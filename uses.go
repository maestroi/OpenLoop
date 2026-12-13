package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

var usedNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,40}$`)

const (
	toolsBegin = "<!-- openloop:uses -->"
	toolsEnd   = "<!-- /openloop:uses -->"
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
func refreshTools(repo string, log *logger) {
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
			log.log("tools: refreshed used projects")
		}
	}
}

func refreshOneTool(repo, p string, log *logger) string {
	env := projectEnv(p)
	slug := slugFromRemoteURL(env["PROJECT_REMOTE_URL"])
	if slug == "" {
		if log != nil {
			log.log("tools: %s: no PROJECT_REMOTE_URL", p)
		}
		return "- " + p + ": no release yet"
	}
	out, err := exec.Command("gh", "release", "view", "-R", slug, "--json", "tagName", "--jq", ".tagName").Output()
	tag := strings.TrimSpace(string(out))
	if err != nil || tag == "" {
		return "- " + p + ": no release yet"
	}
	dir := filepath.Join(repo, ".git", "openloop-tools", p)
	verPath := filepath.Join(dir, "VERSION")
	prev, _ := os.ReadFile(verPath)
	if strings.TrimSpace(string(prev)) != tag {
		os.MkdirAll(dir, 0755)
		cmd := exec.Command("gh", "release", "download", "-R", slug,
			"--pattern", "*linux*", "--pattern", "README*",
			"-D", dir, "--clobber")
		if err := cmd.Run(); err != nil {
			if log != nil {
				log.log("tools: %s: download %s failed: %v", p, tag, err)
			}
			return "- " + p + ": no release yet"
		}
		chmodToolsBinaries(dir)
		os.WriteFile(verPath, []byte(tag+"\n"), 0644)
	}
	bin := toolsBinaryName(dir)
	if bin == "" {
		return "- " + p + ": no release yet"
	}
	return "- " + p + " " + tag + ": .git/openloop-tools/" + p + "/" + bin +
		" (its README is next to it; report its bugs in UPSTREAM.md)"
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
