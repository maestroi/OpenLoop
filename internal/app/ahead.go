package app

import (
	"fmt"
	"openloop/internal/logx"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

// Building ahead (OPENLOOP_AHEAD=1 in a project's .env): while a goal is in its DONE gate, or waits for a person to merge
// it, nothing used the model. OpenEmergence's school kept the desk model idle for 2.5 of 24 hours in two gates
// (2026-12-30). The web server then copies the checkout to <repo>-next, starts the next queued goal there on top of the
// first one's branch, and runs it as project <name>-next. When the first is merged, the copy takes its place.
//
//   - One builds at a time: both loops take the same lock (turn). The first one gives it up while it only runs checks;
//     the copy also stops, between two items, as soon as the first has work again.
//   - The first one's checks run in their own network and /tmp (isolate), so the copy's servers and files cannot make
//     them pass or fail. Where the system does not allow that, the copy builds only while the first waits for its merge.
//   - What the first one repairs later is merged into the copy between items (takeOver).
//
// ponytail: two at most (a copy has no queue), and a light goal holds the turn for its whole run.
const aheadSuffix = "-next"

// aheadOf is the checkout this loop builds ahead of, "" for an ordinary loop.
func aheadOf() string { return os.Getenv("OPENLOOP_AHEAD_OF") }

var aheadPoll = 30 * time.Second // var so tests can shorten it

func turnPath(first string) string   { return gitSub(first, "openloop-turn") }
func wantedPath(first string) string { return gitSub(first, "openloop-turn-wanted") }
func promotePath(repo string) string { return gitSub(repo, "openloop-promote") }
func aheadMark(repo string) string   { return gitSub(repo, "openloop-ahead") }
func unionPath(repo string) string   { return filepath.Join(repo, ".git", "info", "attributes") }

// writeInside writes path, which must lie in root, through a handle on root: a link a session planted, also one it swaps in
// at that moment, cannot lead the write outside. The file is swapped in from its own folder, so one in .git never shows
// in the tree, and a link in its place is replaced.
func writeInside(root, path string, data []byte) error {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return err
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer r.Close()
	tmp := fmt.Sprintf("%s.%d.tmp", rel, os.Getpid())
	r.Remove(tmp) // left by a run that died
	f, err := r.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = r.Rename(tmp, rel)
	}
	if err != nil {
		r.Remove(tmp)
	}
	return err
}
func aheadCheckout(rep string) string { return rep + aheadSuffix }

// firstTesting: the first loop is in its DONE gate, or its goal is accepted and waits for the merge.
func firstTesting(first string) bool {
	if goalAccepted(first) {
		return true
	}
	ls, live := readLive(first)
	return live && ls.Role == "done gate" && checkoutBusy(first)
}

// turn is the right to build, shared by a loop and the one that builds ahead of it.
type turn struct {
	repo, first string // first == repo in an ordinary loop
	f           *os.File
}

var myTurn *turn // nil outside a loop run

func newTurn(repo string) *turn {
	if first := aheadOf(); first != "" {
		return &turn{repo: repo, first: first}
	}
	return &turn{repo: repo, first: repo}
}

func (t *turn) release() {
	if t != nil && t.f != nil {
		t.f.Close()
		t.f = nil
	}
}

func (t *turn) try() bool {
	f, err := os.OpenFile(turnPath(t.first), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0644)
	if err != nil {
		return false
	}
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		f.Close()
		return false
	}
	t.f = f
	return true
}

// take waits until this loop may build. False: the first goal is merged and this checkout is to take its place, so the
// loop must stop. An ordinary loop waits at most for the item the other one is on.
func (t *turn) take(log *logx.Logger) bool {
	if t == nil {
		return true
	}
	ahead, said := t.first != t.repo, false
	may := func() bool { return !ahead || !fileExists(wantedPath(t.first)) && firstTesting(t.first) }
	if !ahead && t.f == nil {
		writeInside(t.first, wantedPath(t.first), nil)
		defer os.Remove(wantedPath(t.first))
	}
	for {
		if ahead && fileExists(promotePath(t.repo)) {
			t.release()
			log.Log("the goal before this one is merged; stopping so that this checkout takes its place")
			return false
		}
		if may() && (t.f != nil || t.try()) {
			if may() { // the first may have come back in between
				return true
			}
		}
		if ahead { // an ordinary loop never lets go here: it only waits
			t.release()
		}
		if !said {
			said = true
			if ahead {
				log.Log("waiting: the goal before this one is being worked on")
			} else {
				log.Log("waiting for the next goal's loop to finish the item it is on")
			}
		}
		time.Sleep(aheadPoll)
	}
}

