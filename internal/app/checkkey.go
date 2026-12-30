package app

import (
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"os/exec"
	"path"
	"regexp"
	"slices"
	"strings"
)

// A pass of the DONE gate is kept until something the check can see changes. The product counts for every check. Texts
// (*.md) and check scripts (checks/) are quiet: they count only for a check that uses them. Before, one edited line in
// README.md or in a check ran all of OpenEmergence's checks again, an hour with the model idle (2026-12-30).
// verify.sh is no part of this: it runs on every DONE claim.

// checkKeys computes the keys of one committed tree; nil when it cannot be named (sourceKey says why).
type checkKeys struct {
	product string            // the product files and the toolchain
	quiet   map[string]string // quiet file or product script -> its ls-tree line
	text    map[string]string // the scripts among them -> content
	byCode  map[string]bool   // quiet files the product's code or scripts name: any check may run those
	byTests map[string]bool   // and those only its tests name
	// verify.sh passed on this very tree and runs every Go test: one that reads a text met the new one there
	verified bool
	scanned  map[string]uses // script -> what it uses, filled as needed
}

func quietFile(p string) bool { return strings.HasSuffix(p, ".md") || strings.HasPrefix(p, "checks/") }

func scriptFile(p string) bool {
	return slices.Contains([]string{".sh", ".py", ".mjs"}, path.Ext(p)) && !strings.HasPrefix(p, "node_modules/")
}

func newCheckKeys(repo string) *checkKeys {
	if sourceKey(repo) == "" {
		return nil
	}
	out, err := exec.Command("git", "-C", repo, "ls-tree", "-r", "HEAD").Output()
	if err != nil {
		return nil
	}
	k := &checkKeys{quiet: map[string]string{}, text: map[string]string{}, byCode: map[string]bool{}, byTests: map[string]bool{}, scanned: map[string]uses{}}
	h := sha256.New()
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		p := l[strings.IndexByte(l, '\t')+1:]
		switch {
		case journalCheckRe.MatchString(p) || p == "DONE" || p == "MILESTONE-MET":
		case (quietFile(p) || scriptFile(p)) && !strings.HasPrefix(l, "120000 "): // a linked text counts as product
			if !quietFile(p) {
				h.Write([]byte(l + "\n")) // product too, but only who runs it uses what it names
			}
			k.quiet[p] = l
			if strings.HasPrefix(p, "checks/") || !quietFile(p) {
				b, ok := readRegularIn(repo, path.Dir(p), path.Base(p))
				if !ok {
					return nil // a link: what it leads to is unknown
				}
				k.text[p] = string(b)
			}
		default:
			h.Write([]byte(l + "\n"))
		}
	}
	if v, ok := readRegularIn(repo, ".", "verify.sh"); ok && verifiedKey != "" && verifiedKey == sourceKey(repo) {
		k.verified = allTestsRe.Match(v)
	}
	if !toolchainKey(h, repo) {
		return nil
	}
	k.product = hex.EncodeToString(h.Sum(nil))

	dirs := map[string]bool{}
	for p := range k.quiet {
		if d, _, ok := strings.Cut(p, "/"); ok && quietFile(p) {
			dirs[d] = true
		}
	}
	pattern := `\.(md|sh|js|py|json|txt)`
	for _, d := range slices.Sorted(maps.Keys(dirs)) {
		pattern += "|" + regexp.QuoteMeta(d)
	}
	// -z ends the file's name with a NUL; the language says what a comment is
	all, err := exec.Command("git", "-C", repo, "grep", "-zIE", pattern, "HEAD", "--", ".", ":!*.md", ":!checks/", ":!.github/", ":!*.sh", ":!*.py", ":!*.mjs").Output()
	if e, ok := err.(*exec.ExitError); err != nil && !(ok && e.ExitCode() == 1) { // 1: nothing found
		return nil
	}
	saidCode, saidTests := map[string]bool{}, map[string]bool{}
	for _, l := range strings.Split(string(all), "\n") {
		file, text, ok := strings.Cut(strings.TrimPrefix(l, "HEAD:"), "\x00")
		if !ok || comment(file, text) {
			continue // speaks of a file, reads none
		}
		if before, _, ok := strings.Cut(text, " // "); ok && slices.Contains([]string{".go", ".js", ".ts"}, path.Ext(file)) &&
			strings.Count(before, `"`)%2+strings.Count(before, "'")%2+strings.Count(before, "`")%2 == 0 {
			text = before // a remark behind the code, and not inside a string
		}
		said := saidCode
		if goTestFileRe.MatchString(file) {
			said = saidTests
		}
		for _, w := range fileNameRe.FindAllString(text, -1) {
			if scriptFile(w) && slices.Contains([]string{".html", ".css", ".txt", ".svg"}, path.Ext(file)) {
				continue // a page runs no shell script
			}
			if strings.ContainsAny(w, "*%") || strings.HasPrefix(w, ".") {
				w = "*" + path.Ext(w) // a pattern, or a name put together: any text; under checks/ it needs the folder's name too
			}
			said[w] = true
		}
		for d := range dirs { // the folder itself, or a name in it put together
			for _, end := range []string{`"`, "'", "`", "/%", "/*", "/$", "/{", `/"`, "/'", "/`"} {
				if strings.Contains(text, d+end) {
					said[d+"/"] = true
				}
			}
		}
	}
	for p := range k.quiet {
		words := strings.Fields(path.Base(p)) // fileNameRe cuts a name at its spaces
		d, _, _ := strings.Cut(p, "/")
		names := func(said map[string]bool) bool {
			return said[words[len(words)-1]] || quietFile(p) && (said["*.md"] && strings.HasSuffix(p, ".md") || said[d+"/"])
		}
		k.byCode[p], k.byTests[p] = names(saidCode), names(saidTests)
	}
	return k
}

