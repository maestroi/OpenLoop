package app

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// feedback is what the next session on an item is told about the last one. It belongs to that item: one shared string
// once told a play's fix items to "play again", and their close erased it before the replay (prompt review 2026-12-22).
type feedback struct{ key, line, text string }

func (f *feedback) set(line, text string) { *f = feedback{itemKey(line), line, text} }

// about: line is the item the feedback is for, or a piece of it (the item itself is no longer open: split or rewritten).
func (f *feedback) about(planPath, line string) bool {
	if f.key == itemKey(line) {
		return true
	}
	data, _ := os.ReadFile(planPath)
	for _, l := range strings.Split(string(data), "\n") {
		if t, ok := strings.CutPrefix(strings.TrimSpace(l), "- [ ] "); ok && itemKey(t) == f.key {
			return false
		}
	}
	return true
}

// forItem is the feedback to show the session on line, "" when it is for another open item, which gets it at its turn.
func (f *feedback) forItem(planPath, line string) string {
	switch {
	case f.text == "" || !f.about(planPath, line):
		return ""
	case f.key != itemKey(line):
		return fmt.Sprintf("\n\nThe next lines are about the item %q, which the plan has since split or rewritten.", firstLines(f.line, 1)) + f.text
	}
	return f.text
}

// closed forgets the feedback once the item it was for closes.
func (f *feedback) closed(planPath, line string) {
	if f.about(planPath, line) {
		*f = feedback{}
	}
}

// failedNote: an attempt that ended in the ladder. kept: its green commits stayed (it used up its sessions).
func failedNote(kept bool, reason, patch string) string {
	s := "\n\nYour previous attempt was reverted. Failure:\n"
	if kept {
		s = "\n\nEarlier sessions on this item did not finish it. Their green commits are kept (see git log): build on them, do not redo them. Why it is not met:\n"
	}
	s += tail(reason, 2000)
	if patch != "" { // a capped item keeps its green commits, but its red tail is only in the patch
		s += "\n\nEverything that attempt changed is saved in " + patch + " (`git apply --3way` it, or read parts of it): reuse what was right, make it green, and commit each green step with its test."
	}
	return s
}

// progressNote: a session that kept progress without meeting the item. The loop ran the check, so the next session sees
// what it printed whether or not the last one claimed the item was met.
func progressNote(said, check, checkOut string, claimed bool) string {
	s := "\n\nThe previous session on this item kept its green commits (see git log); continue from there, do not redo it. It reported:\n" + said
	if check != "" {
		s += "\n" + map[bool]string{true: "It claimed the item is met, but the", false: "The"}[claimed] + " loop's own run of `" + check + "` after it failed:\n" + tail(strings.TrimSpace(checkOut), 800)
	}
	return s
}

// changedProofs are the test and check files that existed at base and that the change edits or removes.
func changedProofs(repo, base string) []string {
	var out []string
	for _, f := range changedFiles(repo, base) {
		if f != "" && (f == "CHECKS.md" || strings.HasPrefix(f, "checks/") || testRe.MatchString(f)) && exec.Command("git", "-C", repo, "cat-file", "-e", base+":"+f).Run() == nil {
			out = append(out, f)
		}
	}
	return out
}

// proofNote points the reviewer at them: builders may edit check scripts, and a weakened one closes its item.
func proofNote(repo, base string) string {
	p := changedProofs(repo, base)
	if len(p) == 0 {
		return ""
	}
	return " This change edits or removes proofs that existed before it: " + strings.Join(p[:min(len(p), 15)], ", ") + map[bool]string{true: " and more"}[len(p) > 15] + ". Read the diff of each and ask: does it now accept something it rejected before (a leg removed, a number lowered, a comparison loosened, a case skipped)? Added or stricter proof is fine. Reject a weaker one, naming the file and what it no longer catches, unless GOAL.md, an outside reference or a ruling in DIRECTION.md shows the old expectation was wrong."
}