// ---- checks in their own network and /tmp ----

// gateLog is the log of the gate that shares its time.
var gateLog *logx.Logger

// gateTmp is the /tmp the DONE gate's checks see; "": the checks run in the open, as everywhere else.
var gateTmp string

const isolateScript = `mount --bind "$1" /tmp && PATH="$PATH:/usr/sbin:/sbin" ip link set lo up && exec sh -c "$2"`

// isolate makes c run cmd in a network of its own (only localhost) and with tmp as its /tmp.
func isolate(c *exec.Cmd, cmd, tmp string) {
	c.Path, c.Args = "/bin/sh", []string{"sh", "-c", isolateScript, "sh", tmp, cmd}
	if c.SysProcAttr == nil {
		c.SysProcAttr = &syscall.SysProcAttr{}
	}
	c.SysProcAttr.Cloneflags = syscall.CLONE_NEWUSER | syscall.CLONE_NEWNS | syscall.CLONE_NEWNET
	c.SysProcAttr.UidMappings = []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getuid(), Size: 1}}
	c.SysProcAttr.GidMappings = []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getgid(), Size: 1}}
}

// shareGate lets the next goal's loop build while this one's gate runs, and returns what ends that. It does so only when
// the checks can be kept apart: without it a check could pass against the other loop's server or binary.
func shareGate(repo string, log *logx.Logger) func() {
	if os.Getenv("OPENLOOP_AHEAD") != "1" || strings.HasPrefix(repo, "/tmp/") { // the checks' own /tmp would hide it
		return func() {}
	}
	tmp, err := os.MkdirTemp(gitSub(repo, ""), "openloop-gate-tmp-")
	if err != nil {
		return func() {}
	}
	os.MkdirAll(filepath.Join(tmp, "opencode"), 0755) // where the sessions' checks put their files
	probe := exec.Command("true")
	isolate(probe, "true", tmp)
	if out, err := probe.CombinedOutput(); err != nil {
		os.RemoveAll(tmp)
		log.Log("the next goal waits for this gate: checks cannot get their own network and /tmp here (%v %s)", err, firstLines(string(out), 1))
		return func() {}
	}
	gateTmp, gateLog = tmp, log
	myTurn.release()
	return func() { gateTmp = ""; os.RemoveAll(tmp) }
}

// inTheOpen ends the isolation before a check that failed in it runs again, and takes the turn back first: it then meets
// the network and the usual /tmp, and nobody else's servers.
func inTheOpen() {
	if gateTmp != "" {
		gateTmp = ""
		myTurn.take(gateLog)
	}
}

// ---- the copy follows the first goal's repairs ----

var journals = []string{"NOTES.md", "NOTES-archive.md", "CHECKS.md", "LESSONS.md", "CHANGELOG.md", "LATER.md"}

// takeOver merges what the first goal's branch gained into this one. The goal's own files stay this goal's, the first
// one's go to its folder under goals/, and journals keep both sides. A conflict in the product becomes a plan item.
func takeOver(repo, first string, log *logx.Logger) bool {
	sha := gitHead(first)
	if sha == "" || gitRun(repo, "merge-base", "--is-ancestor", sha, "HEAD") == nil {
		return false
	}
	if gitDirty(repo) || gitRun(repo, "fetch", "-q", first, sha) != nil && gitRun(repo, "fetch", "-q", first, "HEAD") != nil {
		return false
	}
	before := gitHead(repo)
	gitRun(repo, "-c", "user.name=openloop", "-c", "user.email=openloop@localhost", "merge", "-q", "--no-ff", "--no-commit", sha) // conflicts are read below
	own := append(slices.Clone(goalFiles), "DONE", "MILESTONE-MET")
	for _, f := range own {
		if gitRun(repo, "cat-file", "-e", before+":"+f) == nil {
			gitRun(repo, "checkout", "-q", before, "--", f)
		} else {
			gitRun(repo, "rm", "-qf", "--cached", "--ignore-unmatch", "--", f)
			os.Remove(filepath.Join(repo, f))
		}
	}
	if folder := lastOf(goalDirs(repo)); folder != "" {
		show := func(f string) []byte {
			b, _ := exec.Command("git", "-C", repo, "show", sha+":"+f).Output()
			return b
		}
		for _, f := range goalFiles {
			b := show(f)
			if f == "PLAN.md" {
				b = append(show("PLAN-archive.md"), b...)
			}
			if len(b) > 0 && f != "PLAN-archive.md" {
				writeInside(repo, filepath.Join(folder, f), b)
			}
		}
		gitRun(repo, "add", "--", folder)
	}
	if open := gitOut(repo, "diff", "--name-only", "--diff-filter=U"); open != "" {
		gitRun(repo, "merge", "--abort")
		gitReset(repo, before)
		files := strings.ReplaceAll(open, "\n", ", ")
		if queueRegression(repo+"/PLAN.md", "ahead", fmt.Sprintf("- [ ] regression [ahead]: the goal before this one was repaired after this one began. Run `git merge --no-ff %s` and resolve the conflicts in %s so that both goals' behaviour holds; keep this branch's own %s, then commit the merge. (check: `git merge-base --is-ancestor %s HEAD`)", sha, files, strings.Join(own, ", "), sha)) {
			log.Log("the goal before this one changed the same places (%s): filed as the next item", files)
			gitCommit(repo, "openloop: take over the goal before this one (conflicts)")
			return true
		}
		return false
	}
	gitCommit(repo, "openloop: take over the repairs of the goal before this one")
	log.Log("took over the goal before this one at %.7s", sha)
	return true
}

