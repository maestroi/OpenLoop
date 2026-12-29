package app

import (
	"crypto/sha256"
	"fmt"
	"openloop/internal/logx"
	"openloop/internal/redact"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// Faults that are not this goal's. OpenEmergence's school stood still for 5.5 hours over villagers above hunger 90 beside
// a full store: a tester's own limit, in no goal, and the game before the goal had the fault far worse (2026-12-29).
// So before the first session on a filed `fix:` a short one looks for the fault in the version without this goal. Was it
// there and the goal does not ask for the repair, it goes to LATER.md and the goal goes on. A repair the goal does not
// ask for also goes there after laterMisses failed sessions.
const laterFile = "LATER.md"
const laterMisses = 2

const (
	faultBefore = "before" // the version without this goal has it too
	faultAsked  = "asked"  // GOAL.md or ACCEPTANCE.md asks for the repair
	faultNew    = "new"    // this goal brought it, or the session could not tell
)

var (
	ticketTagRe    = regexp.MustCompile(`\(T\d+\)`)
	faultVerdictRe = regexp.MustCompile(`(?m)^[\s*]*VERDICT:[\s*]*(before|asked|new)\b`)
	faultSeenRe    = regexp.MustCompile(`(?m)^[\s*]*SEEN:[\s*]*(.+)$`)
)

// filedFault: a fix somebody filed from what they saw. Not a user's ticket, not what QA found in the release docs, and
// nothing on a project's first goal, which has no earlier version.
func filedFault(repo, role, line string) bool {
	l := strings.ToLower(line)
	return role == "" && strings.HasPrefix(l, "fix:") && !strings.HasPrefix(l, "fix: what qa found") &&
		!ticketTagRe.MatchString(line) && len(goalDirs(repo)) > 0
}

// The verdicts by item, under .git: asked once per item, also across restarts.
func faultsPath(repo string) string { return filepath.Join(repo, ".git", "openloop-faults") }

func faultID(line string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(line)))[:16] }

func faultVerdict(repo, line string) string {
	b, _ := os.ReadFile(faultsPath(repo))
	for _, l := range strings.Split(string(b), "\n") {
		if id, v, ok := strings.Cut(l, " "); ok && id == faultID(line) {
			return v
		}
	}
	return ""
}

// beforeGoal is the newest commit of the default branch this branch holds: the product without this goal.
func beforeGoal(repo string) string {
	def := defaultBranch(repo)
	if def == "" {
		return ""
	}
	base := gitOut(repo, "merge-base", "HEAD", pushRemote()+"/"+def)
	if base == gitHead(repo) {
		return ""
	}
	return base
}

const faultPrompt = `You are in %[1]s. This repair is about to be built for the current goal: %[2]s

Find out ONE thing: is this fault the goal's business? Do not fix anything, do not edit or commit any file of the project.
1. Read GOAL.md and ACCEPTANCE.md. Only if they ask for this very behaviour, in words you can quote, the verdict is "asked". A limit or number that stands only in the item, PLAN.md, NOTES.md or a check is a tester's own.
2. Otherwise look for the same fault in the version from before this goal. It is checked out in %[3]s: build and run it there, with every output file in that folder too, and follow the steps that showed the fault. The item's check or its tests may not exist there: a check that fails because something is missing proves nothing, so copy only the part that watches the program, or watch it yourself. Did you see the fault itself there, at least as bad, the verdict is "before".
3. Everything else is "new": the fault is not there, it is clearly milder there, it is about something this goal added, or you could not find out.
Use at most about 15 tool calls. Then end your answer with exactly these two lines:
SEEN: <one plain sentence: what you ran on the old version and what it showed, with its numbers, or the words of the goal>
VERDICT: before|asked|new`

// worktreeGit runs `git worktree` without the repo's hooks and without the loop's secrets: a session can write
// .git/hooks/post-checkout, and `worktree add` would run it with everything the loop's own environment holds.
func worktreeGit(repo string, args ...string) error {
	c := exec.Command("git", append([]string{"-C", repo, "-c", "core.hooksPath=/dev/null", "worktree"}, args...)...)
	c.Env = childEnv(os.Environ())
	return c.Run()
}

