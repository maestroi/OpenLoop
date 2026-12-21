package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoalQueueAdvance(t *testing.T) {
	c, f := newTestCtl(t)
	repo, _, _ := nextGoalFixture(t, "MERGED https://example.invalid/pr/1", true) // goal met: DONE is committed
	name := "queuey"
	os.MkdirAll(c.projDir(), 0755)
	os.WriteFile(c.envPath(name), []byte("REPO="+repo+"\nPROJECT_REMOTE_URL=git@github.com:me/emu.git\n"), 0600)
	q := filepath.Join(c.projDir(), name+".goals")
	for _, g := range []string{"04-software", "03-z80"} {
		os.MkdirAll(filepath.Join(q, g), 0755)
		os.WriteFile(filepath.Join(q, g, "GOAL.md"), []byte("# Goal\nThe "+g+" goal for this project.\n"), 0644)
		os.WriteFile(filepath.Join(q, g, "REFERENCES.md"), []byte("- refs of "+g+"\n"), 0644)
	}
	os.MkdirAll(filepath.Join(q, "notes"), 0755) // no GOAL.md: not a queued goal

	merged := false
	defer func(old func(string, string, string) bool) { prMerged = old }(prMerged)
	prMerged = func(_, gh, br string) bool { return merged && gh == "me/emu" && br == "openloop/2026-01-01-r1" }

	c.advanceQueue() // no goal branch recorded yet: fails closed even when merged
	merged = true
	c.advanceQueue()
	if f.active[name] {
		t.Fatal("advanced without a recorded goal branch")
	}
	c.setEnv(name, map[string]string{"OPENLOOP_GOAL_BRANCH": "openloop/2026-01-01-r1"})
	merged = false

	c.advanceQueue() // PR not merged yet: wait
	if f.active[name] || len(queuedGoals(c.projDir(), name)) != 2 {
		t.Fatal("started before the PR was merged")
	}

	merged = true
	c.advanceQueue()
	if !f.active[name] {
		t.Fatal("merged and DONE: the next queued goal should have started")
	}
	if g, _ := os.ReadFile(filepath.Join(repo, "GOAL.md")); !strings.Contains(string(g), "03-z80 goal") {
		t.Fatalf("started the wrong goal: %s", g)
	}
	if r, _ := os.ReadFile(filepath.Join(repo, "REFERENCES.md")); !strings.Contains(string(r), "refs of 03-z80") {
		t.Fatalf("REFERENCES.md not carried: %s", r)
	}
	left := queuedGoals(c.projDir(), name)
	if len(left) != 1 || filepath.Base(left[0]) != "04-software" {
		t.Fatalf("queue after start = %v", left)
	}

	if env, _ := c.readEnv(name); !strings.HasPrefix(env["OPENLOOP_GOAL_BRANCH"], "openloop/") {
		t.Fatalf("goal branch not recorded: %v", env)
	}
	c.advanceQueue() // running: nothing more starts
	if left := queuedGoals(c.projDir(), name); len(left) != 1 {
		t.Fatalf("a running project advanced again: %v", left)
	}
	// stopped again on a branch other than the recorded one (a session checked out an old merged branch): no start
	delete(f.active, name)
	gitRun(repo, "checkout", "-q", "openloop/2026-01-01-r1")
	os.WriteFile(filepath.Join(repo, "DONE"), []byte("x\n"), 0644)
	gitRun(repo, "add", "DONE")
	gitRun(repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "done")
	c.advanceQueue()
	if f.active[name] || len(queuedGoals(c.projDir(), name)) != 1 {
		t.Fatal("advanced on a branch that is not the recorded goal branch")
	}
	if a, _ := os.ReadFile(c.Audit); !strings.Contains(string(a), "loop queue-next-goal 03-z80 queuey ok") {
		t.Fatalf("audit: %s", a)
	}
}

func TestGhRepoOf(t *testing.T) {
	for in, want := range map[string]string{"git@github.com:maestroi/QwenChip-8.git": "maestroi/QwenChip-8", "https://github.com/a/b": "a/b", "https://github.com/a/b.git/": "a/b", "git@gitlab.com:a/b.git": "", "https://github.com/a": "", "": ""} {
		if got := ghRepoOf(in); got != want {
			t.Errorf("ghRepoOf(%q) = %q, want %q", in, got, want)
		}
	}
}

