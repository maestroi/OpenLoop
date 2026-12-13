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

const queueEvery = 10 * time.Minute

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
var prMerged = func(repo, branch string) bool {
	c := exec.Command("gh", "pr", "view", branch, "--json", "state,headRefOid", "--jq", `.state+" "+.headRefOid`)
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
		if want := env["OPENLOOP_GOAL_BRANCH"]; want != "" && br != want {
			continue
		}
		if br == "" || gitOut(repo, "ls-files", "--", "DONE") == "" || !prMerged(repo, br) {
			continue
		}
		_, err = c.startGoalDir(p.Name, q[0])
		c.audit(nil, "queue-next-goal "+filepath.Base(q[0]), p.Name, err)
		if err == nil {
			os.RemoveAll(q[0])
		}
	}
}

// runQueue checks the queues now and then every queueEvery.
func (c *controller) runQueue() {
	for {
		c.advanceQueue()
		time.Sleep(queueEvery)
	}
}
