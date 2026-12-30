package app

import (
	"crypto/sha256"
	"fmt"
	"io"
	"openloop/internal/logx"
	"openloop/internal/redact"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type action int

const (
	retry action = iota // same increment, next rung
	doSplit
	block
)

// maxSplitDepth: an increment id with this many separators (7b.3b.2b.1, 2.12c-iii-d) is already a split of a split; splitting
// it again only re-creates "investigate + same fix", so it gets the top rung and then blocks instead.
const maxSplitDepth = 3

// maxSplitsWithoutGreen: splits in a row with no green between; the next failure blocks instead of splitting again.
const maxSplitsWithoutGreen = 3

func canSplit(line string) bool {
	id, _, _ := strings.Cut(line, " ")
	id = strings.TrimRight(id, ".")
	return strings.Count(id, ".")+strings.Count(id, "-") < maxSplitDepth // models name pieces 2.12c-iii-d as often as 7b.3b
}

// decide picks what to do after a failed attempt (attempts already counts it).
// A session that blew its time/context/output budget is too big for any rung, so it splits first (if splitting is still allowed);
// a wrong answer climbs the ladder first.
func decide(attempts, rungs int, tooBig, alreadySplit, splittable bool) action {
	switch {
	case tooBig && !alreadySplit && splittable:
		return doSplit
	case attempts < rungs:
		return retry
	case !alreadySplit && splittable:
		return doSplit
	default:
		return block
	}
}

const reviewTries = 3

// review has a fresh session look at a green diff for cheating or collateral damage.
// Returns the rejection reason, or "" to accept. A review that did not happen is not an approval: it is tried again, and a
// change nobody could review is turned down (its patch is kept, see saveAttempt).
func review(repo, head, line string, log *logx.Logger) string {
	if os.Getenv("OPENLOOP_REVIEW") == "off" || !hasCodeChange(changedFiles(repo, head)) {
		return ""
	}
	os.Remove(repo + "/REJECT")
	before, snap := treePrint(repo, head), snapshotTree(repo)
	prompt := fmt.Sprintf("You are a strict reviewer. In %s, run `git diff --stat %s` and read the diff of the files that matter (never cat huge files). Also run `git status --short` and read any untracked files, since they are part of the change. The task was: %s. verify.sh already passes. Reject only if the change cheats or does damage: adds binaries, build output, caches or debug dumps to git (they belong in .gitignore), or adds or runs anything downloaded from the web that is an executable, installer, library or script (ROMs and plain data are fine, and so is a library GOAL.md itself says to commit, taken from the URL GOAL.md or REFERENCES.md gives, with its licence); edits a test's expected values or deletes/skips/loosens a test or ratchet entry to make it pass (one exception: re-recording a golden or hash that was recorded from this program's own output, when NOTES.md or the task shows the new output was compared against an outside reference and is closer to it, or when it changed only because of a fix this same diff proves against an outside reference, such as a CPU fix proven by a test ROM, and the new frame still shows the program working), hardcodes outputs for specific test inputs, special-cases one input (a file, ROM or request) so the program behaves differently from its platform spec or reference for it (slower or faster timing, changed rules) to make a check pass (a check that demands behaviour the reference does not have is the thing to fix), disables a check, or makes unrelated changes. Be quick: look only at the diff and the files it touches, and use at most about 15 tool calls. Do not edit any code. If the change is acceptable, do nothing and stop. If not, write one line explaining why into a file named REJECT and stop.", repo, head, line)
	prompt += proofNote(repo, head) + claimNote
	for tries := 1; !runSession(repo, "review", judgeModel("review", log), prompt, log); {
		os.Remove(repo + "/REJECT")
		if !undoChecker(repo, head, before, snap, "review", log) { // a failed reviewer may still have written files
			return "the reviewer modified files and they could not be restored, so the change is no longer the one that passed verify.sh"
		}
		if strings.HasPrefix(lastSessionErr, "provider.") { // the model is down: wait for it, as QA does
			pause(&tries, log)
			continue
		}
		if tries++; tries > reviewTries {
			return "nobody could review the change: the review session failed " + strconv.Itoa(reviewTries) + " times (" + lastSessionErr + ")"
		}
		log.Log("review session failed; trying again")
	}
	why := reviewVerdict(repo)
	if !undoChecker(repo, head, before, snap, "review", log) { // the reviewer has write access (--auto): anything it touched was never verified
		return "the reviewer modified files and they could not be restored, so the change is no longer the one that passed verify.sh"
	}
	return why
}

// treePrint fingerprints everything that would be committed: the diff against head, the status, and untracked file contents.
// snapshotTree records the working tree (tracked and untracked, not ignored) as a git tree object, without touching the
// real index. QA and review are read-only by contract; this is how the loop undoes it when they are not.
type treeSnap struct {
	commit, tree string
	index        []byte // the real index, so staged state comes back too
}

func snapshotTree(repo string) treeSnap {
	idx, err := os.CreateTemp("", "openloop-idx-")
	if err != nil {
		return treeSnap{}
	}
	idx.Close()
	os.Remove(idx.Name()) // git rejects an empty index file; it creates its own at this path
	defer os.Remove(idx.Name())
	git := func(args ...string) (string, error) {
		c := exec.Command("git", append([]string{"-C", repo}, args...)...)
		c.Env = append(os.Environ(), "GIT_INDEX_FILE="+idx.Name())
		b, err := c.Output()
		return strings.TrimSpace(string(b)), err
	}
	if _, err := git("add", "-A"); err != nil {
		return treeSnap{}
	}
	t, err := git("write-tree")
	if err != nil {
		return treeSnap{}
	}
	index, _ := os.ReadFile(gitSub(repo, "index"))
	return treeSnap{gitHead(repo), t, index}
}

// undoChecker: true if the checker left the tree as it was, or the loop put it back exactly from snap.
func undoChecker(repo, head, before string, snap treeSnap, who string, log *logx.Logger) bool {
	if treePrint(repo, head) == before {
		return true
	}
	commit, tree := snap.commit, snap.tree
	if tree == "" {
		return false
	}
	idx, err := os.CreateTemp("", "openloop-idx-")
	if err != nil {
		return false
	}
	idx.Close()
	os.Remove(idx.Name()) // git rejects an empty index file; it creates its own at this path
	defer os.Remove(idx.Name())
	git := func(tmpIndex bool, args ...string) string {
		c := exec.Command("git", append([]string{"-C", repo}, args...)...)
		if tmpIndex {
			c.Env = append(os.Environ(), "GIT_INDEX_FILE="+idx.Name())
		}
		b, _ := c.Output()
		return string(b)
	}
	if gitHead(repo) != commit { // it committed: move the branch back, keep the files for the restore below
		git(false, "reset", "-q", "--soft", commit)
	}
	if snap.index != nil { // first: with its staging undone, the files it added show up as untracked below
		os.WriteFile(gitSub(repo, "index"), snap.index, 0644)
	}
	keep := map[string]bool{}
	for _, f := range strings.Split(git(false, "ls-tree", "-r", "-z", "--name-only", tree), "\x00") {
		keep[f] = true
	}
	for _, f := range strings.Split(git(false, "ls-files", "-o", "--exclude-standard", "-z"), "\x00") { // files it added
		if f != "" && !keep[f] {
			os.Remove(filepath.Join(repo, f))
		}
	}
	git(true, "read-tree", tree)
	git(true, "checkout-index", "-a", "-f") // files it changed or deleted
	if treePrint(repo, head) != before {
		return false
	}
	log.Log("%s changed files; restored them (its verdict still counts)", who)
	return true
}

func treePrint(repo, head string) string {
	out := func(args ...string) string {
		b, _ := exec.Command("git", append([]string{"-C", repo}, args...)...).Output()
		return string(b)
	}
	h := sha256.New()
	h.Write([]byte(out("diff", head)))
	h.Write([]byte(out("status", "--porcelain", "-z", "--", ".", ":(exclude)REJECT", ":(exclude)QA-PASS", ":(exclude)QA-FAIL")))
	for _, f := range strings.Split(out("ls-files", "-o", "--exclude-standard", "-z"), "\x00") {
		if f != "" && f != "REJECT" && f != "QA-PASS" && f != "QA-FAIL" {
			data, _ := os.ReadFile(repo + "/" + f)
			fmt.Fprintf(h, "%s\x00%x", f, sha256.Sum256(data))
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

// hasCodeChange: anything besides the bookkeeping files every increment touches.
func hasCodeChange(files []string) bool {
	for _, f := range files {
		if f != "" && f != "PLAN.md" && f != "NOTES.md" {
			return true
		}
	}
	return false
}

// reviewVerdict reads and removes the REJECT file.
func reviewVerdict(repo string) string {
	path := repo + "/REJECT"
	if _, err := os.Lstat(path); err != nil {
		return ""
	}
	if s := readVerdict(path); s != "" {
		return s
	}
	return "reviewer rejected without a reason"
}

// finish opens a draft PR for the openloop branch when the run ends normally. It never merges.
// Opt out with OPENLOOP_PR=none; skipped without gh, a remote, commits, or when a PR already exists.
func finish(repo string, log *logx.Logger) {
	if os.Getenv("OPENLOOP_PR") == "none" || pushRemote() == "none" {
		return
	}
	git := func(args ...string) string {
		out, _ := exec.Command("git", append([]string{"-C", repo}, args...)...).Output()
		return strings.TrimSpace(string(out))
	}
	branch := git("symbolic-ref", "--short", "HEAD")
	if _, err := exec.LookPath("gh"); err != nil || !strings.HasPrefix(branch, "openloop/") {
		return
	}
	base := strings.TrimPrefix(git("symbolic-ref", "--short", "refs/remotes/"+pushRemote()+"/HEAD"), pushRemote()+"/")
	if base == "" { // origin/HEAD is unset in clones made with init+fetch: ask GitHub (QwenChip-8 has no main)
		base, _ = ghOut(repo, "repo", "view", "--json", "defaultBranchRef", "--jq", ".defaultBranchRef.name")
	}
	if base == "" || base == branch {
		return
	}
	git("fetch", "-q", pushRemote(), base)
	subjects := git("log", "--format=%s", "--reverse", pushRemote()+"/"+base+".."+branch)
	if subjects == "" {
		return
	}
	gitPush(repo)
	gh := func(args ...string) (string, error) {
		return run(repo, nil, ghTimeout, "gh", args...)
	}
	n, err := gh("pr", "list", "--head", branch, "--json", "number", "--jq", "length")
	if err != nil {
		return
	}
	body := prSummary(newSince(repo, pushRemote()+"/"+base), len(strings.Split(subjects, "\n")))
	if l := lightReport(repo); l != "" {
		body = prIntro + " Review before merging; nothing is merged automatically.\n\n" + l
	}
	if first := aheadOf(); first != "" {
		body = strings.Replace(body, prIntro, prIntro+" It is built on top of `"+currentBranch(first)+"`: merge that one first.", 1)
	}
	// readRegular refuses a symlink (a session could point TRY-IT.md at a secrets file and publish it in the PR)
	if try, ok := readRegular(repo + "/TRY-IT.md"); ok && tryItCurrent(repo) {
		body += "\n\n## Try it yourself\n" + redact.RedactBare(strings.TrimSpace(strings.ToValidUTF8(string(try[:min(len(try), 20000)]), "")))
	} else {
		body += "\n\n## Try it yourself\nThe step-by-step guide (TRY-IT.md) is written and added here when the goal is met."
	}
	if n != "0" { // describe a PR opened by hand (qwen8080 #1) if it has no description; keep ours current; never touch a human's text
		if cur, err := gh("pr", "view", branch, "--json", "body", "--jq", ".body"); err == nil && (cur == "" || strings.HasPrefix(cur, prIntro) && cur != redact.Redact(body)) {
			if out, err := gh("pr", "edit", branch, "--body", redact.Redact(body)); err != nil {
				log.Log("could not describe PR: %s", firstLines(out, 2))
			} else {
				log.Log("described the open PR for %s", branch)
			}
		}
		return
	}
	url, err := gh("pr", "create", "--draft", "--base", base, "--head", branch, "--title", "openloop: "+branch, "--body", redact.Redact(body))
	if err != nil {
		log.Log("could not open PR: %s", firstLines(url, 2))
		return
	}
	log.Log("opened draft PR: %s", url)
}

// newSince is this branch's plan (with its archive) minus the items already finished at ref: after a goal's PR is
// merged, the next goal's PR listed every milestone of the earlier goals too (qwen8080 #3 showed two M1..M9 runs).
func newSince(repo, ref string) []planItem {
	done := map[string]bool{}
	for _, f := range []string{"PLAN-archive.md", "PLAN.md"} {
		for _, it := range parsePlan(gitOut(repo, "show", ref+":"+f)) {
			if it.State == "done" {
				done[it.ID+" "+it.Text] = true
			}
		}
	}
	var out []planItem
	for _, it := range planWithArchive(repo) {
		if !(it.State == "done" && done[it.ID+" "+it.Text]) {
			out = append(out, it)
		}
	}
	return out
}

// prSummary is the PR description: the milestones the run closed, one line each, how many fix, play-test and regression
// items it took, and what is blocked. A list of every commit was a few hundred lines on a long run.
const prIntro = "Written by openloop."

func prSummary(items []planItem, commits int) string {
	short := func(t string) string {
		if i := strings.Index(t, ". "); i > 0 {
			t = t[:i]
		}
		if i := strings.Index(t, " (check:"); i > 0 {
			t = t[:i]
		}
		if len(t) > 140 {
			t = t[:140] + "…"
		}
		return t
	}
	var ms, blocked []string
	fixes, plays, regress := 0, 0, 0
	for _, it := range items {
		switch {
		case it.State == "blocked":
			blocked = append(blocked, "- "+strings.TrimSpace(it.ID+" "+short(it.Text)))
		case it.State != "done":
		case planMilestoneRe.MatchString(it.ID + " " + it.Text):
			ms = append(ms, "- **"+it.ID+"** "+short(it.Text))
		case roleOf(it.ID+" "+it.Text) == "ux" || strings.HasPrefix(it.Text, "[ux]"):
			plays++
		case strings.HasPrefix(it.Text, "regression") || strings.HasPrefix(it.ID, "regression"):
			regress++
		default:
			fixes++
		}
	}
	b := prIntro + " It is updated as milestones close. Review before merging; nothing is merged automatically.\n\n## Milestones\n"
	if len(ms) == 0 {
		b += "- none closed\n"
	}
	b += strings.Join(ms, "\n")
	b += fmt.Sprintf("\n\n## How it got there\n%d commits; besides the milestones, %d fix items, %d play tests and %d regression fixes.", commits, fixes, plays, regress)
	if len(blocked) > 0 {
		b += "\n\n## Blocked\n" + strings.Join(blocked, "\n")
	}
	return b
}

// analyze runs a long investigation on a stubborn increment: the top rung writes a hint section (root cause, exact edit,
// verify command) into HINTS.md and may not touch anything else. Returns true if a hint was committed.
func analyze(repo, line string, log *logx.Logger) bool {
	if os.Getenv("OPENLOOP_ANALYZE") == "off" {
		return false
	}
	h := gitHead(repo)
	prompt := fmt.Sprintf("You are the senior investigator for a small model that keeps failing this increment in %s: %s\nRead NOTES.md (the failures and diagnoses so far; older history is in NOTES-archive.md), PLAN.md and TOOLS.md, then the relevant code and the failing test. Take your time. Do NOT change any source or test file. Work out exactly what change is needed and write it into HINTS.md as a section whose heading is the increment id (the part of the increment before its first space), containing: (1) the root cause with file:line; (2) the exact edit as a before/after code snippet or a diff of at most 40 lines; (3) the exact command that verifies it and what output to expect; (4) pitfalls and dead ends from NOTES.md that must be avoided. If you cannot pin down the exact edit, write the smallest experiment (a debug print or one extra test) and what to conclude from each result. Write findings into HINTS.md as soon as you have them and refine, rather than saving everything for the end. Then stop.", repo, line) + sweepDiagnosis
	prompt += stateNote(repo, line)
	if !runSession(repo, "analyze", modelFor("analyze", 0), prompt, log) {
		gitReset(repo, h)
		log.Log("analyze session failed; no hint")
		return false
	}
	if !hintFilesOnly(changedFiles(repo, h)) { // anything else it touched was never verified
		gitReset(repo, h)
		log.Log("analyze changed files other than HINTS.md/NOTES.md; discarded")
		return false
	}
	if !contains(changedFiles(repo, h), "HINTS.md") {
		log.Log("analyze wrote no hint")
		return false
	}
	gitCommit(repo, "openloop: hint for "+firstLines(line, 1))
	log.Log("hint written to HINTS.md; retrying once on the top rung")
	return true
}

// onlyTouches: every changed file is one of allowed (empty names from split are ignored).
func onlyTouches(files []string, allowed ...string) bool {
	for _, f := range files {
		if f != "" && !contains(allowed, f) {
			return false
		}
	}
	return true
}

// hintFilesOnly: the investigator may only touch HINTS.md and NOTES.md.
func hintFilesOnly(files []string) bool { return onlyTouches(files, "HINTS.md", "NOTES.md") }

const (
	curateAfter    = 10000 // bytes NOTES.md must grow before the playbook is re-curated (2000 re-curated after nearly every increment: 21% of model time)
	maxLessonBytes = 12000 // read by every session (~3k tokens); the curator is told this limit so it compresses instead of overflowing
)

// maybeCurate distills NOTES.md into LESSONS.md (a short, repo-specific playbook every increment reads) once NOTES.md has grown.
// *seen is NOTES.md's size at the last attempt, so a failed or rejected curation is not retried until there is more to learn from.
func maybeCurate(repo string, seen *int64, log *logx.Logger) {
	if os.Getenv("OPENLOOP_CURATE") == "off" {
		return
	}
	fi, err := os.Stat(repo + "/NOTES.md")
	if err != nil || fi.Size()-*seen < curateAfter {
		return
	}
	*seen = fi.Size()
	h := gitHead(repo)
	prompt := fmt.Sprintf("Maintain the playbook for the small model that works on %s. Read NOTES.md (failures, diagnoses, dead ends) and the existing LESSONS.md if present. Rewrite LESSONS.md as a short playbook of at most 60 lines and strictly under %d bytes (check with wc -c; if over, compress or drop the least useful lines): where things live (files, functions), commands that work, conventions, and mistakes or dead ends to avoid. Merge duplicates, delete lessons that later notes contradict or that no longer apply, keep every line concrete (file names, exact commands), and leave out per-increment history, which stays in NOTES.md. Do not touch any other file. Then stop.", repo, maxLessonBytes)
	if !runSession(repo, "curate", modelFor("curate", 0), prompt, log) {
		gitReset(repo, h)
		log.Log("curate session failed; keeping the old playbook")
		return
	}
	if !onlyTouches(changedFiles(repo, h), "LESSONS.md") {
		gitReset(repo, h)
		log.Log("curate changed files other than LESSONS.md; discarded")
		return
	}
	data, err := os.ReadFile(repo + "/LESSONS.md")
	if err != nil || len(data) > maxLessonBytes {
		gitReset(repo, h)
		log.Log("curate produced no usable LESSONS.md (missing or over %d bytes); keeping the old one", maxLessonBytes)
		return
	}
	os.WriteFile(repo+"/LESSONS.md", []byte(redact.Redact(string(data))), 0644)
	if n := archiveNotes(repo, keepNotes); n > 0 {
		log.Log("archived %d bytes of NOTES.md into NOTES-archive.md (its lessons are in LESSONS.md now)", n)
	}
	if fi, err := os.Stat(repo + "/NOTES.md"); err == nil {
		*seen = fi.Size() // NOTES.md shrank: count the next growth from here
	}
	gitCommit(repo, "openloop: update playbook")
	log.Log("playbook updated (LESSONS.md, %d bytes)", len(data))
}

const maxRegularRead = 16 << 20 // NOTES.md is kilobytes; anything near this is not a note file

// readRegular reads path only if it is a regular file, checked on the opened handle (no symlink, no swap between check and read).
func readRegular(path string) ([]byte, bool) {
	return readRegularIn(filepath.Dir(path), "", filepath.Base(path))
}

// readRegularIn is readRegular for name inside dir inside root (see openIn).
func readRegularIn(root, dir, name string) ([]byte, bool) {
	f, ok := openIn(root, dir, name) // NONBLOCK there: a planted FIFO must not hang the loop
	if !ok {
		return nil, false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxRegularRead+1))
	return data, err == nil && len(data) <= maxRegularRead
}

const notesHeader = "# Notes (older entries: NOTES-archive.md)\n\n"

const keepNotes = 8000 // bytes of recent NOTES.md kept after curation (~2k tokens, the last few increments)

// archiveNotes moves all but the last ~keep bytes of NOTES.md to the end of NOTES-archive.md, cutting at an entry ("## ")
// so no entry is split. Every role reads NOTES.md; without this it grows forever. Returns the bytes moved.
func archiveNotes(repo string, keep int) int {
	notes, arch := repo+"/NOTES.md", repo+"/NOTES-archive.md"
	// sessions have a shell: either file could be a planted symlink, and appending through one writes outside the repo
	data, ok := readRegular(notes)
	if !ok || len(data) <= keep {
		return 0
	}
	cut := strings.Index(string(data[len(data)-keep:]), "\n## ")
	if cut < 0 {
		return 0 // no entry boundary in the tail: one huge entry, leave it
	}
	cut += len(data) - keep + 1
	if !appendRegular(arch, []byte(strings.TrimPrefix(string(data[:cut]), notesHeader))) || !replaceFile(repo, notes, append([]byte(notesHeader), data[cut:]...)) {
		return 0
	}
	return cut
}

// appendRegular appends to path without following a planted link or blocking on a FIFO.
func appendRegular(path string, data []byte) bool {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0644)
	if err != nil {
		return false
	}
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() { // a FIFO or device would block or write elsewhere
		f.Close()
		return false
	}
	_, err = f.Write(data)
	return f.Close() == nil && err == nil
}

// replaceFile swaps in new contents via a fresh temp file (O_EXCL: never follows a planted link).
func replaceFile(repo, path string, data []byte) bool {
	tmp, err := os.CreateTemp(repo, filepath.Base(path)+".*.tmp")
	if err != nil {
		return false
	}
	_, err = tmp.Write(data)
	if tmp.Close() != nil || err != nil || os.Chmod(tmp.Name(), 0644) != nil || os.Rename(tmp.Name(), path) != nil {
		os.Remove(tmp.Name())
		return false
	}
	return true
}

const keepDone = 5 // done PLAN.md items kept for context; the rest move to PLAN-archive.md

// archivePlan moves all but the last keep done `- [x]` items (with their wrapped lines) from PLAN.md to PLAN-archive.md,
// under their "## " section. qwenchip-8's PLAN.md reached ~1000 lines and the lead read all of it every run. Returns items moved.
func archivePlan(repo string, keep int) int {
	plan := repo + "/PLAN.md"
	data, ok := readRegular(plan)
	if !ok {
		return 0
	}
	lines := strings.Split(string(data), "\n")
	var starts []int // first line of each done item
	for i, l := range lines {
		if m := planLineRe.FindStringSubmatch(l); m != nil && (m[2] == "x" || m[2] == "X") {
			starts = append(starts, i)
		}
	}
	if len(starts) <= keep {
		return 0
	}
	move := map[int]bool{}
	var arch strings.Builder
	section, written := "", ""
	next := 0
	for i := 0; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "## ") {
			section = lines[i]
		}
		if next >= len(starts)-keep || i != starts[next] {
			continue
		}
		next++
		if section != written {
			arch.WriteString("\n" + section + "\n\n")
			written = section
		}
		for j := i; j < len(lines); j++ { // the item and its wrapped lines (indented, not an item, not blank)
			if j > i && (strings.TrimSpace(lines[j]) == "" || planLineRe.MatchString(lines[j]) || lines[j] == strings.TrimLeft(lines[j], " \t")) {
				break
			}
			move[j] = true
			arch.WriteString(lines[j] + "\n")
		}
	}
	var kept []string
	for i, l := range lines {
		if !move[i] {
			kept = append(kept, l)
		}
	}
	archPath, body := repo+"/PLAN-archive.md", arch.String()
	if _, err := os.Lstat(archPath); err != nil {
		body = "# Plan archive (finished increments moved out of PLAN.md)\n" + body
	}
	if !appendRegular(archPath, []byte(body)) || !replaceFile(repo, plan, []byte(strings.Join(kept, "\n"))) {
		return 0
	}
	return next
}

