package app

import (
	"errors"
	"fmt"
	"openloop/internal/logx"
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
		// qwen8080 M1: prose after the backquoted command made the run a shell syntax error
		"M1 ws (check: `./verify.sh && echo $?` prints \"verify: OK\" then 0)": "./verify.sh && echo $?",
		"M4 corax (check: `./checks/m4.sh` — compare with refs/corax.png)":     "./checks/m4.sh",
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

func TestKeepGreenDropsDirtyTreeAfterCommits(t *testing.T) {
	dir, commit := gitRepo(t)
	base := commit(true)
	g1 := commit(true)
	os.WriteFile(filepath.Join(dir, "junk.bin"), []byte("build output"), 0644)
	if kept := keepGreen(dir, base, "M1 x", 5); kept != g1 || gitDirty(dir) {
		t.Fatalf("a session that committed keeps its commits; its uncommitted tail is dropped (kept %s, g1 %s, dirty %v)", kept, g1, gitDirty(dir))
	}
}

func TestKeepGreenCommitsGreenWorkingTree(t *testing.T) {
	dir, commit := gitRepo(t)
	base := commit(true)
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
	ok, out := runCheckOut(t.TempDir(), "sleep 60")
	if ok || time.Since(start) > 15*time.Second {
		t.Fatalf("want a failed check within 15s, got ok=%v after %s", ok, time.Since(start))
	}
	if !strings.Contains(out, "ran past the loop's 2s limit") {
		t.Fatalf("a killed check must say it hit the limit, got %q", out)
	}
	if _, out := runCheckOut(t.TempDir(), "echo no; exit 1"); strings.Contains(out, "limit") {
		t.Fatalf("a plain failure must not claim a timeout, got %q", out)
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
		{"base", "sh e.sh", "met", ok, closeItem},   // nothing to change, claimed, and the loop's run passes: already met
		{"base", "sh e.sh", "", ok, failItem},       // nothing kept, no claim
		{"base", "sh e.sh", "met", bad, failItem},   // nothing kept, claim false
		{"base", "", "met", ok, failItem},           // no check to run: a bare claim with nothing kept is not enough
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
	if !strings.Contains(milestoneRule, "(check:") || !strings.Contains(milestoneRule, "No item may need a change to verify.sh") || !strings.Contains(milestoneSessionNote, "MILESTONE-MET") {
		t.Fatal("rule constants missing their key parts")
	}
}

// A check that leaves a background child holding the output pipe must still end at the timeout.
func TestRunCheckBackgroundChildCannotHang(t *testing.T) {
	old := checkTimeout
	checkTimeout = 2 * time.Second
	defer func() { checkTimeout = old }()
	start := time.Now()
	runCheckOut(t.TempDir(), "sleep 40 & echo hi")
	if d := time.Since(start); d > 20*time.Second {
		t.Fatalf("check with a background child took %s", d)
	}
}

func TestItemIndex(t *testing.T) {
	p := filepath.Join(t.TempDir(), "PLAN.md")
	os.WriteFile(p, []byte("# P\n- [x] M1 a (check: x)\n- [ ] new line above\n- [ ] M2 b (check: sh s.sh)\n"), 0644)
	if i := itemIndex(p, "M2 b (check: sh s.sh)"); i != 3 {
		t.Fatalf("got %d, want 3", i)
	}
	for _, gone := range []string{"M2 b (check: true)", "M1 a (check: x)"} { // rewritten, or already marked done
		if i := itemIndex(p, gone); i != -1 {
			t.Fatalf("%q: got %d, want -1", gone, i)
		}
	}
}

func TestMilestoneBasePersists(t *testing.T) {
	dir, commit := gitRepo(t)
	h := commit(true)
	if milestoneBase(dir, "M1 x", "fallback") != "fallback" {
		t.Fatal("unset: fallback")
	}
	setMilestoneBase(dir, "M1 x", h)
	setMilestoneBase(dir, "M2 y", "other")
	if got := milestoneBase(dir, "M1 x", "fallback"); got != h {
		t.Fatalf("got %q, want %q (it must survive a restart: stored under .git)", got, h)
	}
	clearMilestoneBase(dir, "M1 x")
	if milestoneBase(dir, "M1 x", "fb") != "fb" || milestoneBase(dir, "M2 y", "fb") != "other" {
		t.Fatal("clear must remove only its own item")
	}
}

func TestContinueCap(t *testing.T) {
	if capContinue(continueItem, maxContinues-1) != continueItem || capContinue(continueItem, maxContinues) != failItem || capContinue(closeItem, 99) != closeItem {
		t.Fatal("continue must turn into a failure after maxContinues sessions")
	}
}

// OL-20: a check that always passes and a QA that always rejects closed and reopened the item forever.
func TestRejectCap(t *testing.T) {
	if capReject(closeItem, maxRejects-1) || !capReject(closeItem, maxRejects) || capReject(continueItem, 99) {
		t.Fatal("a close must turn into a failure after maxRejects reopens")
	}
}

func TestItemCountsSurviveARestartPerGoal(t *testing.T) {
	dir := t.TempDir()
	exec.Command("git", "-C", dir, "init", "-q").Run()
	os.WriteFile(filepath.Join(dir, "GOAL.md"), []byte("# Goal\nBuild the first thing.\n"), 0644)
	c := loadCounts(dir)
	c.Rejects[itemKey("M1 x")], c.Rejects["M2"] = 2, 0
	c.Attempts[itemKey("M3a-2c fix the freeze")] = 3
	saveCounts(dir, c)
	m := loadCounts(dir)
	if m.Rejects["M1"] != 2 || len(m.Rejects) != 1 || m.Attempts[itemKey("M3a-2c the freeze, reworded by the lead")] != 3 {
		t.Fatalf("after restart: %+v", m)
	}
	os.WriteFile(filepath.Join(dir, "GOAL.md"), []byte("# Goal\nBuild the second thing.\n"), 0644)
	if m := loadCounts(dir); len(m.Rejects)+len(m.Attempts) != 0 {
		t.Fatalf("another goal's counts carried over: %+v", m)
	}
}

func TestItemKey(t *testing.T) {
	for line, want := range map[string]string{"M3a-2c-r2d freeze": "M3a-2c-r2d", "2.12c-iii-d fix": "2.12c-iii-d", "P3. [ux] run it": "P3",
		"M14 [ux] Release play": "M14", "fix: [ux] frozen screen": "fix: [ux] frozen screen", "Make 3D work": "Make 3D work", "M2": "M2"} {
		if got := itemKey(line); got != want {
			t.Errorf("itemKey(%q)=%q want %q", line, got, want)
		}
	}
}

func TestHandoffPromptKeepsCommits(t *testing.T) {
	if strings.Contains(handoffPrompt, "starts this increment from scratch") || !strings.Contains(handoffPrompt, "committed") {
		t.Fatal("handoff prompt must say committed green work is kept")
	}
}

func TestContextCapFollowsEnv(t *testing.T) {
	t.Setenv("OPENLOOP_CTX_CAP", "")
	if incrementCap() != 0 || handoffMax() != 1<<30 {
		t.Fatalf("default is no cap: cap %d handoff %d", incrementCap(), handoffMax())
	}
	t.Setenv("OPENLOOP_CTX_CAP", "200000")
	if incrementCap() != 200_000 || handoffMax() != 222_000 {
		t.Fatalf("a bigger server: cap %d handoff %d", incrementCap(), handoffMax())
	}
}

// QA at a milestone close must run every user-facing feature the way a user does (the local caveling build passed every
// headless check while its terminal UI drew stripes, because nothing ever ran the TUI).
func TestQAExercisesFeaturesLikeAUser(t *testing.T) {
	for _, want := range []string{"the way a user uses it", " play", "old text gone", "no check that runs it", "ended"} {
		if !strings.Contains(qaFeatureRule, want) {
			t.Errorf("qaFeatureRule lacks %q", want)
		}
	}
	b, _ := os.ReadFile("review.go")
	if !strings.Contains(string(b), "qaFeatureRule") {
		t.Fatal("qa prompt does not use qaFeatureRule")
	}
}

// The web service is another process without the project's env: the cap it shows must come from the loop's live file.
func TestLiveCarriesSessionCap(t *testing.T) {
	dir, commit := gitRepo(t)
	commit(true)
	writeLive(dir, liveState{Role: "increment", Updated: time.Now().Unix(), CtxCap: 200_000})
	if ls, ok := readLive(dir); !ok || ls.CtxCap != 200_000 {
		t.Fatalf("live cap %+v ok=%v", ls, ok)
	}
}

func TestMilestoneCheckNestedParens(t *testing.T) {
	line := "M4 TUI (check: `sh -c 'test $(echo \"(1)\" | wc -c) -gt 0 && ./verify.sh'`)"
	if got, want := milestoneCheck(line), "sh -c 'test $(echo \"(1)\" | wc -c) -gt 0 && ./verify.sh'"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := milestoneCheck("M1 unterminated (check: ./a"); got != "" {
		t.Errorf("unterminated check gave %q", got)
	}
}

func TestPlanMilestoneRe(t *testing.T) {
	for l, want := range map[string]bool{"M5 Br8kout plays": true, "[M1] The workspace builds": true, "[ux] MVP user test": false, "fix: M5 keys": false, "re-verify: M4": false, "[ux] M5": false} {
		if planMilestoneRe.MatchString(l) != want {
			t.Errorf("%q: want %v", l, want)
		}
	}
}

func TestRestorePlanKeepsOtherWork(t *testing.T) {
	repo, commit := gitRepo(t)
	os.WriteFile(filepath.Join(repo, "PLAN.md"), []byte("- [ ] a (check: true)\n"), 0644)
	exec.Command("git", "-C", repo, "add", "-A").Run()
	head := commit(true)
	os.WriteFile(filepath.Join(repo, "PLAN.md"), []byte("- [x] a (check: true)\n"), 0644) // the session closes its own item
	commit(true)
	restorePlan(repo, head)
	if got, _ := os.ReadFile(filepath.Join(repo, "PLAN.md")); !strings.HasPrefix(string(got), "- [ ] a") {
		t.Fatalf("PLAN.md not restored: %q", got)
	}
	if _, err := os.Stat(filepath.Join(repo, "verify.sh")); err != nil || gitHead(repo) == head {
		t.Fatal("restore must keep the session's other work and add a commit")
	}
}

func TestTddUnlessProven(t *testing.T) {
	t.Setenv("OPENLOOP_TDD", "on")
	log := &logx.Logger{}
	if got := tddUnlessProven(func() bool { return true }, t.TempDir(), "HEAD", "x", log); got != "" {
		t.Fatalf("a proving check must skip the gate, got %q", got)
	}
}

// qwen8080 M5: two 50-minute sessions ended red and every line of their work was reset; the next attempt gets it as a patch.
func TestSaveAttemptKeepsRevertedWork(t *testing.T) {
	dir, commit := gitRepo(t)
	head := commit(true)
	commit(true)                                                        // a commit the session made
	os.WriteFile(filepath.Join(dir, "new.rs"), []byte("dcr fix"), 0644) // and uncommitted work
	p := saveAttempt(dir, head)
	data, _ := os.ReadFile(p)
	if p == "" || !strings.Contains(string(data), "dcr fix") || !strings.Contains(string(data), "fc") {
		t.Fatalf("patch %q misses the session's work:\n%s", p, data)
	}
	if !gitDirty(dir) {
		t.Fatal("saveAttempt must leave the tree as it was")
	}
	gitReset(dir, head)
	if saveAttempt(dir, head) != "" {
		t.Fatal("no change since head: no patch")
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatal("a later attempt must not delete an earlier attempt's patch (qwen8080 M8 lost 29 minutes that way)")
	}
	for i := 0; i < keepPatches+2; i++ {
		os.WriteFile(filepath.Join(dir, ".git", fmt.Sprintf("openloop-attempt-2026010%d-000000.patch", i)), []byte("x"), 0644)
	}
	os.WriteFile(filepath.Join(dir, "new.rs"), []byte("more"), 0644)
	saveAttempt(dir, head)
	if all, _ := filepath.Glob(filepath.Join(dir, ".git", "openloop-attempt*.patch")); len(all) != keepPatches {
		t.Fatalf("want the newest %d patches kept, have %v", keepPatches, all)
	}
}

// qwenchip-8 [ux]: the plan gave the play-test a check naming a file the tester may not write; four attempts broke the write rule.
func TestUXItemHasNoCheck(t *testing.T) {
	item := "- [ ] [ux] Skeleton stage, run like a person (check: the tester's report in `notes/UX.md`)"
	if got := itemCheck("ux", item); got != "" {
		t.Fatalf("itemCheck(ux) = %q, want none: the tester's play is the check", got)
	}
	if got := itemCheck("", "- [ ] M3 IBM (check: `./checks/m3.sh`)"); got != "./checks/m3.sh" {
		t.Fatalf("itemCheck(M3) = %q", got)
	}
}

// qwen8080 [ux]: the tester saved its report as ux/reports/cpu-tests.md and the whole play-test was thrown away twice.
func TestKeepOnlyAllowedKeepsNotes(t *testing.T) {
	dir, commit := gitRepo(t)
	head := commit(true)
	os.WriteFile(filepath.Join(dir, "NOTES.md"), []byte("- [ux] played"), 0644)
	os.MkdirAll(filepath.Join(dir, "ux"), 0755)
	os.WriteFile(filepath.Join(dir, "ux", "report.md"), []byte("r"), 0644)
	os.WriteFile(filepath.Join(dir, "verify.sh"), []byte("exit 1\n"), 0644) // a tracked file it must not change
	exec.Command("git", "-C", dir, "add", "-A").Run()
	exec.Command("git", "-C", dir, "commit", "-qm", "tester commit").Run()
	dropped := keepOnlyAllowed(dir, head, uxMayWrite, "openloop: tester notes")
	if len(dropped) != 2 {
		t.Fatalf("dropped %v, want ux/report.md and verify.sh", dropped)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "verify.sh")); string(b) != "exit 0\n" {
		t.Fatalf("verify.sh not restored: %q", b)
	}
	if _, err := os.Stat(filepath.Join(dir, "ux", "report.md")); err == nil {
		t.Fatal("ux/report.md still there")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "NOTES.md")); string(b) != "- [ux] played" {
		t.Fatal("NOTES.md lost")
	}
	if out, _ := exec.Command("git", "-C", dir, "log", "--format=%s", head+"..HEAD").Output(); strings.Contains(string(out), "tester commit") || gitDirty(dir) {
		t.Fatalf("the tester's own commit must leave history and NOTES.md be committed: %q", out)
	}
}

