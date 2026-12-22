package app

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Role-tagged plan items: `- [ ] [ux] ...` and `- [ ] [devops] ...` run a different prompt in a fresh context.
// Everything after the session (verify, reviewer, QA) is the same as for any increment; roleGuard limits what they may touch.
// the optional prefix is a label ("P3.", "9a.", "M14") with no colon; a "fix: [ux] ..." item is a builder's fix that a play filed, and as a
// play it could only touch NOTES.md/PLAN.md: qwengb re-ran one 5 times on the tester (2026-12-21)
var roleRe = regexp.MustCompile(`(?i)^\s*(?:[^\s:]+\s+)?\[(ux|devops)\]`)

func roleOf(line string) string {
	if m := roleRe.FindStringSubmatch(line); m != nil {
		return strings.ToLower(m[1])
	}
	return ""
}

// closedOnlyRule keeps a tester from pulling later milestones forward; on the fast plan the solo built the whole goal,
// so fastFixRule replaces it.
const closedOnlyRule = "Fix items are only for milestones already closed (marked `- [x]` in PLAN.md or PLAN-archive.md): a gap that an unchecked milestone further down will cover (a missing game, menu, help or key map that a later item promises) goes into your NOTES.md block as `later: <milestone>`, never into a fix item, because pulling later work forward stalls the milestones the product needs first. The exception: a gap that stops a person doing what this increment tests (a game whose keys stick or do nothing, a menu or test ROM that cannot be driven past its first screen) is never `later:`, even when a later milestone names it: file its fix item now, because the play is not met while it stays."

// fullPlayBudget is the first play's budget; a re-check gets recheckBudget in its place.
const fullPlayBudget = "Budget: about 25 tool calls in all; a long session finds nothing a short one misses."
const recheckBudget = "Budget: about 10 tool calls in all. This is a re-check: no full tour, play only the steps that showed each named fault, from a fresh start, the way a person would."

const fastFixRule = "Fast path: one solo session built the whole goal, so every ACCEPTANCE.md milestone counts as closed: file a fix item for each place the product breaks GOAL.md (what it says, its conventions included). A nicety GOAL.md does not ask for (an extra marker, a nicer layout) is no fix item: put it in your NOTES.md block as `later:`."

