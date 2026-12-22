package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"openloop/internal/logx"
)

func sweepRepo(t *testing.T, plan string) (string, string) {
	t.Helper()
	repo := t.TempDir()
	for _, a := range [][]string{{"init", "-q"}, {"-c", "user.email=t@t", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "x"}} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", a, out)
		}
	}
	os.WriteFile(filepath.Join(repo, "TOOLS.md"), []byte("`/x/openloop sst --set z80 --op \"00\" -- ./ad`\n"), 0644)
	planPath := filepath.Join(repo, "PLAN.md")
	os.WriteFile(planPath, []byte(plan), 0644)
	os.WriteFile(suitePath(repo), []byte("head "+gitHead(repo)+"\n"+
		"FAIL 37              771/1000  first: FAIL 37 case \"37 0000\" (0 cases passed before it)\n"+
		"FAIL ed b0             0/1000  first: FAIL ed b0 case \"ED B0 0000\" (0 cases passed before it)\n"+
		"FAIL 08                0/1000  first: FAIL 08 case \"08 0000\" (0 cases passed before it)\n"+
		"sst: 1/2 cases pass in 3 files, 3 files fail\n"), 0644)
	return repo, planPath
}

// The worst file goes on top of the open work; a blocked file is skipped; only one sweep item is open at a time.
func TestSuiteSweepQueuesTheWorstFile(t *testing.T) {
	log := logx.NewLogger(filepath.Join(t.TempDir(), "l"))
	repo, planPath := sweepRepo(t, "# Plan\n- [x] done\n- [!] fix: (suite ed b0) old attempt\n- [ ] M5 snapshots\n")
	if !suiteSweep(repo, planPath, log) {
		t.Fatal("want a sweep item")
	}
	plan, _ := os.ReadFile(planPath)
	lines := strings.Split(string(plan), "\n")
	open := ""
	for _, l := range lines {
		if strings.HasPrefix(l, "- [ ]") {
			open = l
			break
		}
	}
	// ed b0 is blocked, so the next worst (08, 0/1000) comes first, above M5, with its own --op check
	if !strings.Contains(open, "fix: (suite 08)") || !strings.Contains(open, `sst --set z80 --op "08" -- ./ad`) || strings.Contains(open, "--all") {
		t.Fatalf("first open item: %q", open)
	}
	if suiteSweep(repo, planPath, log) {
		t.Fatal("a second sweep item while one is open")
	}
}

// A file that passed in the last run and fails now queues a regression; one that failed before does not.
func TestSuiteRatchetQueuesNewFailures(t *testing.T) {
	log := logx.NewLogger(filepath.Join(t.TempDir(), "l"))
	repo, planPath := sweepRepo(t, "# Plan\n- [ ] M5 snapshots\n")
	old := []string{"FAIL 37  771/1000  first: x"}
	if suiteRatchet(repo, "abcdef1234", old, []string{"FAIL 37  700/1000  first: x"}, log) {
		t.Fatal("a file that failed before is no regression")
	}
	if !suiteRatchet(repo, "abcdef1234", old, []string{"FAIL 37  771/1000  first: x", "FAIL cb 46  10/1000  first: y"}, log) {
		t.Fatal("want a regression for cb 46")
	}
	plan, _ := os.ReadFile(planPath)
	if !strings.Contains(string(plan), "regression [suite]") || !strings.Contains(string(plan), "`cb 46` passed at abcdef1") {
		t.Fatalf("plan: %s", plan)
	}
}

// After a suite fix, blocked items whose checks pass now close; the rest stay blocked, untouched.
func TestRecheckBlockedClosesPassingItems(t *testing.T) {
	log := logx.NewLogger(filepath.Join(t.TempDir(), "l"))
	repo, planPath := sweepRepo(t, "# Plan\n- [!] M3a z80doc freeze (check: true)\n- [!] M3b whole suite (check: false)\n- [!] tool: no check here\n")
	bin := t.TempDir()
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("OPENLOOP_MODEL_URL", "")
	t.Setenv("OPENLOOP_QA", "")
	judge := func(verdict string) {
		os.WriteFile(filepath.Join(bin, "opencode"), []byte("#!/bin/sh\ncase \"$*\" in *--help*) exit 0;; esac\ncat >/dev/null\necho 'what shows it' >"+repo+"/"+verdict+"\n"), 0755)
	}
	judge("QA-FAIL")
	if n := recheckBlocked(repo, planPath, log); n != 0 || gitDirty(repo) {
		t.Fatalf("a weak check closed %d blocked items (dirty %v)", n, gitDirty(repo))
	}
	judge("QA-PASS")
	if n := recheckBlocked(repo, planPath, log); n != 0 {
		t.Fatal("QA's no holds for this run")
	}
	delete(qaRefused, "M3a z80doc freeze (check: true)")
	if n := recheckBlocked(repo, planPath, log); n != 1 {
		t.Fatalf("closed %d, want 1", n)
	}
	plan, _ := os.ReadFile(planPath)
	if !strings.Contains(string(plan), "- [x] M3a") || !strings.Contains(string(plan), "- [!] M3b") || !strings.Contains(string(plan), "- [!] tool:") {
		t.Fatalf("plan: %s", plan)
	}
}