// A wip commit the loop pushed and keepGreen then dropped must not block every later push (qwen8080: 159 commits
// unpushed); a commit someone else pushed to the branch must never be overwritten.
func TestPushRecoversFromOwnRewrite(t *testing.T) {
	dir, commit := gitRepo(t)
	remote := t.TempDir()
	exec.Command("git", "init", "-q", "--bare", remote).Run()
	exec.Command("git", "-C", dir, "checkout", "-qb", "openloop/t").Run()
	exec.Command("git", "-C", dir, "remote", "add", "origin", remote).Run()
	t.Setenv("OPENLOOP_REMOTE", "")
	remoteHead := func() string {
		out, _ := exec.Command("git", "-C", remote, "rev-parse", "openloop/t").Output()
		return strings.TrimSpace(string(out))
	}
	base := commit(true)
	commit(false) // the wip
	gitPush(dir)
	exec.Command("git", "-C", dir, "reset", "-q", "--hard", base).Run() // keepGreen drops it
	green := commit(true)
	gitPush(dir)
	if remoteHead() != green {
		t.Fatalf("remote at %s, want the rewritten head %s", remoteHead(), green)
	}

	other := t.TempDir() // someone else pushes to the branch
	exec.Command("git", "clone", "-q", "-b", "openloop/t", remote, other).Run()
	os.WriteFile(filepath.Join(other, "theirs"), []byte("x"), 0644)
	exec.Command("git", "-C", other, "add", "-A").Run()
	exec.Command("git", "-C", other, "-c", "user.name=o", "-c", "user.email=o@o", "commit", "-qm", "theirs").Run()
	exec.Command("git", "-C", other, "push", "-q", "origin", "openloop/t").Run()
	theirs := remoteHead()
	commit(true)
	gitPush(dir)
	if remoteHead() != theirs {
		t.Fatal("a commit someone else pushed was overwritten")
	}
}

