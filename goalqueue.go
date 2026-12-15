package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Goal queue: <projects dir>/<name>.goals/<NN-slug>/ folders, each with a GOAL.md (and optional REFERENCES.md,
// LICENSES.md), in name order. They live beside the project's .env, outside the repo, so no session can edit them.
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
	c := exec.Command("gh", "pr", "view", branch, "--repo", ghRepo, "--json", "state,headRefOid", "--jq", `.state+" "+.headRefOid`)
	c.Dir = repo
	out, err := c.Output()
	return err == nil && strings.TrimSpace(string(out)) == "MERGED "+gitHead(repo)
}

// advanceQueue starts the next queued goal of every project that is stopped with its goal met (DONE) and its pull
// request merged: the merge is the person's go-ahead. The started folder is removed from the queue.
func (c *controller) advanceQueue() {
	for _, p := range loadProjects(c.projDir()) {
		q := queuedGoals(c.projDir(), p.Name)
		if len(q) == 0 || c.isActive(p.Name) {
			continue
		}
		env, err := c.readEnv(p.Name)
		if err != nil {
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
		if br != want {
			if halfStarted(repo, br, q[0]) {
				// a start cut off after the new branch and goal commit landed (the web service restarted mid-way, qwen8080
				// 2026-12-14): the .env, the queue and the loop were never updated, and nothing would ever update them
				restore := withProjectSSH(env)
				tagMergedGoal(repo, want, nil) // the finished goal's release, which the cut-off start never tagged
				restore()
				moveEvidence(repo, filepath.Base(lastOf(goalDirs(repo))))
				_, err := c.finishGoalStart(p.Name, q[0], br)
				c.audit(nil, "queue-resume-goal "+filepath.Base(q[0]), p.Name, err)
				if err == nil {
					os.RemoveAll(q[0])
				}
			}
			continue
		}
		if exec.Command("git", "-C", repo, "cat-file", "-e", "HEAD:DONE").Run() != nil || !prMerged(repo, gh, br) {
			continue
		}
		_, err = c.startGoalDir(p.Name, q[0])
		c.audit(nil, "queue-next-goal "+filepath.Base(q[0]), p.Name, err)
		if err == nil {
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