// qwen8080 2026-12-14: the web service restarted right after startNextGoal's commit; the .env, the queue and the loop
// were never updated, and the queue skipped the project for good (its branch no longer matched the recorded one).
func TestGoalQueueResumesAHalfStart(t *testing.T) {
	c, f := newTestCtl(t)
	repo, _, _ := nextGoalFixture(t, "MERGED https://example.invalid/pr/1", true)
	name := "halfway"
	os.MkdirAll(c.projDir(), 0755)
	os.WriteFile(c.envPath(name), []byte("REPO="+repo+"\nPROJECT_REMOTE_URL=git@github.com:me/emu.git\nOPENLOOP_GOAL_BRANCH=openloop/2026-01-01-r1\n"), 0600)
	g := filepath.Join(c.projDir(), name+".goals", "03-z80")
	os.MkdirAll(g, 0755)
	os.WriteFile(filepath.Join(g, "GOAL.md"), []byte("# Goal\nThe z80 goal for this project.\n"), 0644)
	c.setEnv(name, map[string]string{"OPENLOOP_GOAL_PENDING": "03-z80", "OPENLOOP_GOAL_FROM": currentBranch(repo) + "@" + gitHead(repo)})
	br, err := startNextGoal(repo, g) // then the process died: nothing after it ran
	if err != nil {
		t.Fatal(err)
	}
	c.advanceQueue()
	if env, _ := c.readEnv(name); env["OPENLOOP_GOAL_BRANCH"] != br || !f.active[name] {
		t.Fatalf("not resumed: env=%v active=%v", env, f.active[name])
	}
	if len(queuedGoals(c.projDir(), name)) != 0 {
		t.Fatal("the resumed goal is still queued")
	}
	if a, _ := os.ReadFile(c.Audit); !strings.Contains(string(a), "queue-resume-goal 03-z80 halfway ok") {
		t.Fatalf("audit: %s", a)
	}
}

func TestBenchAutoMerge(t *testing.T) {
	c, f := newTestCtl(t)
	repo, _, _ := nextGoalFixture(t, "OPEN https://example.invalid/pr/1", true) // DONE is committed on the goal branch
	name := "benchy"
	os.MkdirAll(c.projDir(), 0755)
	os.WriteFile(c.envPath(name), []byte("REPO="+repo+"\nPROJECT_REMOTE_URL=git@github.com:me/ban.git\nOPENLOOP_GOAL_BRANCH=openloop/2026-01-01-r1\n"), 0600)

	defer func(old func(string, string, string) bool) { prMerged = old }(prMerged)
	prMerged = func(_, _, _ string) bool { return false }
	type call struct{ gh, br, head, token string }
	var calls []call
	defer func(old func(string, string, string, string, string) error) { mergePR = old }(mergePR)
	mergePR = func(_, gh, br, head, token string) error {
		calls = append(calls, call{gh, br, head, token})
		return nil
	}

	c.advanceQueue() // no bench flag: a person merges
	c.setEnv(name, map[string]string{"OPENLOOP_BENCH_AUTOMERGE": "1"})
	c.advanceQueue() // flag but no token file: no merge
	if len(calls) != 0 {
		t.Fatalf("merged without flag and token: %v", calls)
	}
	os.MkdirAll(filepath.Dir(c.keyPath(name)), 0700)
	os.WriteFile(c.keyPath(name)+".gh-token", []byte("tok123\n"), 0600)
	f.active[name] = true
	c.advanceQueue() // running: never merge under a live loop
	if len(calls) != 0 {
		t.Fatalf("merged while running: %v", calls)
	}
	delete(f.active, name)
	c.advanceQueue() // stopped, DONE, flag, token, empty queue (the last goal): merge it
	if len(calls) != 1 || calls[0] != (call{"me/ban", "openloop/2026-01-01-r1", gitHead(repo), "tok123"}) {
		t.Fatalf("calls = %+v", calls)
	}
	if f.active[name] {
		t.Fatal("an empty queue started something")
	}
	if a, _ := os.ReadFile(c.Audit); strings.Contains(string(a), "tok123") {
		t.Fatal("the token reached the audit log")
	}
}

