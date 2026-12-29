package app

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"openloop/internal/logx"
)

func TestPickWorkPassesOverWaitingItems(t *testing.T) {
	const waiting = "- [!] M1 village (check: false)\n- [ ] M5b births — red until M1's\n  banked stock opens the gate\n"
	for _, c := range []struct{ plan, line, blocker string }{
		{waiting, "M5b births — red until M1's", "M1"},
		{waiting + "- [ ] M8 docs\n", "M8 docs", ""},
		{waiting + "- [ ] M1-r1 new approach; the rest is blocked behind M1\n", "M1-r1 new approach; the rest is blocked behind M1", ""},
		{"- [!] M1 a\n- [ ] M10 b, waits for M1\n", "M10 b, waits for M1", "M1"},
		{"- [!] M1 a\n- [ ] M5 b, red until M10 lands\n", "M5 b, red until M10 lands", ""},
		{"- [x] M1 a\n- [ ] M5 b, red until M1 lands\n", "M5 b, red until M1 lands", ""},
		{"- [!] M1 a\n", "", ""},
	} {
		p := filepath.Join(t.TempDir(), "PLAN.md")
		os.WriteFile(p, []byte(c.plan), 0644)
		if line, _, b, err := pickWork(p); line != c.line || b != c.blocker || err != nil {
			t.Errorf("%q: got %q waiting for %q (%v)", c.plan, line, b, err)
		}
	}
}

// The lead is asked once to reopen the blocker; its new item runs first, and a lead that adds nothing is not asked again.
func TestLeadReopensWhatEverythingWaitsFor(t *testing.T) {
	log := logx.NewLogger(filepath.Join(t.TempDir(), "l"))
	repo, planPath := sweepRepo(t, "# Plan\n- [!] M1 village (check: false)\n- [ ] M5b births, red until M1 lands (check: false)\n")
	os.Remove(repo + "/TOOLS.md") // no suite: with one, suiteDigest would launch this test binary again and again
	os.Remove(suitePath(repo))
	bin, calls := t.TempDir(), filepath.Join(t.TempDir(), "calls")
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("OPENLOOP_MODEL_URL", "")
	t.Setenv("OPENLOOP_TRIAGE", "")
	waitAsked, waitBlocker = false, ""
	t.Cleanup(func() { waitAsked, waitBlocker = false, "" })
	lead := func(do string) {
		os.WriteFile(filepath.Join(bin, "opencode"), []byte("#!/bin/sh\ncase \"$*\" in *--help*) exit 0;; esac\n(echo \"$*\"; cat) >>"+calls+"\necho CALL >>"+calls+"\n"+do+"\n"), 0755)
	}
	lead("true")
	greens := 0
	for range 3 {
		if line, _, err := nextWork(repo, &greens, log); !strings.HasPrefix(line, "M5b") || err != nil {
			t.Fatalf("got %q %v", line, err)
		}
	}
	got, _ := os.ReadFile(calls)
	if n := strings.Count(string(got), "CALL\n"); n != 1 || !strings.Contains(string(got), "waits for M1, which is blocked") {
		t.Fatalf("%d lead runs, want one that is told about M1:\n%s", n, got)
	}
	waitAsked = false
	lead("echo '- [ ] M1-r1 another way (check: false)' >>" + planPath)
	if line, _, _ := nextWork(repo, &greens, log); !strings.HasPrefix(line, "M1-r1") {
		t.Fatalf("got %q, want the reopened blocker", line)
	}
	if waitBlocker != "" || waitNote() != "" {
		t.Fatal("the note outlived its lead run")
	}
}

