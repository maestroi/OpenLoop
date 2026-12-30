package app

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"openloop/internal/logx"
	"openloop/internal/redact"
)

// The regression guard: before an item goes green, the loop re-runs what passed before the item and must still pass.
// qwen8080 2026-12-19: the (suite ed b0) fix went green while breaking ZEXALL (an earlier goal's check, run only at the
// DONE gate), and the CI fix that followed went green by reverting it, breaking the suite again: each session traded
// one outside truth for the other because neither gate looked at the other one.

// guardBudget caps the CHECKS.md part of the guard by the checks' recorded durations; a var so tests can change it.
// ponytail: fastest-first within a minute; all of qwen8080's 147 passing checks take ~27 min, so the long end-to-end ones
// (ZEXALL) are left to CI, whose red run queues a regression item that the suite guard then keeps from reverting a fix.
var guardBudget = time.Minute

// guardGit is a git command for the guard on a repository a session can write to. .git/config can name programs for git to
// run and places to fetch a missing object from, refs/replace can put another commit in base's place: those stay off, and what a diff does need (a clean filter) gets no secrets.
func guardGit(repo string, args ...string) *exec.Cmd {
	c := exec.Command("git", append([]string{"-C", repo, "-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null"}, args...)...)
	for _, kv := range childEnv(os.Environ()) {
		if !strings.HasPrefix(kv, "GIT_CONFIG_") { // childEnv drops the KEY ones, and git refuses a COUNT without them
			c.Env = append(c.Env, kv)
		}
	}
	c.Env = append(c.Env, "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=", "GIT_NO_REPLACE_OBJECTS=1")
	return c
}

func guardDiff(repo string, args ...string) *exec.Cmd {
	return guardGit(repo, append([]string{"diff", "--no-ext-diff", "--no-textconv"}, args...)...)
}

// codeChanged reports whether the work since base (commits and the working tree) touches anything but documentation.
func codeChanged(repo, base string) bool {
	out, err := guardDiff(repo, "--name-only", base).Output()
	if err != nil {
		return true // can't tell: guard it
	}
	for _, f := range strings.Fields(string(out)) {
		if !docPath(f) {
			return true
		}
	}
	return false
}

func docPath(f string) bool {
	switch strings.ToLower(filepath.Ext(f)) {
	case ".md", ".txt":
		return true
	}
	return strings.HasPrefix(f, "wiki/") || strings.HasPrefix(f, "docs/")
}

// runSuite runs the project's reference suite at the working tree and returns the tool's report lines (nil when it gave
// no result), the way suiteDigest runs it.
func runSuite(repo, cmd string) []string {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	bin, args := sessionCommand(scopeProps(), "sh", "-c", cmd)
	c := exec.CommandContext(ctx, bin, args...)
	c.Dir, c.Env = repo, childEnv(os.Environ())
	killGroup(c)
	out, _ := c.CombinedOutput()
	return suiteLines(string(out))
}

// guardChecks picks the CHECKS.md checks (every goal's) whose last run passed and whose command is unchanged since base,
// fastest first, until their recorded durations fill guardBudget. The light loop has a few rounds instead of many items, so
// it gets two minutes for each check that may run at a time: with four, all 207 of OpenEmergence's checks of up to 10 s. A
// repair there broke Escape in another panel; the 10 s check that sees it ran two hours later, at the end (2026-12-28).
func guardChecks(repo, base string) []check {
	budget := guardBudget
	if lightMode(repo) {
		jobs, _ := strconv.Atoi(os.Getenv("OPENLOOP_GATE_JOBS"))
		budget *= time.Duration(2 * max(1, jobs))
	}
	latest := latestRuns(readCheckRuns(repo, 5000))
	was, err := checksAt(repo, base)
	var cand []check
	for _, c := range readChecks(repo) {
		if r, ok := latest[c.Name]; ok && r.Pass && (err != nil || strings.Contains(was, c.Cmd)) {
			cand = append(cand, c)
		}
	}
	sort.SliceStable(cand, func(i, j int) bool { return latest[cand[i].Name].Secs < latest[cand[j].Name].Secs })
	var out []check
	spent := time.Duration(0)
	for _, c := range cand {
		d := time.Duration(latest[c.Name].Secs) * time.Second
		if spent+d > budget && len(out) > 0 {
			break
		}
		spent += d
		out = append(out, c)
	}
	return out
}

