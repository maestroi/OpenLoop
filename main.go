package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const maxFailures = 3
const maxRounds = 10
const maxAttempts = 2 // fail -> split -> fail -> block; each attempt can cost up to sessionTimeout
const sessionTimeout = 60 * time.Minute

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: openloop <repo-dir>")
		os.Exit(2)
	}
	repo := os.Args[1]
	planPath := repo + "/PLAN.md"
	excludeLog(repo)
	log := newLogger(repo + "/openloop.log")
	defer log.close()
	if gitDirty(repo) {
		fmt.Fprintln(os.Stderr, "repo has uncommitted changes; commit or stash first (openloop resets failed attempts)")
		os.Exit(1)
	}
	if b := ensureBranch(repo); b != "" {
		log.log("branch: %s (push remote: %s; set OPENLOOP_REMOTE=none to disable)", b, pushRemote())
	}
	if !preflight(repo, log) {
		os.Exit(1)
	}
	if l, _, _ := nextIncrement(planPath); l != "" {
		oneShot(repo, log, "tighten", "openloop: tighten plan", fmt.Sprintf("Read PLAN.md and NOTES.md (if present) in %s. Split every unchecked `- [ ]` increment that is bigger than one focused change (one file or one failing test, ~10 minutes for a small model) into smaller `- [ ]` increments. Do not touch `- [x]` or `- [!]` lines, do not reorder, do not add new scope. Edit PLAN.md only, then stop.", repo))
	}
	failures := 0
	rounds := 0
	attempts := map[string]int{}
	lastFail := ""
	for {
		line, idx, err := nextIncrement(planPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if line == "" {
			if rounds >= maxRounds {
				log.log("stopping after %d rounds", rounds)
				return
			}
			rounds++
			log.log("round %d: plan exhausted, refining", rounds)
			if !oneShot(repo, log, "refine", "openloop: refine plan", fmt.Sprintf("Read PLAN.md in %s. PLAN is done. Read GOAL.md and NOTES.md. Rewrite PLAN.md with the remaining `- [ ]` increments needed to reach that goal, or leave it with none if the goal is met, then stop.", repo)) {
				if failures++; failures >= maxFailures {
					log.log("too many failures, stopping")
					os.Exit(1)
				}
				continue
			}
			failures = 0
			if line, _, _ = nextIncrement(planPath); line == "" { // refinement produced nothing; bug-hunt
				if !oneShot(repo, log, "bug-hunt", "openloop: bug-hunt", fmt.Sprintf("Read GOAL.md and NOTES.md in %s. Run ./verify.sh and any checks GOAL.md names. Fix failures, commit, then stop.", repo)) {
					if failures++; failures >= maxFailures {
						log.log("too many failures, stopping")
						os.Exit(1)
					}
				}
			}
			continue
		}
		log.log("increment: %s", line)
		headBefore := gitHead(repo)
		prompt := fmt.Sprintf("Read PLAN.md in %s and the last 30 lines of NOTES.md (if present). Do the first unchecked increment: %s. Read TOOLS.md and run ./verify.sh. Commit if green, mark it done in PLAN.md, append 1-3 lines to NOTES.md (what you learned, dead ends), then stop. If tests fail, stop and report.%s", repo, line, lastFail)
		reason := ""
		if !runSession(repo, "increment", prompt, log) {
			reason = "session failed or timed out"
		} else if out, err := verify(repo); err != nil {
			reason = "verify.sh failed:\n" + out
		}
		if reason != "" {
			attempts[line]++
			log.log("attempt %d/%d failed: %s", attempts[line], maxAttempts, firstLines(reason, 4))
			gitReset(repo, headBefore)
			appendNote(repo, fmt.Sprintf("- [openloop] attempt %d on %q failed: %s", attempts[line], line, firstLines(tail(reason, 400), 3)))
			switch {
			case attempts[line] >= maxAttempts:
				log.log("blocked: %s", line)
				markBlocked(planPath, idx)
				gitCommit(repo, "openloop: blocked "+line)
				lastFail = ""
			case attempts[line] == maxAttempts-1:
				// too big for the model: split once, then take the last attempt (on the pieces if split worked)
				oneShot(repo, log, "split", "openloop: split increment", fmt.Sprintf("Increment %q in PLAN.md of %s failed twice; read NOTES.md for why. Replace that line with 2-4 much smaller `- [ ]` increments, each doable in one short session. Edit PLAN.md only, then stop.", line, repo))
				lastFail = "\n\nYour previous attempt was reverted. Failure:\n" + tail(reason, 2000)
			default:
				lastFail = "\n\nYour previous attempt was reverted. Failure:\n" + tail(reason, 2000)
			}
			continue
		}
		log.log("green: %s", line)
		lastFail = ""
		markDone(planPath, idx)
		gitCommit(repo, "openloop: "+line) // no-op if the session already committed everything
	}
}

