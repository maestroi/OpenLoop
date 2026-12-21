package app

import (
	"openloop/internal/logx"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var usedNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,40}$`)
var upstreamOpenRe = regexp.MustCompile(`^- \[ \] ([a-z0-9-]+): (.+)$`)

const (
	toolsBegin = "<!-- openloop:uses -->"
	toolsEnd   = "<!-- /openloop:uses -->"

	upstreamNote = " If a tool from a used project (TOOLS.md, .git/openloop-tools/) behaves wrongly, do not work around it silently: add one line to UPSTREAM.md: `- [ ] <project>: <title> | repro: <command> | expected: ... | got: ...`, park the blocked work as `later:` in NOTES.md and go on. Never edit the other project."
)

// projectsDir is where <name>.env files live.
func projectsDir() string {
	if d := os.Getenv("OPENLOOP_PROJECTS_DIR"); d != "" {
		return d
	}
	cfg, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(cfg, "openloop", "projects")
}

// projectEnv parses projectsDir()/<name>.env as KEY=VALUE lines.
func projectEnv(name string) map[string]string {
	data, err := os.ReadFile(filepath.Join(projectsDir(), name+".env"))
	if err != nil {
		return map[string]string{}
	}
	return parseEnv(string(data))
}

// usedProjects lists OPENLOOP_USES names that match usedNameRe.
func usedProjects() []string {
	raw := os.Getenv("OPENLOOP_USES")
	if raw == "" {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, p := range strings.Split(raw, ",") {
		p = strings.TrimSpace(p)
		if p == "" || !usedNameRe.MatchString(p) || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

// slugFromRemoteURL is owner/name from a GitHub remote URL, or "".
func slugFromRemoteURL(url string) string {
	if m := ghSlugRe.FindStringSubmatch(strings.TrimSpace(url)); m != nil {
		return m[1]
	}
	return ""
}

// refreshTools downloads latest linux release binaries of OPENLOOP_USES projects into
// .git/openloop-tools/<p>/ and rewrites the TOOLS.md uses block.
func refreshTools(repo string, log *logx.Logger) {
	ps := usedProjects()
	if len(ps) == 0 {
		return
	}
	var lines []string
	for _, p := range ps {
		line := refreshOneTool(repo, p, log)
		lines = append(lines, line)
	}
	block := strings.Join(lines, "\n") + "\n"
	if rewriteToolsMD(repo, block) {
		gitCommit(repo, "openloop: tools from used projects")
		if log != nil {
			log.Log("tools: refreshed used projects")
		}
	}
}

func toolsMDLine(p, tag, bin string) string {
	return "- " + p + " " + tag + ": .git/openloop-tools/" + p + "/" + bin +
		" (its README is next to it; report its bugs in UPSTREAM.md)"
}

// keepPriorToolLine keeps an older binary's TOOLS.md line when a newer download fails.
func keepPriorToolLine(p, dir string, prevVer []byte) (string, bool) {
	bin := toolsBinaryName(dir)
	old := strings.TrimSpace(string(prevVer))
	if bin == "" || old == "" {
		return "", false
	}
	return toolsMDLine(p, old, bin), true
}

func refreshOneTool(repo, p string, log *logx.Logger) string {
	env := projectEnv(p)
	slug := slugFromRemoteURL(env["PROJECT_REMOTE_URL"])
	if slug == "" {
		if log != nil {
			log.Log("tools: %s: no PROJECT_REMOTE_URL", p)
		}
		return "- " + p + ": no release yet"
	}
	out, err := exec.Command("gh", "release", "view", "-R", slug, "--json", "tagName", "--jq", ".tagName").Output()
	tag := strings.TrimSpace(string(out))
	if err != nil || tag == "" {
		return "- " + p + ": no release yet"
	}
	toolsRoot := filepath.Join(repo, ".git", "openloop-tools")
	dir := filepath.Join(toolsRoot, p)
	verPath := filepath.Join(dir, "VERSION")
	prev, _ := os.ReadFile(verPath)
	if strings.TrimSpace(string(prev)) == tag {
		if bin := toolsBinaryName(dir); bin != "" {
			return toolsMDLine(p, tag, bin)
		}
		// VERSION pinned without a binary: retry download below.
	}

	os.MkdirAll(toolsRoot, 0755)
	tmp, err := os.MkdirTemp(toolsRoot, p+".tmp-")
	if err != nil {
		if log != nil {
			log.Log("tools: %s: temp dir: %v", p, err)
		}
		if line, ok := keepPriorToolLine(p, dir, prev); ok {
			return line
		}
		return "- " + p + " " + tag + ": download failed (no linux binary)"
	}
	cmd := exec.Command("gh", "release", "download", tag, "-R", slug, // the tag looked up above, not whatever is latest now (OL-25)
		"--pattern", "*linux*", "--pattern", "README*",
		"-D", tmp, "--clobber")
	dlErr := cmd.Run()
	chmodToolsBinaries(tmp)
	bin := toolsBinaryName(tmp)
	if dlErr != nil || bin == "" {
		os.RemoveAll(tmp)
		if log != nil {
			if dlErr != nil {
				log.Log("tools: %s: download %s failed: %v", p, tag, dlErr)
			} else {
				log.Log("tools: %s: download %s: no linux binary", p, tag)
			}
		}
		if line, ok := keepPriorToolLine(p, dir, prev); ok {
			return line
		}
		return "- " + p + " " + tag + ": download failed (no linux binary)"
	}
	if err := installToolsDir(dir, tmp); err != nil {
		os.RemoveAll(tmp)
		if log != nil {
			log.Log("tools: %s: install %s failed: %v", p, tag, err)
		}
		if line, ok := keepPriorToolLine(p, dir, prev); ok {
			return line
		}
		return "- " + p + " " + tag + ": download failed (no linux binary)"
	}
	os.WriteFile(filepath.Join(dir, "VERSION"), []byte(tag+"\n"), 0644)
	return toolsMDLine(p, tag, bin)
}

// installToolsDir replaces dest with the contents of srcDir (a completed download).
// On failure it leaves dest untouched when possible.
func installToolsDir(dest, srcDir string) error {
	newPath := dest + ".new"
	oldPath := dest + ".old"
	os.RemoveAll(newPath)
	os.RemoveAll(oldPath)
	if err := os.Rename(srcDir, newPath); err != nil {
		return err
	}
	if _, err := os.Stat(dest); err == nil {
		if err := os.Rename(dest, oldPath); err != nil {
			os.RemoveAll(newPath)
			return err
		}
	}
	if err := os.Rename(newPath, dest); err != nil {
		os.Rename(oldPath, dest)
		os.RemoveAll(newPath)
		return err
	}
	os.RemoveAll(oldPath)
	return nil
}

func chmodToolsBinaries(dir string) {
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.EqualFold(name, "VERSION") {
			continue
		}
		if strings.HasPrefix(strings.ToLower(name), "readme") {
			continue
		}
		if matched, _ := filepath.Match("*linux*", name); matched {
			os.Chmod(filepath.Join(dir, name), 0755)
		}
	}
}

func toolsBinaryName(dir string) string {
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(strings.ToLower(name), "readme") || name == "VERSION" {
			continue
		}
		if matched, _ := filepath.Match("*linux*", name); matched {
			return name
		}
	}
	return ""
}

// rewriteToolsMD replaces the openloop:uses block (or appends markers). Returns true if the file changed.
func rewriteToolsMD(repo, block string) bool {
	return rewriteToolsBlock(repo, toolsBegin, toolsEnd, block)
}

// rewriteToolsBlock replaces the block between toolsBegin and toolsEnd in TOOLS.md, or appends it.
func rewriteToolsBlock(repo, toolsBegin, toolsEnd, block string) bool {
	path := filepath.Join(repo, "TOOLS.md")
	prev, _ := os.ReadFile(path)
	text := string(prev)
	inner := toolsBegin + "\n" + block + toolsEnd
	var next string
	switch {
	case strings.Contains(text, toolsBegin) && strings.Contains(text, toolsEnd):
		i := strings.Index(text, toolsBegin)
		j := strings.Index(text, toolsEnd)
		if j < i {
			next = text
			if !strings.HasSuffix(next, "\n") && next != "" {
				next += "\n"
			}
			next += inner + "\n"
		} else {
			next = text[:i] + inner + text[j+len(toolsEnd):]
		}
	case text == "":
		next = inner + "\n"
	default:
		if !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
		next = text + "\n" + inner + "\n"
	}
	if next == string(prev) {
		return false
	}
	os.WriteFile(path, []byte(next), 0644)
	return true
}

// upstreamTitle is the part before " |" in a UPSTREAM.md rest-of-line, or the whole rest.
func upstreamTitle(rest string) string {
	if i := strings.Index(rest, " |"); i >= 0 {
		return rest[:i]
	}
	return rest
}

// fileUpstream queues open UPSTREAM.md lines onto used projects' inboxes.
// Returns how many were filed. At most 3 open ([~]) filings per project; a title already
// present on another line for the same project is skipped. Does not start other loops.
func fileUpstream(repo string, log *logx.Logger) int {
	path := filepath.Join(repo, "UPSTREAM.md")
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	used := map[string]bool{}
	for _, p := range usedProjects() {
		used[p] = true
	}
	lines := strings.Split(string(data), "\n")
	// Count open [~] filings per project (cap of 3).
	openByProj := map[string]int{}
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if !strings.HasPrefix(t, "- [~] ") {
			continue
		}
		rest := t[len("- [~] "):]
		if i := strings.Index(rest, ":"); i > 0 {
			openByProj[rest[:i]]++
		}
	}

	from := filepath.Base(repo)
	today := time.Now().Format("2006-01-02")
	filed := 0
	changed := false
	for i, raw := range lines {
		m := upstreamOpenRe.FindStringSubmatch(strings.TrimSpace(raw))
		if m == nil {
			continue
		}
		p, rest := m[1], m[2]
		title := upstreamTitle(rest)

		if !used[p] {
			if log != nil {
				log.Log("upstream: %s not in OPENLOOP_USES, leaving line", p)
			}
			continue
		}
		if openByProj[p] >= 3 {
			continue
		}
		// Same title already on another line for this project (any checkbox state).
		if titleSeenElsewhere(lines, i, p, title) {
			continue
		}
		env := projectEnv(p)
		other := env["REPO"]
		if other == "" {
			if log != nil {
				log.Log("upstream: %s has no REPO, leaving line", p)
			}
			continue
		}
		if _, err := os.Stat(filepath.Join(other, ".git")); err != nil {
			if log != nil {
				log.Log("upstream: %s REPO has no .git, leaving line", p)
			}
			continue
		}
		text := "from project " + from + ": " + rest
		if len(text) > 4000 {
			text = text[:4000]
		}
		if err := queueInbox(other, inboxItem{Kind: "bug", ID: "normal", Text: text}); err != nil {
			if log != nil {
				log.Log("upstream: queue %s: %v", p, err)
			}
			continue
		}
		// Mark filed: "- [~] <p>: <rest> -> filed <date>"
		prefix := ""
		if n := len(raw) - len(strings.TrimLeft(raw, " \t")); n > 0 {
			prefix = raw[:n]
		}
		lines[i] = prefix + "- [~] " + p + ": " + rest + " -> filed " + today
		openByProj[p]++
		filed++
		changed = true
		if log != nil {
			if _, err := os.Stat(runMarker(other)); err != nil {
				log.Log("filed on %s; start its loop to fix it", p)
			} else {
				log.Log("filed on %s", p)
			}
		}
	}
	if !changed {
		return 0
	}
	out := strings.Join(lines, "\n")
	if err := os.WriteFile(path, []byte(out), 0644); err != nil {
		if log != nil {
			log.Log("upstream: write UPSTREAM.md: %v", err)
		}
		return 0 // marks not persisted; inbox may already have been queued
	}
	gitCommit(repo, "openloop: filed upstream ticket(s)")
	return filed
}

// titleSeenElsewhere is true if title appears on another UPSTREAM.md line for the same project.
func titleSeenElsewhere(lines []string, idx int, project, title string) bool {
	for j, l := range lines {
		if j == idx {
			continue
		}
		t := strings.TrimSpace(l)
		if !(strings.HasPrefix(t, "- [ ] ") || strings.HasPrefix(t, "- [~] ") || strings.HasPrefix(t, "- [x] ")) {
			continue
		}
		rest := t[len("- [?] "):]
		colon := strings.Index(rest, ": ")
		if colon < 0 {
			continue
		}
		if rest[:colon] != project {
			continue
		}
		if upstreamTitle(rest[colon+2:]) == title {
			return true
		}
	}
	return false
}

const (
	loopToolsBegin = "<!-- openloop:loop-tools -->"
	loopToolsEnd   = "<!-- /openloop:loop-tools -->"
)

// loopToolsBlock lists OpenLoop's own helper commands in the project's TOOLS.md, where sessions look for tools first;
// the prompts name them only in passing. The loop rewrites it at start, so the path and the list stay current.
func loopToolsBlock(repo string) string {
	x := selfExe()
	b := "## OpenLoop's helpers (kept by the loop; do not edit this block)\n\n" +
		"- `" + x + " play [--size 100x40] -- CMD ... < SCRIPT`: drives a terminal UI like a person (wait/expect text, type, key, screen FILE, ended); exits 0 when every step passes, else prints the failing step and the screen. Use it instead of hand-written tmux send-keys/sleep/capture-pane, also inside checks.\n" +
		"- `" + x + " look SHOT [--before EARLIER] [--ref REFERENCE] -o OUT.png`: a screenshot side by side with an earlier one or a reference, changes in red, with a printed list of shapes and how far it agrees with the reference.\n" +
		"- `" + x + " firstdiff A B [context-lines]`: the first line where two logs or traces differ, with context.\n" +
		"- `" + x + " gate`: runs every acceptance check (CHECKS.md and each finished item's check) and lists each that fails; slow, so run it once in the background.\n"
	if goal, _ := os.ReadFile(filepath.Join(repo, "GOAL.md")); z80GoalRe.Match(goal) {
		b += "- `" + x + " sst [--all] [--op NAME]... -- ADAPTER`: SingleStepTests per-instruction Z80 cases through this project's adapter; prints the first case that differs (run it bare once for the protocol).\n"
	}
	return b
}