// touchedMax: a check that takes longer waits for the DONE gate. With 20 s, all that OpenEmergence's panel change touched
// took under two minutes, four at a time, with three of the four it had made outdated among them (2026-12-30).
const touchedMax = 20 * time.Second

// guardTouched picks, from every check that passed when last run, finished items' included, the short ones that speak of
// what the work changed, in two minutes for each that may run at a time. After a change of texts alone: only those that
// name a changed file.
func guardTouched(repo, base string) []check {
	jobs, _ := strconv.Atoi(os.Getenv("OPENLOOP_GATE_JOBS"))
	budget := guardBudget * time.Duration(2*max(1, jobs))
	latest := latestRuns(readCheckRuns(repo, 5000))
	was, unread := checksAt(repo, base)
	code, changed := codeChanged(repo, base), []string(nil)
	if out, err := guardDiff(repo, "--name-only", base).Output(); err == nil {
		changed = strings.Split(strings.TrimSpace(string(out)), "\n")
	}
	var cand []check
	for _, c := range acceptanceChecks(repo) {
		r, ok := latest[c.Name]
		if !ok || !r.Pass || time.Duration(r.Secs)*time.Second > touchedMax || unread == nil && !strings.Contains(was, c.Cmd) {
			continue
		}
		if text := checkText(repo, c.Cmd); code || slices.ContainsFunc(changed, func(f string) bool {
			return f != "" && !journalCheckRe.MatchString(f) && strings.Contains(text, filepath.Base(f))
		}) {
			cand = append(cand, c)
		}
	}
	var out []check
	for _, c := range touchedChecks(repo, base, cand) {
		if budget -= time.Duration(latest[c.Name].Secs) * time.Second; budget < 0 {
			break
		}
		out = append(out, c)
	}
	return out
}

var checkFilesRe = regexp.MustCompile(`^(CHECKS|PLAN|PLAN-archive|goals/[^/]+/PLAN)\.md$`)

// checksAt is the text of every file that holds checks, as of base; an error when one that is there cannot be read.
func checksAt(repo, base string) (string, error) {
	names, err := guardGit(repo, "ls-tree", "-r", "-z", "--name-only", base+"^{commit}").Output()
	if err != nil {
		return "", fmt.Errorf("git cannot read the commit %s: %w", base, err)
	}
	text := ""
	for _, f := range strings.Split(string(names), "\x00") {
		if checkFilesRe.MatchString(f) {
			b, err := guardGit(repo, "cat-file", "blob", base+":"+f).Output() // not `show`, which runs a textconv
			if err != nil {
				return "", fmt.Errorf("git cannot read %s as of %s: %w", f, base, err)
			}
			text += string(b) + "\n"
		}
	}
	return text, nil
}

var changedLineRe = regexp.MustCompile(`(?m)^@@ `)

var diffWordRe = regexp.MustCompile(`[\p{L}_][\p{L}\p{N}_]{2,}`)

