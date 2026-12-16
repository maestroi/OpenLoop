package main

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Exercise the actual scheduler and git transitions without contacting a model,
// publishing a branch, or using a project checkout.
func TestOneReviewPerDecision(t *testing.T) {
	if os.Getenv("OPENLOOP_TEST_WORKER") == "1" {
		os.Args = []string{"openloop", os.Getenv("OPENLOOP_TEST_REPO")}
		main()
		return
	}
	dir, commit := gitRepo(t)
	bin := t.TempDir()
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"GOAL.md", "TOOLS.md", "ACCEPTANCE.md", "ARCHITECTURE.md", "TRY-IT.md"} {
		write(dir+"/"+name, "fixture\n")
	}
	write(dir+"/PLAN.md", "- [ ] M1 produce the result (check: sh probe.sh)\n")
	write(dir+"/probe.sh", "echo probe >> .git/calls\ntest -s result\n")
	commit(true)
	write(bin+"/opencode", `#!/bin/sh
case "$*" in *--help*) exit 0;; esac
prompt=$(cat)
case "$prompt" in
  *"No unchecked items remain"*) echo final >> .git/calls; echo checked > DONE ;;
  *"Maintain the playbook"*) echo curate >> .git/calls; echo lessons > LESSONS.md ;;
  *"PROJECT LEAD"*) echo plan >> .git/calls; echo "M1: produce the result" > ACCEPTANCE.md ;;
  *"Do the first unchecked increment"*)
    echo build >> .git/calls
    echo ok > result
    head -c 12000 /dev/zero | tr '\000' x > NOTES.md ;;
  *"You are QA"*) echo qa >> .git/calls; echo checked > QA-PASS ;;
  *) echo unexpected >> .git/calls; exit 1 ;;
esac
`)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestOneReviewPerDecision$")
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "OPENLOOP_TEST_WORKER=1", "OPENLOOP_TEST_REPO="+dir,
		"OPENLOOP_MODEL_URL=", "OPENLOOP_REMOTE=none", "OPENLOOP_PR=none", "OPENLOOP_NOTIFY_URL=", "OPENLOOP_REEXEC=",
		"OPENLOOP_REVIEW=off", "OPENLOOP_TDD=on", "OPENLOOP_QA=on", "OPENLOOP_CURATE=on", "OPENLOOP_TRIAGE=on")
	out, err := cmd.CombinedOutput()
	calls, _ := os.ReadFile(dir + "/.git/calls")
	// The check runs before the build, after it (shared with TDD), and at DONE.
	if err != nil || string(calls) != "plan\nprobe\nbuild\nprobe\nqa\nfinal\nprobe\n" || !strings.Contains(string(out), "goal met (DONE") {
		t.Fatalf("worker %v, calls %q\n%s", err, calls, out)
	}
}

func TestReleasePrepEvidence(t *testing.T) {
	for _, line := range []string{"[devops] Release prep", "[devops] Release prep: " + tryItGuide} {
		p := rolePrompt("devops", "/r", line, "")
		if strings.Count(p, tryItGuide) != 1 || !strings.Contains(p, "one fresh clone") || !strings.Contains(p, "missing or stale") || strings.Contains(p, "each with a command you ran from a fresh clone") {
			t.Fatal(p)
		}
	}
}

func TestFastPlanNeedsCurrentGoalProofs(t *testing.T) {
	dir, commit := gitRepo(t)
	put := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(dir+"/"+name, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("OPENLOOP_QA", "off")
	const old = "- **old** (M1): `true`\n"
	put("CHECKS.md", old)
	put("GOAL.md", "next goal")
	commit(true)
	put("ACCEPTANCE.md", "M1: startup\nM2: action\nM3: exit\n")
	const partial = old + "- **second** (M2): `true`\n- **unrelated**: `true`\n"
	put("CHECKS.md", partial)
	if got := strings.Join(missingProofs(dir), ", "); got != "M1, M3" {
		t.Fatalf("partial coverage: %q", got)
	}
	if why := qa(dir, "", coverageItem, nil); !strings.Contains(why, "M1, M3") {
		t.Fatalf("accepted partial coverage: %q", why)
	}
	put("CHECKS.md", partial+"- **start** (M1): `sh start.sh`\n- **end** (M3): `sh end.sh`\n")
	if got := missingProofs(dir); len(got) != 0 {
		t.Fatalf("unexpected extra checks session: %v", got)
	}
	if why := qa(dir, "", coverageItem, nil); why != "" {
		t.Fatal(why)
	}
}

func TestGateLearnsOrderOnly(t *testing.T) {
	dir, commit := gitRepo(t)
	put := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(dir+"/"+name, []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	put("package.json", `{"version":"1.0.0"}`)
	put("CHECKS.md", "- **release**: `sh proof.sh`\n")
	run := func(script string, pass bool, setups ...string) {
		t.Helper()
		put("proof.sh", script)
		head := commit(true)
		if got := failingChecks(dir); (len(got) == 0) != pass {
			t.Fatalf("pass=%t, failures=%v", pass, got)
		}
		var actual []string
		for _, r := range readCheckRuns(dir, 100) {
			if r.Commit == head {
				actual = append(actual, r.LocalTag)
			}
		}
		if strings.Join(actual, "|") != strings.Join(setups, "|") || len(actual) != len(setups) {
			t.Fatalf("got %q, want %q", actual, setups)
		}
		if gitOut(dir, "tag", "-l") != "" {
			t.Fatal("leaked local release tag")
		}
	}
	const tag = "v1.0.0"
	const tagged = "git rev-parse --verify refs/tags/v1.0.0"
	run(tagged, true, "", tag)
	if d := recordedChecksDigest(dir); !strings.Contains(d, "temporary local release tag") || strings.Contains(d, "failing:") {
		t.Fatal(d)
	}
	run(tagged, true, tag)
	run("exit 1", false, tag, "")
	run("! "+tagged, true, tag, "")
	run(tagged, true, "", tag)
	put("CHECKS.md", "- **release**: `sh proof.sh different`\n")
	run(tagged, true, "", tag)
}