// OL-07: a start that archived the goal but could not start the loop (a busy slot) kept a success result, so the
// queue dropped the goal and nothing ever started it. The folder now stays and the next poll finishes the start.
func TestGoalQueueRetriesAFailedStart(t *testing.T) {
	c, f := newTestCtl(t)
	repo, _, _ := nextGoalFixture(t, "MERGED https://example.invalid/pr/1", true)
	name := "queuey"
	os.MkdirAll(c.projDir(), 0755)
	os.WriteFile(c.envPath(name), []byte("REPO="+repo+"\nPROJECT_REMOTE_URL=git@github.com:me/emu.git\nOPENLOOP_GOAL_BRANCH=openloop/2026-01-01-r1\n"), 0600)
	g := filepath.Join(c.projDir(), name+".goals", "03-z80")
	os.MkdirAll(g, 0755)
	os.WriteFile(filepath.Join(g, "GOAL.md"), []byte("# Goal\nThe 03-z80 goal for this project.\n"), 0644)
	defer func(old func(string, string, string) bool) { prMerged = old }(prMerged)
	prMerged = func(string, string, string) bool { return true }
	busy := true
	c.Sys = func(args ...string) (string, error) {
		if args[0] == "start" && busy {
			return "", errors.New("slot busy")
		}
		return f.run(args...)
	}
	c.advanceQueue()
	if f.active[name] || len(queuedGoals(c.projDir(), name)) != 1 {
		t.Fatal("a failed start must keep its queued goal")
	}
	busy = false
	env, _ := c.readEnv(name)
	rec := env["OPENLOOP_GOAL_PENDING"]
	c.setEnv(name, map[string]string{"OPENLOOP_GOAL_PENDING": "-"}) // the same repo state without the controller's record
	c.advanceQueue()
	if f.active[name] {
		t.Fatal("started from repo content alone, skipping the merge check")
	}
	c.setEnv(name, map[string]string{"OPENLOOP_GOAL_PENDING": rec})
	c.advanceQueue()
	if !f.active[name] || len(queuedGoals(c.projDir(), name)) != 0 {
		t.Fatalf("the next poll should finish the start: active %v, queue %v", f.active[name], queuedGoals(c.projDir(), name))
	}
	if n := strings.Count(gitOut(repo, "log", "--format=%s"), "goal: archive"); n != 1 {
		t.Fatalf("the goal was archived %d times:\n%s", n, gitOut(repo, "log", "--format=%s"))
	}
}

// OL-07: the controller records a goal start before it touches the repo; a start cut off at any step is finished from
// that record, archiving once. Without the record, the same repo state starts nothing (no skipping the merge check).
func TestGoalQueueResumesEachCutOffStep(t *testing.T) {
	for _, step := range []string{"before archive", "after archive", "after new branch", "no record"} {
		t.Run(step, func(t *testing.T) {
			c, f := newTestCtl(t)
			repo, _, _ := nextGoalFixture(t, "MERGED https://example.invalid/pr/1", true)
			name := "cut"
			os.MkdirAll(c.projDir(), 0755)
			os.WriteFile(c.envPath(name), []byte("REPO="+repo+"\nPROJECT_REMOTE_URL=git@github.com:me/emu.git\nOPENLOOP_GOAL_BRANCH=openloop/2026-01-01-r1\n"), 0600)
			g := filepath.Join(c.projDir(), name+".goals", "03-z80")
			os.MkdirAll(g, 0755)
			os.WriteFile(filepath.Join(g, "GOAL.md"), []byte("# Goal\nThe z80 goal for this project.\n"), 0644)
			defer func(old func(string, string, string) bool) { prMerged = old }(prMerged)
			prMerged = func(string, string, string) bool { return false } // a resume must not need the merge check again
			old, sha := currentBranch(repo), gitHead(repo)
			if step != "no record" {
				c.setEnv(name, map[string]string{"OPENLOOP_GOAL_PENDING": "03-z80", "OPENLOOP_GOAL_FROM": old + "@" + sha})
			}
			switch step {
			case "before archive": // it had moved files, not committed
				gitRun(repo, "mv", "GOAL.md", "OLD-GOAL.md")
			default:
				br, err := startNextGoal(repo, g)
				if err != nil {
					t.Fatal(err)
				}
				gitRun(repo, "checkout", "-q", "-f", old)
				gitRun(repo, "branch", "-D", br)
				if step == "after new branch" {
					gitRun(repo, "checkout", "-q", "-b", br)
				}
			}
			c.advanceQueue()
			if step == "no record" {
				if f.active[name] {
					t.Fatal("started without the controller's record")
				}
				return
			}
			env, _ := c.readEnv(name)
			if !f.active[name] || len(queuedGoals(c.projDir(), name)) != 0 || env["OPENLOOP_GOAL_PENDING"] != "-" {
				t.Fatalf("not resumed: active %v queue %v env %v", f.active[name], queuedGoals(c.projDir(), name), env)
			}
			if g, _ := os.ReadFile(filepath.Join(repo, "GOAL.md")); !strings.Contains(string(g), "z80 goal") || gitDirty(repo) {
				t.Fatalf("goal %q, dirty %v", g, gitDirty(repo))
			}
			if n := strings.Count(gitOut(repo, "log", "--format=%s"), "goal: archive"); n != 1 {
				t.Fatalf("archived %d times:\n%s", n, gitOut(repo, "log", "--format=%s"))
			}
		})
	}
}

