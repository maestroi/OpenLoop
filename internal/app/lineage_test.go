package app

import (
	"openloop/internal/logx"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLineage(t *testing.T) {
	for line, want := range map[string]string{"2.12c-iii-d x": "2.12", "4.1-i x": "4.1", "12. fix": "12", "re-verify: 2.12a": "", "M3a-2c-r2d z80doc freeze": "M3a", "M10 [ux] Release play": "M10", "fix: M3": ""} {
		if got := lineageRoot(line); got != want {
			t.Errorf("lineageRoot(%q) = %q, want %q", line, got, want)
		}
	}
	repo := t.TempDir()
	os.Mkdir(repo+"/.git", 0755)
	for i := 1; i <= 2*stallEvery; i++ {
		lvl := lineageTick(repo, "2.12c-"+strings.Repeat("i", i)+" x")
		if i < stallEvery {
			lineageTick(repo, "3.1 other") // another root stays below the limit
		}
		lineageTick(repo, "re-verify: no root")
		want := 0
		if i%stallEvery == 0 {
			want = i / stallEvery
		}
		if lvl != want {
			t.Fatalf("tick %d: level %d, want %d", i, lvl, want)
		}
	}
	if p := parkedRoots(repo); len(p) != 1 || p[0] != "2.12" {
		t.Fatalf("parked %v", p)
	}
	plan := repo + "/PLAN.md"
	os.WriteFile(plan, []byte("- [x] 2.12a done\n- [ ] 2.12c-iii a\n  more text\n- [ ] 2.13 keep\n- [ ] 2.12d b\n- [!] 2.12e c\n"), 0644)
	if n := parkLineage(plan, "2.12"); n != 2 {
		t.Fatalf("parked %d", n)
	}
	got, _ := os.ReadFile(plan)
	if string(got) != "- [x] 2.12a done\n- [!] 2.12c-iii a\n  more text\n- [ ] 2.13 keep\n- [!] 2.12d b\n- [!] 2.12e c\n" {
		t.Fatalf("plan:\n%s", got)
	}
}

func TestArchivePlan(t *testing.T) {
	repo := t.TempDir()
	os.WriteFile(repo+"/PLAN.md", []byte("# Plan\n\nintro\n\n## Phase 0\n\n- [x] 0.1 a\n  wrapped a\n- [x] 0.2 b\n- [!] 0.3 c\n\n## Phase 1\n\n- [x] 1.1 d\n  wrapped d\n- [ ] 1.2 e\n  wrapped e\n- [x] 1.3 f\n"), 0644)
	if n := archivePlan(repo, 2); n != 2 {
		t.Fatalf("moved %d", n)
	}
	plan, _ := os.ReadFile(repo + "/PLAN.md")
	if string(plan) != "# Plan\n\nintro\n\n## Phase 0\n\n- [!] 0.3 c\n\n## Phase 1\n\n- [x] 1.1 d\n  wrapped d\n- [ ] 1.2 e\n  wrapped e\n- [x] 1.3 f\n" {
		t.Fatalf("plan:\n%s", plan)
	}
	if n := archivePlan(repo, 1); n != 1 {
		t.Fatalf("second run moved %d", n)
	}
	arch, _ := os.ReadFile(repo + "/PLAN-archive.md")
	if string(arch) != "# Plan archive (finished increments moved out of PLAN.md)\n\n## Phase 0\n\n- [x] 0.1 a\n  wrapped a\n- [x] 0.2 b\n\n## Phase 1\n\n- [x] 1.1 d\n  wrapped d\n" {
		t.Fatalf("archive:\n%s", arch)
	}
	all := planWithArchive(repo)
	if len(all) != 6 || !all[0].Archived || all[0].Section != "Phase 0" || all[3].Archived {
		t.Fatalf("%+v", all)
	}
}

func TestConsult(t *testing.T) {
	repo := inboxRepo(t)
	fake := t.TempDir() + "/agent"
	// a misbehaving consultant: edits the plan, prints its diagnosis and echoes its arguments (which carry the key)
	os.WriteFile(fake, []byte("#!/bin/sh\necho hacked >> PLAN.md\necho 'root cause: cpu.rs:42'\necho 'VERDICT: fix known'\necho \"$@ $CURSOR_API_KEY\"\n"), 0755)
	t.Setenv("OPENLOOP_CONSULT_CMD", fake)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir()) // key, toggle and budget live outside the repo
	t.Setenv("OPENLOOP_REMOTE", "none")
	log := logx.NewLogger(t.TempDir() + "/log")
	if consult(repo, "2.12", log) {
		t.Fatal("no key: must not run")
	}
	os.MkdirAll(openloopDir(), 0700)
	os.WriteFile(consultKeyPath(), []byte("sk-test\n"), 0600)
	os.WriteFile(consultOffPath(repo), nil, 0644)
	if consult(repo, "2.12", log) {
		t.Fatal("switched off: must not run")
	}
	os.Remove(consultOffPath(repo))
	t.Setenv("OPENLOOP_CONSULT_MAX", "1")
	if !consult(repo, "2.12", log) {
		t.Fatal("consult failed")
	}
	plan, _ := os.ReadFile(repo + "/PLAN.md")
	hints, _ := os.ReadFile(repo + "/HINTS.md")
	iv, _ := os.ReadFile(repo + "/INTERVENTIONS.md")
	if strings.Contains(string(plan), "hacked") || !strings.Contains(string(hints), "cpu.rs:42") || !strings.Contains(string(iv), "consultant ("+defaultConsultModel+", automatic)") {
		t.Fatalf("plan %q\nhints %q\ninterventions %q", plan, hints, iv)
	}
	if strings.Contains(string(hints), "sk-test") {
		t.Fatal("the key leaked into HINTS.md")
	}
	if gitDirty(repo) {
		t.Fatal("consult must leave a clean, committed tree")
	}
	if consult(repo, "2.12", log) {
		t.Fatal("over the daily budget: must not run")
	}
}