// runMarker is a file in .git that exists while a loop runs on repo.
func runMarker(repo string) string {
	out, err := exec.Command("git", "-C", repo, "rev-parse", "--absolute-git-dir").Output()
	if err != nil {
		return repo + "/.openloop.running"
	}
	return strings.TrimSpace(string(out)) + "/openloop.running"
}

// recoverLeftover: if the previous loop died mid-attempt (power loss, systemctl stop, kill) its marker is still there and the
// dirty tree is that attempt's leftovers, so discard it (listing the files). Without a marker, or off an openloop/ branch,
// a dirty tree is somebody's own work and is left alone (the caller then refuses to start).
func recoverLeftover(repo string, log *logx.Logger) {
	if _, err := os.Stat(runMarker(repo)); err != nil || !gitDirty(repo) {
		return
	}
	branch, _ := exec.Command("git", "-C", repo, "symbolic-ref", "--short", "HEAD").Output()
	if !strings.HasPrefix(strings.TrimSpace(string(branch)), "openloop/") {
		return
	}
	files, _ := exec.Command("git", "--no-optional-locks", "-C", repo, "status", "--short").Output()
	log.Log("previous run died mid-attempt; discarding its leftovers: %s", firstLines(string(files), 8))
	gitReset(repo, "HEAD")
}

