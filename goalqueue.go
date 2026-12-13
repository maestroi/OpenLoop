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

// prMerged reports whether the pull request of the repo's current branch is merged.
var prMerged = func(repo string) bool {
	br := gitOut(repo, "symbolic-ref", "--short", "HEAD")
	if br == "" {
		return false
	}
	c := exec.Command("gh", "pr", "view", br, "--json", "state", "--jq", ".state")
	c.Dir = repo
	out, err := c.Output()
	return err == nil && strings.TrimSpace(string(out)) == "MERGED"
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
		repo := env["REPO"]
		if _, err := os.Stat(filepath.Join(repo, "DONE")); err != nil || !prMerged(repo) {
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