// oneShot runs a non-increment session; commits on success, resets on failure.
func oneShot(repo string, log *logger, name, commitMsg, prompt string) bool {
	h := gitHead(repo)
	if !runSession(repo, name, prompt, log) {
		gitReset(repo, h)
		log.log("%s session failed", name)
		return false
	}
	gitCommit(repo, commitMsg)
	return true
}

// appendNote records a failure in NOTES.md (after reset, so it survives) and commits it.
func appendNote(repo, note string) {
	f, err := os.OpenFile(repo+"/NOTES.md", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return
	}
	fmt.Fprintln(f, redact(strings.ReplaceAll(note, "\n", " ")))
	f.Close()
	gitCommit(repo, "openloop: note")
}

func firstLines(s string, n int) string {
	l := strings.Split(strings.TrimSpace(s), "\n")
	if len(l) > n {
		l = l[len(l)-n:] // the tail is where errors are
	}
	return strings.Join(l, " | ")
}

// verify runs verify.sh, returning combined output.
func verify(repo string) (string, error) {
	var buf bytes.Buffer
	cmd := exec.Command("sh", "verify.sh")
	cmd.Dir = repo
	cmd.Stdout, cmd.Stderr = &buf, &buf
	err := cmd.Run()
	return buf.String(), err
}

func tail(s string, n int) string {
	if len(s) > n {
		return s[len(s)-n:]
	}
	return s
}

// gitReset discards everything since head, including untracked files (not openloop.log).
func gitReset(repo, head string) {
	exec.Command("git", "-C", repo, "reset", "--hard", head).Run()
	exec.Command("git", "-C", repo, "clean", "-fd", "-e", "openloop.log").Run()
}

// excludeLog hides openloop.log via .git/info/exclude (local, doesn't touch the repo's .gitignore).
func excludeLog(repo string) {
	out, err := exec.Command("git", "-C", repo, "rev-parse", "--path-format=absolute", "--git-path", "info/exclude").Output()
	if err != nil {
		return
	}
	p := strings.TrimSpace(string(out))
	if data, _ := os.ReadFile(p); strings.Contains(string(data), "openloop.log") {
		return
	}
	os.MkdirAll(filepath.Dir(p), 0755)
	if f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644); err == nil {
		fmt.Fprintln(f, "openloop.log")
		f.Close()
	}
}

func gitDirty(repo string) bool {
	out, _ := exec.Command("git", "-C", repo, "status", "--porcelain").Output()
	return len(strings.TrimSpace(string(out))) > 0
}

func markBlocked(path string, idx int) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	lines := strings.Split(string(data), "\n")
	if idx < 0 || idx >= len(lines) {
		return
	}
	lines[idx] = strings.Replace(lines[idx], "- [ ]", "- [!]", 1)
	os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0644)
}

// goalFile is the repo's existing goal file (goal.md, GOALS.md, ... any case) or GOAL.md.
var goalFile = "GOAL.md"

