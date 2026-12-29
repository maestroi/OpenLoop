package app

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

const keepPatches = 3

// A plan item is a milestone a user can see, worked on across sessions until its check passes
// (docs/superpowers/specs/2026-12-11-milestone-sessions-design.md).

// milestoneCheck is the command in the item's last `(check: ...)`, or "" for a fix item or a legacy plan line. The scan
// knows shell quotes: OpenGB's repair item named the check "plan M5b ... `Passed` (check: ./che" in its command, the last
// "(check:" of the line; the loop ran the rest of the line from there and could never close the item (2026-12-23).
func milestoneCheck(line string) string {
	const open = "(check:"
	cmd := ""
	for at := 0; ; {
		i := strings.Index(line[at:], open)
		if i < 0 {
			return cmd
		}
		at += i + len(open)
		body, n := checkBody(line[at:], true)
		if n < 0 { // quotes that do not pair up, such as an apostrophe in prose
			body, n = checkBody(line[at:], false)
		}
		if n >= 0 {
			cmd = body
			at += n
		}
	}
}

// checkBody reads s, the text after "(check:", to the parenthesis that closes it and returns the command and where that
// is; -1 when nothing closes it. A command in backticks ends at the backtick outside its quotes, and what follows it
// ("`cmd` prints OK") is prose.
func checkBody(s string, quotes bool) (string, int) {
	start := len(s) - len(strings.TrimLeft(s, " \t"))
	ticked := strings.HasPrefix(s[start:], "`")
	if ticked {
		start++
	}
	cmd, depth, quote := "", 1, byte(0)
	inCmd := true
	for j := start; j < len(s); j++ {
		c := s[j]
		if inCmd && quotes {
			if quote != 0 {
				if c == '\\' && quote == '"' {
					j++
				} else if c == quote {
					quote = 0
				}
				continue
			}
			if c == '\\' {
				j++
				continue
			}
			if c == '\'' || c == '"' {
				quote = c
				continue
			}
		}
		switch {
		case c == '`' && ticked && inCmd:
			cmd, inCmd, depth = s[start:j], false, 1
		case c == '(':
			depth++
		case c == ')':
			if depth--; depth == 0 {
				if ticked && inCmd {
					depth = 1 // a shell `case x)` inside the backticks closes nothing
					continue
				}
				if !ticked {
					cmd = strings.Trim(strings.TrimSpace(s[start:j]), "`")
				}
				return strings.TrimSpace(cmd), j + 1
			}
		}
	}
	return "", -1
}

// checkSyntax is what sh says about a command it cannot even parse, "" when it can.
func checkSyntax(cmd string) string {
	if out, err := exec.Command("sh", "-n", "-c", cmd).CombinedOutput(); err != nil {
		return strings.TrimSpace(string(out))
	}
	return ""
}

// unreadableCheck says why the loop cannot run an item's check at all, "" when it can or the item has none.
func unreadableCheck(role, item, check string) string {
	if role == "ux" || !strings.Contains(item, "(check:") {
		return ""
	}
	if check == "" {
		return "no command can be read from its (check: ...)"
	}
	if e := checkSyntax(check); e != "" {
		return "the loop reads `" + tail(check, 300) + "`, and sh says: " + e
	}
	return ""
}

