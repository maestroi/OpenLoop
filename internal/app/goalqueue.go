package app

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Goal queue: <projects dir>/<name>.goals/<NN-slug>/ folders, each with a GOAL.md (and optional REFERENCES.md,
// LICENSES.md, ACCEPTANCE.md, PLAN.md, DIRECTION.md), in name order. They live beside the project's .env, outside the repo, so no session can edit them.
// When a project's goal is met and its pull request is merged, the web server starts the first queued goal.

const queueEvery = time.Minute // cheap: GitHub is asked only once a stopped project has DONE on its goal branch

// queuedGoals returns the queued goal folders of a project, first one next.
func queuedGoals(projDir, name string) []string {
	ents, _ := os.ReadDir(filepath.Join(projDir, name+".goals"))
	var out []string
	for _, e := range ents {
		d := filepath.Join(projDir, name+".goals", e.Name())
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			if _, err := os.Stat(filepath.Join(d, "GOAL.md")); err == nil {
				out = append(out, d)
			}
		}
	}
	sort.Strings(out)
	return out
}

// prMerged reports whether branch's pull request is merged with exactly the commit the repo has checked out, so what
// starts the next goal is what the person reviewed and merged.
// ghRepo is the GitHub owner/name, taken from the project's .env, never from the repo's own git config.
var prMerged = func(repo, ghRepo, branch string) bool {
	// pr list, not pr view BRANCH: view by branch name found no PR for OpenEmergence's merged one (its default branch was
	// the goal branch), while a merged-state list by head always does.
	out, err := ghOut(repo, "pr", "list", "--head", branch, "--state", "merged", "--repo", ghRepo, "--json", "state,headRefOid", "--jq", `.[]|.state+" "+.headRefOid`)
	if err != nil {
		return false
	}
	for _, l := range strings.Split(out, "\n") {
		if strings.TrimSpace(l) == "MERGED "+gitHead(repo) {
			return true
		}
	}
	return false
}

// advanceQueue starts the next queued goal of every project that is stopped with its goal met (DONE) and its pull
// request merged: the merge is the person's go-ahead. The started folder is removed from the queue.
func (c *controller) advanceQueue() {
	for _, p := range loadProjects(c.projDir()) {
		env, err := c.readEnv(p.Name)
		if err != nil || env["OPENLOOP_AHEAD_OF"] != "" { // a copy is looked after through its first goal
			continue
		}
		if c.advanceAhead(p.Name, env, queuedGoals(c.projDir(), p.Name)) || c.isActive(p.Name) {
			continue
		}
		c.benchMerge(p.Name, env) // a bench project merges its own finished goal; the check below then sees it merged
		q := queuedGoals(c.projDir(), p.Name)
		if len(q) == 0 {
			continue
		}
		// The go-ahead rests on state no session controls: the branch the loop recorded for this goal (in the .env,
		// outside the repo), DONE committed on it, and that branch's PR merged at the checked-out commit.
		repo := env["REPO"]
		br := gitOut(repo, "symbolic-ref", "--short", "HEAD")
		// Every piece fails closed: no recorded branch or no GitHub remote in the .env means no automatic start.
		want, gh := env["OPENLOOP_GOAL_BRANCH"], ghRepoOf(env["PROJECT_REMOTE_URL"])
		if want == "" || gh == "" {
			continue
		}
		if env["OPENLOOP_GOAL_PENDING"] == filepath.Base(q[0]) {
			// a start the controller recorded, after its approval, and that was cut off (the web service restarted
			// mid-way, qwen8080 2026-12-14) or whose loop failed to start (a busy slot): finish exactly what is missing
			res, err := c.resumeGoal(p.Name, env, q[0])
			c.audit(nil, "queue-resume-goal "+filepath.Base(q[0]), p.Name, err)
			if err == nil && res["started"] == true {
				os.RemoveAll(q[0])
			}
			continue
		}
		if br != want || !goalAccepted(repo) || !prMerged(repo, gh, br) {
			continue
		}
		res, err := c.startGoalDir(p.Name, q[0])
		c.audit(nil, "queue-next-goal "+filepath.Base(q[0]), p.Name, err)
		if err == nil && res["started"] == true { // a failed start keeps the folder: the next poll finishes it above
			os.RemoveAll(q[0])
		}
	}
}

