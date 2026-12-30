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
	quiet   map[string]string // quiet file -> its ls-tree line
	text    map[string]string // the scripts among them -> content
	// verify.sh runs the project's tests, and it runs on every DONE claim: a test that reads a text met the new one there
	verified bool
	scanned  map[string]uses // script -> what it uses, filled as needed
	named    map[string]bool // quiet files the product's own files speak of: its tests may read them
}

func quietFile(p string) bool { return strings.HasSuffix(p, ".md") || strings.HasPrefix(p, "checks/") }

func newCheckKeys(repo string) *checkKeys {
	if sourceKey(repo) == "" {
		return nil
	}
	out, err := exec.Command("git", "-C", repo, "ls-tree", "-r", "HEAD").Output()
	if err != nil {
		return nil
	}
	k := &checkKeys{quiet: map[string]string{}, text: map[string]string{}, named: map[string]bool{}, scanned: map[string]uses{}}
	h := sha256.New()
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		p := l[strings.IndexByte(l, '\t')+1:]
		switch {
		case journalCheckRe.MatchString(p) || p == "DONE" || p == "MILESTONE-MET":
		case quietFile(p):
			k.quiet[p] = l
			if strings.HasPrefix(p, "checks/") {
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
	v, _ := readRegularIn(repo, ".", "verify.sh")
	for _, l := range strings.Split(string(v), "\n") {
		k.verified = k.verified || !commentRe.MatchString(l) && runsTestsRe.MatchString(l)
	}
	if !toolchainKey(h, repo) {
		return nil
	}
	k.product = hex.EncodeToString(h.Sum(nil))

	all, _ := exec.Command("git", "-C", repo, "grep", "-hIE", `\.(md|sh|js|py|json|txt)|checks`, "HEAD", "--", ".", ":!*.md", ":!checks/").Output()
	said, anyScript := map[string]bool{}, false
	for _, l := range strings.Split(string(all), "\n") {
		if commentRe.MatchString(l) {
			continue // speaks of a file, reads none
		}
		for _, w := range fileNameRe.FindAllString(l, -1) {
			said[w] = true
		}
		anyScript = anyScript || checksDirRe.MatchString(l)
	}
	for p := range k.quiet {
		words := strings.Fields(path.Base(p)) // the grep above cuts a name at its spaces
		k.named[p] = said[words[len(words)-1]] || anyScript && strings.HasPrefix(p, "checks/")
	}
	return k
}

var (
	commentRe   = regexp.MustCompile(`^\s*(//|#|\*|/\*|<!--)`)
	fileNameRe  = regexp.MustCompile(`[A-Za-z0-9_.-]+\.(md|sh|js|py|json|txt)`)
	checksDirRe = regexp.MustCompile("checks/?[\"'`]|checks/[%*${]") // the folder itself, or a name put together
	// a command that picks files by pattern, by a variable or from git can see any of them
	anyFileRe = regexp.MustCompile(`checks/["']?[*$?\[{;&|)\s]|checks/["']?$|\b(ls|cp|tar|cat|wc|du|for \w+ in) [^;|&\n>]*\bchecks\b["']?(\s|$)|[*}$][^\s/]*\.(md|sh)\b|\$\{?\w+\}?\.(md|sh)\b|\.(md|sh)\$|\bcd ["']?(\./)?(checks|wiki|docs|goals)\b|\bfind\s+[\"'$./~-]|\bgrep +(-\w+ +)*(-\w*[rR]|--recursive)|\brg\b|\bgit +(-C +\S+ +)?(ls-files|ls-tree|grep|diff|log|show|status|archive|describe|rev-parse +HEAD)\b`)
	// one that runs the product's tests can see what those read
	runsTestsRe = regexp.MustCompile(`\btest\s+(\./|-|\w+/)|\b(pytest|unittest|ctest|vitest|jest|mocha|playwright|make|just|npm|pnpm|yarn|bun)\b|\bverify\.sh\b|\.test\b`)
)

// uses is what one command or script can see of the quiet files.
type uses struct {
	every, tests bool
	files        []string
}

func (k *checkKeys) scan(text string) uses {
	lines := strings.Split(text, "\n")
	text = strings.Join(slices.DeleteFunc(lines, commentRe.MatchString), "\n") // a comment uses nothing
	u := uses{every: anyFileRe.MatchString(text), tests: !k.verified && runsTestsRe.MatchString(text)}
	for p := range k.quiet {
		dir := path.Dir(p)
		if strings.Contains(text, path.Base(p)) || dir != "." && dir != "checks" && strings.Contains(text, dir) {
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
	seen, todo := map[string]bool{}, []uses{k.scan(cmd)}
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
					k.scanned[p] = k.scan(text)
				}
				todo = append(todo, k.scanned[p])
			}
		}
		for _, p := range u.files {
			add(p)
		}
		if u.every || u.tests {
			for p := range k.quiet {
				if u.every || k.named[p] {
					add(p)
				}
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