// A lineage failing for stallAfter escalates after stallMinFails failures, without waiting for stallEvery; a file
// written before the timestamp existed (`root n lvl`) still reads.
func TestLineageStallsByTime(t *testing.T) {
	repo := t.TempDir()
	os.Mkdir(repo+"/.git", 0755)
	defer func(f func() time.Time) { lineageNow = f }(lineageNow)
	now := time.Unix(1_000_000, 0)
	lineageNow = func() time.Time { return now }
	os.WriteFile(lineagePath(repo), []byte("M3a 2 0\n"), 0644)
	if lvl := lineageTick(repo, "M3a-2c-r2e x"); lvl != 0 {
		t.Fatalf("3 fails at once escalated: %d", lvl)
	}
	now = now.Add(stallAfter - time.Minute)
	if lvl := lineageTick(repo, "M3a-2c-r3 x"); lvl != 0 {
		t.Fatalf("4 fails within %v escalated: %d", stallAfter, lvl)
	}
	now = now.Add(2 * time.Minute)
	if lvl := lineageTick(repo, "M3a-2c-r4 x"); lvl != 1 {
		t.Fatalf("5 fails over %v: level %d, want 1", stallAfter, lvl)
	}
	if st := readLineage(repo)["M3a"]; st.n != 0 || st.lvl != 1 || st.since != 0 {
		t.Fatalf("escalation must restart the count and clock: %+v", st)
	}
}

// OL-21: a parked lineage belongs to its goal; the next goal's M3 starts clean.
func TestLineageIsPerGoal(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, ".git"), 0755)
	os.WriteFile(filepath.Join(dir, "GOAL.md"), []byte("# Goal\nBuild the first thing.\n"), 0644)
	writeLineage(dir, map[string]lineageState{"M3": {lvl: 2}})
	if len(parkedRoots(dir)) != 1 {
		t.Fatal("same goal: M3 stays parked")
	}
	os.WriteFile(filepath.Join(dir, "GOAL.md"), []byte("# Goal\nBuild the second thing.\n"), 0644)
	if p := parkedRoots(dir); len(p) != 0 {
		t.Fatalf("another goal's parked roots carried over: %v", p)
	}
}