// ---- the web server's side ----

// copyEnv is the .env of the copy that builds ahead of repo. A project that only happens to be called <name>-next is none:
// its .env, which no session can write, does not name this checkout.
func (c *controller) copyEnv(next, repo string) (map[string]string, bool) {
	ne, err := c.readEnv(next)
	return ne, err == nil && repo != "" && ne["OPENLOOP_AHEAD_OF"] == repo && ne["REPO"] == aheadCheckout(repo)
}

// advanceAhead starts, watches and promotes the copy of project name. True: the ordinary queue has nothing to do.
func (c *controller) advanceAhead(name string, env map[string]string, q []string) bool {
	next, repo := name+aheadSuffix, env["REPO"]
	want, gh := env["OPENLOOP_GOAL_BRANCH"], ghRepoOf(env["PROJECT_REMOTE_URL"])
	if fileExists(c.envPath(next)) {
		ne, ours := c.copyEnv(next, repo)
		if !ours {
			return false // somebody's own project: the ordinary queue goes on
		}
		merged := want != "" && gh != "" && !c.isActive(name) && currentBranch(repo) == want && goalAccepted(repo) && prMerged(repo, gh, want)
		gone := !fileExists(aheadCheckout(repo)) || !fileExists(repo) // a swap that was cut off
		if gone || merged {
			done, err := c.promote(name, env)
			if done || err != nil {
				c.audit(nil, "queue-promote "+next, name, err)
			}
		}
		if ne["OPENLOOP_GOAL_PENDING"] == "ahead" && !c.isActive(next) {
			c.start(next) // its first start failed or was cut off; a start that works clears the record
		}
		return true // one goal ahead is the most
	}
	pending := env["OPENLOOP_GOAL_PENDING"]
	if env["OPENLOOP_AHEAD"] != "1" || want == "" || gh == "" || len(q) == 0 || pending != "" && pending != "-" || !nameRe.MatchString(next) ||
		currentBranch(repo) != want || !firstTesting(repo) {
		return false
	}
	if goalAccepted(repo) && !c.isActive(name) && prMerged(repo, gh, want) {
		return false // merged already: the ordinary start
	}
	err := c.startAhead(name, env, q[0])
	c.audit(nil, "queue-start-ahead "+filepath.Base(q[0]), name, err)
	return true
}