// ghRepoOf turns git@github.com:owner/name.git or https://github.com/owner/name(.git) into owner/name; "" otherwise.
func ghRepoOf(url string) string {
	for _, p := range []string{"git@github.com:", "https://github.com/", "ssh://git@github.com/"} {
		if rest, ok := strings.CutPrefix(url, p); ok {
			rest = strings.TrimSuffix(strings.TrimSuffix(rest, "/"), ".git")
			if o, n, ok := strings.Cut(rest, "/"); ok && o != "" && n != "" && !strings.Contains(n, "/") {
				return rest
			}
		}
	}
	return ""
}

// runQueue checks the queues now and then every queueEvery.
func (c *controller) runQueue() {
	for {
		c.advanceQueue()
		time.Sleep(queueEvery)
	}
}

// halfStarted: the repo is on a new openloop/ branch whose last commit started the queued goal in dir (its GOAL.md is
// the repo's), with a clean tree: startNextGoal finished but what follows it did not.
func halfStarted(repo, br, dir string) bool {
	want, err := os.ReadFile(filepath.Join(dir, "GOAL.md"))
	have, err2 := os.ReadFile(filepath.Join(repo, "GOAL.md"))
	return err == nil && err2 == nil && string(want) == string(have) && strings.HasPrefix(br, "openloop/") && !gitDirty(repo) &&
		gitOut(repo, "log", "-1", "--format=%s") == "goal: "+goalSlug(firstGoalLine(filepath.Join(dir, "GOAL.md")))
}

func lastOf(s []string) string {
	if len(s) == 0 {
		return ""
	}
	return s[len(s)-1]
}

// mergePR marks the goal's pull request ready and merges exactly the commit the repo has checked out. The token is only
// in this command's environment: never in a project env, a log or a session.
var mergePR = func(repo, ghRepo, branch, head, token string) error {
	for _, args := range [][]string{
		{"pr", "ready", branch, "--repo", ghRepo},
		{"pr", "merge", branch, "--repo", ghRepo, "--merge", "--match-head-commit", head},
	} {
		if out, err := run(repo, []string{"GH_TOKEN=" + token}, ghTimeout, "gh", args...); err != nil && !(args[1] == "ready" && strings.Contains(out, "already")) {
			return fmt.Errorf("gh %s: %v: %s", args[1], err, firstLines(out, 2))
		}
	}
	return nil
}

// benchMerge merges the finished goal of a bench project (the Sokoban bench, docs/superpowers/specs/
// 2026-12-15-sokoban-bench-design.md): only with OPENLOOP_BENCH_AUTOMERGE=1 in its env AND its own token file, which
// only that repo's token is written to. Every other project waits for a person to merge.
func (c *controller) benchMerge(name string, env map[string]string) bool {
	if env["OPENLOOP_BENCH_AUTOMERGE"] != "1" {
		return false
	}
	tok, err := os.ReadFile(c.keyPath(name) + ".gh-token")
	token := strings.TrimSpace(string(tok))
	repo, want, gh := env["REPO"], env["OPENLOOP_GOAL_BRANCH"], ghRepoOf(env["PROJECT_REMOTE_URL"])
	if err != nil || token == "" || want == "" || gh == "" || gitOut(repo, "symbolic-ref", "--short", "HEAD") != want {
		return false
	}
	sha, ok := acceptedHead(repo)
	if !ok || prMerged(repo, gh, want) { // never merge an unverified DONE claim
		return false
	}
	err = mergePR(repo, gh, want, sha, token) // the accepted commit, as the PR's required head
	c.audit(nil, "bench-merge "+want, name, err)
	return err == nil
}