// qa is a second, independent check in a fresh context: it re-runs what the increment claims instead of reading the diff.
// A passing QA appends its evidence to NOTES.md; a failing or silent QA rejects the attempt. A QA session that cannot run
// is retried (a model outage is waited out) and never passes the work unverified. OPENLOOP_QA=off disables it.
func qa(repo, head, line string, log *logx.Logger) string {
	if strings.HasPrefix(line, coverageItem) {
		if missing := missingProofs(repo); len(missing) > 0 {
			return "CHECKS.md still lacks current-goal checks for " + strings.Join(missing, ", ") + ". Use unique names and tag each with its milestone."
		}
	}
	if os.Getenv("OPENLOOP_QA") == "off" {
		return ""
	}
	unbuilt := head != "" && head == gitHead(repo) // nothing was committed for this item: there is no new work to verify
	if unbuilt && (!loopCheck.pass || checkIsTheItem(line) || onFastPlan(repo+"/PLAN.md")) {
		// qwen8080 2026-12-13: 78 of 143 QA runs judged an empty change
		log.Log("qa: skipped, nothing was committed for this item")
		return ""
	}
	clearVerdicts := func() {
		for _, f := range []string{"QA-PASS", "QA-FAIL"} {
			os.Remove(repo + "/" + f)
		}
	}
	clearVerdicts()
	before, snap, qaHead := treePrint(repo, head), snapshotTree(repo), gitHead(repo)
	// restore puts back what QA wrote; when it cannot, the tree goes back to the committed candidate QA was judging,
	// so the caller's note and commit never carry QA's edits
	restore := func() bool {
		if undoChecker(repo, head, before, snap, "qa", log) {
			return true
		}
		gitReset(repo, qaHead)
		return false
	}
	prompt := fmt.Sprintf("You are QA, a fresh pair of eyes. Do not trust anything the author wrote. In %s the author just finished this increment: %s. Their notes are the last lines of NOTES.md and the commit messages since %s (`git log %s..HEAD`). Do this: (1) list what they CLAIM works; (2) run ./verify.sh yourself, plus the repo's evidence or demo command for each claim (for example `sh scripts/evidence.sh`, or the exact command they quote), and compare the real output with what they claimed; (3) if ACCEPTANCE.md exists, say which of its milestones are met by real output; (4) check the increment's own goal was really met, not just that tests pass (a fix must change the observed behaviour; a check that says 'if X then do Y' where X is false is NOT done).%s%s Never edit, create or delete project files and never commit; write any scratch output (screenshots, logs) under /tmp. Read the Rulings in DIRECTION.md (if present) first: a ruling there overrides the wording of GOAL.md, ACCEPTANCE.md and the item. If the item or goal cannot be met as written because the facts rule it out (the ROM, spec or reference shows the asked-for behaviour does not exist), start QA-FAIL with `contradiction:` and give the evidence; the project lead rules on it. Use at most about 30 tool calls (QA runs once per milestone) and keep output short (pipe through tail -40). If everything claimed is true and the goal is met, write a file named QA-PASS with 2 to 6 lines: each command you ran and its key real output. Reject only when a claim about behaviour or evidence is false or the goal is not met; a slip in bookkeeping (a misquoted diffstat, line count or file list) is not a reason to reject: mention it in QA-PASS. Otherwise write one to four lines into a file named QA-FAIL: what was claimed, the command you ran, the real output, and what is still wrong. Then stop.", repo, line, head, head, qaFeatureRule, visionNote())
	if unbuilt {
		prompt = fmt.Sprintf(unbuiltPrompt, repo, line, loopCheck.cmd)
	}
	prompt += claimNote
	prompt += laterNote(repo)
	// QA re-runs the work, so it needs time for this project's verify.sh and the slow item check it may repeat: a fixed 10 minutes killed QA three times
	// on an item whose check alone took ~9 (qwen8080 sp07 2026-12-20), and the loop reopened a met item for it
	qaExtra = 2 * lastVerifyTook // QA runs ./verify.sh itself: a project whose verify takes 5 minutes needs that twice over
	if loopCheck.cmd != "" {     // reset per item, so never another item's run
		qaExtra += 2 * loopCheck.took
		if loopCheck.pass && !unbuilt { // unbuiltPrompt says so itself
			prompt += fmt.Sprintf(" The loop itself just ran the item's check `%s` and it passed in %s: do not run it again; judge the claims around it.", loopCheck.cmd, loopCheck.took.Round(time.Second))
		}
	}
	defer func() { qaExtra = 0 }()
	for bad := 0; !runSession(repo, "qa", judgeModel("qa", log), prompt, log); { // never pass unverified work
		if lastSessionTimedOut { // out of time is not a verdict: give the next try twice as long instead of the same limit
			qaExtra = 2*qaExtra + timeoutFor("review")
		}
		clearVerdicts() // a failed try's verdict must not count for the next try
		if !restore() { // the next try, or the caller, sees the tree QA was given
			return "QA modified files and they could not be restored, so the change is no longer the one that passed verify.sh"
		}
		if bad >= 2 || !pause(&bad, log) { // pause waits out a model outage without counting it
			return "QA could not run (its session failed: " + lastSessionErr + "); verification pending, the work is kept and checked again"
		}
		log.Log("qa session failed; verification pending, retrying QA (limit now %s)", timeoutFor("qa"))
	}
	fail, pass := readVerdict(repo+"/QA-FAIL"), readVerdict(repo+"/QA-PASS")
	switch {
	case !restore():
		return "QA modified files and they could not be restored, so the change is no longer the one that passed verify.sh"
	case fail != "":
		return "QA failed: " + fail
	case pass == "":
		return "QA gave no verdict (neither QA-PASS with command output nor QA-FAIL)"
	}
	appendNote(repo, "- [qa] "+firstLines(pass, 6))
	return ""
}

