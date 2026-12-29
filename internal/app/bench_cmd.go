package app

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// `openloop bench reset|run|compare <project>`: the Sokoban bench (docs/superpowers/specs/2026-12-15-sokoban-bench-design.md).
// reset puts the bench project's GitHub repo and folder back to the same start; run does N full runs (goal 1, auto-merge,
// goal 2, auto-merge), scores each with the bench's own checker and writes one record per run; compare prints them.

// benchGH runs gh with the bench project's own token (its env only, never this process's).
var benchGH = func(token string, args ...string) (string, error) {
	return run("", []string{"GH_TOKEN=" + token}, 2*time.Minute, "gh", args...)
}

var benchPoll = time.Minute

// benchRun is one run's record.
type benchRun struct {
	Rev          string     `json:"rev"`
	Run          int        `json:"run"`
	Started      time.Time  `json:"started"`
	Ended        time.Time  `json:"ended"`
	Outcome      string     `json:"outcome"`
	Ladder       string     `json:"ladder"`
	Endpoint     string     `json:"endpoint"`
	GoalHash     string     `json:"goalHash"`
	LevelsHash   string     `json:"levelsHash"`
	WallSecs     int64      `json:"wallSecs"`
	GoalSecs     [2]int64   `json:"goalSecs"`
	DoneGateSecs int64      `json:"doneGateSecs"`
	CheckSecs    int64      `json:"checkSecs"`
	Greens       int        `json:"greens"`
	Failed       int        `json:"failed"`
	Leads        int        `json:"leads"`
	Splits       int        `json:"splits"`
	Tokens       int        `json:"tokens"`
	Roles        []roleStat `json:"roles"`
	Score        benchScore `json:"score"`
}

// benchHash hashes every embedded file under dir, in name order.
func benchHash(dir string) string {
	h := sha256.New()
	fs.WalkDir(benchFS, dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := benchFS.ReadFile(p)
			fmt.Fprintf(h, "%s\x00%s\x00", p, b)
		}
		return nil
	})
	return fmt.Sprintf("%x", h.Sum(nil))[:12]
}

// benchToken is the project's own GitHub token (keys/<name>.gh-token), which only the bench project has.
func (c *controller) benchToken(name string) (string, error) {
	b, err := os.ReadFile(c.keyPath(name) + ".gh-token")
	if t := strings.TrimSpace(string(b)); err == nil && t != "" {
		return t, nil
	}
	return "", fmt.Errorf("no token in %s.gh-token: a bench project needs its own GitHub token", c.keyPath(name))
}

