package app

import (
	"net"
	"openloop/internal/logx"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func put(t *testing.T, repo, file, text, msg string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(filepath.Join(repo, file)), 0755)
	if err := os.WriteFile(filepath.Join(repo, file), []byte(text), 0644); err != nil {
		t.Fatal(err)
	}
	gitRun(repo, "add", "-A")
	if err := gitRun(repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", msg); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, p ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(p...))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The whole way: the first goal is accepted but not merged, the next one starts on a copy on top of it, takes over a
// repair of the first, and moves into its place when the first is merged.
func TestBuildAheadFromStartToPromotion(t *testing.T) {
	c, f := newTestCtl(t)
	repo, _, branch := nextGoalFixture(t, "", false)
	put(t, repo, "NOTES.md", "- one\n", "notes")
	put(t, repo, "game.txt", "a\nb\nc\nd\ne\nf\n", "game")
	recordAccepted(repo, gitHead(repo))
	name := "village"
	os.MkdirAll(c.projDir(), 0755)
	base := "REPO=" + repo + "\nPROJECT_REMOTE_URL=git@github.com:me/v.git\nOPENLOOP_LADDER=desk/m\nOPENLOOP_GOAL_BRANCH=" + branch + "\n"
	os.WriteFile(c.envPath(name), []byte(base), 0600)
	c.Slots["desk"] = 2
	for _, g := range []string{"02-paths", "03-bridges"} {
		os.MkdirAll(filepath.Join(c.projDir(), name+".goals", g), 0755)
		os.WriteFile(filepath.Join(c.projDir(), name+".goals", g, "GOAL.md"), []byte("# Goal\n"+g+" for the village.\n"), 0644)
	}
	merged := false
	defer func(old func(string, string, string) bool) { prMerged = old }(prMerged)
	prMerged = func(r, _, br string) bool { return merged && r == repo && br == branch }
	next, dst := name+"-next", repo+"-next"

	c.advanceQueue()
	if fileExists(dst) || f.active[next] {
		t.Fatal("built ahead although the project does not ask for it")
	}
	c.setEnv(name, map[string]string{"OPENLOOP_AHEAD": "1"})
	c.Slots["desk"], f.active["other"] = 1, true // the model has no room yet: the copy starts at a later poll
	os.WriteFile(c.envPath("other"), []byte("REPO=/x\nOPENLOOP_LADDER=desk/m\n"), 0600)
	c.advanceQueue()
	if f.active[next] || !fileExists(dst) {
		t.Fatal("the copy must wait for room on the model")
	}
	delete(f.active, "other")
	c.advanceQueue()
	env, err := c.readEnv(next)
	if err != nil || !f.active[next] || env["REPO"] != dst || env["OPENLOOP_AHEAD_OF"] != repo || env["OPENLOOP_AHEAD"] != "" || env["OPENLOOP_LADDER"] != "desk/m" {
		t.Fatalf("not started ahead: %v %v active %v; audit %s", err, env, f.active, read(t, c.Audit))
	}
	if !strings.Contains(read(t, dst, "GOAL.md"), "02-paths") || read(t, dst, "game.txt") != "a\nb\nc\nd\ne\nf\n" || fileExists(dst+"/DONE") || goalAccepted(dst) {
		t.Fatal("the copy is not the next goal on top of the first one's work")
	}
	if !goalAccepted(repo) || currentBranch(repo) != branch || len(queuedGoals(c.projDir(), name)) != 1 {
		t.Fatal("the first goal's checkout changed, or the queue kept the started goal")
	}
	c.advanceQueue()
	if len(queuedGoals(c.projDir(), name)) != 1 {
		t.Fatal("a third goal began")
	}

	// both go on: the first repairs the game and its plan, the copy works elsewhere
	put(t, dst, "NOTES.md", "- one\n- paths\n", "paths note")
	put(t, dst, "PLAN.md", "- [ ] P1 paths\n", "paths plan")
	put(t, repo, "NOTES.md", "- one\n- repair\n", "note")
	put(t, repo, "PLAN.md", "- [x] M1 a (check: `true`)\n- [x] repair\n", "plan")
	put(t, repo, "game.txt", "A\nb\nc\nd\ne\nf\n", "repair")
	log := logx.NewLogger(filepath.Join(t.TempDir(), "l"))
	if !takeOver(dst, repo, log) || takeOver(dst, repo, log) {
		t.Fatal("the repair must be taken over exactly once")
	}
	if g := read(t, dst, "game.txt"); !strings.HasPrefix(g, "A\n") {
		t.Fatalf("repair missing: %q", g)
	}
	if n := read(t, dst, "NOTES.md"); !strings.Contains(n, "paths") || !strings.Contains(n, "repair") || strings.Contains(n, "<<<") {
		t.Fatalf("notes: %q", n)
	}
	if p := read(t, dst, "PLAN.md"); p != "- [ ] P1 paths\n" || !strings.Contains(read(t, dst, "GOAL.md"), "02-paths") || fileExists(dst+"/DONE") {
		t.Fatalf("the copy lost its own goal files: %q", p)
	}
	if a := read(t, lastOf(goalDirs(dst)), "PLAN.md"); !strings.Contains(a, "repair") || !strings.Contains(a, "M0 setup") {
		t.Fatalf("the first goal's archive is out of date: %q", a)
	}

	// the same line on both sides: an item for a session, and no half merge
	put(t, dst, "game.txt", "A\nb\nPATHS\nd\ne\nf\n", "paths")
	put(t, repo, "game.txt", "A\nb\nSCHOOL\nd\ne\nf\n", "repair 2")
	if !takeOver(dst, repo, log) || takeOver(dst, repo, log) || gitDirty(dst) {
		t.Fatal("a conflict must be filed once and leave a clean tree")
	}
	if p := read(t, dst, "PLAN.md"); strings.Count(p, "regression [ahead]") != 1 || !strings.Contains(p, "game.txt") || !strings.Contains(p, "- [ ] P1 paths") || strings.Contains(read(t, dst, "game.txt"), "SCHOOL") {
		t.Fatalf("plan: %q", p)
	}

	// merged: the copy finishes its item first, then takes the place
	put(t, repo, "DONE", "done again\n", "done")
	recordAccepted(repo, gitHead(repo))
	merged = true
	c.advanceQueue()
	if !fileExists(promotePath(dst)) || !f.active[next] || fileExists(repo+"-done") {
		t.Fatal("a copy at work must be asked to stop, not be moved")
	}
	delete(f.active, next)
	c.advanceQueue()
	env, _ = c.readEnv(name)
	if !f.active[name] || fileExists(c.envPath(next)) || fileExists(dst) || !strings.Contains(read(t, repo, "GOAL.md"), "02-paths") || env["REPO"] != repo || env["OPENLOOP_GOAL_BRANCH"] != currentBranch(repo) || env["OPENLOOP_AHEAD"] != "1" {
		t.Fatalf("not promoted: env %v active %v; audit %s", env, f.active, read(t, c.Audit))
	}
	if !strings.Contains(read(t, repo+"-done", "GOAL.md"), "old goal") || fileExists(unionPath(repo)) {
		t.Fatal("the merged checkout must be kept, and the merge settings removed")
	}
}

// A swap that stopped between its two renames is finished at the next poll.
func TestPromotionResumes(t *testing.T) {
	c, f := newTestCtl(t)
	repo, _, branch := nextGoalFixture(t, "", false)
	os.MkdirAll(c.projDir(), 0755)
	os.WriteFile(c.envPath("v"), []byte("REPO="+repo+"\nOPENLOOP_AHEAD=1\nOPENLOOP_GOAL_BRANCH=openloop/old\n"), 0600)
	os.WriteFile(c.envPath("v-next"), []byte("REPO="+repo+"-next\nOPENLOOP_AHEAD_OF="+repo+"\nOPENLOOP_GOAL=paths\nOPENLOOP_GOAL_BRANCH="+branch+"\n"), 0600)
	os.WriteFile(promotePath(repo), nil, 0644)
	os.WriteFile(aheadMark(repo), nil, 0644)
	os.Remove(acceptedPath(repo))
	os.Rename(repo, repo+"-next") // the first rename (to -done) happened, this one did not
	c.advanceQueue()
	env, _ := c.readEnv("v")
	if !fileExists(repo) || fileExists(c.envPath("v-next")) || env["OPENLOOP_GOAL_BRANCH"] != branch || !f.active["v"] {
		t.Fatalf("env %v active %v; audit %s", env, f.active, read(t, c.Audit))
	}
}

// Another project may be called <name>-next: it is never moved, replaced or unregistered. And without a recorded branch
// or a GitHub remote nothing starts or moves, as in the ordinary queue.
func TestAheadLeavesOthersAlone(t *testing.T) {
	c, f := newTestCtl(t)
	repo, goal, branch := nextGoalFixture(t, "", false)
	os.MkdirAll(c.projDir(), 0755)
	defer func(old func(string, string, string) bool) { prMerged = old }(prMerged)
	prMerged = func(_, _, _ string) bool { return true }
	env := "REPO=" + repo + "\nOPENLOOP_AHEAD=1\nOPENLOOP_GOAL_BRANCH=" + branch + "\n"
	os.WriteFile(c.envPath("v"), []byte(env+"PROJECT_REMOTE_URL=git@github.com:me/v.git\n"), 0600)
	other := "REPO=" + t.TempDir() + "\nOPENLOOP_GOAL_BRANCH=openloop/theirs\n"
	os.WriteFile(c.envPath("v-next"), []byte(other), 0600)
	c.advanceQueue()
	if read(t, c.envPath("v-next")) != other || currentBranch(repo) != branch || len(f.active) != 0 {
		t.Fatal("a project that is no copy was taken for one")
	}
	if _, err := c.promote("v", map[string]string{"REPO": repo}); err == nil {
		t.Fatal("promote took a project that is no copy")
	}
	os.Remove(c.envPath("v-next"))
	prMerged = func(_, _, _ string) bool { return false }
	os.MkdirAll(filepath.Join(c.projDir(), "v.goals"), 0755)
	os.Rename(goal, filepath.Join(c.projDir(), "v.goals", "02-x"))
	os.WriteFile(filepath.Join(c.projDir(), "v.goals", "02-x", "GOAL.md"), []byte("# Goal\nNext.\n"), 0644)
	os.WriteFile(c.envPath("v"), []byte(env), 0600) // no remote
	c.advanceQueue()
	if fileExists(repo+"-next") || len(f.active) != 0 {
		t.Fatal("built ahead without a GitHub remote")
	}
}

func TestTurnGoesToTheFirstLoop(t *testing.T) {
	defer func(d time.Duration) { aheadPoll = d }(aheadPoll)
	aheadPoll = 5 * time.Millisecond
	first, _, _ := nextGoalFixture(t, "", false) // accepted: the copy may build
	copyDir := t.TempDir()
	os.MkdirAll(copyDir+"/.git", 0755)
	log := logx.NewLogger(filepath.Join(t.TempDir(), "l"))
	a, b := &turn{repo: first, first: first}, &turn{repo: copyDir, first: first}
	if !b.take(log) || b.f == nil {
		t.Fatal("the copy may build while the first goal waits for its merge")
	}
	got := make(chan bool, 1)
	go func() { got <- a.take(log) }()
	for !fileExists(wantedPath(first)) {
		time.Sleep(time.Millisecond)
	}
	select {
	case <-got:
		t.Fatal("both build at once")
	case <-time.After(50 * time.Millisecond):
	}
	back := make(chan bool, 1)
	go func() { back <- b.take(log) }() // between two items
	if !<-got {
		t.Fatal("the first loop always gets its turn")
	}
	os.Remove(acceptedPath(first)) // it works again
	a.release()
	select {
	case <-back:
		t.Fatal("the copy builds while the first goal is being worked on")
	case <-time.After(50 * time.Millisecond):
	}
	os.WriteFile(promotePath(copyDir), nil, 0644)
	if <-back {
		t.Fatal("a copy that is to be moved must stop")
	}
	var none *turn
	if none.release(); !none.take(log) {
		t.Fatal("outside a loop there is no turn to wait for")
	}
}

func TestGateChecksRunApart(t *testing.T) {
	repo, err := os.MkdirTemp("/var/tmp", "openloop-apart-") // not under /tmp, which the checks replace
	if err != nil {
		t.Skip(err)
	}
	defer os.RemoveAll(repo)
	if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	t.Setenv("OPENLOOP_AHEAD", "1")
	l, err := net.Listen("tcp", "127.0.0.1:0") // the other loop's server
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	port := l.Addr().String()[strings.LastIndex(l.Addr().String(), ":")+1:]
	mark := filepath.Join(t.TempDir(), "x") // and its file in /tmp
	os.WriteFile(mark, nil, 0644)
	reach := "bash -c 'exec 3<>/dev/tcp/127.0.0.1/" + port + "'"
	if ok, out := runCheckOut(repo, reach+" && test -e "+mark); !ok {
		t.Fatalf("in the open both are there: %s", out)
	}
	end := shareGate(repo, logx.NewLogger(filepath.Join(t.TempDir(), "l")))
	if gateTmp == "" {
		t.Skip("this system does not let checks have their own network and /tmp")
	}
	if ok, _ := runCheckOut(repo, reach); ok {
		t.Fatal("a check reached the other loop's server")
	}
	if ok, out := runCheckOut(repo, "! test -e "+mark+" && test -d /tmp/opencode && echo hi > /tmp/opencode/y && echo hi > here && ping -c1 -W1 127.0.0.1 >/dev/null"); !ok {
		t.Fatalf("own /tmp, the repo writable, localhost up: %s", out)
	}
	if ok, _ := runCheckOut(repo, "exit 3"); ok {
		t.Fatal("a failing check must fail")
	}
	end()
	if gateTmp != "" || fileExists("/tmp/opencode/y") {
		t.Fatal("the gate's /tmp must end with it")
	}
	if ok, _ := runCheckOut(repo, "test -O here"); !ok {
		t.Fatal("files made by a check belong to the loop's user")
	}
}

// A session can plant links in its checkout: what the loop writes there never lands outside.
func TestWriteInsideFollowsNoLink(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	victim := filepath.Join(out, "victim")
	os.WriteFile(victim, []byte("mine"), 0644)
	os.MkdirAll(filepath.Join(root, "goals", "1"), 0755)
	os.Symlink(victim, filepath.Join(root, "goals", "1", "PLAN.md"))
	os.Symlink(out, filepath.Join(root, "linked"))
	if err := writeInside(root, filepath.Join(root, "goals", "1", "PLAN.md"), []byte("plan")); err != nil {
		t.Fatal(err)
	}
	if err := writeInside(root, filepath.Join(root, "linked", "victim"), []byte("x")); err == nil {
		t.Fatal("a linked folder")
	}
	if err := writeInside(root, victim, nil); err == nil {
		t.Fatal("outside")
	}
	if b, _ := os.ReadFile(victim); string(b) != "mine" {
		t.Fatalf("written through a link: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "goals", "1", "PLAN.md")); string(b) != "plan" {
		t.Fatalf("got %q", b)
	}
}