func TestPassesOnceTagged(t *testing.T) {
	dir, commit := gitRepo(t)
	os.WriteFile(filepath.Join(dir, "Cargo.toml"), []byte("[package]\nname = \"x\"\nversion = \"0.4.0\"\n"), 0644)
	commit(true)
	tagCheck := `git tag -l v0.4.0 | grep -q .`
	if !passesOnceTagged(dir, tagCheck) {
		t.Fatal("a check missing only the release tag should pass once tagged")
	}
	if passesOnceTagged(dir, "false") {
		t.Fatal("a check failing for another reason passed")
	}
	if out, _ := exec.Command("git", "-C", dir, "tag", "-l").Output(); len(out) != 0 {
		t.Fatalf("the temporary tag stayed: %q", out)
	}
}

// A tracked MILESTONE-MET leaves git for good, and a session that commits it by force does not bring it into the change.
func TestClaimFileStaysOutOfGit(t *testing.T) {
	dir := t.TempDir()
	exec.Command("git", "-C", dir, "init", "-q", "-b", "openloop/x").Run()
	claim := filepath.Join(dir, "MILESTONE-MET")
	os.WriteFile(claim, []byte("M1 old record\n"), 0644)
	os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0644)
	gitCommit(dir, "base")
	if !untrackClaim(dir) || gitOut(dir, "ls-files") != "main.go" || gitDirty(dir) {
		t.Fatalf("a tracked claim file must leave git: %q", gitOut(dir, "ls-files"))
	}
	head := gitHead(dir)
	if untrackClaim(dir) || gitHead(dir) != head {
		t.Fatal("nothing tracked: no commit")
	}
	os.WriteFile(claim, []byte("M2 met\n"), 0644)
	if gitDirty(dir) {
		t.Fatal("an uncommitted claim must not make the tree dirty")
	}
	gitCommit(dir, "nothing")
	if gitHead(dir) != head {
		t.Fatal("add -A must not commit the claim")
	}
	if got := milestoneClaimed(dir); got != "M2 met" {
		t.Fatalf("the loop must still read the claim, got %q", got)
	}
	os.WriteFile(claim, []byte("M2 met\n"), 0644)
	exec.Command("git", "-C", dir, "add", "-f", "MILESTONE-MET").Run()
	os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main // work\n"), 0644)
	gitCommit(dir, "session")
	if !untrackClaim(dir) || strings.TrimSpace(strings.Join(changedFiles(dir, head), " ")) != "main.go" {
		t.Fatalf("the reviewed change must hold only the work: %v", changedFiles(dir, head))
	}
}