// unbuiltPrompt: an item whose check passes before any session worked on it. OpenEmergence closed "jobs shift with need"
// and "births land" that way (2026-12-22): both asked to restore a weakened check script, and the weakened one passed.
const unbuiltPrompt = "You are QA, a fresh pair of eyes. In %s no session has built anything for this PLAN.md item, but its check already passes, so the loop is about to close it: %s. The loop just ran the check `%s` and it passed: do not run it again. Decide whether the item is really met or its check is too weak or out of date to tell. Read the whole item in PLAN.md, the GOAL.md lines it serves, the Rulings in DIRECTION.md (if present), and the check with every script it calls. For each thing the item asks for (work to do, a diagnosis to write down, a check to add or tighten, a number to reach) find the code, note or real output that shows it is there; run a short command where reading does not settle it. Earlier work may well have met it: then it closes. Never edit, create or delete project files and never commit; scratch output goes under /tmp. At most about 12 tool calls, output piped through tail -40, no ./verify.sh. If everything asked for is there, write a file named QA-PASS with 2 to 4 lines: what shows it. Otherwise write a file named QA-FAIL with one to four lines: what the item asks for that is missing, and what the check does not test. Then stop."

// checkIsTheItem: items that ask for nothing beyond their check passing, so a pass needs no second look.
func checkIsTheItem(line string) bool {
	return strings.HasPrefix(line, "regression [") || strings.HasPrefix(line, coverageItem) || strings.Contains(line, suiteTag)
}