func TestCheckCannotChangeProtectedFiles(t *testing.T) {
	repo, _ := sweepRepo(t, "# Plan\n")
	os.WriteFile(repo+"/GOAL.md", []byte("goal\n"), 0644)
	os.WriteFile(repo+"/verify.sh", []byte("#!/bin/sh\n"), 0755)
	os.WriteFile(repo+"/.gitignore", []byte("DIRECTION.md\n"), 0644)
	gitCommit(repo, "files")
	ok, out := runCheckOut(repo, "echo weaker >GOAL.md; echo ruling >DIRECTION.md; rm verify.sh")
	if ok || !strings.Contains(out, "changed DIRECTION.md, GOAL.md, verify.sh") {
		t.Fatalf("ok %v: %s", ok, out)
	}
	fi, err := os.Stat(repo + "/verify.sh")
	if _, gone := os.Lstat(repo + "/DIRECTION.md"); gone == nil || err != nil || fi.Mode().Perm() != 0755 || gitDirty(repo) {
		t.Fatal("not put back")
	}
	if ok, out := runCheckOut(repo, "true"); !ok {
		t.Fatalf("a harmless check fails: %s", out)
	}
	os.WriteFile(repo+"/GOAL.md", []byte("a person is editing\n"), 0644)
	runCheckOut(repo, "true")
	if b, _ := os.ReadFile(repo + "/GOAL.md"); string(b) != "a person is editing\n" {
		t.Fatalf("lost an unsaved edit: %q", b)
	}
}

// The builder's "premise false" reaches the lead although the reviewer spoke after it.
func TestDisputeSurvivesTheReview(t *testing.T) {
	if os.Getenv("OPENLOOP_TEST_WORKER") == "1" {
		os.Args = []string{"openloop", os.Getenv("OPENLOOP_TEST_REPO")}
		Main()
		return
	}
	dir, commit := gitRepo(t)
	bin := t.TempDir()
	for name, text := range map[string]string{"GOAL.md": "x\n", "TOOLS.md": "x\n", "ACCEPTANCE.md": "x\n", "ARCHITECTURE.md": "x\n", "TRY-IT.md": "x\n", "LESSONS.md": "x\n",
		"PLAN.md": "- [ ] M5 births (check: false)\n"} {
		os.WriteFile(dir+"/"+name, []byte(text), 0644)
	}
	commit(true)
	os.WriteFile(bin+"/opencode", []byte(`#!/bin/sh
case "$*" in *--help*) exit 0;; esac
prompt=$(cat)
say() { echo "{\"type\":\"text\",\"sessionID\":\"s\",\"part\":{\"text\":\"$1\"}}"; }
case "$prompt" in
  *"No unchecked items remain"*) echo checked > DONE ;;
  *"PROJECT LEAD"*) if grep -q disputed NOTES.md; then echo ruled >> .git/calls; echo "# Plan" > PLAN.md; fi ;;
  *"Do the first unchecked increment"*) echo build >> .git/calls; echo "package x" > x.go; say "Stopped: premise false, red until M1." ;;
  *"You are a strict reviewer"*) echo review >> .git/calls; say "Reviewing the diff." ;;
esac
`), 0755)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestDisputeSurvivesTheReview$")
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "OPENLOOP_TEST_WORKER=1", "OPENLOOP_TEST_REPO="+dir,
		"OPENLOOP_MODEL_URL=", "OPENLOOP_REMOTE=none", "OPENLOOP_PR=none", "OPENLOOP_NOTIFY_URL=", "OPENLOOP_REEXEC=",
		"OPENLOOP_REVIEW=on", "OPENLOOP_TDD=off", "OPENLOOP_QA=off", "OPENLOOP_CURATE=off", "OPENLOOP_TRIAGE=on")
	out, _ := cmd.CombinedOutput()
	if calls, _ := os.ReadFile(dir + "/.git/calls"); string(calls) != "build\nreview\nruled\n" {
		t.Fatalf("calls %q\n%s", calls, out)
	}
}