func rolePrompt(role, repo, line, extra string) string {
	switch role {
	case "ux":
		plan, _ := os.ReadFile(filepath.Join(repo, "PLAN.md"))
		fast := bytes.Contains(plan, []byte(fastPlanMark))
		if strings.Contains(strings.ToLower(line), "re-check") {
			// qwen8080 2026-12-12: every re-check filed new fixes plus another re-check, so 24 of 62 increments were plays
			extra = " This is a re-check: judge only the fixes it names. File a fix item (and one re-check) only for a named fix that is still not working; every new gap you notice goes into your NOTES.md block as `later:`, never into a new item." + extra
		}
		recheck := strings.Contains(strings.ToLower(line), "re-check")
		p := fmt.Sprintf("You are a user-experience tester in a fresh context: a person who has just got this program and wants to use it. Increment: %s (project in %s). Be quick, like a person: someone who installs this sees in seconds when a key does nothing, sticks or a menu will not move, and does not keep playing. The first thing that stops you using it is your top finding: confirm it once (a second try or a second ROM), then stop playing and report. "+fullPlayBudget+" Play first, blind: before you have played, read only what a user has, namely GOAL.md, README, `--help` and what the program shows on screen, plus your general knowledge of the program and its platform (how this game is normally played, the platform's standard controls). Do NOT read NOTES.md, PLAN.md, DIRECTION.md, source, tests, scripts or disassembly before you have played: they hold the author's assumptions, and a tester who believes them cannot find what the author got wrong. Run the real frontend, not headless flags, and really use it toward the goal for a while (for a game: play it, for example move the paddle under the ball, hit bricks and watch the score) with the keys a person would try; record which keys you tried and what happened. Play every game the goal names, not only the first, and judge its pace as a person would: a game that crawls or races compared with how it plays on the original platform is a finding.%s Only after playing, read PLAN.md, ACCEPTANCE.md and the last 30 lines of NOTES.md, and where the author's notes disagree with what you saw as a player, the player is right. Take a screenshot at every step, before and after each key you press, numbered in order, into \"$(git rev-parse --git-dir)/openloop-evidence/"+uxEvidenceDir(repo, line, time.Now())+"/\" (create it; save nothing elsewhere in openloop-evidence): `01-start.txt` from a `screen FILE` step of `play` for a terminal screen, `02-after-right.png` (or .ppm) from the program's own screenshot for a picture; short names saying what the step shows, each under 256 KB (keep raw pty recordings in /tmp/opencode and save only what you measured from them). For a picture (a .png/.ppm screenshot, or a tmux capture .txt of a screen drawn with ▀ ▄ █ blocks), run `"+selfExe()+" look SHOT [--before EARLIER_SHOT] [--ref REFERENCE_PICTURE] -o /tmp/opencode/look.png` and open the PNG with the read tool: frames side by side with a grid, changes in red, and a printed list of the shapes, what moved, and how far the frame agrees with the reference; trust what you see only where the printed numbers agree. Measure by script: colour count, how many pixels or bytes changed between steps; never judge from a single frame). Compare what you saw with the milestones in ACCEPTANCE.md. Then judge it as a person who has just installed this program and wants to use it, not as a test runner: run it with no arguments and with --help first, the way they would. Ask what such a person expects from this kind of product (for an emulator played over SSH: running it with no arguments opens the terminal UI with a picker of the ROMs in roms/, the keys are shown on screen, it can be paused and quit cleanly, a bad file gives a clear message; for a network service: start it the way the README says, send it real requests with curl, kill and restart it and see what survived, and read its errors as an operator would); headless flags such as frame counts and screenshots are for tests, never the main way to use it. Press the keys a person would press: the ones the screen, --help or README name, and the usual ones for this kind of program (arrows, WASD, space, Enter). For a program driven from the keyboard, docs that name internal codes instead of keyboard keys (\"hex key 7\") are a defect: an emulator maps its keypad to the platform's standard keyboard layout (look it up in the references), and the help names the keyboard keys. Rank what a person would miss or trip over, worst first. Do NOT edit source, tests or scripts. Append a `- [ux]` block (max 8 lines) to NOTES.md: each step, the real command and its real output, a verdict per relevant milestone (met / not met / cannot tell), and the ranked experience gaps. Fix items are only for milestones already closed (marked `- [x]` in PLAN.md or PLAN-archive.md): a gap that an unchecked milestone further down will cover (a missing game, menu, help or key map that a later item promises) goes into your NOTES.md block as `later: <milestone>`, never into a fix item, because pulling later work forward stalls the milestones the product needs first. The exception: a gap that stops a person doing what this increment tests (a game whose keys stick or do nothing, a menu or test ROM that cannot be driven past its first screen) is never `later:`, even when a later milestone names it: file its fix item now, because the play is not met while it stays. You only report and file: never write the fix yourself and never mark any item done, the loop does. If anything a user would notice is wrong or missing in what the closed milestones promise (the top experience gaps count), insert directly below this increment in PLAN.md at most 3 new `- [ ] fix: ...` increments (each one focused change ending in `(check: cmd)`: one shell command, run the way a user would use the program, that exits 0 exactly when it is fixed, with nothing else inside the parentheses; `! cmd` for a run that must fail; run it once before filing: it must fail on today's code and be passable by a correct product (take the expected result from GOAL.md or a reference, never a guess), and a defect you saw in the UI must show the same way when you reproduce it a second way (headless, or the same keys again from a fresh start; in a game a letter may be a command, such as u for undo, so type keys, never move notation): when the two disagree, record both in NOTES.md instead of filing it, and a test filter that matches no test yet, such as `go test -run X`, passes) followed by one `- [ ] [ux] re-check: ...` line that names only the fixed faults and the steps that showed them; then commit PLAN.md and NOTES.md and stop; leave this increment's own line unchanged, the loop marks it done. Claim nothing you did not run.%s", line, repo, tuiTestNote, extra) // an argument: its printf example holds a %s
		if fast {
			// qwenban runs F and G 2026-12-16: an added "every milestone counts as closed" line lost to this rule, and the
			// tester still filed nothing because the fast plan has no `- [x]` milestone; replace the rule itself
			p = strings.Replace(p, closedOnlyRule, fastFixRule, 1)
		}
		if recheck {
			// qwenban run H 2026-12-16: the re-check replayed the whole first play (5m42s) to confirm three small fixes
			p = strings.Replace(p, fullPlayBudget, recheckBudget, 1)
		}
		return p
	case "devops":
		if strings.Contains(strings.ToLower(line), "release prep") {
			// the docs fell behind the code until the release play found it; tagging stays after the merge (the loop)
			guide := tryItGuide
			if strings.Contains(line, tryItGuide) {
				guide = "Follow the guide requirements in the increment."
			}
			extra = " This is the release prep. Read GOAL.md. Update existing docs in place, keeping accurate sections. README: install and run first, then every user-facing feature GOAL.md names (commands, flags, keys, files). For both guides use the same recorded commands and real outputs from this goal's play and checks. Attribute those to their source. Run missing or stale examples yourself. Prove the documented install, build and startup once in one fresh clone. CHANGELOG.md: a section for the manifest's version listing what this goal changed for a user; if that version is not newer than the last release (`git tag -l 'v*' --sort=-v:refname | head -1`), move it to the next minor version in the manifest and the CHANGELOG. ARCHITECTURE.md (if present): match the code as it is now. TRY-IT.md: " + guide + " The DONE gate rejects a TRY-IT.md committed before GOAL.md (qwenchip-8 and qwenban 2026-12-15). REFERENCES.md: drop links that no longer answer. Docs and manifest only." + extra
		}
		return fmt.Sprintf("You are DevOps in a fresh context. Increment: %s. Read PLAN.md, TOOLS.md and the last 30 lines of NOTES.md in %s. Scope: pipeline, versioning and release plumbing only: .github/workflows/*.yml: a CI workflow (run ./verify.sh on `pull_request:` and on `push:` to the default branch only, `branches: [main]`: a bare `push:` next to `pull_request:` tests every update of the branch twice and doubles the CI bill; cache the build; CI holds only steps that pass on this tree today: run each step locally, and leave out a step for a feature a later, still open milestone delivers (the session that closes it adds the step) or CI goes red before that milestone starts, qwenban bench 2026-12-15) and a release workflow (on a pushed `v*` tag: build the release binaries, at least for linux x86_64, and publish them as a GitHub Release with that version's CHANGELOG.md section as the notes; the tag must match the version in the manifest); check every workflow file parses as YAML (and run actionlint if it is installed). README install and run instructions (download from Releases or build from source) (a fresh clone must build and run from them alone: prove it by following them in a temporary clone, `git clone . $(mktemp -d)`), the version in the manifest, CHANGELOG.md, and a suggested tag in NOTES.md. Never change source code, tests or verify.sh, never push, never create tags. Never run `openloop gate` or the whole set of acceptance checks: the loop runs them itself when DONE is claimed; run only this item's own check. Paste the real output of the fresh-clone build into NOTES.md, commit and stop; leave the increment's own line in PLAN.md unchanged, the loop marks it done.%s", line, repo, extra)
	}
	return ""
}

