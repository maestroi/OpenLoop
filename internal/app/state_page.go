package app

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"openloop/internal/logx"
	"openloop/internal/redact"
)

// The state page: wiki/State of M1.md, one page that adds up what every failed attempt on a milestone shows together.
// Sessions only append: OpenEmergence's village article grew to 83 KB of "nth session" sections, each saying that one more
// single change was not enough, and the measurement that spoke against the cause everyone built on sat in HINTS.md, set
// aside as off its topic (2026-12-22). One session rewrites the page before the lead plans; everyone else reads it.

const (
	stateAfter    = 3     // failed attempts on a milestone before its page is written, and before it is written again
	stateBytes    = 6000  // what the session is told
	stateMaxBytes = 12000 // what is accepted: a page somewhat over the limit is still worth more than none
	wikiKeep      = 12000 // bytes of a long article that stay in it once its evidence is on a state page
)

var familyRe = regexp.MustCompile(`^M\d+`)

// family is the milestone an item belongs to: M1 for M1, M1e and M1-r2.
func family(line string) string { return familyRe.FindString(line) }

func statePage(fam string) string { return "State of " + fam }

func hasStatePage(repo, fam string) bool {
	_, ok := readRegular(filepath.Join(repo, "wiki", statePage(fam)+".md"))
	return fam != "" && ok
}

func stateCountPath(repo string) string { return filepath.Join(repo, ".git", "openloop-state-pages") }

// stateCounts: failed attempts per milestone since its page was last written. A project that failed before this was
// counted starts from its lineage counts.
func stateCounts(repo string) map[string]int {
	m := map[string]int{}
	if b, err := os.ReadFile(stateCountPath(repo)); err == nil && json.Unmarshal(b, &m) == nil {
		return m
	}
	m = map[string]int{}
	for r, v := range readLineage(repo) {
		if f := family(r); f != "" {
			m[f] += v.n
		}
	}
	return m
}

func saveStateCounts(repo string, m map[string]int) {
	b, _ := json.Marshal(m)
	os.WriteFile(stateCountPath(repo), b, 0644)
}

func countFailure(repo, line string) {
	if f := family(line); f != "" {
		m := stateCounts(repo) // read before lineageTick counts this attempt
		m[f]++
		saveStateCounts(repo, m)
	}
}

// stateDue is the unfinished milestone with the most failures since its last page, or "".
func stateDue(repo string) string {
	plan, _ := os.ReadFile(filepath.Join(repo, "PLAN.md"))
	counts, best := stateCounts(repo), ""
	for _, l := range strings.Split(string(plan), "\n") {
		t := strings.TrimSpace(l)
		rest, open := strings.CutPrefix(t, "- [ ]")
		if !open {
			rest, open = strings.CutPrefix(t, "- [!]")
		}
		if f := family(strings.TrimSpace(rest)); open && f != "" && counts[f] >= stateAfter && counts[f] > counts[best] {
			best = f
		}
	}
	return best
}

const statePrompt = "Add up the evidence on milestone %[1]s of the project in %[2]s (items whose id starts with %[1]s, and the items that wait for it). Many sessions have failed on it. Each recorded the one change it tried and that the target was still missed; nobody has said what all those results show together. That is your only job: change no code, run no new experiments, plan nothing.\n\n" +
	"Read GOAL.md on this milestone, its items in PLAN.md, then ALL the recorded evidence: every section about it in wiki/ (long articles: read them in parts, to the end), HINTS.md and NOTES.md, and grep NOTES-archive.md for its id. Then write `wiki/State of %[1]s.md` whole (replace an older one; keep what still holds), strictly under %[3]d bytes (check with wc -c), with these sections:\n" +
	"## Target and today - the target's numbers, and the best measured result against each.\n" +
	"## What was observed - the 5 to 10 measurements that say most about WHY the target is missed, strongest first, each with its numbers and where it is recorded.\n" +
	"## Causes - every suspected cause, each with: evidence for, evidence against, what is not tested yet.\n" +
	"## Tried - each change in one line: what it made better, what it made worse, alone or together with what.\n" +
	"## What the failures have in common - what still goes wrong in every one of those runs, whatever was changed.\n" +
	"## Next - the cause the evidence supports most, and the cheapest experiment that would prove that wrong. It must explain what the failures have in common; if it does not, name the cause that does and why you do not start there.\n\n" +
	"How to weigh it:\n" +
	"- A measurement counts for every cause it bears on, not only for the question its session was asking. A result that a session set aside as confounded or off its topic still shows what happened in that run: say what.\n" +
	"- A cause is tested by a run in which it was removed. If the target was missed about as badly without it, it is not the main cause, however often the notes repeat it.\n" +
	"- Totals and averages (supply against demand) are not a cause: look for what happened to the single cases that failed.\n" +
	"- A change that failed on its own is \"not enough alone\", never \"dead\": say which combinations were never tried.\n" +
	"- Where notes contradict each other, go by the numbers and say so. Do not repeat a conclusion just because many notes state it.\n" +
	"Touch no other file. Then stop."

