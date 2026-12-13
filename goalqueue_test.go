package main

import (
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
	os.WriteFile(c.envPath(name), []byte("REPO="+repo+"\n"), 0600)
	q := filepath.Join(c.projDir(), name+".goals")
	for _, g := range []string{"04-software", "03-z80"} {
		os.MkdirAll(filepath.Join(q, g), 0755)
		os.WriteFile(filepath.Join(q, g, "GOAL.md"), []byte("# Goal\nThe "+g+" goal for this project.\n"), 0644)
		os.WriteFile(filepath.Join(q, g, "REFERENCES.md"), []byte("- refs of "+g+"\n"), 0644)
	}
	os.MkdirAll(filepath.Join(q, "notes"), 0755) // no GOAL.md: not a queued goal

	merged := false
	defer func(old func(string) bool) { prMerged = old }(prMerged)
	prMerged = func(string) bool { return merged }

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

	c.advanceQueue() // running: nothing more starts
	if left := queuedGoals(c.projDir(), name); len(left) != 1 {
		t.Fatalf("a running project advanced again: %v", left)
	}
	if a, _ := os.ReadFile(c.Audit); !strings.Contains(string(a), "loop queue-next-goal 03-z80 queuey ok") {
		t.Fatalf("audit: %s", a)
	}
}