// startAhead copies the checkout with its state (evidence, check history, log), starts the queued goal in dir on it and
// registers it. The .env is written last, so a start that was cut off leaves only a folder that is ours to replace.
func (c *controller) startAhead(name string, env map[string]string, dir string) error {
	goalStart.Lock()
	defer goalStart.Unlock()
	defer withProjectSSH(env)()
	repo, dst := env["REPO"], aheadCheckout(env["REPO"])
	if fileExists(dst) {
		if !fileExists(aheadMark(dst)) {
			return fmt.Errorf("%s exists and is not a copy OpenLoop made", dst)
		}
		if err := os.RemoveAll(dst); err != nil {
			return err
		}
	}
	head := gitHead(repo)
	if err := os.MkdirAll(filepath.Join(dst, ".git"), 0755); err != nil {
		return err
	}
	if err := writeInside(dst, aheadMark(dst), []byte(head+"\n")); err != nil {
		return err
	}
	out, _ := exec.Command("cp", "-a", repo+"/.", dst+"/").CombinedOutput() // a running check may take a file away under it
	for _, f := range []string{"index.lock", "openloop.lock", "openloop.running", "openloop-live.json", "openloop-turn", "openloop-turn-wanted", "openloop-accepted", "openloop-published", "openloop-inbox"} {
		os.RemoveAll(gitSub(dst, f))
	}
	if left, _ := filepath.Glob(gitSub(dst, "openloop-gate-tmp-*")); len(left) > 0 {
		for _, d := range left {
			os.RemoveAll(d)
		}
	}
	if gitHead(dst) != head || gitRun(dst, "reset", "-q", "--hard", head) != nil || gitRun(dst, "clean", "-qfd", "-e", "openloop.log") != nil {
		return fmt.Errorf("the copy of %s is not whole: %s", repo, firstLines(string(out), 2))
	}
	br, err := startNextGoal(dst, dir)
	if err != nil {
		return err
	}
	os.MkdirAll(filepath.Dir(unionPath(dst)), 0755)
	writeInside(dst, unionPath(dst), []byte(strings.Join(journals, " merge=union\n")+" merge=union\n"))
	data, err := os.ReadFile(c.envPath(name))
	if err != nil {
		return err
	}
	set := map[string]string{"REPO": dst, "OPENLOOP_AHEAD_OF": repo, "OPENLOOP_GOAL_PENDING": "ahead", "OPENLOOP_GOAL_BRANCH": br, "OPENLOOP_GOAL": goalSlug(firstGoalLine(filepath.Join(dir, "GOAL.md")))}
	var lines []string
	for _, l := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		k, _, _ := strings.Cut(l, "=")
		if k = strings.TrimSpace(k); set[k] == "" && k != "OPENLOOP_AHEAD" && k != "OPENLOOP_GOAL_FROM" {
			lines = append(lines, l)
		}
	}
	for _, k := range []string{"REPO", "OPENLOOP_AHEAD_OF", "OPENLOOP_GOAL_PENDING", "OPENLOOP_GOAL_BRANCH", "OPENLOOP_GOAL"} {
		lines = append(lines, k+"="+set[k])
	}
	if err := os.WriteFile(c.envPath(name+aheadSuffix), []byte(strings.Join(lines, "\n")+"\n"), 0600); err != nil {
		return err
	}
	os.RemoveAll(dir) // it is under way now, whether or not the loop starts at once
	_, err = c.start(name + aheadSuffix)
	return err
}

// promote puts the copy in the merged goal's place: same project, same folder. The merged checkout stays as <repo>-done
// until the next time. False without an error: the copy's loop is still on an item. Every step can be repeated.
func (c *controller) promote(name string, env map[string]string) (bool, error) {
	next, repo := name+aheadSuffix, env["REPO"]
	ne, ours := c.copyEnv(next, repo)
	if !ours {
		return false, fmt.Errorf("%s does not build ahead of %s", next, name)
	}
	dst, old := aheadCheckout(repo), repo+"-done"
	if fileExists(dst) && !fileExists(aheadMark(dst)) {
		return false, fmt.Errorf("%s is not a copy OpenLoop made", dst)
	}
	if c.isActive(next) {
		return false, writeInside(dst, promotePath(dst), nil)
	}
	goalStart.Lock()
	run := true // a copy somebody stopped by hand stays stopped
	if fileExists(dst) {
		run = fileExists(promotePath(dst))
		if fileExists(repo) {
			restore := withProjectSSH(env)
			tagMergedGoal(repo, "", nil)
			restore()
			if fileExists(old) {
				if !fileExists(aheadMark(old)) {
					goalStart.Unlock()
					return false, fmt.Errorf("%s exists and is not OpenLoop's", old)
				}
				os.RemoveAll(old)
			}
			writeInside(repo, aheadMark(repo), nil)
			if err := os.Rename(repo, old); err != nil {
				goalStart.Unlock()
				return false, err
			}
		}
		if err := os.Rename(dst, repo); err != nil {
			goalStart.Unlock()
			return false, err
		}
	}
	err := c.setEnv(name, map[string]string{"OPENLOOP_GOAL": ne["OPENLOOP_GOAL"], "OPENLOOP_GOAL_BRANCH": ne["OPENLOOP_GOAL_BRANCH"]})
	if err == nil {
		err = os.Remove(c.envPath(next))
	}
	for _, f := range []string{promotePath(repo), aheadMark(repo), unionPath(repo)} {
		os.Remove(f)
	}
	goalStart.Unlock()
	if err == nil && run && !goalAccepted(repo) {
		_, err = c.start(name)
	}
	return true, err
}