// keepGreen keeps the newest green state a session left: a dirty tree is committed as a wip commit first, then HEAD and up
// to maxBack commits before it are tried (never past headBefore) and the repo is reset to the first one verify.sh passes.
// Nothing green: back to headBefore. Returns the kept commit.
func keepGreen(repo, headBefore, line string, maxBack int) string {
	out, _ := exec.Command("git", "-C", repo, "rev-list", "--max-count="+strconv.Itoa(maxBack+1), headBefore+"..HEAD").Output()
	if gitDirty(repo) {
		if len(strings.Fields(string(out))) > 0 { // it committed its green steps: the uncommitted tail is half-done work (or junk)
			gitReset(repo, "HEAD")
		} else { // it committed nothing: keep the tree if it is green, so a session that forgot to commit loses nothing
			first, _, _ := strings.Cut(strings.TrimSpace(line), "\n")
			gitCommit(repo, "openloop: wip "+first)
			out, _ = exec.Command("git", "-C", repo, "rev-list", "--max-count=1", headBefore+"..HEAD").Output()
		}
	}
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

// untrackClaim keeps MILESTONE-MET out of git: it is a session's note to the loop, which runs the check itself. Projects
// committed it, made it a permanent record in LESSONS.md, and the reviewer then threw away two sessions' green work for
// overwriting it (OpenEmergence 2026-12-22). Returns whether it had to be untracked.
func untrackClaim(repo string) bool {
	excludeLocal(repo, "/MILESTONE-MET")
	tracked := gitOut(repo, "ls-files", "--", "MILESTONE-MET") != ""
	if tracked {
		gitRun(repo, "rm", "-q", "-f", "--cached", "--", "MILESTONE-MET")
	}
	os.Remove(filepath.Join(repo, "MILESTONE-MET")) // a stale claim must not speak for the next session
	if tracked {
		gitCommit(repo, "openloop: MILESTONE-MET is a session's note to the loop, not a project file")
	}
	return tracked
}

// claimNote tells the judges the same, whatever a project's own lessons say about the file.
const claimNote = " MILESTONE-MET is a throwaway note from a session to the loop, which deletes it: a missing, overwritten or removed MILESTONE-MET is never a reason to reject, whatever LESSONS.md or PLAN.md says about keeping it."

// milestoneRule sizes plan items everywhere a prompt plans work (bootstrap, refine, split, lead).
// Its first sentence: a plan told a builder to edit verify.sh, and the loop threw the session away (OpenEmergence 2026-12-29).
var milestoneRule = "No item may need a change to verify.sh, GOAL.md or DIRECTION.md: the loop throws away a session that makes one, so plan another way or leave it out. Each `- [ ]` item is one milestone a user can see or run (from ACCEPTANCE.md, e.g. `M5 Br8kout plays in the TUI (check: <command>)`), naming in `(check: ...)` the one shell command that proves it: it exits 0 exactly when the milestone is met, and nothing else goes inside the parentheses (put what must be seen into the command: `cmd | grep -q usage`, `! cmd` for a run that must fail, or a checks/ script); a session works on it until that check passes and it may take several sessions, so never slice a milestone into internal steps that nobody can see. Milestones are a ladder: each one adds one thing a person can see or run on top of the one before, in the order it can be built, about an hour of work; a milestone that needs a whole subsystem working at once (a full instruction set, an assembler, a protocol) is too big and is reached through smaller visible rungs, simplest ground truth first (for an emulator: the test programs that need the fewest instructions, then the instruction tests, then the real programs). Small `- [ ] fix: ...` items are only for one failing or weak check after a milestone closed." + noMergeRule + noRerunRule

// noRerunRule: the DONE gate re-runs every check, earlier goals' included, with hours to spare; an item check that re-runs
// them too must fit that work into the loop's item check limit (OPENLOOP_CHECK_TIMEOUT, 10m by default) (qwen8080 M7 2026-12-20: sp07 re-ran 34 earlier gates,
// each with its own release build, and five hours of sessions went into making that fit).
var noRerunRule = fmt.Sprintf(" An item's check tests only what that item adds: it never re-runs other items' or earlier goals' checks, because the loop's DONE gate re-runs every one of them at the end with hours to spare, while an item's check must finish inside the loop's %s item check limit. When an unchecked item's check re-runs other checks, rewrite it to test only what the item adds (plan a fix item to drop the re-runs from its script if needed) and record the ruling.", checkTimeout)

// noMergeRule: a merged PR, a pushed tag and a published release exist only after a person merges, which waits for the
// goal to be met, so a check that needs one never passes (qwen8080 2026-12-16: 7h on an M7 whose red clause was the tag;
// bench run A stalled the same way).
const noMergeRule = " No check may need a person's action: a merged PR, a pushed tag or a published release exists only after a person merges, which waits for this goal to be met, so such a check never passes. Prove a release locally instead (the release workflow exists and parses, a local build with the manifest's version prints it); when an existing item, check or ACCEPTANCE.md milestone asks for a tag, release or merge, rewrite it to that local proof (retire the old check in CHECKS.md if needed) and record the ruling."

// milestoneSessionNote is appended to the increment prompt.
const milestoneSessionNote = "\n\nWork toward this item until its check passes; do as much as you can in this session. After every step that leaves ./verify.sh green, commit it. When the check passes, write a file MILESTONE-MET with the command and its real output (2-6 lines; a throwaway note the loop reads and deletes: never commit it or keep records in it, whatever LESSONS.md or PLAN.md says; lasting evidence goes in NOTES.md); the loop runs the check itself before it believes you. If you run low on room, stop at a green commit and say in 3-5 lines what is done and what is next. If GOAL.md asks CI to check something this item delivers and .github/workflows does not run it yet, add that CI step in this item."

// checkLimitNote (with checkTimeout) follows milestoneSessionNote: a session saw a 27-minute check pass and never learned
// that the loop kills it at 10 minutes.
// unreachableRule: what the lead may rule away. OpenEmergence's lead (2026-12-21) retired "nobody starved, 3 houses, 25
// people" and then births as "no product satisfying GOAL can pass": the proof was ten failed runs of its own build and a
// food sum that left out fishing, which GOAL.md allows without a cap. It lowered ACCEPTANCE.md to what the build reached.
const unreachableRule = "\n\nWhat you may rule away from GOAL.md: only a clause that contradicts itself or another clause, or one no build could meet. Our build not reaching it is work, never a ruling. These prove nothing about what is reachable: runs, measurements or failed attempts of this project's own build, however many; a limit in our own code that GOAL.md does not set; and sessions that repeat an earlier note. The proof that no build could meet a clause is a derivation from GOAL.md's own numbers (or the target's ROM, spec or reference) that quotes each line it uses and counts every way GOAL.md allows; if it leaves one out, it fails. Never lower ACCEPTANCE.md, an item or a check to the number our build reaches. When a clause stays unmet after several attempts, keep its item unchecked with the strict check, put a different approach in it (name the ones that failed), and order other milestones that do not need it first. " +
	"This holds for earlier rulings too, whatever is said about keeping them: test each ruling that dropped or lowered a GOAL.md clause against this rule, and when it fails, delete the ruling, put GOAL.md's wording back in ACCEPTANCE.md and add an unchecked item for the clause with a check that demands GOAL.md's own numbers; DONE waits for it."

// sweepRule: ten OpenEmergence sessions (2026-12-22) each tried one or two numbers by hand, 10 to 35 minutes apiece, on a
// simulation that runs in seconds.
const sweepRule = "\n\nMeasured targets: when earlier sessions missed a number the product must reach (a score, a rate, a survival count) and one run needs no model and takes seconds, do not try values one at a time. Put the free numbers of the behaviour (thresholds, shares, orders, distances, now often buried in code) in one struct or file whose defaults keep today's behaviour, and sweep them: many settings in parallel, on at most half the cores (`nice -n 19 xargs -P $(( ($(nproc)+1)/2 ))`; other loops share this machine), in batches that finish within a few minutes, with the sweep script under tools/. Choose by the target, then confirm the winner on inputs or seeds the sweep did not use, so it is no lucky fit, and write the best few and their numbers in NOTES.md. Numbers GOAL.md or its references fix are not free: never change them in the product; you may vary them in a scratch copy only to report in NOTES.md which one holds the target back. When no setting comes close, the product lacks a behaviour, not a value: build that and sweep again. A sweep measures this build, so it never proves a target unreachable."

// causeRule: some sixteen OpenEmergence sessions (2026-12-22) worked on a shortage that totals suggested; with the
// shortage removed the run failed just the same.
const causeRule = "\n\nSuspected causes: before you build on a cause (yours, or one NOTES.md, HINTS.md or the wiki records), test it by removing it completely: in a scratch copy make it impossible (give far more than enough of what seems short, skip the step that seems slow, feed the exact value that seems wrong) and run the failing check. If it still fails about as badly, that is not the main cause, however well the totals fit: say so in NOTES.md, correct the old note, and follow one concrete failing case step by step to see what really happens to it. If the failure goes away, you have the cause and know how much a fix can gain. Work that adds more of something helps only when this test says it is short."

// sweepDiagnosis is for the investigators, whose code changes are dropped: only what the sweep showed survives.
const sweepDiagnosis = sweepRule + causeRule + "\n\nYou are investigating, so run the sweep and the cause test as experiments in this checkout or a copy under /tmp and record what outlives them: the cause you removed and what happened, the free numbers with file:line, the ranges tried, the best settings with their results, and the exact edit that applies them.\n\n"

// leadCheckLimitNote tells the lead, who writes the items' checks, the limit the loop runs them with: only builders were
// told, so after qwen8080's limit rose to 30m (2026-12-21) the lead still wrote `[ $SECONDS -lt 600 ]` into sp07's
// regression item, and QA reopened it at 641s with every gate passing.
const leadCheckLimitNote = "\n\nThe loop runs each item's check with a %s limit and kills it past that. Write no tighter time bound into a check unless GOAL.md asks for that speed: a timed assertion fails under load while every gate passes."

const checkLimitNote = " The loop runs the item's check with a %s limit (the DONE gate excepted): a check that runs longer fails however it would end, so if it is slower than that, make it faster without making it weaker instead of waiting for it. Dropping a part that only re-runs other items' or earlier goals' checks does not make it weaker: the DONE gate re-runs all of those."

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
	case check != "" && claim != "" && checkErr == nil: // the loop ran the check and it passed (also an item already met, no change needed)
		return closeItem
	case kept == headBefore:
		return failItem
	case check == "":
		return closeItem
	}
	return continueItem
}