// roleGuard returns a reason when a role session touched something outside its remit.
func roleGuard(role string, files []string) string {
	for _, f := range files {
		switch {
		case f == "":
		case role == "ux" && f != "NOTES.md" && f != "PLAN.md":
			return "the UX tester may only write NOTES.md and PLAN.md, but changed " + f
		case role == "devops" && (f == "verify.sh" || srcRe.MatchString(f) || testRe.MatchString(f)):
			return "DevOps may not change source, tests or verify.sh, but changed " + f
		}
	}
	return ""
}

func uxMayWrite(f string) bool { return f == "NOTES.md" || f == "PLAN.md" }

// keepOnlyAllowed rebuilds the repo from head with only the files keep allows taken from the session's tree, committed
// without a push (the normal success path pushes after the reviewer), and returns the files it dropped. The session's own
// commits leave history, so nothing outside its remit can be pushed. A tester's report saved outside NOTES.md must not
// throw away the play-test itself (qwen8080: ux/reports/cpu-tests.md).
func keepOnlyAllowed(repo, head string, keep func(string) bool, msg string) []string {
	var dropped []string
	saved := map[string][]byte{}
	for _, f := range changedFiles(repo, head) {
		if f == "" {
			continue
		}
		if !keep(f) {
			dropped = append(dropped, f)
		} else if b, ok := readRegular(filepath.Join(repo, f)); ok { // never through a symlink a session planted
			saved[f] = b
		} else {
			dropped = append(dropped, f)
		}
	}
	if len(dropped) == 0 {
		return nil
	}
	gitReset(repo, head)
	for f, b := range saved {
		os.WriteFile(filepath.Join(repo, f), b, 0644)
		exec.Command("git", "-C", repo, "add", "--", f).Run()
	}
	if len(saved) > 0 {
		exec.Command("git", "-C", repo, "-c", "core.hooksPath=/dev/null", "commit", "-qm", msg).Run()
	}
	return dropped
}