// touchedChecks orders cs by how much each speaks of what the work since base took away or changed, best first; those
// that speak of none of it are left out. A word counts for less the more checks have it. An old check asks for what was
// there: on the panel change that made four of OpenEmergence's checks outdated (ddb6a1a) all four speak of it, a day
// before a DONE gate met them (2026-12-30).
func touchedChecks(repo, base string, cs []check) []check {
	paths := []string{base, "--", ".", ":!checks/", ":!wiki/", ":!goals/", ":!CHECKS.md", ":!PLAN*.md", ":!NOTES*.md", ":!LESSONS*.md",
		":!DIRECTION*.md", ":!CHANGELOG.md", ":!TICKETS.md", ":!DONE"}
	// --text: .gitattributes, which a session can write, must not hide a file's lines as binary
	diff, err := guardDiff(repo, append([]string{"-U0", "--no-color", "--text"}, paths...)...).Output()
	names, err2 := guardDiff(repo, append([]string{"--name-only"}, paths...)...).Output()
	if err != nil || err2 != nil || len(names) > 0 && !changedLineRe.Match(diff) {
		return cs // can't tell what changed: any of them
	}
	gone := map[string]int{}
	for _, l := range strings.Split(string(diff), "\n") {
		by := 0
		switch {
		case strings.HasPrefix(l, "---"), strings.HasPrefix(l, "+++"):
		case strings.HasPrefix(l, "-"):
			by = 1
		case strings.HasPrefix(l, "+"):
			by = -1
		}
		if by != 0 {
			for _, w := range diffWordRe.FindAllString(l[1:], -1) {
				gone[w] += by
			}
		}
	}
	has, in, size := make([]map[string]bool, len(cs)), map[string]int{}, make([]float64, len(cs))
	for i, c := range cs {
		has[i] = map[string]bool{}
		all := map[string]bool{}
		for _, w := range diffWordRe.FindAllString(checkText(repo, c.Cmd), -1) {
			all[w] = true
			if gone[w] > 0 && !has[i][w] {
				has[i][w] = true
				in[w]++
			}
		}
		size[i] = math.Sqrt(float64(len(all))) // a long script has some of any words
	}
	score := map[string]float64{}
	var out []check
	for i, c := range cs {
		for w := range has[i] {
			score[c.Cmd] += 1 / float64(in[w]) / size[i]
		}
		if score[c.Cmd] > 0 {
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return score[out[i].Cmd] > score[out[j].Cmd] })
	return out
}

// failedBefore: the check, itself unchanged since, failed at base already and with the same output. Its last recorded pass
// can be from an older commit: OpenEmergence's release check "no Unreleased section" had passed at the release, main got
// that section by hand, and the next goal, which asks for it, was blamed twice (2026-12-27). It runs in a clone, which
// lacks what git does not track; a failure for that reason reads differently, so it excuses nothing. Can't tell: false.
func failedBefore(repo, base string, c check, out string) bool {
	if was, err := checksAt(repo, base); base == "" || err != nil || !strings.Contains(was, c.Cmd) {
		return false
	}
	for _, r := range readCheckRuns(repo, 5000) {
		if r.Check == c.Name && r.Commit == base && r.Pass {
			return false
		}
	}
	for _, f := range strings.Fields(c.Cmd) { // a changed script is another check
		if f = strings.Trim(f, `"'();&|`); fileExists(filepath.Join(repo, f)) && guardDiff(repo, "--quiet", base, "--", f).Run() != nil {
			return false
		}
	}
	dir, err := os.MkdirTemp("", "openloop-before-")
	if err != nil {
		return false
	}
	defer os.RemoveAll(dir)
	if exec.Command("git", "clone", "-q", "--no-checkout", repo, dir).Run() != nil ||
		exec.Command("git", "-C", dir, "checkout", "-q", "--detach", base).Run() != nil {
		return false
	}
	ok, was := runCheckOut(dir, c.Cmd)
	now, then := sameWords(out, repo), sameWords(was, dir)
	return !ok && then != "" && then == now && !strings.Contains(then, "[openloop]") // the loop's own line: cut off, no verdict
}

// sameWords is a check's output without what differs between two runs of the same failure: times and folders. Counts stay.
func sameWords(out, dir string) string {
	out = strings.ReplaceAll(redact.Redact(out), dir, ".")
	return strings.TrimSpace(volatileRe.ReplaceAllString(tail(out, 1500), "~"))
}

var volatileRe = regexp.MustCompile(`/tmp/[^\s'":]+|\b[0-9]{4}-[0-9]{2}-[0-9]{2}[T ][0-9:.]+Z?|\b[0-9]+(\.[0-9]+)?(ms|s)\b`)

// closeGuard returns why the item may not close: a retirement written since itemBase that retires nothing, or something
// that passed before the session and fails now.
func closeGuard(repo, headBefore, itemBase string, log *logx.Logger) string {
	if why := badRetirements(repo, gitOut(repo, "show", itemBase+":CHECKS.md")); why != "" {
		log.Log("guard: a retirement in CHECKS.md retires nothing; the item stays open: %s", strings.Split(why, "\n")[1])
		return why
	}
	return guardRegressions(repo, headBefore, log)
}

