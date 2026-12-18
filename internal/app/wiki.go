package app

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// The project wiki: wiki/*.md in the repo, Obsidian-style (title = file name, [[Title]] links, wiki/INDEX.md lists every
// article with its keywords). It holds what is known about the target and the product, claim by claim, so a session that
// fails still leaves what it established: qwen8080's z80doc freeze went through five diagnoses in three days because each
// handoff replaced the last and every session re-traced the ROM from scratch (2026-12-18).

const wikiRule = " The project wiki (wiki/ in the repo, Obsidian-style markdown) holds what is known about the target and this product, one article per topic; wiki/INDEX.md lists each article with its keywords. Before you start, grep wiki/ (INDEX.md first) for the terms of your item and read the matching articles: build on their verified facts and do not re-chase what they mark ruled out. Before you stop, also when your attempt failed or ran out of time, record what you established: add to or create the topic's article (`wiki/<Title>.md`, the title as file name, related articles linked as [[Title]]) and give a new article one line in wiki/INDEX.md (`- [[Title]] — keywords`). Mark each claim **verified**, **theory**, or **ruled out** (and why). **verified** about the real target needs evidence independent of our code: its documentation or spec, its own source or disassembly, a reference test suite's expectation, or another emulator's notes (cite it). A trace, dump or test of our own build only verifies what our build does: label it so ('our build: …'), never as how the target behaves. Keep articles short and factual; correct a wrong claim in place instead of appending a contradiction. Wiki edits are kept even when the attempt is reverted."

var wikiNameRe = regexp.MustCompile(`^[\w .,()'+-]{1,100}$`)

// wikiArticles lists the article names (file names without .md) in wiki/, INDEX first; only regular files with safe names.
func wikiArticles(repo string) []string {
	dir := filepath.Join(repo, "wiki")
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() { // a symlinked wiki/ could point the web UI outside the repo
		return nil
	}
	ents, _ := os.ReadDir(dir)
	var out []string
	for _, e := range ents {
		n, ok := strings.CutSuffix(e.Name(), ".md")
		if ok && e.Type().IsRegular() && wikiNameRe.MatchString(n) {
			out = append(out, n)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i] == "INDEX" || out[j] != "INDEX" && out[i] < out[j] })
	return out
}

// keepWiki snapshots wiki/ before a reset; the returned func writes it back, so what a reverted session learned stays.
func keepWiki(repo string) func() {
	files := map[string][]byte{}
	for _, n := range wikiArticles(repo) {
		if b, err := os.ReadFile(filepath.Join(repo, "wiki", n+".md")); err == nil {
			files[n] = b
		}
	}
	return func() {
		if len(files) == 0 {
			return
		}
		os.MkdirAll(filepath.Join(repo, "wiki"), 0755)
		for n, b := range files {
			os.WriteFile(filepath.Join(repo, "wiki", n+".md"), b, 0644)
		}
	}
}
