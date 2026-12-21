package app

import (
	"encoding/json"
	"fmt"
	"openloop/internal/logx"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const goalsNote = " goals/ holds this project's finished goals (goals/NN-<name>/GOAL.md, PLAN.md, RESULT.md): grep it when history matters, never read it whole, and never treat its milestones as the current ones."

var goalDirRe = regexp.MustCompile(`^\d{2}-[a-z0-9-]+$`)

var goalFiles = []string{"GOAL.md", "REFERENCES.md", "ACCEPTANCE.md", "PLAN.md", "PLAN-archive.md", "HINTS.md", "DIRECTION.md"}

// goalSlug lowercases s, turns each run of non-[a-z0-9] into one "-", trims "-", cuts to 30 chars; empty → "goal".
func goalSlug(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	dash := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
			continue
		}
		if !dash {
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 30 {
		out = out[:30]
		out = strings.TrimRight(out, "-")
	}
	if out == "" {
		return "goal"
	}
	return out
}

// goalDirs returns absolute paths of repo/goals/NN-* directories matching ^\d{2}-[a-z0-9-]+$, sorted.
func goalDirs(repo string) []string {
	entries, err := os.ReadDir(filepath.Join(repo, "goals"))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() || !goalDirRe.MatchString(e.Name()) {
			continue
		}
		out = append(out, filepath.Join(repo, "goals", e.Name()))
	}
	sort.Strings(out)
	return out
}

// nextGoalNumber is 1 + the highest NN among goalDirs (1 when none).
func nextGoalNumber(repo string) int {
	max := 0
	for _, d := range goalDirs(repo) {
		n, err := strconv.Atoi(filepath.Base(d)[:2])
		if err == nil && n > max {
			max = n
		}
	}
	return max + 1
}

// firstGoalLine is the first non-heading, non-empty line of GOAL.md (the title used for the slug).
func firstGoalLine(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		return line
	}
	return ""
}

