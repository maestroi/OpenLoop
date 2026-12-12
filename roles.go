package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// Role-tagged plan items: `- [ ] [ux] ...` and `- [ ] [devops] ...` run a different prompt in a fresh context.
// Everything after the session (verify, reviewer, QA) is the same as for any increment; roleGuard limits what they may touch.
var roleRe = regexp.MustCompile(`(?i)^\s*(?:\S+\s+)?\[(ux|devops)\]`)

func roleOf(line string) string {
	if m := roleRe.FindStringSubmatch(line); m != nil {
		return strings.ToLower(m[1])
	}
	return ""
}

func rolePrompt(role, repo, line, extra string) string {
	switch role {
	case "ux":
		return fmt.Sprintf("You are a user-experience tester in a fresh context: a person who has just got this program and wants to use it. Increment: %s (project in %s). Play first, blind: before you have played, read only what a user has, namely GOAL.md, README, `--help` and what the program shows on screen, plus your general knowledge of the program and its platform (how this game is normally played, the platform's standard controls). Do NOT read NOTES.md, PLAN.md, DIRECTION.md, source, tests, scripts or disassembly before you have played: they hold the author's assumptions, and a tester who believes them cannot find what the author got wrong. Run the real frontend, not headless flags, and really use it toward the goal for a while (for a game: play it, for example move the paddle under the ball, hit bricks and watch the score) with the keys a person would try; record which keys you tried and what happened."+tuiTestNote+" Only after playing, read PLAN.md, ACCEPTANCE.md and the last 30 lines of NOTES.md, and where the author's notes disagree with what you saw as a player, the player is right. Capture evidence at every step (screenshots or output saved under \"$(git rev-parse --git-dir)/openloop-evidence/\"; measure by script: colour count, how many pixels or bytes changed between steps; never judge from a single frame). Compare what you saw with the milestones in ACCEPTANCE.md. Then judge it as a person who has just installed this program and wants to use it, not as a test runner: run it with no arguments and with --help first, the way they would. Ask what such a person expects from this kind of product (for an emulator played over SSH: running it with no arguments opens the terminal UI with a picker of the ROMs in roms/, the keys are shown on screen, it can be paused and quit cleanly, a bad file gives a clear message; for a network service: start it the way the README says, send it real requests with curl, kill and restart it and see what survived, and read its errors as an operator would); headless flags such as frame counts and screenshots are for tests, never the main way to use it. Press the keys a person would press: the ones the screen, --help or README name, and the usual ones for this kind of program (arrows, WASD, space, Enter). For a program driven from the keyboard, docs that name internal codes instead of keyboard keys (\"hex key 7\") are a defect: an emulator maps its keypad to the platform's standard keyboard layout (look it up in the references), and the help names the keyboard keys. Rank what a person would miss or trip over, worst first. Do NOT edit source, tests or scripts. Append a `- [ux]` block (max 8 lines) to NOTES.md: each step, the real command and its real output, a verdict per relevant milestone (met / not met / cannot tell), and the ranked experience gaps. Fix items are only for milestones already closed (marked `- [x]` in PLAN.md or PLAN-archive.md): a gap that an unchecked milestone further down will cover (a missing game, menu, help or key map that a later item promises) goes into your NOTES.md block as `later: <milestone>`, never into a fix item, because pulling later work forward stalls the milestones the product needs first. If anything a user would notice is wrong or missing in what the closed milestones promise (the top experience gaps count), insert directly below this increment in PLAN.md at most 3 new `- [ ] fix: ...` increments (each one focused change ending in `(check: cmd)`: one shell command, run the way a user would use the program, that exits 0 exactly when it is fixed, with nothing else inside the parentheses; `! cmd` for a run that must fail) followed by one `- [ ] [ux] re-check: ...` line; then commit PLAN.md and NOTES.md and stop; leave this increment's own line unchanged, the loop marks it done. Claim nothing you did not run.%s", line, repo, extra)
	case "devops":
		return fmt.Sprintf("You are DevOps in a fresh context. Increment: %s. Read PLAN.md, TOOLS.md and the last 30 lines of NOTES.md in %s. Scope: pipeline, versioning and release plumbing only: .github/workflows/*.yml: a CI workflow (run ./verify.sh on push and pull request, cache the build) and a release workflow (on a pushed `v*` tag: build the release binaries, at least for linux x86_64, and publish them as a GitHub Release with that version's CHANGELOG.md section as the notes; the tag must match the version in the manifest); check every workflow file parses as YAML (and run actionlint if it is installed). README install and run instructions (download from Releases or build from source) (a fresh clone must build and run from them alone: prove it by following them in a temporary clone, `git clone . $(mktemp -d)`), the version in the manifest, CHANGELOG.md, and a suggested tag in NOTES.md. Never change source code, tests or verify.sh, never push, never create tags. Paste the real output of the fresh-clone build into NOTES.md, commit and stop; leave the increment's own line in PLAN.md unchanged, the loop marks it done.%s", line, repo, extra)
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
func keepOnlyAllowed(repo, head string, keep func(string) bool) []string {
	var dropped []string
	saved := map[string][]byte{}
	for _, f := range changedFiles(repo, head) {
		if f == "" {
			continue
		}
		if !keep(f) {
			dropped = append(dropped, f)
		} else if b, err := os.ReadFile(filepath.Join(repo, f)); err == nil {
			saved[f] = b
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
		exec.Command("git", "-C", repo, "-c", "core.hooksPath=/dev/null", "commit", "-qm", "openloop: tester notes (writes outside NOTES.md/PLAN.md dropped)").Run()
	}
	return dropped
}