// readVerdict reads and removes a verdict file the model wrote. The model has write access, so it could leave a symlink
// to a secret that would then be committed into NOTES.md: only a small regular file is read, and the text is redacted.
func readVerdict(path string) string {
	defer os.Remove(path)
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, 4096))
	return redact.Redact(strings.TrimSpace(string(b)))
}

const triageEvery = 8 // greens between ground-truth triage runs

// leadIdle: the lead's last run changed only DIRECTION.md (or nothing); leadSkipped: a milestone close already skipped it since.
var leadIdle, leadSkipped bool

// leadPlanEmpty: this lead run also checks the goal (no unchecked items left), so it gets refine's longer timeout.
var leadPlanEmpty bool

const leadAgainNote = "\n\nThe lead session before you ran out of time and its edits are gone. Rule and edit first: settle the `[disputed]` and contradiction notes in PLAN.md and write DIRECTION.md, before any check that takes over a minute, and never wait for one."

// planEmptyNote: with no unchecked items left the lead also does what the refine session used to.
const planEmptyNote = "\n\nNo unchecked items remain in PLAN.md. Reconsider each blocked `- [!]` item using NOTES.md: if it is still needed, add a different approach as a new `- [ ]` item (leave the `- [!]` line). Every unmet GOAL.md success criterion or ACCEPTANCE.md milestone becomes one `- [ ]` item. A check whose only failing part is the release tag or release that exists only after a person merges (OpenLoop tags after the merge) counts as passing: the DONE gate re-runs it with that tag set. Only if every check you ran passes and every GOAL.md criterion is met, create a file named DONE with the evidence (each command and its key real output)."