// writeStatePage rewrites the page of the milestone that is due, if any. A failed session keeps the old page and waits for
// stateAfter more failures.
func writeStatePage(repo string, log *logx.Logger) {
	fam := stateDue(repo)
	if fam == "" || os.Getenv("OPENLOOP_ANALYZE") == "off" {
		return
	}
	counts := stateCounts(repo)
	counts[fam] = 0
	saveStateCounts(repo, counts)
	h, file := gitHead(repo), "wiki/"+statePage(fam)+".md"
	ok := runSession(repo, "analyze", modelFor("analyze", 0), fmt.Sprintf(statePrompt, fam, repo, stateBytes), log)
	page, regular := readRegular(filepath.Join(repo, file)) // also after a timeout: the page may be written
	gitReset(repo, h)
	if old := gitOut(repo, "show", h+":"+file); !regular || len(page) > stateMaxBytes || !strings.Contains(string(page), "## Causes") || strings.TrimSpace(string(page)) == old {
		log.Log("state page for %s: nothing usable (session ok: %v, %d bytes); the old one stays", fam, ok, len(page))
		return
	}
	os.MkdirAll(filepath.Join(repo, "wiki"), 0755)
	// a session may have committed a link in place of wiki/ or the page: never write through one
	if fi, err := os.Lstat(filepath.Join(repo, "wiki")); err != nil || !fi.IsDir() || !replaceFile(repo, filepath.Join(repo, file), []byte(redact.Redact(string(page)))) {
		log.Log("state page for %s: could not write %s", fam, file)
		return
	}
	index := filepath.Join(repo, "wiki", "INDEX.md")
	if b, _ := readRegular(index); !strings.Contains(string(b), "[["+statePage(fam)+"]]") {
		appendRegular(index, []byte("\n- [["+statePage(fam)+"]] — read first for "+fam+": what all its attempts show together (rewritten by the loop)\n"))
	}
	for _, n := range wikiArticles(repo) {
		if k := archiveArticle(repo, n); k > 0 {
			log.Log("wiki: moved %d bytes of old entries from %q to its archive article", k, n)
		}
	}
	gitCommit(repo, "openloop: state of "+fam)
	log.Log("state page for %s written (%d bytes)", fam, len(page))
}

// archiveArticle moves all but the newest entries of an article well over wikiKeep to "<name> archive".
func archiveArticle(repo, name string) int {
	if name == "INDEX" || strings.HasPrefix(name, "State of ") || strings.HasSuffix(name, " archive") {
		return 0
	}
	path := filepath.Join(repo, "wiki", name+".md")
	data, ok := readRegular(path)
	if !ok || len(data) < 3*wikiKeep {
		return 0
	}
	s, start := string(data), len(data)-wikiKeep
	head := strings.Index(s, "\n## ") + 1 // title and introduction stay
	cut := strings.Index(s[start:], "\n## ") + 1
	if head == 0 || cut == 0 || start+cut <= head {
		return 0
	}
	cut += start
	if !appendRegular(filepath.Join(repo, "wiki", name+" archive.md"), []byte("# "+name+" archive\n\n"+s[head:cut])) ||
		!replaceFile(repo, path, []byte(s[:head]+"Older entries: [["+name+" archive]] (grep it for a detail, do not read it whole).\n\n"+s[cut:])) {
		return 0
	}
	return cut - head
}

// stateNote points a session at the page of its item's milestone.
func stateNote(repo, line string) string {
	f := family(line)
	if !hasStatePage(repo, f) {
		return ""
	}
	return " Read wiki/" + statePage(f) + ".md before anything else about this item: it adds up what every attempt on " + f + " showed. Where an older note, hint or article disagrees with it, go by the measurements it cites. The loop rewrites that page, so do not edit it; record your own measurements in the topic's article."
}

// leadStateNote: the lead plans a milestone that has a page from that page.
func leadStateNote(repo string) string {
	plan, _ := os.ReadFile(filepath.Join(repo, "PLAN.md"))
	var pages []string
	for _, l := range strings.Split(string(plan), "\n") {
		t := strings.TrimSpace(l)
		if !strings.HasPrefix(t, "- [ ]") && !strings.HasPrefix(t, "- [!]") {
			continue
		}
		if f := family(strings.TrimSpace(t[5:])); hasStatePage(repo, f) && !contains(pages, "wiki/"+statePage(f)+".md") {
			pages = append(pages, "wiki/"+statePage(f)+".md")
		}
	}
	if len(pages) == 0 {
		return ""
	}
	return "\n\nThese pages add up what every failed attempt on a milestone showed; read them before you plan anything for it: " + strings.Join(pages, ", ") + ". An unchecked item for such a milestone must say which cause from the page it removes, the measurement that supports that cause, and what the run should show if it is right. If an open item is built on a cause the page has evidence against, rewrite it now. What the page calls \"not enough alone\" may be combined with other changes, also where an older note calls it dead or ruled out; planning only another change of one kind that already failed is not a new approach."
}

// checkGotStricter: today's version of the check fails on the last good code too, so nothing broke: the check was
// tightened after it passed. OpenEmergence's lead deleted the same two false regressions after every restart (2026-12-22).
func checkGotStricter(repo, good, cmd string) bool {
	var files []string // scripts only: a data file the command names is the product's output
	for _, f := range strings.Split(gitOut(repo, "diff", "--name-only", "--diff-filter=AM", "--no-renames", good, "HEAD"), "\n") {
		if f != "" && (strings.HasPrefix(f, "checks/") || strings.HasSuffix(f, ".sh") && contains(strings.Fields(cmd), f)) {
			files = append(files, f)
		}
	}
	if len(files) == 0 {
		return false
	}
	today := func(wt string) {
		exec.Command("git", append([]string{"-C", wt, "checkout", gitHead(repo), "--"}, files...)...).Run()
	}
	// the check as it was must pass in such a worktree: one that needs git-ignored files (ROMs, a build) fails there
	// whatever it says, and a real regression would be waved through. Today's version must fail twice, not flake once.
	return passesAt(repo, good, cmd) && !passesAt(repo, good, cmd, today) && !passesAt(repo, good, cmd, today)
}
