package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// A lineage is every increment under one plan root (2.12, 2.12c-iii-d-5d-i-1a-2b-c-4a, re-split by split and the lead).
// Normal roots close in <= 6 attempts; qwenchip-8 spent 66 on 2.12 slicing one bug into NOTES-only steps. Every stallEvery
// attempts on one root the loop escalates: first a long rethink by the investigator, then it parks the lineage.
const stallEvery = 12

var rootRe = regexp.MustCompile(`^\d+(?:\.\d+)?`)

func lineageRoot(line string) string { return rootRe.FindString(line) }

func lineagePath(repo string) string { return filepath.Join(repo, ".git", "openloop-lineage") }

// readLineage: root -> [attempts since the last escalation, escalations so far].
func readLineage(repo string) map[string][2]int {
	m := map[string][2]int{}
	data, _ := os.ReadFile(lineagePath(repo))
	for _, l := range strings.Split(string(data), "\n") {
		var r string
		var n, lvl int
		if c, _ := fmt.Sscanf(l, "%s %d %d", &r, &n, &lvl); c == 3 {
			m[r] = [2]int{n, lvl}
		}
	}
	return m
}

func writeLineage(repo string, m map[string][2]int) {
	var b strings.Builder
	for r, v := range m {
		fmt.Fprintf(&b, "%s %d %d\n", r, v[0], v[1])
	}
	os.WriteFile(lineagePath(repo), []byte(b.String()), 0644)
}

// lineageTick counts one finished attempt (green or failed); it returns the new escalation level when one is due, else 0.
func lineageTick(repo, line string) int {
	r := lineageRoot(line)
	if r == "" {
		return 0
	}
	m := readLineage(repo)
	v := m[r]
	v[0]++
	lvl := 0
	if v[0] >= stallEvery {
		v = [2]int{0, v[1] + 1}
		lvl = v[1]
	}
	m[r] = v
	writeLineage(repo, m)
	return lvl
}

// parkedRoots: lineages the loop parked, for the lead.
func parkedRoots(repo string) []string {
	var p []string
	for r, v := range readLineage(repo) {
		if v[1] >= 2 {
			p = append(p, r)
		}
	}
	return p
}

// parkLineage marks every unchecked increment of root blocked; returns how many.
func parkLineage(planPath, root string) int {
	data, err := os.ReadFile(planPath)
	if err != nil {
		return 0
	}
	lines := strings.Split(string(data), "\n")
	n := 0
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if rest, ok := strings.CutPrefix(t, "- [ ]"); ok && lineageRoot(strings.TrimSpace(rest)) == root {
			lines[i] = strings.Replace(l, "- [ ]", "- [!]", 1)
			n++
		}
	}
	os.WriteFile(planPath, []byte(strings.Join(lines, "\n")), 0644)
	return n
}

// escalate: level 1 = rethink (the investigator debugs the lineage itself and rewrites its open items); if that fails, or on
// any later stall, park the lineage so the loop moves to other milestones (refine reopens it when nothing else is left).
func escalate(repo, planPath, root string, level int, log *logger) {
	log.log("stalled lineage %s: %d attempts without closing it (escalation %d)", root, stallEvery, level)
	if level == 1 && rethink(repo, root, log) {
		return
	}
	n := parkLineage(planPath, root)
	log.log("parked lineage %s (%d open increments blocked)", root, n)
	appendNote(repo, fmt.Sprintf("- [openloop] parked lineage %s after %d more attempts without closing it: other milestones first; refine reopens it with a different approach when nothing else is left", root, stallEvery))
}

// rethink gives a stalled lineage one long investigator session. It may experiment (debug prints, scratch tests), but only
// its HINTS.md, NOTES.md and PLAN.md edits are kept. True if it rewrote the lineage in PLAN.md.
func rethink(repo, root string, log *logger) bool {
	h := gitHead(repo)
	prompt := fmt.Sprintf("You are the senior investigator for %[1]s. Lineage %[2]s (every PLAN.md increment whose id starts with %[2]s) has taken %[3]d attempts without being closed: the small model keeps slicing it into smaller steps and loses the thread. Read GOAL.md, ACCEPTANCE.md and DIRECTION.md (if present), the lineage's items in PLAN.md (done and open; grep, the file is long), what NOTES.md says about it (grep; older history in NOTES-archive.md) and HINTS.md. Then find the actual problem yourself: run the failing check once, read the code involved, compare against the reference (`%[4]s firstdiff OURS REFERENCE` prints the first differing line), add debug prints or scratch tests as needed. Take your time, but keep tool output small (grep, tail -40). Your source and test edits are reverted afterwards; only HINTS.md, NOTES.md and PLAN.md are kept. Write into HINTS.md a section headed `%[2]s` with: (1) the root cause with file:line; (2) the exact edit as a before/after snippet or a diff of at most 40 lines; (3) the command that verifies it and its expected output; (4) dead ends from NOTES.md to avoid. Write findings there as soon as you have them and refine them. Finally rewrite the lineage in PLAN.md: replace ALL its unchecked `- [ ]` lines with at most 3 new `- [ ]` increments with ids %[2]s-r1, %[2]s-r2, ... in order, the first one applying the edit from HINTS.md. Each must change code or a test and leave verify.sh green (a test and the fix that makes it pass go together); no increment that only edits NOTES.md or PLAN.md or only investigates. If you could not pin down the cause, leave exactly one increment that runs the best experiment you wrote into HINTS.md. Leave `- [x]` and `- [!]` lines alone. Then stop.", repo, root, stallEvery, selfExe())
	if !runSession(repo, "analyze", modelFor("analyze", 0), prompt, log) {
		gitReset(repo, h)
		log.log("rethink %s: session failed", root)
		return false
	}
	planBefore := gitOut(repo, "show", h+":PLAN.md")
	saved := map[string][]byte{}
	for _, f := range []string{"HINTS.md", "NOTES.md", "PLAN.md"} {
		if b, err := os.ReadFile(filepath.Join(repo, f)); err == nil {
			saved[f] = b
		}
	}
	gitReset(repo, h) // drop its experiments, keep only what it wrote down
	for f, b := range saved {
		os.WriteFile(filepath.Join(repo, f), b, 0644)
	}
	if strings.TrimSpace(string(saved["PLAN.md"])) == strings.TrimSpace(planBefore) {
		gitCommit(repo, "openloop: rethink notes for "+root)
		log.log("rethink %s: plan unchanged", root)
		return false
	}
	gitCommit(repo, "openloop: rethink "+root)
	log.log("rethink %s: lineage rewritten (see HINTS.md)", root)
	return true
}