// nextWork coalesces startup, scheduled and end-of-plan reviews. A lead that
// starts with work can prune the last item, but only an empty-plan review
// can claim DONE. Never run two empty-plan reviews for the same decision.
func nextWork(repo string, greens *int, log *logx.Logger) (string, int, error) {
	plan := repo + "/PLAN.md"
	if n := numberedPlan(plan); n > 0 {
		gitCommit(repo, "openloop: plan items as checkboxes")
		log.Log("PLAN.md: %d numbered items turned into `- [ ]` items", n)
	}
	line, idx, blocker, err := pickWork(plan)
	for err == nil && line != "" {
		if blocker == "" {
			waitAsked = false
		} else if !waitAsked {
			waitAsked = true
			if recheckBlocked(repo, plan, log) > 0 { // the blocker may be met by now
				line, idx, blocker, err = pickWork(plan)
				waitAsked = false
				continue
			}
			log.Log("every open item waits for blocked %s: the lead reopens it before they run", blocker)
			waitBlocker, *greens = blocker, triageEvery
		}
		if *greens < triageEvery {
			break
		}
		maybeTriage(repo, greens, log)
		waitBlocker, *greens = "", 0
		line, idx, blocker, err = pickWork(plan)
	}
	if err != nil || line != "" {
		return line, idx, err
	}
	log.Log("plan exhausted: the lead checks the goal and re-plans")
	*greens = triageEvery
	maybeTriage(repo, greens, log)
	line, idx, _, err = pickWork(plan)
	if line != "" && os.Remove(repo+"/DONE") == nil {
		gitCommit(repo, "openloop: DONE not trusted, triage found failing checks")
	}
	return line, idx, err
}

// maybeTriage turns failing ground-truth checks (test ROMs, reference-image compares, the evidence script) into narrow PLAN.md
// increments, so wrong output drives the plan instead of unit-test greens alone. It only edits PLAN.md/HINTS.md; the model still does the debugging.
// ticketRules: how the lead files user tickets (TICKETS.md) into the plan.
const ticketRules = `

TICKETS.md holds reports from the user (bug, feature, goal change), each with an urgency. They are part of the goal: a goal change wins where it contradicts GOAL.md. Read it after GOAL.md. For each open ` + "`- [ ] T<n>`" + ` ticket: decide where it fits and add 1-3 ` + "`- [ ]`" + ` increments to PLAN.md that name the ticket (e.g. "(T3)"): urgent above all other unchecked work; normal where it fits by dependency (a wrong CPU result before features that depend on it); low after the current milestone. A bug's first increment reproduces it with a check that fails now (added to CHECKS.md, compared against a reference, not against our own output; it drives the program as the reporter did: typed input one key at a time with a pause, never a whole line in one send); a bug's last increment is a ` + "`- [ ] [ux] re-check (T<n>): ...`" + ` in which a tester follows the report's own steps the way its reporter would and confirms the fault is gone; for a goal change, also update ACCEPTANCE.md. Then mark the ticket ` + "`- [~] T<n> ... -> <increment ids>`" + `. For each ` + "`- [~]`" + ` ticket whose increments are all done: run its check once; if it passes mark it ` + "`- [x]`" + `, otherwise add a new increment for what is still wrong. Only if a ticket is impossible or contradicts the goal outright, mark it ` + "`- [x] wontfix: <why>`" + `. Never delete a ticket or rewrite its text.`