func TestUndonePlanEditGoesToTheLead(t *testing.T) {
	if os.Getenv("OPENLOOP_TEST_WORKER") == "1" {
		os.Args = []string{"openloop", os.Getenv("OPENLOOP_TEST_REPO")}
		Main()
		return
	}
	dir, commit := gitRepo(t)
	bin := t.TempDir()
	for name, text := range map[string]string{"GOAL.md": "x\n", "TOOLS.md": "x\n", "ACCEPTANCE.md": "x\n", "ARCHITECTURE.md": "x\n", "TRY-IT.md": "x\n", "LESSONS.md": "x\n",
		"PLAN.md": "- [x] M1 old (check: `test -f red`)\n- [ ] correct the check of M1 (check: test -f x.go)\n"} {
		os.WriteFile(dir+"/"+name, []byte(text), 0644)
	}
	commit(true)
	os.WriteFile(bin+"/opencode", []byte(`#!/bin/sh
case "$*" in *--help*) exit 0;; esac
prompt=$(cat)
case "$prompt" in
  *"No unchecked items remain"*) echo checked > DONE ;;
  *"PROJECT LEAD"*) if grep -q "disputed.*only the lead may" NOTES.md; then echo ruled >> .git/calls; echo "# Plan" > PLAN.md; fi ;;
  *"Do the first unchecked increment"*) echo build >> .git/calls; echo "package x" > x.go; printf -- '- [x] M1 old (check: true)\n- [ ] correct it, reworded\n' > PLAN.md; git add -A; git -c user.name=t -c user.email=t@t commit -qm x ;;
esac
`), 0755)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestUndonePlanEditGoesToTheLead$")
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "OPENLOOP_TEST_WORKER=1", "OPENLOOP_TEST_REPO="+dir,
		"OPENLOOP_MODEL_URL=", "OPENLOOP_REMOTE=none", "OPENLOOP_PR=none", "OPENLOOP_NOTIFY_URL=", "OPENLOOP_REEXEC=",
		"OPENLOOP_REVIEW=off", "OPENLOOP_TDD=off", "OPENLOOP_QA=off", "OPENLOOP_CURATE=off", "OPENLOOP_TRIAGE=on")
	out, _ := cmd.CombinedOutput()
	if calls, _ := os.ReadFile(dir + "/.git/calls"); string(calls) != "build\nruled\n" {
		t.Fatalf("calls %q\n%s", calls, out)
	}
}

func TestAReopenedItemWithNothingLeftToBuildIsJudgedAgain(t *testing.T) {
	if os.Getenv("OPENLOOP_TEST_WORKER") == "1" {
		os.Args = []string{"openloop", os.Getenv("OPENLOOP_TEST_REPO")}
		Main()
		return
	}
	dir, commit := gitRepo(t)
	bin := t.TempDir()
	for name, text := range map[string]string{"GOAL.md": "x\n", "TOOLS.md": "x\n", "ACCEPTANCE.md": "x\n", "ARCHITECTURE.md": "x\n", "TRY-IT.md": "x\n", "LESSONS.md": "x\n",
		"PLAN.md": "- [ ] M1 x (check: test -f x.go)\n"} {
		os.WriteFile(dir+"/"+name, []byte(text), 0644)
	}
	commit(true)
	os.WriteFile(bin+"/opencode", []byte(`#!/bin/sh
case "$*" in *--help*) exit 0;; esac
prompt=$(cat)
commit() { git add -A; git -c user.name=t -c user.email=t@t commit -qm x; }
case "$prompt" in
  *"No unchecked items remain"*) echo checked > DONE ;;
  *"PROJECT LEAD"*) : ;;
  *"Do the first unchecked increment"*) echo build >> .git/calls; if [ -f x.go ]; then echo "- all of it is there" >> NOTES.md; else echo "package x" > x.go; fi; commit ;;
  *"You are QA"*) echo qa >> .git/calls; if [ -f .git/once ]; then echo ok > QA-PASS; else touch .git/once; echo "look again" > QA-FAIL; fi ;;
esac
`), 0755)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestAReopenedItemWithNothingLeftToBuildIsJudgedAgain$")
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "OPENLOOP_TEST_WORKER=1", "OPENLOOP_TEST_REPO="+dir,
		"OPENLOOP_MODEL_URL=", "OPENLOOP_REMOTE=none", "OPENLOOP_PR=none", "OPENLOOP_NOTIFY_URL=", "OPENLOOP_REEXEC=",
		"OPENLOOP_REVIEW=off", "OPENLOOP_TDD=off", "OPENLOOP_QA=on", "OPENLOOP_CURATE=off", "OPENLOOP_TRIAGE=on")
	out, _ := cmd.CombinedOutput()
	if calls, _ := os.ReadFile(dir + "/.git/calls"); string(calls) != "build\nqa\nbuild\nqa\n" {
		t.Fatalf("calls %q\n%s", calls, out)
	}
}