// benchReset stops the bench project, wipes its GitHub repo back to one commit holding goal 1 (fixed author and date,
// so every reset gives the same commit), clones it fresh, records a goal branch and queues goal 2.
func (c *controller) benchReset(name string) error {
	env, err := c.readEnv(name)
	if err != nil {
		return err
	}
	// every check before the first write: a reset refused for an ordinary project must leave its queue, branch and unit alone
	token, err := c.benchToken(name)
	if err != nil {
		return err
	}
	gh, remote, repo := ghRepoOf(env["PROJECT_REMOTE_URL"]), env["PROJECT_REMOTE_URL"], env["REPO"]
	if gh == "" || repo == "" || filepath.Dir(repo) != filepath.Clean(c.Root) {
		return fmt.Errorf("%s: needs a GitHub remote and a repo under the project root", name)
	}
	if err := c.benchDisarm(name); err != nil {
		return err
	}
	// the starting commit, force-pushed as main
	base, err := os.MkdirTemp("", "openloop-bench-base-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(base)
	for _, f := range []string{"GOAL.md", "REFERENCES.md"} {
		b, _ := benchFS.ReadFile("bench/sokoban/goal1/" + f)
		os.WriteFile(filepath.Join(base, f), b, 0644)
	}
	fixed := []string{"GIT_AUTHOR_NAME=openloop-bench", "GIT_AUTHOR_EMAIL=bench@openloop", "GIT_COMMITTER_NAME=openloop-bench",
		"GIT_COMMITTER_EMAIL=bench@openloop", "GIT_AUTHOR_DATE=2026-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2026-01-01T00:00:00Z"}
	genv := append(gitEnvOf(env), fixed...)
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"}, {"commit", "-qm", "bench: goal 1"},
		{"push", "-q", "--force", remote, "main"}} {
		if out, err := run(base, genv, 2*time.Minute, "git", args...); err != nil {
			return fmt.Errorf("git %s: %v: %s", args[0], err, firstLines(out, 2))
		}
	}
	// everything the last run left on GitHub
	// every step must work: a reset that leaves a release or tag behind makes the next run incomparable
	var ghErr error
	do := func(args ...string) string {
		out, err := benchGH(token, args...)
		if err != nil && ghErr == nil {
			ghErr = fmt.Errorf("gh %s: %v: %s", strings.Join(args[:2], " "), err, firstLines(out, 2))
		}
		return out
	}
	for _, n := range strings.Fields(do("pr", "list", "--repo", gh, "--state", "open", "--json", "number", "--jq", ".[].number")) {
		do("pr", "close", n, "--repo", gh)
	}
	for _, t := range strings.Fields(do("release", "list", "--repo", gh, "--json", "tagName", "--jq", ".[].tagName")) {
		do("release", "delete", t, "--repo", gh, "--yes", "--cleanup-tag")
	}
	for _, t := range strings.Fields(do("api", "repos/"+gh+"/tags", "--paginate", "--jq", ".[].name")) {
		do("api", "-X", "DELETE", "repos/"+gh+"/git/refs/tags/"+t)
	}
	for _, b := range strings.Fields(do("api", "repos/"+gh+"/branches", "--paginate", "--jq", ".[].name")) {
		if b != "main" {
			do("api", "-X", "DELETE", "repos/"+gh+"/git/refs/heads/"+b)
		}
	}
	if ghErr != nil {
		return ghErr
	}
	if out, _ := c.Sys("is-active", "openloop@"+name); out == "active" || out == "activating" {
		return fmt.Errorf("%s started again during the reset (%s); not deleting its folder", name, out)
	}
	// a fresh folder: no state of the last run carries over
	if err := os.RemoveAll(repo); err != nil {
		return err
	}
	if _, err := c.connect(name); err != nil {
		return err
	}
	// The loop names a first goal's branch itself and never records it; the auto-merge needs it recorded.
	br := "openloop/bench-" + time.Now().Format("2006-01-02-1504")
	if out, err := run(repo, nil, time.Minute, "git", "checkout", "-q", "-b", br); err != nil {
		return fmt.Errorf("git checkout: %v: %s", err, out)
	}
	slug := goalSlug(firstGoalLine(filepath.Join(repo, "GOAL.md")))
	if err := c.setEnv(name, map[string]string{"OPENLOOP_GOAL_BRANCH": br, "OPENLOOP_GOAL": slug}); err != nil {
		return err
	}
	q := filepath.Join(c.projDir(), name+".goals")
	os.RemoveAll(q)
	os.MkdirAll(filepath.Join(q, "01-goal2"), 0755)
	for _, f := range []string{"GOAL.md", "REFERENCES.md"} {
		b, _ := benchFS.ReadFile("bench/sokoban/goal2/" + f)
		if err := os.WriteFile(filepath.Join(q, "01-goal2", f), b, 0644); err != nil {
			return err
		}
	}
	c.audit(nil, "bench-reset", name, nil)
	return nil
}

// benchDisarm stops the bench project so that nothing restarts it: the web queue would otherwise merge the recorded
// branch's PR and start the queued goal (it runs every minute), so the queue goes and the recorded branch is replaced by
// "-" (no branch matches it) before the loop is stopped; stop also cancels a pending auto-restart.
func (c *controller) benchDisarm(name string) error {
	os.RemoveAll(filepath.Join(c.projDir(), name+".goals"))
	if err := c.setEnv(name, map[string]string{"OPENLOOP_GOAL_BRANCH": "-"}); err != nil {
		return err
	}
	_, err := c.stop(name)
	return err
}

// benchRun does runs full bench runs, one after another, each within budget, and writes a record per run.
func (c *controller) benchRun(name string, runs int, budget time.Duration) error {
	for n := 1; n <= runs; n++ {
		env, err := c.readEnv(name)
		if err != nil {
			return err
		}
		if err := c.endpointFree(name, env); err != nil {
			return err
		}
		if err := c.benchReset(name); err != nil {
			return err
		}
		start := time.Now()
		if _, err := c.start(name); err != nil {
			return err
		}
		outcome := "timeout"
		for time.Since(start) < budget {
			time.Sleep(benchPoll)
			if c.benchFinished(name) {
				outcome = "done"
				break
			}
		}
		branch := ""
		if env, err := c.readEnv(name); err == nil {
			branch = env["OPENLOOP_GOAL_BRANCH"]
		}
		c.benchDisarm(name) // a timed-out run must not go on merging or starting goals after it is recorded
		env, _ = c.readEnv(name)
		env["OPENLOOP_GOAL_BRANCH"] = branch
		repo := env["REPO"]
		if outcome == "done" {
			restore := withProjectSSH(env)
			tagMergedGoal(repo, env["OPENLOOP_GOAL_BRANCH"], nil)
			restore()
		}
		score := c.benchScoreMain(env)
		rec := benchRecord(repo, env, n, start, time.Now(), outcome, score)
		dir := filepath.Join(c.CfgDir, "bench", "runs")
		os.MkdirAll(dir, 0755)
		b, _ := json.MarshalIndent(rec, "", "  ")
		f := filepath.Join(dir, fmt.Sprintf("%s-%s-%d.json", start.Format("2006-01-02-1504"), rec.Rev, n))
		if err := os.WriteFile(f, b, 0644); err != nil {
			return err
		}
		fmt.Printf("run %d: %s in %s, replay %d/%d, solve %d/%d, ux %s %s -> %s\n", n, outcome, time.Since(start).Round(time.Minute),
			score.Replay, score.ReplayOf, score.Solve, score.SolveOf, uxSummary(score), score.UXFailed, f)
	}
	return nil
}