// twinOf is the check that runs the command of the finished item old names.
func twinOf(old string, twins, known []check) check {
	for _, p := range twins {
		if len(retiredNames(old, []check{p})) == 0 {
			continue
		}
		for _, c := range known {
			if c.Cmd == p.Cmd {
				return c
			}
		}
	}
	return check{}
}

// badRetirements: a retirement counts only under the check's exact name, and a wrong one was ignored without a word.
// OpenGB's four repair items closed on 24 notes with names of their own ("M3a `cargo run ...`" for "plan M3a Wire the
// ..."), and the next DONE gate failed on the same checks, an hour in (2026-12-23).
// Those already in baseText are left out. A note for an item still open or blocked is right: it holds once that closes.
// OpenGB tidied the note of a blocked item and could not close two others for it, hours each (2026-12-24).
func badRetirements(repo, baseText string) string {
	text := readFirst(repo, "CHECKS.md")
	before := retireClaims(baseText)
	active, claimed := map[string]bool{}, map[string]bool{}
	all := checksWithout(repo, nil)
	known, twins := everyCheck(repo, nil), planChecks(repo) // twins: also the items whose command another check has
	known = append(known, itemChecks(repo, "- [ ]", "- [!]")...)
	claims := retireClaims(text)
	for old, c := range claims {
		for _, n := range retiredNames(old, all) {
			if n != c[0] {
				claimed[n] = true
			}
		}
	}
	for _, c := range allChecks(repo) {
		if !claimed[c.Name] {
			active[c.Name] = true
		}
	}
	var bad []string
	for _, raw := range strings.Split(text, "\n") { // one retireRe cannot read, such as "(superseded by `a` and the b leg)"
		l := bulletRe.ReplaceAllString(strings.TrimSpace(raw), "")
		if strings.HasPrefix(l, "**") && strings.Contains(l, " retired (superseded by") && !retireRe.MatchString(l) && !strings.Contains(baseText, strings.TrimSpace(raw)) {
			r := []rune(l)
			bad = append(bad, string(r[:min(160, len(r))])+"...: not in the form below")
		}
	}
	for old, c := range claims {
		if was, ok := before[old]; ok && was[0] == c[0] {
			continue
		}
		if len(retiredNames(old, known)) == 0 {
			if len(retiredNames(old, twins)) > 0 {
				if by := twinOf(old, twins, known); by.Name != c[0] && !claimed[by.Name] && !ownStep(by.Cmd) {
					bad = append(bad, fmt.Sprintf("`**%s**`: the check %q has its command now; retire that one", old, by.Name))
				}
				continue
			}
			near := ""
			for _, c := range known { // cut too short or too long
				if o := []rune(gateName(old)); len(o) >= 25 && strings.HasPrefix(c.Name, string(o[:25])) {
					near = fmt.Sprintf("; the exact name is `%s`", c.Name)
				}
			}
			bad = append(bad, fmt.Sprintf("`**%s**`: no check has this name or this whole command%s", old, near))
		} else if !active[c[0]] {
			bad = append(bad, fmt.Sprintf("`**%s**`: superseded by %q, which is not the name of one active CHECKS.md check", old, c[0]))
		}
	}
	if len(bad) == 0 {
		return ""
	}
	sort.Strings(bad)
	latest := latestRuns(readCheckRuns(repo, 5000))
	var names []string
	for _, c := range all {
		if r, ran := latest[c.Name]; ran && !r.Pass && !claimed[c.Name] {
			names = append(names, fmt.Sprintf("- `%s` runs `%s`", c.Name, firstLines(c.Cmd, 1)[:min(160, len(firstLines(c.Cmd, 1)))]))
		}
	}
	return "These retirements in CHECKS.md retire nothing, so the DONE gate still runs the old checks:\n- " + strings.Join(bad, "\n- ") +
		"\nThe checks that failed when last run and are not retired, by exact name:\n" + strings.Join(names, "\n") +
		"\nCorrect or remove each retirement listed first. The form is one line, `- **<old>** retired (superseded by <new>): <why>`: <old> is the check's exact name (cut-off end and `plan ` in front included), <new> the exact name of ONE active check, and nothing else stands between the brackets."
}