// maxContinues: sessions after the first (continues and QA reopens) one milestone may take before it counts as a failure
// and goes to the ladder (stronger rung, split, block): two sessions, then split. At 8, qwenchip-8's M10 (a whole game:
// title, walking, firing, doors) could take 8 sessions of ~an hour each, every one ending in a context abort.
const maxContinues = 1

// maxRejects: guard/QA reopens of a passing item before the next close counts as a failure (the ladder then escalates).
const maxRejects = 2

func capReject(o outcome, rejects int) bool { return o == closeItem && rejects >= maxRejects }

// The reject counts are kept per goal in .git: a restart (every deploy) zeroed them, so an item that QA rejected
// before each restart never reached maxRejects. Counts of another goal are dropped.
func countsPath(repo string) string { return gitSub(repo, "openloop-items.json") }

// itemCounts: per-item attempts, continues and guard/QA reopens of the current goal, by itemKey.
type itemCounts struct{ Attempts, Continues, Rejects map[string]int }

// loadCounts reads the current goal's counts; another goal's are dropped, so a new goal reusing an id starts fresh.
func loadCounts(repo string) itemCounts {
	var all map[string]itemCounts
	b, _ := os.ReadFile(countsPath(repo))
	json.Unmarshal(b, &all)
	c := all[currentGoal(repo)]
	for _, m := range []*map[string]int{&c.Attempts, &c.Continues, &c.Rejects} {
		if *m == nil {
			*m = map[string]int{}
		}
	}
	return c
}