// untick turns back to `- [ ]` every `- [x]` line in cur that was not done in base: only the loop marks items done.
// qwenchip-8 2026-12-12: the M12 tester wrote its own fixes (dropped, it may not edit source) and ticked them anyway, so
// the fixes never got an author session and M12 looped four times. Lines match on their first 60 characters after the
// box, so a done item the tester annotated stays done. Returns the new text and how many it undid.
func untick(base, cur string) (string, int) {
	key := func(l string) string {
		s := strings.TrimSpace(l)[5:]
		if len(s) > 60 {
			s = s[:60]
		}
		return s
	}
	var done []string               // ponytail: O(lines²), plans are a few hundred lines
	ticked := func(l string) bool { // "- [X]" counts as done too (markdown takes either case)
		s := strings.TrimSpace(l)
		return strings.HasPrefix(s, "- [x]") || strings.HasPrefix(s, "- [X]")
	}
	for _, l := range strings.Split(base, "\n") {
		if ticked(l) {
			done = append(done, key(l))
		}
	}
	wasDone := func(l string) bool {
		s := strings.TrimSpace(l)[5:]
		for _, d := range done {
			if strings.HasPrefix(s, d) {
				return true
			}
		}
		return false
	}
	lines, n := strings.Split(cur, "\n"), 0
	for i, l := range lines {
		if ticked(l) && !wasDone(l) {
			lines[i], n = strings.Replace(strings.Replace(l, "- [X]", "- [ ]", 1), "- [x]", "- [ ]", 1), n+1
		}
	}
	return strings.Join(lines, "\n"), n
}

// untickPlan applies untick to PLAN.md against head and commits the result.
func untickPlan(repo, head string) int {
	base, _ := exec.Command("git", "-C", repo, "show", head+":PLAN.md").Output()
	cur, err := os.ReadFile(filepath.Join(repo, "PLAN.md"))
	if err != nil {
		return 0
	}
	out, n := untick(string(base), string(cur))
	if n > 0 {
		os.WriteFile(filepath.Join(repo, "PLAN.md"), []byte(out), 0644)
		exec.Command("git", "-C", repo, "add", "--", "PLAN.md").Run()
		exec.Command("git", "-C", repo, "-c", "core.hooksPath=/dev/null", "commit", "-qm", "openloop: undo the tester's done marks (only the loop marks items done)").Run()
	}
	return n
}

// openCount is the number of unchecked items in the plan.
func openCount(planPath string) int {
	b, _ := os.ReadFile(planPath)
	n := 0
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "- [ ]") {
			n++
		}
	}
	return n
}

// fixesFirst moves the unchecked items below the item at idx that are not in base (what its tester filed) to just above it and drops
// the `[ux] re-check` among them: a play-test milestone re-runs itself after its fixes, so it stays the last milestone
// and is not ticked while its fixes are still open (qwen8080 2026-12-12: 13/13 milestones shown, a play's fixes still
// running). Returns the new plan and how many items moved.
func fixesFirst(base, plan string, idx int) (string, int) {
	old := map[string]bool{}
	for _, l := range strings.Split(base, "\n") {
		old[strings.TrimSpace(l)] = true
	}
	lines := strings.Split(plan, "\n")
	if idx < 0 || idx >= len(lines) {
		return plan, 0
	}
	cont := func(l string) bool {
		t := strings.TrimSpace(l)
		return t != "" && l != t && !strings.HasPrefix(t, "- [")
	}
	end := idx + 1
	for end < len(lines) && cont(lines[end]) {
		end++
	}
	var moved []string
	n, j := 0, end
	for j < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[j]), "- [ ]") && !old[strings.TrimSpace(lines[j])] {
		k := j + 1
		for k < len(lines) && cont(lines[k]) {
			k++
		}
		if !strings.Contains(strings.ToLower(lines[j]), "re-check") {
			moved = append(moved, lines[j:k]...)
			n++
		}
		j = k
	}
	if n == 0 {
		return plan, 0
	}
	out := append(append(append([]string{}, lines[:idx]...), moved...), lines[idx:end]...)
	return strings.Join(append(out, lines[j:]...), "\n"), n
}