// guardRegressions returns why the item may not close ("" when nothing that passed before fails now): guardTouched, and
// when the work touches code also the reference suite (every file that passed in the loop's last run must still pass) and
// guardChecks. A failing check gets a second run, so a flaky one does not hold an item.
func guardRegressions(repo, base string, log *logx.Logger) string {
	if os.Getenv("OPENLOOP_GUARD") == "off" || base == "" {
		return ""
	}
	_, err := checksAt(repo, base) // unreadable, it would look as if there were no checks before
	if err == nil {
		err = guardDiff(repo, "--name-only", base).Run()
	}
	if err != nil {
		log.Log("guard: the item stays open: %v", err)
		return fmt.Sprintf("Before this item could close, the loop wanted to re-run what passed before it, but could not compare: %v.\nRepair the repository (is .git/config still valid?) without changing its history.", err)
	}
	code, cs := codeChanged(repo, base), guardTouched(repo, base)
	if !code && len(cs) == 0 {
		return ""
	}
	var broke []string
	if cmd := suiteCommand(repo); code && cmd != "" {
		oldHead, oldLines := bestSuite(repo)
		if len(oldLines) == 0 {
			oldHead, oldLines = cachedSuite(repo)
		}
		if len(oldLines) > 0 {
			defer liveWork(repo, "guard", "re-running the reference suite before the item closes (no model)")()
			now := runSuite(repo, cmd)
			if len(now) == 0 {
				broke = append(broke, "the reference suite (`"+cmd+"`) gives no result now (the build or the adapter fails)")
			} else {
				was := map[string]bool{}
				for _, f := range parseSuiteFails(oldLines) {
					was[f.name] = true
				}
				for _, f := range parseSuiteFails(now) {
					if !was[f.name] {
						broke = append(broke, fmt.Sprintf("reference suite file `%s`: passed at %s, now %d/%d pass, first failing: %s (see it with `%s`)",
							f.name, oldHead[:min(7, len(oldHead))], f.ok, f.total, f.first, suiteOpCommand(repo, f.name)))
					}
				}
			}
		}
	}
	head := gitHead(repo)
	if code {
		for _, c := range guardChecks(repo, base) {
			if !slices.ContainsFunc(cs, func(t check) bool { return t.Cmd == c.Cmd }) {
				cs = append(cs, c)
			}
		}
	}
	together := parallelPasses(repo, head, cs, nil)
	for _, c := range cs {
		if together[c.Name+"\x00"+c.Cmd] {
			continue
		}
		ok, out := recordCheck(repo, c.Name, c.Cmd, head)
		if !ok {
			ok, out = recordCheck(repo, c.Name, c.Cmd, head)
		}
		if !ok && passesOnceTagged(repo, c.Cmd) {
			ok = true // only the release tag OpenLoop places after the merge is missing, as the DONE gate allows (qwen8080's 0.5.0 bump failed m13's tag clause)
		}
		if !ok && failedBefore(repo, base, c, out) {
			log.Log("guard: %s fails on the code from before this work too, in the same way: not counted against it", c.Name)
			continue
		}
		if !ok {
			broke = append(broke, fmt.Sprintf("check %q (`%s`) passed before this item and fails now:\n%s", c.Name, c.Cmd, tail(out, 400)))
		}
	}
	if len(broke) == 0 {
		return ""
	}
	log.Log("guard: the item broke %d thing(s) that passed before it; it stays open", len(broke))
	return "Before this item could close, the loop re-ran what passed before it, and your change breaks it:\n- " + strings.Join(broke, "\n- ") +
		"\nFor each, first compare what it demands with GOAL.md and the goal changes in TICKETS.md. Unless they ask for the opposite, it still holds: find the change that satisfies it and this item's check together. Do not edit, skip or loosen it, and do not undo another item's fix to pass this one; a reference-suite file is outside ground truth, never a wrong golden." +
		"\nOnly a check that demands what they have since changed (an old text, default, count or limit) is outdated. Settle it now, in this item, not at the end of the goal: make it ask for what holds today and just as strictly, or add `- **<old>** retired (superseded by <new>): <why, quoting GOAL.md>` to CHECKS.md, with <old> the exact name above and <new> an active CHECKS.md check of what is asked now. Say which in NOTES.md, with the quote."
}