func findGoal(repo string) string {
	ents, _ := os.ReadDir(repo)
	for _, e := range ents {
		if n := strings.ToLower(e.Name()); n == "goal.md" || n == "goals.md" {
			return e.Name()
		}
	}
	return "GOAL.md"
}

func preflight(repo string, log *logger) bool {
	steps := []struct{ file, prompt string }{
		{"verify.sh", "Investigate the repo at %s: detect language(s), build system, test runner, linter/formatter, and how to run it. Write TOOLS.md noting these (commands, versions needed, gotchas). Then write an executable verify.sh (sh, set -e) that runs this repo's own build/check + tests (+ lint if cheap) and exits non-zero on failure. Run it once to confirm it works. Then stop."},
		{"GOAL.md", "Read the repo at %s (README, code, git log). Write GOAL.md: '# Goal' one sentence; '## Success looks like' 2-4 checkable outcomes; '## Non-goals'; '## Constraints'. Max 20 lines. Then stop."},
		{"PLAN.md", "Read GOAL.md in %s. Write PLAN.md: small ordered increments as `- [ ]` checkboxes that reach the goal. Each must be one focused change a small model can finish and verify in about 10 minutes (one file or one failing test), never a whole subsystem. Then stop."},
	}
	goalFile = findGoal(repo)
	for _, s := range steps {
		if s.file == "GOAL.md" {
			s.file = goalFile
		}
		if _, err := os.Stat(repo + "/" + s.file); err == nil {
			continue
		}
		log.log("%s missing, bootstrapping", s.file)
		if !runSession(repo, "bootstrap "+s.file, fmt.Sprintf(s.prompt, repo), log) {
			log.log("bootstrap of %s failed", s.file)
			return false
		}
		if _, err := os.Stat(repo + "/" + s.file); err != nil {
			log.log("%s still missing after bootstrap", s.file)
			return false
		}
		// commit now so a later reset can't eat bootstrapped files
		for _, f := range []string{s.file, "TOOLS.md"} {
			exec.Command("git", "-C", repo, "add", "--", f).Run()
		}
		exec.Command("git", "-C", repo, "commit", "-m", "openloop: bootstrap "+s.file).Run()
	}
	return true
}

// runSession runs opencode with JSON events and logs one summary line:
// steps, tools, peak context, compactions, output tok/s. Agent text is not echoed.
func runSession(repo, name, prompt string, log *logger) bool {
	prompt = strings.ReplaceAll(prompt, "GOAL.md", goalFile) // ponytail: prompts say GOAL.md; swap in the repo's actual name
	ctx, cancel := context.WithTimeout(context.Background(), sessionTimeout)
	defer cancel() // ponytail: kills opencode only, not grandchildren; use process group if orphans appear
	cmd := exec.CommandContext(ctx, "opencode", "run", "--model", "qwen3.8-27b/caveling-2-mini", "--format", "json", "--auto", prompt)
	cmd.Dir = repo
	var errBuf bytes.Buffer
	cmd.Stderr = &errBuf
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		log.log("could not start opencode")
		return false
	}
	st := readEvents(out, log)
	err = cmd.Wait()
	log.log("%s %s | %s", name, st.elapsed(), st)
	if err != nil {
		log.log("%s error: %v %s", name, err, firstLines(tail(errBuf.String(), 500), 3))
		return false
	}
	return true
}