func gitRun(repo string, args ...string) error {
	cmd := exec.Command("git", append([]string{"-C", repo, "-c", "core.hooksPath=/dev/null"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("git %v: %s", args, out)
	}
	return nil
}

// defaultBranch is the remote's HEAD branch name (same lookup as finish in review.go).
func defaultBranch(repo string) string {
	remote := pushRemote()
	base := strings.TrimPrefix(gitOut(repo, "symbolic-ref", "--short", "refs/remotes/"+remote+"/HEAD"), remote+"/")
	if base != "" {
		return base
	}
	c := exec.Command("gh", "repo", "view", "--json", "defaultBranchRef", "--jq", ".defaultBranchRef.name")
	c.Dir = repo
	out, _ := c.Output()
	return strings.TrimSpace(string(out))
}

// resultNote builds RESULT.md for an archived goal.
func resultNote(repo, branch, prURL string) string {
	if prURL == "" {
		prURL = "none"
	}
	rangeSpec := "HEAD"
	if remote, def := pushRemote(), defaultBranch(repo); remote != "none" && def != "" {
		rangeSpec = remote + "/" + def + ".." + branch
	}
	subjects := gitOut(repo, "log", "--format=%s", "--reverse", rangeSpec)
	commits := 0
	if subjects != "" {
		commits = len(strings.Split(subjects, "\n"))
	}
	return fmt.Sprintf("# Result\n\nFinished: %s\nBranch: %s\nPR: %s\n\n%s",
		time.Now().Format("2006-01-02"), branch, prURL, prSummary(planWithArchive(repo), commits))
}

// startNextGoal archives the current goal under goals/NN-slug and starts the next on a new openloop/ branch.
func startNextGoal(repo, goalDir string) (string, error) {
	if gitDirty(repo) {
		return "", fmt.Errorf("repo has uncommitted changes; commit or stash first")
	}
	if _, err := os.Stat(runMarker(repo)); err == nil { // callers hold the checkout lock (lockCheckout) around this
		return "", fmt.Errorf("loop is running; stop it before starting the next goal")
	}
	newGoalPath := filepath.Join(goalDir, "GOAL.md")
	if _, err := os.Stat(newGoalPath); err != nil {
		return "", fmt.Errorf("missing %s", newGoalPath)
	}

	oldSlug := goalSlug(firstGoalLine(filepath.Join(repo, "GOAL.md")))
	nn := nextGoalNumber(repo)
	folderName := fmt.Sprintf("%02d-%s", nn, oldSlug)
	folder := filepath.Join(repo, "goals", folderName)

	oldBranch := gitOut(repo, "symbolic-ref", "--short", "HEAD")
	if oldBranch == "" {
		return "", fmt.Errorf("not on a branch")
	}

	merged, prURL := goalPR(repo, oldBranch)

	// Capture RESULT.md before moving PLAN files (planWithArchive reads the root).
	note := resultNote(repo, oldBranch, prURL)

	if err := os.MkdirAll(folder, 0755); err != nil {
		return "", err
	}
	for _, f := range goalFiles {
		src := filepath.Join(repo, f)
		if _, err := os.Stat(src); err != nil {
			continue
		}
		if f == "PLAN-archive.md" {
			arch, _ := os.ReadFile(src)
			planPath := filepath.Join(folder, "PLAN.md")
			existing, _ := os.ReadFile(planPath)
			var combined []byte
			if len(arch) > 0 {
				combined = append(combined, arch...)
				if arch[len(arch)-1] != '\n' {
					combined = append(combined, '\n')
				}
			}
			combined = append(combined, existing...)
			if err := os.WriteFile(planPath, combined, 0644); err != nil {
				return "", err
			}
			if err := gitRun(repo, "rm", "-q", "--", f); err != nil {
				// untracked: just remove
				os.Remove(src)
			}
			continue
		}
		if err := gitRun(repo, "mv", "--", f, filepath.Join("goals", folderName, f)); err != nil {
			// untracked fallback
			if err := os.Rename(src, filepath.Join(folder, f)); err != nil {
				return "", err
			}
		}
	}
	if err := os.WriteFile(filepath.Join(folder, "RESULT.md"), []byte(note), 0644); err != nil {
		return "", err
	}
	for _, f := range []string{"DONE", "MILESTONE-MET"} {
		if gitOut(repo, "ls-files", "--", f) != "" {
			gitRun(repo, "rm", "-q", "--", f)
		} else {
			os.Remove(filepath.Join(repo, f))
		}
	}

	gitCommit(repo, "goal: archive "+oldSlug)
	if merged { // after the commit: its network calls must never leave a half-archived tree (qwen8080 2026-12-14)
		tagMergedGoal(repo, "", nil)
	}
	if _, err := os.Stat(folder); err != nil {
		return "", fmt.Errorf("archive commit did not land: %s missing", folder)
	}
	if _, err := os.Stat(filepath.Join(repo, "GOAL.md")); err == nil {
		return "", fmt.Errorf("archive commit did not land: GOAL.md still at repo root")
	}
	return startArchivedGoal(repo, goalDir, oldBranch, folderName, merged)
}

// goalPR fetches and reports whether branch's PR is merged, and its URL (see prMerged).
func goalPR(repo, branch string) (merged bool, url string) {
	if remote := pushRemote(); remote != "none" {
		exec.Command("git", "-C", repo, "fetch", "-q", remote).Run()
	}
	c := exec.Command("gh", "pr", "list", "--head", branch, "--state", "merged", "--json", "state,url", "--jq", `.[0]|.state+" "+.url`)
	c.Dir = repo
	if out, err := c.Output(); err == nil {
		parts := strings.SplitN(strings.TrimSpace(string(out)), " ", 2)
		merged = parts[0] == "MERGED"
		if len(parts) > 1 {
			url = parts[1]
		}
	}
	return merged, url
}

// startArchivedGoal is the part of a goal start after the archive commit (HEAD, on oldBranch): the new branch and the
// goal commit. resumeGoalStart calls it for a start cut off right after the archive.
func startArchivedGoal(repo, goalDir, oldBranch, folderName string, merged bool) (string, error) {
	newGoalPath := filepath.Join(goalDir, "GOAL.md")
	remote, def := pushRemote(), defaultBranch(repo)
	base := oldBranch
	if merged && def != "" && remote != "none" {
		base = remote + "/" + def
	}
	archived := func(err error) error {
		return fmt.Errorf("archive commit already landed; %w", err)
	}

	newSlug := goalSlug(firstGoalLine(newGoalPath))
	stem := "openloop/" + time.Now().Format("2006-01-02") + "-" + newSlug
	newBranch, err := checkoutNewGoalBranch(repo, stem, base)
	if err != nil {
		return "", archived(err)
	}
	if merged && def != "" && remote != "none" {
		// Branch from default: bring the archive tree over from the old run branch.
		// origin/<default> still has the pre-archive root goal files; drop them.
		if err := gitRun(repo, "checkout", oldBranch, "--", "goals/"); err != nil {
			return "", archived(err)
		}
		for _, f := range append(append([]string{}, goalFiles...), "DONE", "MILESTONE-MET", "RESULT.md") {
			if gitOut(repo, "ls-files", "--", f) != "" {
				gitRun(repo, "rm", "-qf", "--", f)
			} else {
				os.Remove(filepath.Join(repo, f))
			}
		}
	}

	for _, f := range []string{"GOAL.md", "REFERENCES.md", "LICENSES.md"} {
		src := filepath.Join(goalDir, f)
		if _, err := os.Stat(src); err != nil {
			continue
		}
		b, err := os.ReadFile(src)
		if err != nil {
			return "", archived(err)
		}
		if err := os.WriteFile(filepath.Join(repo, f), b, 0644); err != nil {
			return "", archived(err)
		}
	}
	gitCommit(repo, "goal: "+newSlug)

	moveEvidence(repo, folderName)
	return newBranch, nil
}

// resumeGoalStart finishes a goal start the controller recorded before it began (from: "<branch>@<sha>", the approved
// tip) and that was cut off, and returns the new goal's branch. The step it stopped after is read from the repo:
// nothing archived yet, archive committed, new branch made without its goal commit, or goal commit landed. Anything
// else means the repo moved on, and a person finishes it.
func resumeGoalStart(repo, goalDir, from string) (string, error) {
	oldBranch, sha, _ := strings.Cut(from, "@")
	if oldBranch == "" || sha == "" {
		return "", fmt.Errorf("no recorded starting point for the goal start")
	}
	git := func(args ...string) error {
		out, err := exec.Command("git", append([]string{"-C", repo, "-c", "core.hooksPath=/dev/null"}, args...)...).CombinedOutput()
		if err != nil {
			return fmt.Errorf("git %s: %v: %s", args[0], err, firstLines(string(out), 2))
		}
		return nil
	}
	cur := currentBranch(repo)
	if cur != oldBranch && halfStarted(repo, cur, goalDir) { // only the .env, the queue and the loop start are missing
		tagMergedGoal(repo, oldBranch, nil)
		moveEvidence(repo, filepath.Base(lastOf(goalDirs(repo))))
		return cur, nil
	}
	if cur != oldBranch { // the new branch exists but its goal commit never landed: drop it, back to the archive
		if !strings.HasPrefix(cur, "openloop/") {
			return "", fmt.Errorf("on %q, neither the recorded branch %s nor a new goal branch", cur, oldBranch)
		}
		// only a branch with nothing of its own: at the archive commit (or behind it), or at the default branch it was cut from
		def := pushRemote() + "/" + defaultBranch(repo)
		if gitRun(repo, "merge-base", "--is-ancestor", "HEAD", oldBranch) != nil && (defaultBranch(repo) == "" || gitHead(repo) != gitOut(repo, "rev-parse", def)) {
			return "", fmt.Errorf("%s has commits of its own; not dropping it, finish the goal start by hand", cur)
		}
		if err := git("checkout", "-q", "-f", oldBranch); err != nil {
			return "", err
		}
		if err := git("branch", "-D", cur); err != nil {
			return "", err
		}
	}
	head := gitHead(repo)
	switch {
	case head == sha: // cut off before the archive commit: put back whatever it had moved, then start over
		if err := git("reset", "-q", "--hard", sha); err != nil {
			return "", err
		}
		if err := git("clean", "-qfd", "-e", "openloop.log"); err != nil {
			return "", err
		}
		return startNextGoal(repo, goalDir)
	case gitOut(repo, "rev-parse", "HEAD^") == sha && strings.HasPrefix(gitOut(repo, "log", "-1", "--format=%s"), "goal: archive "):
		if err := git("reset", "-q", "--hard", "HEAD"); err != nil {
			return "", err
		}
		folder := ""
		for _, f := range strings.Split(gitOut(repo, "show", "--name-only", "--format=", "HEAD"), "\n") {
			if rest, ok := strings.CutPrefix(f, "goals/"); ok {
				folder, _, _ = strings.Cut(rest, "/")
				break
			}
		}
		if folder == "" {
			return "", fmt.Errorf("the archive commit names no goals/ folder")
		}
		tagMergedGoal(repo, oldBranch, nil)
		merged, _ := goalPR(repo, oldBranch)
		return startArchivedGoal(repo, goalDir, oldBranch, folder, merged)
	}
	return "", fmt.Errorf("the repo moved on since the recorded goal start (HEAD %.7s, recorded %.7s on %s); finish it by hand", head, sha, oldBranch)
}

// checkoutNewGoalBranch creates openloop/<date>-<slug>, or -<n> if that name is taken (cap 50).
func checkoutNewGoalBranch(repo, stem, base string) (string, error) {
	var last error
	for n := 1; n <= 50; n++ {
		name := stem
		if n > 1 {
			name = fmt.Sprintf("%s-%d", stem, n)
		}
		if err := gitRun(repo, "checkout", "-b", name, base); err == nil {
			return name, nil
		} else {
			last = err
		}
	}
	return "", fmt.Errorf("no free branch name under %s: %w", stem, last)
}

var cargoVersionRe = regexp.MustCompile(`(?m)^version\s*=\s*"([^"]+)"`)

// projectVersion reads version from Cargo.toml ([package] or [workspace.package]) or package.json; "" when none.
// projectVersion reads the version from the working tree, or from commit rev when rev is set.
// passesOnceTagged: cmd fails now but passes once the release tag OpenLoop places after the merge exists (v<version> on
// HEAD, set locally only while cmd runs). Such a check is met as far as the loop can go: the merge is a person's step
// (qwen8080 2026-12-16: about 8h of sessions on an M7 gate whose one red clause was that tag).
// ponytail: a check reading the remote's tags (ls-remote) still fails here; teach it the remote when one does.
func passesOnceTagged(repo, cmd string) bool {
	return withReleaseTag(repo, func(string) bool { return runCheck(repo, cmd) })
}

// Remove the temporary local tag before the loop moves to another check.
func withReleaseTag(repo string, check func(tag string) bool) bool {
	v := projectVersion(repo, "")
	if v == "" {
		return false
	}
	tag := "v" + v
	if exec.Command("git", "-C", repo, "rev-parse", "-q", "--verify", "refs/tags/"+tag).Run() == nil {
		return false // the tag is there already: the check fails for another reason
	}
	if exec.Command("git", "-C", repo, "tag", tag).Run() != nil {
		return false
	}
	defer exec.Command("git", "-C", repo, "tag", "-d", tag).Run()
	return check(tag)
}

func projectVersion(repo, rev string) string {
	read := func(f string) ([]byte, error) {
		if rev == "" {
			return os.ReadFile(filepath.Join(repo, f))
		}
		return exec.Command("git", "-C", repo, "show", rev+":"+f).Output()
	}
	if b, err := read("Cargo.toml"); err == nil {
		inPkg := false
		for _, line := range strings.Split(string(b), "\n") {
			trim := strings.TrimSpace(line)
			if strings.HasPrefix(trim, "[") {
				inPkg = trim == "[package]" || trim == "[workspace.package]"
				continue
			}
			if !inPkg {
				continue
			}
			if m := cargoVersionRe.FindStringSubmatch(line); m != nil {
				return m[1]
			}
		}
	}
	if b, err := read("package.json"); err == nil {
		var m map[string]interface{}
		if json.Unmarshal(b, &m) == nil {
			if v, ok := m["version"].(string); ok {
				return v
			}
		}
	}
	// a plain VERSION file (Go and other projects without a manifest version): OpenEmergence's 0.1.0 and 0.2.0 went out
	// as goal-01/goal-02, which its v* release workflow never builds
	if b, err := read("VERSION"); err == nil {
		v := strings.TrimPrefix(strings.TrimSpace(strings.SplitN(string(b), "\n", 2)[0]), "v")
		if versionFileRe.MatchString(v) {
			return v
		}
	}
	return ""
}

var versionFileRe = regexp.MustCompile(`^\d+\.\d+\.\d+([-+][0-9A-Za-z.-]+)?$`)

// tagMergedGoal tags the merge commit of branch's merged PR ("" = the current branch) and pushes it; the version is the
// one in the merge commit. A goal's branch is passed when the repo has already moved on to the next goal: the tagging
// at goal start was cut off once and qwen8080's v0.2.0 was never released (2026-12-14).
// Returns the tag name pushed, or "" when skipped.
func tagMergedGoal(repo, branch string, log *logx.Logger) string {
	remote := pushRemote()
	if remote == "none" {
		return ""
	}
	current := gitOut(repo, "symbolic-ref", "--short", "HEAD")
	if branch == "" {
		branch = current
	}
	if branch == "" {
		return ""
	}
	c := exec.Command("gh", "pr", "list", "--state", "merged", "--head", branch, "--json", "mergeCommit", "--jq", ".[0].mergeCommit.oid")
	c.Dir = repo
	out, err := c.Output()
	if err != nil {
		return ""
	}
	mergeSHA := strings.TrimSpace(string(out))
	if mergeSHA == "" || mergeSHA == "null" {
		return ""
	}

	nn := nextGoalNumber(repo)
	// Mid-startNextGoal the current goal is already under goals/, so nn is one past it.
	if _, err := os.Stat(filepath.Join(repo, "GOAL.md")); err != nil || branch != current { // or that goal is archived already
		nn--
	}
	if nn < 1 {
		nn = 1
	}
	// Merge commit may only exist on the remote until we fetch (loop start has no prior fetch).
	exec.Command("git", "-C", repo, "fetch", "-q", remote).Run()
	goalTag := fmt.Sprintf("goal-%02d", nn)
	tag := goalTag
	v := projectVersion(repo, mergeSHA)
	if v == "" && branch == current {
		v = projectVersion(repo, "")
	}
	if v != "" {
		tag = "v" + v
	}
	// remoteTag: the commit a tag on the remote points at ("" when absent)
	remoteTag := func(t string) string {
		out, _ := exec.Command("git", "-C", repo, "ls-remote", "--tags", remote, "refs/tags/"+t, "refs/tags/"+t+"^{}").Output()
		f := strings.Fields(string(out))
		if len(f) >= 2 {
			return f[len(f)-2] // the peeled ^{} line comes last for an annotated tag
		}
		return ""
	}
	if at := remoteTag(tag); at == mergeSHA {
		return "" // this merge is released already
	} else if at != "" && tag != goalTag {
		// the version was not bumped for this goal: release it as goal-NN rather than not at all
		tag = goalTag
		if at := remoteTag(tag); at != "" {
			return ""
		}
	} else if at != "" {
		return ""
	}

	// -f: the remote lacks the tag (checked above), so a local one is a leftover, e.g. the DONE gate's temporary
	// release tag from a run that was cut off; it must not block the real release.
	if err := gitRun(repo, "tag", "-f", tag, mergeSHA); err != nil {
		if log != nil {
			log.Log("release %s: tagging failed: %v", tag, err)
		}
		return ""
	}
	push := exec.Command("git", "-C", repo, "-c", "core.hooksPath=/dev/null", "push", remote, tag)
	if err := push.Run(); err != nil {
		exec.Command("git", "-C", repo, "tag", "-d", tag).Run()
		return ""
	}
	if log != nil {
		log.Log("released %s (goal PR merged)", tag)
	}
	return tag
}

// moveEvidence relocates files sitting directly in .git/openloop-evidence/ into
// .git/openloop-evidence/goals/NN-slug/ so the new goal starts with an empty evidence folder.
func moveEvidence(repo, folderName string) {
	ev := gitSub(repo, "openloop-evidence")
	ents, err := os.ReadDir(ev)
	if err != nil {
		return
	}
	dest := filepath.Join(ev, "goals", folderName)
	moved := false
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		if !moved {
			if err := os.MkdirAll(dest, 0755); err != nil {
				return
			}
			moved = true
		}
		_ = os.Rename(filepath.Join(ev, e.Name()), filepath.Join(dest, e.Name()))
	}
}