// A start that failed and was then started by hand: the record goes with that start, so a later poll can never
// "resume" over the loop's work; and a resume never drops a new branch that has commits of its own.
func TestGoalPendingNeverOutlivesAStart(t *testing.T) {
	c, f := newTestCtl(t)
	repo, _, _ := nextGoalFixture(t, "MERGED https://example.invalid/pr/1", true)
	name := "manual"
	os.MkdirAll(c.projDir(), 0755)
	os.WriteFile(c.envPath(name), []byte("REPO="+repo+"\nPROJECT_REMOTE_URL=git@github.com:me/emu.git\nOPENLOOP_GOAL_BRANCH=openloop/2026-01-01-r1\n"), 0600)
	g := filepath.Join(c.projDir(), name+".goals", "03-z80")
	os.MkdirAll(g, 0755)
	os.WriteFile(filepath.Join(g, "GOAL.md"), []byte("# Goal\nThe z80 goal for this project.\n"), 0644)
	defer func(old func(string, string, string) bool) { prMerged = old }(prMerged)
	prMerged = func(string, string, string) bool { return true }
	busy := true
	c.Sys = func(args ...string) (string, error) {
		if args[0] == "start" && busy {
			return "", errors.New("slot busy")
		}
		return f.run(args...)
	}
	c.advanceQueue() // archived, start failed: pending
	busy = false
	if _, err := c.start(name); err != nil {
		t.Fatal(err)
	}
	if env, _ := c.readEnv(name); env["OPENLOOP_GOAL_PENDING"] != "-" || len(queuedGoals(c.projDir(), name)) != 0 {
		t.Fatalf("a hand start left the record or the queued goal: %v", env)
	}

	// a forged or stale record over a branch with its own work: refused, branch kept
	old := gitOut(repo, "rev-parse", "HEAD")
	gitRun(repo, "checkout", "-q", "-b", "openloop/work")
	os.WriteFile(filepath.Join(repo, "work.txt"), []byte("x"), 0644)
	gitRun(repo, "add", "work.txt")
	gitRun(repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "work")
	if _, err := resumeGoalStart(repo, g, "openloop/2026-01-01-r1@"+old); err == nil || currentBranch(repo) != "openloop/work" {
		t.Fatalf("dropped a branch with work: %v, on %s", err, currentBranch(repo))
	}
}

// OL-01: DONE is committed and pushed before the gate runs; a loop stopped mid-gate left a claim that the queue, the
// bench merge and the dashboard read as a met goal. Only the gate's record of the exact HEAD counts.
func TestUnverifiedDoneIsOnlyAClaim(t *testing.T) {
	c, f := newTestCtl(t)
	repo, _, _ := nextGoalFixture(t, "MERGED https://example.invalid/pr/1", true)
	if !goalAccepted(repo) || loopState(repo, "") != "done" {
		t.Fatal("the fixture's gate-accepted goal must count")
	}
	os.Remove(acceptedPath(repo)) // stopped mid-gate: DONE is in HEAD, no acceptance
	if goalAccepted(repo) || loopState(repo, "") == "done" {
		t.Fatal("a DONE claim without the gate's record counted")
	}
	name := "claimy"
	os.MkdirAll(c.projDir(), 0755)
	os.WriteFile(c.envPath(name), []byte("REPO="+repo+"\nPROJECT_REMOTE_URL=git@github.com:me/emu.git\nOPENLOOP_GOAL_BRANCH="+currentBranch(repo)+"\n"), 0600)
	g := filepath.Join(c.projDir(), name+".goals", "03-next")
	os.MkdirAll(g, 0755)
	os.WriteFile(filepath.Join(g, "GOAL.md"), []byte("# Goal\nThe next goal for this project.\n"), 0644)
	defer func(old func(string, string, string) bool) { prMerged = old }(prMerged)
	prMerged = func(string, string, string) bool { return true }
	c.advanceQueue()
	if f.active[name] {
		t.Fatal("the queue advanced on an unverified DONE claim")
	}
	recordAccepted(repo, gitHead(repo))
	os.WriteFile(filepath.Join(repo, "more.txt"), []byte("new work\n"), 0644)
	gitRun(repo, "add", "more.txt")
	gitRun(repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "new work")
	if goalAccepted(repo) {
		t.Fatal("new work must void the acceptance")
	}
}