func saveCounts(repo string, c itemCounts) {
	for _, m := range []map[string]int{c.Attempts, c.Continues, c.Rejects} {
		for k, v := range m {
			if v == 0 {
				delete(m, k)
			}
		}
	}
	b, _ := json.Marshal(map[string]itemCounts{currentGoal(repo): c})
	tmp := countsPath(repo) + ".tmp"
	if os.WriteFile(tmp, b, 0644) == nil {
		os.Rename(tmp, countsPath(repo))
	}
}

// itemIDRe: a plan item's id (M3a-2c-r2d, 2.12c-iii, P3, 9a) at the start of its line, before a space, '.' or ':'.
var itemIDRe = regexp.MustCompile(`^((?:\d+(?:\.\d+)*[a-z]?|[MP]\d+[a-z]?)(?:-[A-Za-z0-9]+)*)(?:[.:]?\s|[.:]?$)`)

// itemKey names an item for its counters: its id, so the lead rewording "M3 x" as "M3 y" keeps the count; an item
// without an id falls back to its wording. ponytail: two open items sharing an id share counts (they split sooner).
func itemKey(line string) string {
	if m := itemIDRe.FindStringSubmatch(line); m != nil {
		return m[1]
	}
	return line
}

func currentGoal(repo string) string {
	return goalSlug(firstGoalLine(filepath.Join(repo, findGoal(repo))))
}

func capContinue(o outcome, continues int) outcome {
	if o == continueItem && continues >= maxContinues {
		return failItem
	}
	return o
}

// itemIndex is the PLAN.md line index of the unchecked item, or -1 if that exact line is gone (rewritten, or marked).
func itemIndex(planPath, line string) int {
	data, _ := os.ReadFile(planPath)
	for i, l := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(l) == "- [ ] "+line {
			return i
		}
	}
	return -1
}