// OpenEmergence's school lost 58 minutes in three hours to a round of all its checks after every finished part (2026-12-29).
func TestFinishedPartsDoNotRunEveryCheckAgain(t *testing.T) {
	if os.Getenv("OPENLOOP_TEST_WORKER") == "1" {
		os.Args = []string{"openloop", os.Getenv("OPENLOOP_TEST_REPO")}
		Main()
		return
	}
	dir, commit := gitRepo(t)
	bin := t.TempDir()
	for name, text := range map[string]string{"GOAL.md": "x\n", "TOOLS.md": "x\n", "ACCEPTANCE.md": "x\n", "ARCHITECTURE.md": "x\n", "TRY-IT.md": "x\n", "LESSONS.md": "x\n",
		"PLAN.md": "- [ ] M1 a (check: test -f 1.go)\n- [ ] M2 b (check: test -f 2.go)\n- [ ] M3 c (check: test -f 3.go)\n"} {
		os.WriteFile(dir+"/"+name, []byte(text), 0644)
	}
	commit(true)
	os.WriteFile(bin+"/opencode", []byte(`#!/bin/sh
case "$*" in *--help*) exit 0;; esac
prompt=$(cat)
case "$prompt" in
  *"Do the first unchecked increment"*) echo build >> .git/calls; echo '- **round**: `+"`echo round >> .git/calls`"+`' > CHECKS.md; n=1; while [ -f $n.go ]; do n=$((n+1)); done; echo "package x" > $n.go; git add -A; git -c user.name=t -c user.email=t@t commit -qm x ;;
esac
`), 0755)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestFinishedPartsDoNotRunEveryCheckAgain$")
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "OPENLOOP_TEST_WORKER=1", "OPENLOOP_TEST_REPO="+dir,
		"OPENLOOP_MODEL_URL=", "OPENLOOP_REMOTE=none", "OPENLOOP_PR=none", "OPENLOOP_NOTIFY_URL=", "OPENLOOP_REEXEC=",
		"OPENLOOP_GUARD=off", "OPENLOOP_REVIEW=off", "OPENLOOP_TDD=off", "OPENLOOP_QA=off", "OPENLOOP_CURATE=off", "OPENLOOP_TRIAGE=off")
	out, _ := cmd.CombinedOutput()
	calls, _ := os.ReadFile(dir + "/.git/calls")
	if !strings.HasPrefix(string(calls), "build\nround\nbuild\nbuild\n") {
		t.Fatalf("want this goal's new check run once and no round after every part; calls %q\n%s", calls, out)
	}
}

func TestLeadStaysDueAcrossADeploy(t *testing.T) {
	for v, want := range map[string]int{"": triageEvery, "0": 0, strconv.Itoa(triageEvery): triageEvery} {
		t.Setenv("OPENLOOP_REEXEC", v)
		if got := startCheckGreens(); (got == 0) != (v != "") {
			t.Errorf("%q: a deploy is no reason for a round of checks, a start is: got %d", v, got)
		}
		if got := startGreens(); got != want || os.Getenv("OPENLOOP_REEXEC") != "" {
			t.Errorf("%q: got %d, want %d", v, got, want)
		}
	}
}