func maybeTriage(repo string, greens *int, log *logx.Logger) {
	if os.Getenv("OPENLOOP_TRIAGE") == "off" || *greens < triageEvery {
		return
	}
	*greens = 0
	if n := archivePlan(repo, keepDone); n > 0 { // before the lead: it reads the whole plan
		gitCommit(repo, "openloop: archive finished plan items")
		log.Log("archived %d finished plan items to PLAN-archive.md", n)
	}
	writeStatePage(repo, log)       // before the lead: it plans from the page
	suite := suiteDigest(repo, log) // runs the suite at HEAD (cached per commit) so the sweep below sees it
	if suiteSweep(repo, repo+"/PLAN.md", log) {
		gitCommit(repo, "openloop: reference-suite sweep item")
	}
	h := gitHead(repo)
	prompt := fmt.Sprintf("You are the PROJECT LEAD for %s: you set direction and keep the plan honest, you do not debug. Read GOAL.md, ACCEPTANCE.md (if present), DIRECTION.md (if present, your previous note), wiki/INDEX.md and the wiki articles on the areas you plan (if present: the project's verified knowledge about the target; plan from its verified facts, never re-plan what it marks ruled out, and name the article in an item about that area), PLAN.md, the last 40 lines of NOTES.md and the last 40 lines of openloop.log. Run the project's ground-truth checks ONCE each, except those the loop already recorded (their results are at the end): the evidence script, and every reference check (test input, reference compare) named in ACCEPTANCE.md or PLAN.md that can run today (one command per check, output capped with head/tail; never repeat a command). Do not read source beyond one grep per question and do NOT edit any source or test file. Then edit PLAN.md only: (1) if the real program cannot yet run end to end on its real inputs (components built but not wired together, a stubbed CLI/runner, a skipped evidence step), insert ONE `- [ ]` increment at the top of the unchecked items that wires it up, naming the exact file and the command that must then run; (2) for each check that fails, add ONE `- [ ]` increment (skip it if an equivalent unchecked or blocked line already exists) naming the input or sub-test, the observed wrong output in a few words, and the command that must pass; if an existing `- [!]` blocked item is the root cause of a failing check (e.g. a recorded diagnosis nobody has fixed), add a NEW `- [ ]` increment for it with a smaller or different approach, placed ABOVE any unrelated unchecked work (a later feature such as audio must not queue ahead of a broken CPU/boot path); order them by dependency (CPU instruction tests before timing before PPU pictures). Plan items: "+milestoneRule+" The single increments you add above for one failing or weak check are such `- [ ] fix: ...` items; a missing or unmet milestone is added as a milestone item. Before adding an item that asks an external target (a ROM, hardware, a protocol, a third-party program) to do something, confirm in the references (REFERENCES.md, .git/openloop-ref/) or a trace you ran that the behaviour exists; if they contradict it, do not ask for it — rewrite the item to what the target really does and record the ruling. Ship an MVP first: the product runs end to end and a user can use it, however imperfectly (for an emulator: real programs run and can be played in the intended frontend). Correctness work goes ahead of the MVP only when it blocks it (the program crashes, cannot boot, or is unusable); exact conformance (pixel-exact test screens, edge-case quirks) and polish come after the MVP, so move such increments below the MVP work. If a failing check contradicts an increment already marked `- [x]` (older finished items are in PLAN-archive.md; grep it, never read it whole) (it passed its unit test but the real ROM breaks), add `- [ ] re-verify: <that increment> - <failing command and wrong output>` instead of trusting the old claim; a DONE file is an unproven claim until every check passes. If a test or check pins an exact golden (hash, frame, log) that this program recorded from its own output and the screen is known to be wrong (failure marks, or it differs from the reference), it blocks every partial fix: add ONE `- [ ]` increment at the top that turns it into a ratchet (the mismatch against the reference may not grow; lower the number as fixes land) instead of planning to re-record it later. Add at most ONE new `fix:`/`re-verify:`/`[ux]` item per run, and none while another unchecked item of those kinds exists: finish those first, and never restate a blocked `- [!]` item (or a part of it) as a new fix: a goal still unmet after a block is one milestone item with its own check, not a chain of small fixes. Leave `- [x]` and `- [!]` lines themselves unedited, with one exception: when the `(check: ...)` of a `- [x]` item can no longer pass on a correct product (it demanded a failure that ended when a later milestone closed, or what a later goal changed), correct that check yourself, now, in that line. Never plan an increment whose fix is an edit to PLAN.md: builders may not change it and the loop undoes it. If every check passes, change nothing. Judge the checks themselves too: a check that passes on a weak criterion (non-blank, exit 0, file exists, a count) proves little; if a milestone is only covered by such a check, add ONE `- [ ]` increment to strengthen it (compare against a known-good reference, assert exact values) and say in CHECKS.md (a short note after the bullet) which checks are weak. Also: (a) if CHECKS.md is missing (and no CHECKS.txt), create it as markdown, one bullet per ground-truth check that passes right now: `- **name**: `command`` (exit 0 = pass; a short sentence of what it proves may follow on the same line after the command), so later regressions can be found automatically; (b) if REFERENCES.md is missing, create it as markdown with up to 10 bullets, each an `https://` URL (optional `file name` in backticks after it, plus a few words on what it is) of primary documentation, test data and known-good traces for this target that you are sure exist. Prefer the spec or instruction-set reference itself as a raw text or markdown file (for example a raw.githubusercontent.com link to a README, opcode table or technical reference) over a repository landing page or an encyclopedia article; the opcode/instruction table is the single most useful file; the loop downloads them, you cannot. As lead you may also, in PLAN.md only: reorder unchecked items so dependency order holds, merge duplicates (several items that only verify the same test or lock the same ratchet entry become the last of them), merge an item that only adds a test which fails until a later item's fix into that fix item (verify.sh must pass after every item; a `reproduce` item for a user's ticket stays), delete unchecked items that no longer serve GOAL.md, and move work that depends on something still broken below the fix. Look for patterns in NOTES.md and the log: the same area failing again and again, many increments green while a ground-truth check still fails, polishing while a root cause is open; if you see one, change the plan to attack the cause. Resolve contradictions between the project files yourself; never leave one for a human (two checks in CHECKS.md that cannot both pass: retire the one GOAL.md no longer backs with a bullet `- **<old>** retired (superseded by <new>): <why, quoting GOAL.md>`, which holds only while <new> passes; a QA note saying 'needs a human ruling' or starting `contradiction:`, and a `[disputed]` note (a session found that item's premise false), is yours to rule on: when the evidence shows the asked-for behaviour does not exist, rewrite the unchecked item and its check to what the goal can really mean, and record the ruling; the target's own behaviour (its ROM or code, a spec, a trace the session ran) outranks your reading of the goal's wording: keep an item against such evidence only with stronger evidence of the same kind, never because the goal mentions the feature, since a goal that names a feature without saying when it shows (at start-up, or only after a key) does not say it shows at start-up). Precedence, highest first: HINTS.md sections marked 'from the web UI' (the human), DIRECTION.md, GOAL.md, ACCEPTANCE.md, PLAN.md, NOTES.md. Fix the lower-precedence file: you may edit ACCEPTANCE.md and PLAN.md (including its header text); never edit GOAL.md or HINTS.md. Tag each CHECKS.md bullet with the milestone it proves, e.g. `- **flags-ratchet** (M4): `cmd``. If evidence files do not follow `<check>.png / <check>.ref.png / <check>.txt`, add one increment to rename what the checks produce. Finally rewrite DIRECTION.md (plain markdown): `**Focus:**` the one thing the next increments must achieve and the command that proves it; `**Parked:**` what must not be started yet and why; `**Watch:**` the pattern you noticed, if any (at most 6 lines for these three); then `**Rulings:**`, your memory across runs: keep every earlier ruling bullet that still holds, word for word, and add one short bullet for each contradiction or decision you settled this time (what was decided and why), at most 10 bullets, dropping only rulings that no longer apply. Read the existing Rulings before planning and do not re-decide them, except one that sets aside a GOAL.md constraint (its stack, a library or file it says to use or commit): no ruling, reviewer rejection or loop rule outranks GOAL.md's constraints, so drop such a ruling and plan the work that meets the constraint. Every session reads DIRECTION.md first. Then stop.", repo)
	if openTickets(repo) > 0 {
		prompt += ticketRules
	}
	allowed := []string{"PLAN.md", "HINTS.md", "CHECKS.md", "REFERENCES.md", "DIRECTION.md", "ACCEPTANCE.md", "TICKETS.md"}
	leadPlanEmpty = false
	if l, _, _ := nextIncrement(repo + "/PLAN.md"); l == "" {
		// blocked items whose check passes now close on that evidence before the lead re-plans them: qwen8080's M3
		// items stayed [!] after a later fix resolved the z80doc wall they were blocked on
		recheckBlocked(repo, repo+"/PLAN.md", log)
		leadPlanEmpty = true
		prompt += planEmptyNote
		allowed = append(allowed, "DONE")
	}
	prompt += replanNote()
	prompt += suite // the sweep commit moved HEAD: reuse this run, not a second one
	prompt += toolDigest(repo)
	prompt += slowChecksDigest(repo)
	prompt += fmt.Sprintf(leadCheckLimitNote, checkTimeout)
	prompt += unreachableRule
	if missedBefore(repo, "") {
		prompt += sweepRule + causeRule
	}
	prompt += recordedChecksDigest(repo)
	defer os.Remove(commandsLog(repo)) // the next digest covers the sessions after this review
	if p := parkedRoots(repo); len(p) > 0 {
		prompt += "\n\nThe loop parked these plan lineages after too many attempts without closing them: " + strings.Join(p, ", ") + ". While other unchecked work remains, add no increments for them and do not reorder their blocked lines above other work."
	}
	prompt += leadStateNote(repo)
	prompt += laterNote(repo)
	prompt += waitNote()
	ok := runSession(repo, "lead", modelFor("lead", 0), prompt, log)
	if !ok && lastSessionTimedOut { // its ruling is asked for once: OpenGB's was lost, and the item ran on as it was (2026-12-23)
		gitReset(repo, h)
		log.Log("the lead ran out of time; it gets one more try")
		ok = runSession(repo, "lead", modelFor("lead", 0), prompt+leadAgainNote, log)
	}
	if !ok {
		gitReset(repo, h)
		log.Log("lead session failed")
		return
	}
	leadSkipped = false
	// one stray file must not cost the plan: OpenEmergence lost two whole lead runs to one, unnamed in the log (2026-12-22)
	if d := keepOnlyAllowed(repo, h, func(f string) bool { return contains(allowed, f) }, "openloop: lead"); len(d) > 0 {
		log.Log("lead: dropped its edits to %s (not the lead's to change)", strings.Join(d, ", "))
	}
	leadIdle = onlyTouches(changedFiles(repo, h), "DIRECTION.md")
	if n := dedupePlan(repo + "/PLAN.md"); n > 0 {
		log.Log("lead: dropped %d near-duplicate plan items", n)
	}
	gitCommit(repo, "openloop: lead")
	architectJudge(repo, h, log)
	if d, err := os.ReadFile(repo + "/DIRECTION.md"); err == nil {
		for _, l := range strings.Split(string(d), "\n") {
			if strings.Contains(l, "Focus") {
				log.Log("lead: %s", tail(redact.Redact(strings.TrimSpace(l)), 300))
				break
			}
		}
	}
}