// An item that is about to close with no work done gets a look from QA, unless the check is all it asks for.
func TestQALooksAtAnItemNobodyBuilt(t *testing.T) {
	dir, bin := t.TempDir(), t.TempDir()
	exec.Command("git", "-C", dir, "init", "-q", "-b", "openloop/x").Run()
	os.WriteFile(filepath.Join(dir, "PLAN.md"), []byte("- [ ] M2 restore the check (check: sh c.sh)\n"), 0644)
	gitCommit(dir, "base")
	got := filepath.Join(bin, "prompt")
	os.WriteFile(filepath.Join(bin, "opencode"), []byte("#!/bin/sh\ncase \"$*\" in *--help*) exit 0;; esac\ncat >"+got+"\necho 'the script still has the old leg' >"+dir+"/QA-FAIL\n"), 0755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("OPENLOOP_MODEL_URL", "")
	t.Setenv("OPENLOOP_QA", "")
	t.Setenv("OPENLOOP_FAST", "")
	log := logx.NewLogger(filepath.Join(t.TempDir(), "log"))
	defer func() { loopCheck = itemCheckRun{} }()
	head := gitHead(dir)

	loopCheck = itemCheckRun{}
	if why := qa(dir, head, "M2 restore the check", log); why != "" {
		t.Fatalf("no passing check, nothing committed: nothing to judge, got %q", why)
	}
	loopCheck = itemCheckRun{cmd: "sh c.sh", pass: true}
	for _, l := range []string{"regression [ci]: x", coverageItem + " for M1", "z80 case " + suiteTag + "z80)"} {
		if !checkIsTheItem(l) {
			t.Fatalf("%q asks only for its check", l)
		}
	}
	if why := qa(dir, head, "regression [ci]: x", log); why != "" {
		t.Fatalf("a regression item closes on its check, got %q", why)
	}
	if _, err := os.Stat(got); err == nil {
		t.Fatal("no session was due yet")
	}
	if why := qa(dir, head, "M2 restore the check", log); !strings.Contains(why, "old leg") {
		t.Fatalf("QA's finding must keep the item open, got %q", why)
	}
	if p, _ := os.ReadFile(got); !strings.Contains(string(p), "no session has built anything") || !strings.Contains(string(p), "sh c.sh") {
		t.Fatalf("wrong prompt: %.200s", p)
	}
}

// Whoever works on a stuck measured target is told to sweep: the first version left out the investigators.
func TestInvestigatorsAreToldToSweep(t *testing.T) {
	if p := diagnosePrompt("/r", "M1", "senior investigator", "Write"); !strings.Contains(p, "do not try values one at a time") || !strings.Contains(p, "test it by removing it completely") || strings.Contains(p, "%!") {
		t.Fatalf("diagnose prompt lacks the sweep or cause rule or is garbled: %s", tail(p, 300))
	}
}