func gitHead(repo string) string {
	out, err := exec.Command("git", "-C", repo, "rev-parse", "HEAD").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func gitCommit(repo, msg string) {
	add := exec.Command("git", "-C", repo, "add", "-A") // quiet: the log lines already say what happened
	add.Run()
	unstageSecrets(repo)
	commit := exec.Command("git", "-C", repo, "commit", "-m", redact(msg))
	commit.Run()
	gitPush(repo)
}

// ensureBranch moves work onto openloop/<date> (unless already on an openloop/ branch)
// so auto-commits, resets and pushes never touch the user's branch.
func ensureBranch(repo string) string {
	cur, _ := exec.Command("git", "-C", repo, "symbolic-ref", "--short", "HEAD").Output()
	if b := strings.TrimSpace(string(cur)); strings.HasPrefix(b, "openloop/") {
		return b
	}
	name := "openloop/" + time.Now().Format("2006-01-02")
	if exec.Command("git", "-C", repo, "checkout", "-b", name).Run() != nil &&
		exec.Command("git", "-C", repo, "checkout", name).Run() != nil {
		return ""
	}
	return name
}

var secretName = regexp.MustCompile(`(?i)(^|/)(\.env(\..*)?|id_(rsa|ed25519|ecdsa)|.*\.(pem|key|p12|pfx)|credentials(\.json)?|\.npmrc|\.netrc|openloop\.log)$`)

// unstageSecrets keeps sensitive files (and openloop.log, even if excludeLog failed or the repo tracks it) out of auto-commits.
func unstageSecrets(repo string) {
	out, _ := exec.Command("git", "-C", repo, "diff", "--cached", "--name-only", "-z").Output()
	for _, f := range strings.Split(string(out), "\x00") {
		if f != "" && secretName.MatchString(f) {
			exec.Command("git", "-C", repo, "reset", "-q", "--", ":(literal)"+f).Run()
			fmt.Fprintf(os.Stderr, "WARN not committing likely secret: %q\n", f)
		}
	}
}

var (
	secretVal  = regexp.MustCompile(`(?i)((?:key|token|secret|passw(?:or)?d|auth)\w*["']?\s*[=:]\s*)("[^"]*"|'[^']*'|\S+)`)
	bearerVal  = regexp.MustCompile(`(?i)\b(bearer|basic)\s+[^\s"']+`)
	urlUserinf = regexp.MustCompile(`(\w+://)[^/\s@]+@`)
)

// redact masks credentials in text before it is written to NOTES.md or a commit message.
// Best-effort regexes: unusual formats can slip through.
func redact(s string) string {
	s = bearerVal.ReplaceAllString(s, "${1} [redacted]")
	s = urlUserinf.ReplaceAllString(s, "${1}[redacted]@")
	return secretVal.ReplaceAllString(s, "${1}[redacted]")
}

func pushRemote() string {
	if r := os.Getenv("OPENLOOP_REMOTE"); r != "" { // "none" disables pushing
		return r
	}
	return "origin"
}

var pushWarned bool

// gitPush is best-effort backup of the openloop branch: no remote or a failure only warns once.
// Never force; only ever pushes an openloop/ branch.
func gitPush(repo string) {
	cur, _ := exec.Command("git", "-C", repo, "symbolic-ref", "--short", "HEAD").Output()
	branch := strings.TrimSpace(string(cur))
	remote := pushRemote()
	if !strings.HasPrefix(branch, "openloop/") || remote == "none" ||
		exec.Command("git", "-C", repo, "remote", "get-url", remote).Run() != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "git", "-C", repo, "push", "-u", remote, branch).CombinedOutput(); err != nil && !pushWarned {
		pushWarned = true
		fmt.Fprintf(os.Stderr, "WARN push to %s failed (further failures silent): %s\n", remote, firstLines(string(out), 2))
	}
}

func nextIncrement(path string) (string, int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", -1, err
	}
	lines := strings.Split(string(data), "\n")
	for i, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "- [ ]") {
			return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "- [ ]")), i, nil
		}
	}
	return "", -1, nil
}

func markDone(path string, idx int) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	lines := strings.Split(string(data), "\n")
	if idx < 0 || idx >= len(lines) {
		return
	}
	lines[idx] = strings.Replace(lines[idx], "- [ ]", "- [x]", 1)
	os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0644)
}