// visionNote tells QA to look at frames the increment claims to draw: the models can read images, a pixel count cannot say
// "this is the IBM logo". Qwen4 misreads small pixel fonts, so what QA sees is supporting evidence, never the only ground for a reject.
// OPENLOOP_VISION=off drops it.
func visionNote() string {
	if os.Getenv("OPENLOOP_VISION") == "off" {
		return ""
	}
	return fmt.Sprintf(" (4b) If a claim is about what is on screen (a frame, screenshot, .ppm/.png file, or a terminal capture .txt drawn with ▀ ▄ █ blocks), LOOK at it: run `%s look FRAME [--before EARLIER_FRAME] [--ref REFERENCE_PICTURE] -o /tmp/qa-look.png` (the reference from .git/openloop-ref or REFERENCES.md when there is one; an earlier frame of the same run when the claim is that something moves or changes) and open /tmp/qa-look.png with the read tool. It shows the frames side by side, scaled up with a grid (a line every 8 pixels), the changed pixels in red, and prints the shapes on the frame with their positions, what moved, and how many pixels agree with the reference. Before looking, write down 2-4 yes/no questions the claim must pass (\"is the IBM logo complete, all three letters?\", \"did the paddle move right?\"); answer each from the picture and check each answer against the printed numbers. Reject on what you see only when the picture and the numbers agree; if you cannot view images, use the numbers alone and say so.", selfExe())
}