var (
	fileNameRe   = regexp.MustCompile(`[A-Za-z0-9_.*%-]*\.(md|sh|js|py|json|txt)\b`)
	goTestFileRe = regexp.MustCompile(`_test\.go$`)
	// verify.sh runs every Go test, and a check runs some of them in the same way
	allTestsRe  = regexp.MustCompile(`(?m)^\s*go test (-v )?\./\.\.\.(\s|$)`)
	otherTestRe = regexp.MustCompile(`\w=\S*\s+(\S+=\S*\s+)*go test|\bexport\b|-(tags|race|ldflags|args|exec|short|cpu|bench)\b`)
	// a command that picks files by pattern, by a variable or from git can see any of them
	anyFileRe = regexp.MustCompile(`checks/["']?[*$?\[{;&|)\s]|checks/["']?$|\b(ls|cp|tar|cat|wc|du|for \w+ in) [^;|&\n>]*\bchecks\b["']?(\s|$)|[*}$][^\s/]*\.(md|sh)\b|["'%]\.md\b|\$\{?\w+\}?\.(md|sh)\b|\.(md|sh)\$|\bcd ["']?(\./)?(checks|wiki|docs|goals)\b|\bfind\s+[\"'$./~-]|\bgrep +(-\w+ +)*(-\w*[rR]|--recursive)|\brg\b|\bgit +(-C +\S+ +)?(ls-files|ls-tree|grep|diff|log|show|status|archive|describe|rev-parse +HEAD)\b`)
	// one that runs the product's tests can see what those read
	runsTestsRe = regexp.MustCompile(`\b(go|cargo|deno|node|dotnet|swift|zig( build)?) test\b|--test\b|\b(pytest|unittest|ctest|vitest|jest|mocha|playwright|make|just)\b|\b(npm|pnpm|yarn|bun)( run)? +(t|test\S*|run)\b|\bverify\.sh\b|\.test\b`)
)

// uses is what one command or script can see of the quiet files.
type uses struct {
	every, tests bool
	files        []string
}

// comment: this line of file is a whole-line comment, which uses nothing. Only where the language is known; in doubt it
// counts, which costs a run and never a verdict. "" is a check's command, which the shell reads.
func comment(file, line string) bool {
	line = strings.TrimSpace(line)
	switch path.Ext(file) {
	case ".go", ".js", ".mjs", ".cjs", ".ts", ".css":
		return strings.HasPrefix(line, "//")
	case "", ".sh", ".py", ".yml", ".yaml":
		return strings.HasPrefix(line, "#")
	}
	return false
}

func (k *checkKeys) scan(file, text string) uses {
	text = strings.Join(slices.DeleteFunc(strings.Split(text, "\n"), func(l string) bool { return comment(file, l) }), "\n")
	tests := text
	if k.verified && !otherTestRe.MatchString(text) {
		tests = strings.NewReplacer("go test", "", "verify.sh", "").Replace(text)
	}
	u := uses{every: anyFileRe.MatchString(text), tests: runsTestsRe.MatchString(tests)}
	for p := range k.quiet {
		dir := path.Dir(p)
		if strings.Contains(text, path.Base(p)) || quietFile(p) && dir != "." && dir != "checks" && strings.Contains(text, dir) {
			u.files = append(u.files, p)
		}
	}
	return u
}

// of is the key of the check whose command is cmd.
func (k *checkKeys) of(cmd string) string {
	if k == nil {
		return ""
	}
	seen, todo := map[string]bool{}, []uses{k.scan("", cmd)}
	for len(todo) > 0 { // a script can run another
		u := todo[0]
		todo = todo[1:]
		add := func(p string) {
			if seen[p] {
				return
			}
			seen[p] = true
			if text, ok := k.text[p]; ok {
				if _, ok := k.scanned[p]; !ok {
					k.scanned[p] = k.scan(p, text)
				}
				todo = append(todo, k.scanned[p])
			}
		}
		for _, p := range u.files {
			add(p)
		}
		for p := range k.quiet {
			if u.every || k.byCode[p] || u.tests && k.byTests[p] {
				add(p)
			}
		}
	}
	h := sha256.New()
	h.Write([]byte(k.product + "\n"))
	for _, p := range slices.Sorted(maps.Keys(seen)) {
		h.Write([]byte(k.quiet[p] + "\n"))
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}