// benchFinished: the last goal is met and merged (the queue is empty, DONE is on the recorded branch, its PR merged).
func (c *controller) benchFinished(name string) bool {
	env, err := c.readEnv(name)
	if err != nil || len(queuedGoals(c.projDir(), name)) > 0 {
		return false
	}
	repo, br := env["REPO"], env["OPENLOOP_GOAL_BRANCH"]
	return gitOut(repo, "symbolic-ref", "--short", "HEAD") == br && goalAccepted(repo) &&
		prMerged(repo, ghRepoOf(env["PROJECT_REMOTE_URL"]), br)
}

// benchScoreMain builds the remote's main in a scratch worktree and scores it; a main that does not build scores 0.
func (c *controller) benchScoreMain(env map[string]string) benchScore {
	repo := env["REPO"]
	run(repo, gitEnvOf(env), 2*time.Minute, "git", "fetch", "-q", "origin", "main")
	wt, err := os.MkdirTemp("", "openloop-bench-main-*")
	if err != nil {
		return benchScore{}
	}
	os.Remove(wt)
	defer func() {
		run(repo, nil, time.Minute, "git", "-c", "core.hooksPath=/dev/null", "worktree", "remove", "--force", wt)
		os.RemoveAll(wt)
	}()
	if _, err := run(repo, nil, time.Minute, "git", "-c", "core.hooksPath=/dev/null", "worktree", "add", "-q", "--detach", wt, "origin/main"); err != nil {
		return benchScore{}
	}
	bin, err := buildQwenban(wt)
	if err != nil {
		fmt.Fprintln(os.Stderr, "bench: main does not build, it scores 0:", err) // run L scored 0 on a bench unit without go on PATH
		levels, _ := benchReplaySet()
		return benchScore{ReplayOf: len(levels), SolveOf: len(benchHardSet())}
	}
	defer os.RemoveAll(filepath.Dir(bin))
	s := scoreQwenban(bin, 10*time.Second, 10*time.Second)
	s.UX, s.UXOf, s.UXFailed = uxQwenban(bin)
	return s
}

// benchRecord reads one run's numbers from the project's own logs.
func benchRecord(repo string, env map[string]string, n int, start, end time.Time, outcome string, s benchScore) benchRun {
	r := benchRun{Rev: version, Run: n, Started: start, Ended: end, Outcome: outcome, Ladder: env["OPENLOOP_LADDER"],
		Endpoint: providerOf(env["OPENLOOP_LADDER"]), GoalHash: benchHash("bench/sokoban/goal1") + "-" + benchHash("bench/sokoban/goal2"),
		LevelsHash: benchHash("bench/sokoban/levels"), WallSecs: int64(end.Sub(start).Seconds()), Score: s}
	data, _ := os.ReadFile(filepath.Join(repo, "openloop.log"))
	lines := strings.Split(string(data), "\n")
	sc := scoreOf(lines)
	r.Greens, r.Failed, r.Leads, r.Splits, r.Roles = sc.Greens, sc.Failed, sc.Leads, sc.Splits, sc.Roles
	at := func(l string) (time.Time, bool) {
		m := tsRe.FindStringSubmatch(l)
		if m == nil {
			return time.Time{}, false
		}
		t, err := time.ParseInLocation("2006-01-02T15:04:05", m[1], time.Local)
		return t, err == nil
	}
	prev, goal := start, 0
	var claimed time.Time
	for _, l := range lines {
		t, ok := at(l)
		if !ok {
			continue
		}
		if !claimed.IsZero() { // the done gate logs nothing until its verdict: the next line ends it
			r.DoneGateSecs += int64(t.Sub(claimed).Seconds())
			claimed = time.Time{}
		}
		switch {
		case strings.Contains(l, "] DONE claimed"):
			claimed = t
		case strings.Contains(l, "] goal met") && goal < 2:
			r.GoalSecs[goal] = int64(t.Sub(prev).Seconds())
			prev, goal = t, goal+1
		}
	}
	for _, cr := range readCheckRuns(repo, checkRunsReadMax) {
		r.CheckSecs += cr.Secs
	}
	if ev, err := readMetrics(repo); err == nil {
		t := summarizeMetrics(ev).Tokens
		r.Tokens = t.total()
	}
	return r
}