// judgeFault is a var so tests can answer without a model. "" = the session did not end properly: asked again next time.
var judgeFault = func(repo, line string, log *logx.Logger) (verdict, seen string) {
	base := beforeGoal(repo)
	if base == "" {
		return faultNew, ""
	}
	os.MkdirAll("/tmp/opencode", 0755) // where sessions may read and write outside the project
	wt, err := os.MkdirTemp("/tmp/opencode", "before-goal-")
	if err != nil {
		return "", ""
	}
	defer os.RemoveAll(wt)
	if worktreeGit(repo, "add", "--detach", "-f", wt, base) != nil {
		return "", ""
	}
	defer worktreeGit(repo, "remove", "--force", wt)
	h := gitHead(repo)
	ok := runSession(repo, "fault", modelFor("fault", 0), fmt.Sprintf(faultPrompt, repo, line, wt), log)
	said := lastSessionText
	gitReset(repo, h) // it only looks: the tree was clean before it
	if !ok {
		return "", ""
	}
	return parseFault(said)
}

func parseFault(said string) (verdict, seen string) {
	verdict = faultNew
	if m := faultVerdictRe.FindAllStringSubmatch(said, -1); m != nil {
		verdict = m[len(m)-1][1]
	}
	if m := faultSeenRe.FindAllStringSubmatch(said, -1); m != nil {
		seen = strings.TrimSpace(m[len(m)-1][1])
	}
	return verdict, seen
}

// olderFault asks once whose fault a filed fix is, and sets it aside when the version before the goal had it: true =
// the item is off the plan.
func olderFault(repo, planPath, role, line string, log *logx.Logger) bool {
	if !filedFault(repo, role, line) || faultVerdict(repo, line) != "" {
		return false
	}
	v, seen := judgeFault(repo, line, log)
	if v == "" {
		return false
	}
	appendRegular(faultsPath(repo), []byte(faultID(line)+" "+v+"\n"))
	log.Log("fault check: %s (%s): %s", v, firstLines(seen, 1), firstLines(line, 1))
	return v == faultBefore && setAside(repo, planPath, line, "the version before this goal has it too: "+seen, log)
}

// setAside moves an open item from PLAN.md to LATER.md and tells the lead.
func setAside(repo, planPath, line, why string, log *logx.Logger) bool {
	i := itemIndex(planPath, line)
	if i < 0 {
		return false
	}
	b, _ := os.ReadFile(planPath)
	lines := strings.Split(string(b), "\n")
	end := i + 1
	for end < len(lines) { // its wrapped lines, as blockAt reads them
		t := strings.TrimSpace(lines[end])
		if t == "" || lines[end] == t || strings.HasPrefix(t, "- [") {
			break
		}
		end++
	}
	// a model wrote both and the file is pushed: no secret in it
	item, why := redact.RedactBare(blockAt(lines, i)), redact.RedactBare(strings.Join(strings.Fields(why), " "))
	path := filepath.Join(repo, laterFile)
	entry := item + "\n  Set aside: " + why + "\n"
	if _, err := os.Lstat(path); err != nil {
		entry = "# Later\n\nFaults found while building a goal that are not that goal's: set aside so that the goal goes on. Each can become a small job of its own.\n\n" + entry
	}
	if !appendRegular(path, []byte(entry)) {
		return false
	}
	if os.WriteFile(planPath, []byte(strings.Join(append(lines[:i:i], lines[end:]...), "\n")), 0644) != nil {
		return false
	}
	log.Log("set aside for later: %s", firstLines(line, 1))
	appendNote(repo, fmt.Sprintf("- [later] %q is in LATER.md, off this goal's plan (%s). Lead: do not plan it again. Take it out of DIRECTION.md and out of any open [ux] re-check, and drop a re-check that has nothing else left to judge. If a CHECKS.md check demands this repair, let it ask only what GOAL.md asks.", redact.RedactBare(firstLines(line, 1)), why))
	return true
}

// laterNote tells the sessions that file, plan or judge work what is off this goal's plan.
func laterNote(repo string) string {
	if !fileExists(filepath.Join(repo, laterFile)) {
		return ""
	}
	return "\n\nLATER.md lists faults that were set aside: they are not this goal's work. Read it before you file, plan or reject anything: never file, plan or reject for a fault it lists, also not in other words or in pieces, unless GOAL.md itself asks for that repair."
}