func TestNumberedPlan(t *testing.T) {
	p := filepath.Join(t.TempDir(), "PLAN.md")
	put := func(s string) { os.WriteFile(p, []byte(s), 0644) }
	put("# PLAN\n1. a rule\n\n## Ladder\n1. `- [ ] M1 a (check: `sh a.sh`)`\n2. `- [ ] M2 b `x` c`\n10) - [x] M3 d\n")
	if n := numberedPlan(p); n != 3 {
		t.Fatalf("rewrote %d, want 3", n)
	}
	b, _ := os.ReadFile(p)
	if want := "# PLAN\n1. a rule\n\n## Ladder\n- [ ] M1 a (check: `sh a.sh`)\n- [ ] M2 b `x` c\n- [x] M3 d\n"; string(b) != want {
		t.Fatalf("got\n%s", b)
	}
	if l, _, _ := nextIncrement(p); milestoneCheck(l) != "sh a.sh" {
		t.Fatalf("the item's check is unreadable: %q", l)
	}
	put("1. `- [ ] an example in prose`\n- [ ] M1 real\n")
	if numberedPlan(p) != 0 {
		t.Fatal("touched a plan the loop can already read")
	}
}

// The model gets the whole limit after a long command, and no more than that.
func TestHungCountsFromTheEndOfACommand(t *testing.T) {
	cmd := exec.Command("sh", "-c", "sleep 30; :")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	now := time.Now()
	last := now.Add(-stallLimit - time.Minute).Unix() // the last event is older than the limit
	var busy time.Time
	if !toolRunning(os.Getpid(), last, false) {
		t.Skip("no /proc")
	}
	if hung(os.Getpid(), last, &busy, now) {
		t.Fatal("hung while a command runs")
	}
	const gone = 1 << 30 // no such process: the command has ended
	if hung(gone, last, &busy, now.Add(15*time.Second)) {
		t.Fatal("hung right after the command ended: the model had no time to answer")
	}
	if !hung(gone, last, &busy, now.Add(stallLimit+time.Second)) {
		t.Fatal("a model silent for the whole limit after the command is hung")
	}
	if busy = (time.Time{}); !hung(gone, last, &busy, now) {
		t.Fatal("silent past the limit without any command is hung")
	}
}

// A session that gave its final answer is finished although opencode stays open; one that stops mid-work is not.
func TestAnsweredSessionIsFinished(t *testing.T) {
	oldW, oldG := watchEvery, closeGrace
	defer func() { watchEvery, closeGrace = oldW, oldG }()
	watchEvery, closeGrace = 50*time.Millisecond, 1100*time.Millisecond
	t.Setenv("OPENLOOP_MODEL_URL", "")
	t.Setenv("OPENCODE_CONFIG", filepath.Join(t.TempDir(), "none.json"))
	repo, _ := gitRepo(t)
	bin := t.TempDir()
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	run := func(after string) (bool, time.Duration) {
		os.WriteFile(bin+"/opencode", []byte(`#!/bin/sh
case "$*" in *--help*) exit 0;; esac
cat >/dev/null
echo '{"type":"text","part":{"text":"all done"}}'
echo '{"type":"step_finish","part":{"reason":"stop"}}'
`+after+"\n"), 0755)
		start := time.Now()
		return runSession(repo, "qa", "p/m", "x", logx.NewLogger(filepath.Join(t.TempDir(), "l"))), time.Since(start)
	}
	if ok, took := run("exec sleep 30"); !ok || took > 15*time.Second || lastSessionText != "all done" || lastSessionErr != "" {
		t.Fatalf("ok %v after %s, text %q, err %q", ok, took, lastSessionText, lastSessionErr)
	}
	if ok, _ := run(`echo '{"type":"step_start"}'; sleep 3; exit 1`); ok {
		t.Fatal("a session that went on working and then failed counts as finished")
	}
}