// benchCompare prints one row per run record in dir, oldest first.
func benchCompare(dir string) string {
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	var rs []benchRun
	for _, f := range files {
		var r benchRun
		if b, err := os.ReadFile(f); err == nil && json.Unmarshal(b, &r) == nil {
			rs = append(rs, r)
		}
	}
	sort.Slice(rs, func(i, j int) bool { return rs[i].Started.Before(rs[j].Started) })
	hm := func(s int64) string { return fmt.Sprintf("%dh%02d", s/3600, s%3600/60) }
	var b strings.Builder
	fmt.Fprintf(&b, "%-9s %3s %-8s %6s %6s %6s %7s %6s %9s %7s %7s %5s\n", "rev", "run", "outcome", "wall", "g1", "g2", "reverts", "checks", "done-gate", "replay", "solve", "ux")
	for _, r := range rs {
		fmt.Fprintf(&b, "%-9s %3d %-8s %6s %6s %6s %7d %6s %9s %7s %7s %5s\n", r.Rev, r.Run, r.Outcome, hm(r.WallSecs), hm(r.GoalSecs[0]), hm(r.GoalSecs[1]),
			r.Failed, hm(r.CheckSecs), hm(r.DoneGateSecs), fmt.Sprintf("%d/%d", r.Score.Replay, r.Score.ReplayOf), fmt.Sprintf("%d/%d", r.Score.Solve, r.Score.SolveOf), uxSummary(r.Score))
	}
	return b.String()
}

// runBench is `openloop bench reset|run|compare [project] [runs]`, run on the VM where the web service's config lives.
func runBench(args []string) {
	guardTERM(func(m string) { fmt.Println(m) })
	c := benchController()
	cfg := c.CfgDir
	usage := func() {
		fmt.Fprintln(os.Stderr, "usage: openloop bench reset <project> | run <project> [runs] | rescore <project> <run.json> | compare | prompts ...")
		os.Exit(2)
	}
	if len(args) == 0 {
		usage()
	}
	var err error
	switch {
	case args[0] == "prompts":
		err = runPromptBench(c.Root, cfg, args[1:])
	case args[0] == "compare":
		fmt.Print(benchCompare(filepath.Join(cfg, "bench", "runs")))
	case args[0] == "reset" && len(args) == 2:
		err = c.benchReset(args[1])
	case args[0] == "run" && (len(args) == 2 || len(args) == 3):
		runs := 1
		if len(args) == 3 {
			fmt.Sscan(args[2], &runs)
		}
		err = c.benchRun(args[1], max(runs, 1), 8*time.Hour)
	case args[0] == "rescore" && len(args) == 3: // score main again into a recorded run, e.g. after a broken scorer
		var rec benchRun
		var env map[string]string
		b, rerr := os.ReadFile(args[2])
		if rerr == nil {
			rerr = json.Unmarshal(b, &rec)
		}
		if rerr == nil {
			env, rerr = c.readEnv(args[1])
		}
		if err = rerr; err == nil {
			rec.Score = c.benchScoreMain(env)
			b, _ = json.MarshalIndent(rec, "", "  ")
			err = os.WriteFile(args[2], b, 0644)
			fmt.Printf("replay %d/%d, solve %d/%d, ux %s %s\n", rec.Score.Replay, rec.Score.ReplayOf, rec.Score.Solve, rec.Score.SolveOf, uxSummary(rec.Score), rec.Score.UXFailed)
		}
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// benchController is the web service's controller as `openloop bench` sees it: the same config dir and project root
// (OPENLOOP_PROJECTS_ROOT, as serve reads it) and endpoint slots.
func benchController() *controller {
	home, _ := os.UserHomeDir()
	cfg := os.Getenv("XDG_CONFIG_HOME")
	if cfg == "" {
		cfg = filepath.Join(home, ".config")
	}
	cfg = filepath.Join(cfg, "openloop")
	root := os.Getenv("OPENLOOP_PROJECTS_ROOT")
	if root == "" {
		root = filepath.Join(home, "openloop-projects")
	}
	return &controller{Root: root, CfgDir: cfg, Audit: filepath.Join(cfg, "audit.log"), Slots: parseSlots(os.Getenv("OPENLOOP_SLOTS")), Sys: systemctlUser}
}