// insertAbove puts item on the line above the unchecked item line; false if line is not in the plan.
func insertAbove(planPath, line, item string) bool {
	i := itemIndex(planPath, line)
	if i < 0 {
		return false
	}
	data, _ := os.ReadFile(planPath)
	lines := strings.Split(string(data), "\n")
	lines = append(lines[:i], append([]string{item}, lines[i:]...)...)
	return os.WriteFile(planPath, []byte(strings.Join(lines, "\n")), 0644) == nil
}

// The commit a milestone started from, kept under .git so QA sees the whole milestone diff across loop restarts.
func milestonePath(repo string) string { return repo + "/.git/openloop-milestone" }

func readMilestones(repo string) map[string]string {
	m := map[string]string{}
	data, _ := os.ReadFile(milestonePath(repo))
	for _, l := range strings.Split(string(data), "\n") {
		if h, item, ok := strings.Cut(l, "\t"); ok {
			m[item] = h
		}
	}
	return m
}

func writeMilestones(repo string, m map[string]string) {
	var b strings.Builder
	for item, h := range m {
		fmt.Fprintf(&b, "%s\t%s\n", h, item)
	}
	os.WriteFile(milestonePath(repo), []byte(b.String()), 0644)
}

func milestoneBase(repo, line, fallback string) string {
	if h := readMilestones(repo)[line]; h != "" {
		return h
	}
	return fallback
}

func setMilestoneBase(repo, line, head string) {
	m := readMilestones(repo)
	m[line] = head
	writeMilestones(repo, m)
}

func clearMilestoneBase(repo, line string) {
	m := readMilestones(repo)
	delete(m, line)
	writeMilestones(repo, m)
}

// qaFeatureRule: QA at a milestone close exercises every user-facing feature itself, in its real frontend.
// tuiTestNote: a terminal UI is judged on the screen a terminal renders, not on raw pty bytes (those looked fine while
// the real TUI drew over the old shell text, misplaced rows and left garbage after exit).
var tuiTestNote = " To test a terminal UI, drive it with `" + selfExe() + " play` (run it with --help once): it starts the program in a real terminal (tmux) whose screen is already full of old text, as after a login, and runs a script from stdin, waiting for what must appear instead of sleeping, e.g. `printf '%s\\n' 'wait A>' 'type \"DIR\\n\"' 'wait A>DIR' 'screen /tmp/opencode/s1.txt' 'key C-c' 'ended' | " + selfExe() + " play --size 100x40 -- ./target/release/app boot disk.img`; it exits 0 when every step passes and prints the failing step and the screen otherwise. Use it instead of hand-written tmux send-keys/sleep/capture-pane, also inside checks (a short script in checks/ that feeds it a heredoc). The program must own the whole screen (the old text gone), with the full picture in the right place: compare the saved screen with the headless screenshot of the same frame, row by row (every row must start in the same column; a staircase or rows drifting right means raw mode without carriage returns); press the documented keys (`key`) and look again; `type` enters text one key at a time like a person, so a program that works only when a whole line arrives at once fails it; end with the exit key and `ended`, which checks the exit code and that the shell still answers afterwards. Judge the rendered screen, never raw pty output. A still screen cannot show flicker, and tmux shows only settled text: for flicker, kitty, terminal graphics or anything a picture shows, run the same script with `--terminal kitty` (a real kitty window on a private display: the program sees the real kitty and its real answers to probes, never a fake pty that answers the way you believe kitty does) and add `watch 5s /tmp/opencode/flicker.png` while the program runs: it samples screenshots and fails when pictures go blank or half drawn; `screen FILE` there also saves a real screenshot (FILE's name with .png) to judge the picture."

var qaFeatureRule = " (5) List every user-facing feature GOAL.md and ACCEPTANCE.md name that this milestone delivers or touches (a terminal UI, keys, a CLI flag, a file it writes) and exercise each one the way a user uses it, not only through headless or unit checks: run a terminal UI the way tuiTestNote says, judge what it draws (the right picture, not stripes, garbage or a blank screen; when .git/openloop-ref has a reference picture of that screen, compare with it part by part: a missing logo or sprite is a fail), and press the documented keys; run a CLI with its real flags; start a service and send it real requests. A feature with no check that runs it is not met: reject, naming the feature and the command that should prove it. If this milestone changed input handling or timing (key press/release/hold, frame rate, speed, timers, timeouts, retries), it touches every scenario the goal names: re-run each one (for a game: one short tap of a movement key moves a small step, holding keeps moving, and the pace matches the reference, not a blur or a slideshow; for a service: timeouts and retries still behave as specified); a change that helps one scenario and breaks another fails." + tuiTestNote

