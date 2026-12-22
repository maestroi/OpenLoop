package app

import (
	"fmt"
	"openloop/internal/logx"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The sweep turns the reference suite's failures into plan items the lead cannot wave off. qwen8080's lead saw the
// suite's 49 failing files, classified LDIR's correctly as a real-bug candidate, and still planned nothing: an old
// "exhausted, do not attack" ruling, "conformance is post-MVP" and the one-fix cap all outranked it (2026-12-19).

var suiteFailRe = regexp.MustCompile(`^FAIL (.+?)\s+(\d+)/(\d+)\s+first: (.*)$`)

type suiteFail struct {
	name      string
	ok, total int
	first     string
}

func parseSuiteFails(lines []string) []suiteFail {
	var fs []suiteFail
	for _, l := range lines {
		if m := suiteFailRe.FindStringSubmatch(l); m != nil {
			ok, _ := strconv.Atoi(m[2])
			total, _ := strconv.Atoi(m[3])
			fs = append(fs, suiteFail{m[1], ok, total, m[4]})
		}
	}
	return fs
}

// suiteOpCommand runs only the given opcode files: the whole-suite command with --all replaced by --op flags.
func suiteOpCommand(repo string, ops ...string) string {
	cmd := suiteCommand(repo)
	if cmd == "" {
		return ""
	}
	var b strings.Builder
	for _, o := range ops {
		fmt.Fprintf(&b, " --op %q", o)
	}
	return strings.Replace(cmd, " --all -- ", b.String()+" -- ", 1)
}

// cachedSuite: the head and report lines of the last whole-suite run.
// bestSuite is the loop's run with the fewest failing files so far (latest of equals): the guard's baseline, which a
// later worse run never lowers (qwen8080: the run after a revert would have made the revert look clean).
func bestSuite(repo string) (string, []string) {
	b, _ := os.ReadFile(suiteBestPath(repo))
	first, rest, _ := strings.Cut(string(b), "\n")
	return strings.TrimPrefix(first, "head "), suiteLines(rest)
}

func suiteBestPath(repo string) string { return filepath.Join(repo, ".git", "openloop-suite-best.txt") }

func cachedSuite(repo string) (string, []string) {
	b, _ := os.ReadFile(suitePath(repo))
	first, rest, _ := strings.Cut(string(b), "\n")
	return strings.TrimPrefix(first, "head "), suiteLines(rest)
}

const suiteTag = "(suite "

// suiteSweep inserts one `fix: (suite NAME)` item at the top of the open work for the worst failing file, unless one is
// open already; a file whose item got blocked is skipped so the sweep moves on. Returns whether PLAN.md changed.
func suiteSweep(repo, planPath string, log *logx.Logger) bool {
	head, lines := cachedSuite(repo)
	fails := parseSuiteFails(lines)
	if len(fails) == 0 || head != gitHead(repo) {
		return false
	}
	plan, _ := os.ReadFile(planPath)
	blocked := map[string]bool{}
	for _, l := range strings.Split(string(plan), "\n") {
		t := strings.TrimSpace(l)
		i := strings.Index(t, suiteTag)
		if i < 0 {
			continue
		}
		if strings.HasPrefix(t, "- [ ]") {
			return false // one sweep item at a time
		}
		if strings.HasPrefix(t, "- [!]") {
			if name, _, ok := strings.Cut(t[i+len(suiteTag):], ")"); ok {
				blocked[name] = true
			}
		}
	}
	sort.SliceStable(fails, func(a, b int) bool { // the worst pass rate first
		return fails[a].ok*fails[b].total < fails[b].ok*fails[a].total
	})
	for _, f := range fails {
		if blocked[f.name] {
			continue
		}
		item := fmt.Sprintf("- [ ] fix: %s%s) the reference suite's `%s` cases pass: %d/%d pass at %s, the first failing is %s. Run the check to see that case's input state and each wrong register, flag or memory byte. Make every case pass: if the instruction is wrong, fix it, and change any of this project's own tests that pin the old behaviour (the suite is outside truth, our tests are not); if the cause is the adapter (state it cannot set or does not report), extend the adapter. Correct any wiki or NOTES.md claim this suite contradicts. (check: %s)",
			suiteTag, f.name, f.name, f.ok, f.total, head[:min(7, len(head))], strings.TrimPrefix(f.first, "FAIL "+f.name+" "), suiteOpCommand(repo, f.name))
		if queueRegression(planPath, "suite-sweep", item) {
			log.Log("suite sweep: queued %s (%d/%d) at the top of the open work", f.name, f.ok, f.total)
			return true
		}
		return false
	}
	return false
}

// suiteRatchet queues a regression when files that passed in the previous whole-suite run fail now.
func suiteRatchet(repo, oldHead string, oldLines, newLines []string, log *logx.Logger) bool {
	if oldHead == "" || len(oldLines) == 0 {
		return false
	}
	was := map[string]bool{}
	for _, f := range parseSuiteFails(oldLines) {
		was[f.name] = true
	}
	var worse []string
	for _, f := range parseSuiteFails(newLines) {
		if !was[f.name] {
			worse = append(worse, f.name)
		}
	}
	if len(worse) == 0 {
		return false
	}
	item := fmt.Sprintf("- [ ] regression [suite]: the reference suite got worse: %s passed at %s and fail at %s; find the commit that broke them and fix it (check: %s)",
		"`"+strings.Join(worse, "`, `")+"`", oldHead[:min(7, len(oldHead))], gitHead(repo)[:min(7, len(gitHead(repo)))], suiteOpCommand(repo, worse...))
	if queueRegression(repo+"/PLAN.md", "suite", item) {
		log.Log("suite ratchet: %d files fail that passed at %s: %s", len(worse), oldHead[:min(7, len(oldHead))], strings.Join(worse, ", "))
		return true
	}
	return false
}

var qaRefused = map[string]bool{} // blocked items whose passing check QA found too weak, this run

// recheckBlocked runs the check of every blocked item once and closes those that pass now: after a reference-suite fix,
// items blocked on a symptom of that bug resolve on their own evidence (no item is deleted or hand-edited).
//
// A check that passes on an item nobody finished may just be weak, so QA looks first, as at any item closed without a
// session. An item QA turned down stays blocked for the rest of this run; the lead reads why in NOTES.md.
func recheckBlocked(repo, planPath string, log *logx.Logger) int {
	data, err := os.ReadFile(planPath)
	if err != nil {
		return 0
	}
	lines := strings.Split(string(data), "\n")
	closed, judged := 0, false
	for i, l := range lines {
		if !strings.HasPrefix(strings.TrimSpace(l), "- [!]") {
			continue
		}
		check := itemCheck(roleOf(l), itemBlock(planPath, i))
		if check == "" {
			continue
		}
		t0 := time.Now()
		if ok, _ := runCheckOut(repo, check); ok {
			item := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "- [!]"))
			if qaRefused[item] {
				continue
			}
			prev := loopCheck
			loopCheck = itemCheckRun{cmd: check, took: time.Since(t0), pass: true}
			why := qa(repo, gitHead(repo), item, log)
			loopCheck = prev
			judged = true
			if why != "" {
				qaRefused[item] = !strings.HasPrefix(why, "QA could not run")
				log.Log("blocked item's check passes but QA does not agree, it stays blocked: %s", firstLines(item, 1))
				appendNote(repo, fmt.Sprintf("- [qa] kept blocked %q though its check passes: %s", firstLines(item, 1), firstLines(why, 3)))
				continue
			}
			lines[i] = strings.Replace(l, "- [!]", "- [x]", 1)
			closed++
			log.Log("blocked item's check passes now, closing: %s", firstLines(strings.TrimSpace(l), 1))
		}
	}
	if closed > 0 {
		os.WriteFile(planPath, []byte(strings.Join(lines, "\n")), 0644)
		gitCommit(repo, fmt.Sprintf("openloop: %d blocked items pass their checks now", closed))
	} else if judged {
		gitCommit(repo, "openloop: note")
	}
	return closed
}
