package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMilestoneCheck(t *testing.T) {
	for line, want := range map[string]string{
		"M5 Br8kout plays (check: `sh scripts/evidence.sh`)":     "sh scripts/evidence.sh",
		"M3 IBM (check: a) then (check: ./verify.sh && echo ok)": "./verify.sh && echo ok",
		"fix: corax 8XY6 sets VF":                                "",
	} {
		if got := milestoneCheck(line); got != want {
			t.Errorf("milestoneCheck(%q) = %q, want %q", line, got, want)
		}
	}
}

// gitRepo makes a repo whose first commit has a green verify.sh and returns it with a commit helper.
// commit(green) writes verify.sh as exit 0 or exit 1 (plus a unique file) and commits it, returning the hash.
func gitRepo(t *testing.T) (string, func(green bool) string) {
	dir := t.TempDir()
	n := 0
	run := func(args ...string) {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	commit := func(green bool) string {
		n++
		body := "exit 1\n"
		if green {
			body = "exit 0\n"
		}
		os.WriteFile(filepath.Join(dir, "verify.sh"), []byte(body), 0644)
		os.WriteFile(filepath.Join(dir, "f"+string(rune('a'+n))), []byte("x"), 0644)
		run("add", "-A")
		run("commit", "-qm", "c")
		return gitHead(dir)
	}
	run("init", "-q")
	return dir, commit
}

func subject(dir string) string {
	out, _ := exec.Command("git", "-C", dir, "log", "-1", "--format=%s").Output()
	return strings.TrimSpace(string(out))
}

func TestKeepGreenDropsRedTip(t *testing.T) {
	dir, commit := gitRepo(t)
	base := commit(true)
	g1 := commit(true)
	commit(false)
	if kept := keepGreen(dir, base, "M1 x", 5); kept != g1 || gitHead(dir) != g1 {
		t.Fatalf("kept %s head %s, want g1 %s", kept, gitHead(dir), g1)
	}
}

func TestKeepGreenCommitsGreenWorkingTree(t *testing.T) {
	dir, commit := gitRepo(t)
	base := commit(true)
	commit(true)
	os.WriteFile(filepath.Join(dir, "new.txt"), []byte("work"), 0644)
	kept := keepGreen(dir, base, "M1 x\nmore", 5)
	if kept != gitHead(dir) || !strings.HasPrefix(subject(dir), "openloop: wip M1 x") || gitDirty(dir) {
		t.Fatalf("green working tree not committed and kept: subject %q dirty %v", subject(dir), gitDirty(dir))
	}
}

func TestKeepGreenFallsBackToHeadBefore(t *testing.T) {
	dir, commit := gitRepo(t)
	base := commit(true)
	commit(false)
	commit(false)
	if kept := keepGreen(dir, base, "M1 x", 5); kept != base || gitHead(dir) != base || gitDirty(dir) {
		t.Fatalf("kept %s head %s, want base %s", kept, gitHead(dir), base)
	}
}

func TestKeepGreenRespectsMaxBack(t *testing.T) {
	dir, commit := gitRepo(t)
	base := commit(true)
	commit(true)
	commit(false)
	commit(false)
	if kept := keepGreen(dir, base, "M1 x", 1); kept != base {
		t.Fatalf("maxBack 1 should give up and return base, kept %s", kept)
	}
}

func TestRunCheckTimesOut(t *testing.T) {
	old := checkTimeout
	checkTimeout = 2 * time.Second
	defer func() { checkTimeout = old }()
	start := time.Now()
	if ok, _ := runCheckOut(t.TempDir(), "sleep 60"); ok || time.Since(start) > 15*time.Second {
		t.Fatalf("want a failed check within 15s, got ok=%v after %s", ok, time.Since(start))
	}
}

func TestMilestoneClaimed(t *testing.T) {
	dir := t.TempDir()
	if milestoneClaimed(dir) != "" {
		t.Fatal("no file: no claim")
	}
	os.WriteFile(filepath.Join(dir, "MILESTONE-MET"), []byte("met: x\n"), 0644)
	if got := milestoneClaimed(dir); got != "met: x" {
		t.Fatalf("got %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "MILESTONE-MET")); err == nil {
		t.Fatal("claim file should be removed")
	}
}

func TestSessionOutcome(t *testing.T) {
	ok, bad := error(nil), errors.New("exit 1")
	cases := []struct {
		kept, check, claim string
		err                error
		want               outcome
	}{
		{"base", "sh e.sh", "met", ok, failItem},    // nothing kept
		{"c1", "", "", ok, closeItem},               // fix item, green
		{"c1", "sh e.sh", "met", ok, closeItem},     // claimed and the loop's run passes
		{"c1", "sh e.sh", "met", bad, continueItem}, // claimed, but the loop's run fails
		{"c1", "sh e.sh", "", ok, continueItem},     // progress, no claim
	}
	for _, c := range cases {
		if got := sessionOutcome(c.kept, "base", c.check, c.claim, c.err); got != c.want {
			t.Errorf("%+v: got %v", c, got)
		}
	}
}

// The session can rewrite its item's check in PLAN.md; the loop keeps using the command from the line it read before.
func TestCheckComesFromPreSessionLine(t *testing.T) {
	if milestoneCheck("M5 x (check: sh strict.sh)") != "sh strict.sh" {
		t.Fatal("check must come from the pre-session line")
	}
}

func TestNoMicroSizingInPrompts(t *testing.T) {
	for _, f := range []string{"main.go", "review.go", "lineage.go", "oracle.go", "roles.go"} {
		b, _ := os.ReadFile(f)
		for _, bad := range []string{"one file or one failing test", "about 10 minutes", "~10 minutes"} {
			if strings.Contains(string(b), bad) {
				t.Errorf("%s still contains %q", f, bad)
			}
		}
	}
	if !strings.Contains(milestoneRule, "(check:") || !strings.Contains(milestoneSessionNote, "MILESTONE-MET") {
		t.Fatal("rule constants missing their key parts")
	}
}