// planMilestoneRe: a plan item that is an ACCEPTANCE milestone (`M5 ...` or `[M5] ...`), as opposed to a small
// fix/re-verify/ux item.
var planMilestoneRe = regexp.MustCompile(`^\[?M\d`)

// editedFinishedItem: PLAN.md at head has a finished item whose line the session changed or dropped.
func editedFinishedItem(repo, head string) bool {
	old, err := exec.Command("git", "-C", repo, "show", head+":PLAN.md").Output()
	if err != nil {
		return false
	}
	now, _ := os.ReadFile(repo + "/PLAN.md")
	lines := strings.Split(string(now), "\n")
	for _, l := range strings.Split(string(old), "\n") {
		if strings.HasPrefix(l, "- [x] ") && !contains(lines, l) {
			return true
		}
	}
	return false
}

// restorePlan puts PLAN.md back to its state at head (a session may not edit its own item) and commits it.
func restorePlan(repo, head string) {
	exec.Command("git", "-C", repo, "checkout", head, "--", "PLAN.md").Run()
	exec.Command("git", "-C", repo, "-c", "core.hooksPath=/dev/null", "commit", "-qm", "openloop: restore PLAN.md (a session may not edit its own item)").Run()
}

// itemCheck is the plan item's check, except for a [ux] item: the tester's play is its check, and a check line there
// (qwenchip-8: "the tester's report in notes/UX.md") asks for files the tester may not write.
func itemCheck(role, item string) string {
	if role == "ux" {
		return ""
	}
	return milestoneCheck(item)
}

// saveAttempt writes everything the session changed since head (commits and the dirty tree, untracked files included) to
// .git/openloop-attempt-<time>.patch and returns its path, or "" if nothing changed. The tree is left as it was. A red
// ending resets all of it; the next attempt can apply the patch instead of redoing 50 minutes of work. Each attempt gets
// its own file and the newest keepPatches stay: qwen8080 M8 (2026-12-14) lost a 29-minute ZEXDOC attempt when the next
// item's save deleted the one shared patch.
func saveAttempt(repo, head string) string {
	if old, _ := filepath.Glob(repo + "/.git/openloop-attempt*.patch"); len(old) >= keepPatches {
		sort.Strings(old) // the time stamp sorts oldest first
		for _, f := range old[:len(old)-keepPatches+1] {
			os.Remove(f)
		}
	}
	p := repo + "/.git/openloop-attempt-" + time.Now().UTC().Format("20060102-150405.000000000") + ".patch"
	if gitHead(repo) == head && !gitDirty(repo) {
		return ""
	}
	exec.Command("git", "-C", repo, "add", "-A").Run()
	out, _ := exec.Command("git", "-C", repo, "diff", "--binary", "--cached", head).Output()
	exec.Command("git", "-C", repo, "reset", "-q").Run()
	if len(out) == 0 || os.WriteFile(p, out, 0644) != nil {
		return ""
	}
	return p
}

// blockedMilestones lists milestones with a blocked `- [!]` item in PLAN.md and no ticked plain `- [x] M<n>` item in
// PLAN.md or PLAN-archive.md: the DONE gate re-runs checks only, and a blocked milestone has none there (qwen8080's M3
// stayed [!] while the loop went on to release prep).
func blockedMilestones(repo string) []string {
	plan, _ := os.ReadFile(filepath.Join(repo, "PLAN.md"))
	arch, _ := os.ReadFile(filepath.Join(repo, "PLAN-archive.md"))
	closed := map[string]bool{}
	for _, m := range tickedMilestoneRe.FindAllStringSubmatch(string(plan)+"\n"+string(arch), -1) {
		closed[m[1]] = true
	}
	var out []string
	for _, m := range blockedMilestoneRe.FindAllStringSubmatch(string(plan), -1) {
		if !closed[m[1]] && !slices.Contains(out, m[1]) {
			out = append(out, m[1])
		}
	}
	return out
}

var blockedMilestoneRe = regexp.MustCompile(`(?m)^\s*- \[!\]\s+\**\[?(M\d+)(?:[^\d]|$)`)