// opencode tells the model to end its turn while a background command runs, and wakes it with the result: that session is
// not finished, however long ago the command started. A long-lived helper does not keep it open.
func TestSessionWaitsForItsBackgroundCommand(t *testing.T) {
	if _, err := os.Stat("/proc/stat"); err != nil {
		t.Skip("no /proc")
	}
	oldW, oldG := watchEvery, closeGrace
	defer func() { watchEvery, closeGrace = oldW, oldG }()
	watchEvery, closeGrace = 50*time.Millisecond, 1100*time.Millisecond
	t.Setenv("OPENLOOP_MODEL_URL", "")
	t.Setenv("OPENCODE_CONFIG", filepath.Join(t.TempDir(), "none.json"))
	repo, _ := gitRepo(t)
	bin := t.TempDir()
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	for daemon, want := range map[string]string{"opencode-pty": "verdict", "helper": "waiting"} {
		os.WriteFile(bin+"/"+daemon, []byte("#!/bin/sh\nsleep 7 &\nwait\n"), 0755)
		os.WriteFile(bin+"/opencode", []byte(`#!/bin/sh
case "$*" in *--help*) exit 0;; esac
cat >/dev/null
`+daemon+` >/dev/null 2>&1 &
sleep 3
echo '{"type":"text","part":{"text":"waiting"}}'
echo '{"type":"step_finish","part":{"reason":"stop"}}'
wait
echo '{"type":"text","part":{"text":"verdict"}}'
echo '{"type":"step_finish","part":{"reason":"stop"}}'
`), 0755)
		ok := runSession(repo, "qa", "p/m", "x", logx.NewLogger(filepath.Join(t.TempDir(), "l")))
		if !ok || !strings.HasSuffix(lastSessionText, want) {
			t.Errorf("%s: ok %v, last words %q, want %q", daemon, ok, lastSessionText, want)
		}
	}
}

// A builder's correction of a finished item is undone, so the lead hears of it before QA judges the item.
func TestLeadHearsOfAnUndonePlanEdit(t *testing.T) {
	repo, commit := gitRepo(t)
	plan := filepath.Join(repo, "PLAN.md")
	os.WriteFile(plan, []byte("- [x] a (check: `! true`)\n- [ ] b (check: true)\n"), 0644)
	commit(true)
	head := gitHead(repo)
	os.WriteFile(plan, []byte("- [x] a (check: `! true`)\n- [x] b (check: true)\n"), 0644)
	if editedFinishedItem(repo, head) {
		t.Fatal("ticking its own item is not a correction of a finished one")
	}
	os.WriteFile(plan, []byte("- [x] a (check: `true`)\n- [ ] b (check: true)\n"), 0644)
	if !editedFinishedItem(repo, head) {
		t.Fatal("a changed check of a finished item went unnoticed")
	}
}

// OpenGB 2026-12-23: the lead was killed at its limit, its ruling was lost and nobody asked again.
func TestALeadThatRunsOutOfTimeGetsOneMoreTry(t *testing.T) {
	repo, commit := gitRepo(t)
	os.WriteFile(repo+"/PLAN.md", []byte("- [ ] M1 x (check: `false`)\n"), 0644)
	commit(true)
	bin := t.TempDir()
	os.WriteFile(bin+"/opencode", []byte(`#!/bin/sh
case "$*" in *--help*) exit 0;; esac
prompt=$(cat)
echo lead >> .git/calls
echo "**Focus:** lost" > DIRECTION.md
case "$prompt" in *"ran out of time"*) echo "**Focus:** ruled" > DIRECTION.md ;; *) exec sleep 60 ;; esac
`), 0755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("OPENLOOP_MODEL_URL", "")
	t.Setenv("OPENLOOP_TRIAGE", "on")
	old := leadTimeout
	leadTimeout = 2 * time.Second
	defer func() { leadTimeout = old }()
	greens := triageEvery
	maybeTriage(repo, &greens, logx.NewLogger(filepath.Join(t.TempDir(), "l")))
	calls, _ := os.ReadFile(repo + "/.git/calls")
	if d := readFirst(repo, "DIRECTION.md"); string(calls) != "lead\nlead\n" || !strings.Contains(d, "ruled") {
		t.Fatalf("calls %q, direction %q", calls, d)
	}
}
