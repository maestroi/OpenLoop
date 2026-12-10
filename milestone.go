package main

import (
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

// A plan item is a milestone a user can see, worked on across sessions until its check passes
// (docs/superpowers/specs/2026-12-11-milestone-sessions-design.md).

var checkRe = regexp.MustCompile(`\(check:\s*([^()]*(?:\([^()]*\)[^()]*)*)\)`)

// milestoneCheck is the command in the item's last `(check: ...)`, or "" for a fix item or a legacy plan line.
func milestoneCheck(line string) string {
	m := checkRe.FindAllStringSubmatch(line, -1)
	if len(m) == 0 {
		return ""
	}
	return strings.Trim(strings.TrimSpace(m[len(m)-1][1]), "`")
}

// keepGreen keeps the newest green state a session left: a dirty tree is committed as a wip commit first, then HEAD and up
// to maxBack commits before it are tried (never past headBefore) and the repo is reset to the first one verify.sh passes.
// Nothing green: back to headBefore. Returns the kept commit.
func keepGreen(repo, headBefore, line string, maxBack int) string {
	if gitDirty(repo) {
		first, _, _ := strings.Cut(strings.TrimSpace(line), "\n")
		gitCommit(repo, "openloop: wip "+first)
	}
	out, _ := exec.Command("git", "-C", repo, "rev-list", "--max-count="+strconv.Itoa(maxBack+1), headBefore+"..HEAD").Output()
	for _, c := range strings.Fields(string(out)) { // newest first, only commits the session made
		gitReset(repo, c)
		if _, err := verify(repo); err == nil {
			return c
		}
	}
	gitReset(repo, headBefore)
	return headBefore
}

// milestoneClaimed is the session's MILESTONE-MET text (removed once read), or "".
func milestoneClaimed(repo string) string { return readVerdict(repo + "/MILESTONE-MET") }

// milestoneRule sizes plan items everywhere a prompt plans work (bootstrap, refine, split, lead).
const milestoneRule = "Each `- [ ]` item is one milestone a user can see or run (from ACCEPTANCE.md, e.g. `M5 Br8kout plays in the TUI (check: <command>)`), naming in `(check: ...)` the command that proves it; a session works on it until that check passes and it may take several sessions, so never slice a milestone into internal steps. Small `- [ ] fix: ...` items are only for one failing or weak check after a milestone closed."

// milestoneSessionNote is appended to the increment prompt.
const milestoneSessionNote = "\n\nWork toward this item until its check passes; do as much as you can in this session. After every step that leaves ./verify.sh green, commit it. When the check passes, write a file MILESTONE-MET with the command and its real output (2-6 lines); the loop runs the check itself before it believes you. If you run low on room, stop at a green commit and say in 3-5 lines what is done and what is next."

type outcome int

const (
	failItem     outcome = iota // the session kept nothing: the failure ladder (retry, split, block)
	continueItem                // it kept green commits but the item is not met: the next session continues it
	closeItem                   // met (or a fix item / legacy line that is green): QA, then done
)

// sessionOutcome decides what a finished session means for its item. checkErr is the loop's own run of check, made only
// when the session claimed the milestone.
func sessionOutcome(kept, headBefore, check, claim string, checkErr error) outcome {
	switch {
	case kept == headBefore:
		return failItem
	case check == "", claim != "" && checkErr == nil:
		return closeItem
	}
	return continueItem
}
