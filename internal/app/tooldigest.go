package app

import (
	"fmt"
	"openloop/internal/dur"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// The lead sees which jobs the sessions keep doing by hand, and may plan a project tool for one. qwen8080 (2026-12-14):
// 413 hand-written tmux calls, 416 sleeps, a home-made pty_drive.py and 221 inline python snippets, all found only by a
// person reading the session database. The loop counts command shapes itself (no model); the lead decides; a normal
// increment builds the tool in the project's tools/, so OpenLoop stays generic.

const (
	toolDigestAfter = 5 // closed plan items before the lead gets the digest: short runs pay nothing
	toolDigestTop   = 5
	toolDigestMin   = 3 // a shape must recur in this many sessions to be worth a tool
)

func commandsLog(repo string) string { return filepath.Join(repo, ".git", "openloop-commands.log") }

// recordCommands appends the shapes of a session's shell commands to the commands log.
func recordCommands(repo, role, session string, cmds []string) {
	if len(cmds) == 0 {
		return
	}
	var b strings.Builder
	for _, c := range cmds {
		for _, s := range commandShapes(c) {
			fmt.Fprintf(&b, "%s\t%s\t%s\n", role, session, s)
		}
	}
	if fi, err := os.Stat(commandsLog(repo)); err == nil && fi.Size() > 5<<20 {
		os.Remove(commandsLog(repo)) // the lead clears it at each review; with the lead off it would only grow
	}
	f, err := os.OpenFile(commandsLog(repo), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return
	}
	defer f.Close()
	f.WriteString(b.String())
}

var (
	shapeSplitRe = regexp.MustCompile(`&&|\|\||[;|\n]`)
	// ordinary work and plumbing: never a tool candidate
	shapeBoring = map[string]bool{"cd": true, "echo": true, "true": true, "false": true, "export": true, "set": true, "ls": true,
		"cat": true, "head": true, "tail": true, "grep": true, "rg": true, "sed": true, "awk": true, "wc": true, "find": true,
		"sort": true, "uniq": true, "cut": true, "tr": true, "mkdir": true, "rm": true, "cp": true, "mv": true, "touch": true,
		"git": true, "cargo": true, "go": true, "npm": true, "make": true, "diff": true, "cmp": true, "test": true, "[": true,
		"printf": true, "xxd": true, "od": true, "hexdump": true, "stat": true, "file": true, "pwd": true, "date": true,
		"./verify.sh": true, "sh": true, "bash": true, "env": true, "exit": true, "wait": true, "kill": true, "ps": true,
		"pgrep": true, "pkill": true, "for": true, "while": true, "do": true, "done": true, "if": true, "then": true,
		"else": true, "fi": true, "{": true, "}": true, "(": true, ")": true, "tee": true, "basename": true, "dirname": true, "realpath": true, "readlink": true}
	shapeWrappers = map[string]bool{"timeout": true, "nice": true, "time": true, "setsid": true, "stdbuf": true, "env": true}
)

// commandShapes reduces a shell command line to what it does, one shape per simple command: the program and, for
// interpreters and multiplexers, its sub-command or script ("tmux send-keys", "python3 -", "python3 checks/x.py").
// Heredoc bodies are dropped. ponytail: a token scan, not a shell parser; quoted separators split early.
func commandShapes(cmd string) []string {
	if i := strings.Index(cmd, "<<"); i >= 0 { // the heredoc body is data, not commands
		if j := strings.IndexByte(cmd[i:], '\n'); j >= 0 {
			cmd = cmd[:i+j]
		}
	}
	var shapes []string
	for _, seg := range shapeSplitRe.Split(cmd, -1) {
		f := strings.Fields(seg)
		for len(f) > 0 && (shapeWrappers[f[0]] || strings.Contains(f[0], "=") || isNumberArg(f[0])) {
			f = f[1:] // timeout 20 x, VAR=1 x, nice x
		}
		if len(f) == 0 {
			continue
		}
		prog := f[0]
		if strings.HasPrefix(prog, "/") && !strings.Contains(prog, "/target/") {
			prog = filepath.Base(prog) // /usr/bin/python3, ~/.local/bin/openloop
		}
		if shapeBoring[prog] || strings.Contains(prog, "target/") || strings.HasPrefix(strings.TrimPrefix(prog, "./"), "checks/") {
			continue // plumbing, the product itself, its own checks: ordinary work
		}
		s := prog
		switch prog {
		case "tmux", "python3", "python", "openloop", "script", "node":
			for _, a := range f[1:] {
				if a == "-" || !strings.HasPrefix(a, "-") {
					s += " " + strings.Trim(a, `'"`)
					break
				}
			}
		}
		shapes = append(shapes, s)
	}
	return shapes
}

func isNumberArg(s string) bool {
	return s != "" && strings.Trim(s, "0123456789.smh") == ""
}

// toolDigest is the lead's prompt addition: the hand-repeated jobs since its last run, or "" for a short run.
func toolDigest(repo string) string {
	if closedItems(repo) < toolDigestAfter {
		return ""
	}
	data, err := os.ReadFile(commandsLog(repo))
	if err != nil {
		return ""
	}
	calls, sessions := map[string]int{}, map[string]map[string]bool{}
	for _, l := range strings.Split(string(data), "\n") {
		p := strings.SplitN(l, "\t", 3)
		if len(p) != 3 {
			continue
		}
		calls[p[2]]++
		if sessions[p[2]] == nil {
			sessions[p[2]] = map[string]bool{}
		}
		sessions[p[2]][p[1]] = true
	}
	var keep []string
	for s := range calls {
		if len(sessions[s]) >= toolDigestMin {
			keep = append(keep, s)
		}
	}
	if len(keep) == 0 {
		return ""
	}
	sort.Slice(keep, func(i, j int) bool {
		return calls[keep[i]] > calls[keep[j]] || calls[keep[i]] == calls[keep[j]] && keep[i] < keep[j]
	})
	if len(keep) > toolDigestTop {
		keep = keep[:toolDigestTop]
	}
	var lines []string
	for _, s := range keep {
		lines = append(lines, fmt.Sprintf("`%s`: %d calls in %d sessions", s, calls[s], len(sessions[s])))
	}
	return "\n\nCommands the sessions ran by hand most since your last review (counted by the loop; ordinary build, git and file commands left out): " + strings.Join(lines, "; ") + ". If one of these is the same job done again and again by hand (driving the program, decoding a file, comparing output with a reference, waiting with guessed sleeps) and it costs real time, add ONE `- [ ] tool: ...` item directly above the next unchecked milestone: a small command in the project's tools/ folder that does that job, named with its usage in TOOLS.md, with a `(check: ...)` that runs it on a real input and fails when it is wrong. Prefer improving an existing tools/ or checks/ helper over a new one; skip it when the tool would save little or one already does the job: TOOLS.md, and the loop's own `openloop play` (drives a terminal UI by script, waiting for text instead of sleeping) and `openloop sst` (per-instruction CPU tests), where the fix is to have the sessions use it (say so in DIRECTION.md), not a new tool. At most one tool item per review; never a change to OpenLoop itself."
}

// closedItems counts done plan items, archived ones included.
func closedItems(repo string) int {
	n := 0
	for _, f := range []string{"PLAN.md", "PLAN-archive.md"} {
		data, _ := os.ReadFile(filepath.Join(repo, f))
		n += strings.Count(string(data), "\n- [x] ")
	}
	return n
}

// slowChecksMin: below this many minutes for one full round of checks, the digest stays quiet.
const slowChecksMin = 10

// slowChecksDigest tells the lead which acceptance checks cost the most time (each check's latest timed run), so it can
// plan one item that makes the slowest one faster without making it weaker. qwen8080's DONE gate took 25 minutes.
func slowChecksDigest(repo string) string {
	latest := latestRuns(readCheckRuns(repo, 5000))
	type run struct {
		name string
		secs int64
	}
	var rs []run
	var total int64
	for _, c := range acceptanceChecks(repo) {
		if r, ok := latest[c.Name]; ok && r.Secs > 0 {
			rs = append(rs, run{c.Name, r.Secs})
			total += r.Secs
		}
	}
	if total < slowChecksMin*60 {
		return ""
	}
	sort.Slice(rs, func(i, j int) bool {
		return rs[i].secs > rs[j].secs || rs[i].secs == rs[j].secs && rs[i].name < rs[j].name
	})
	var lines []string
	for _, r := range rs[:min(len(rs), toolDigestTop)] {
		lines = append(lines, fmt.Sprintf("`%s` %s", r.name, dur.Format(time.Duration(r.secs)*time.Second)))
	}
	return fmt.Sprintf("\n\nOne round of the acceptance checks takes %s (%d timed checks; the DONE gate runs them all, earlier goals' included). Slowest: %s. If one costs far more than what it proves needs, add ONE `- [ ] fix: ...` item directly above the next unchecked milestone that makes the slowest one faster without making it weaker: the same inputs and the same assertions, but run headless instead of in a terminal where it does not test the terminal itself, drive a terminal with `openloop play` (waiting for text) instead of fixed sleeps, use the release build, or run a duplicate assertion once (when two checks prove the same thing, retire one in CHECKS.md with `- **<old>** retired (superseded by <new>): <why>`). Its `(check: ...)` runs the faster check and it must pass. Never drop or loosen an assertion to save time. At most one such item per review.", dur.Format(time.Duration(total)*time.Second), len(rs), strings.Join(lines, "; ")) + nestedNote(nestedChecks(repo))
}

func nestedNote(nested []string) string {
	if len(nested) == 0 {
		return ""
	}
	return "\n\nThese check scripts appear to run other checks, so the DONE gate does that work more than once: " + strings.Join(nested, "; ") + ". Prefer this for the one speed item: read the script, and if it does re-run them, plan the item that takes the re-runs out of it and keeps every assertion of its own. That is not weakening: each of those checks stays in CHECKS.md and the DONE gate runs it anyway. Leave a script alone when what it runs is only a shared helper, or when a check it runs is not itself listed in CHECKS.md."
}

var (
	// soleScriptRe: a check that is one script and nothing else; with arguments (`fetch.sh --check`) it is a shared helper.
	soleScriptRe = regexp.MustCompile(`^(?:(?:sh|bash|python3)\s+)?(?:\./)?(checks/[\w.-]+\.(?:sh|py))$`)
	checkPathRe  = regexp.MustCompile(`checks/([\w.${}-]+\.(?:sh|py))\b`)
	shellVarRe   = regexp.MustCompile(`\$\{?\w+\}?`)
	fileWordRe   = regexp.MustCompile(`[\w-]+`)
)

// nestedChecks lists the check scripts that run other checks' scripts, the most re-runs first. noRerunRule keeps new
// items from doing it; this finds the ones already closed: qwen8080's sp07 ran 37 other gates inside a gate that runs
// them all (2026-12-21). ponytail: a text scan of checks/ scripts, not a shell parser and not through helpers; the lead
// reads the script before it plans anything.
func nestedChecks(repo string) []string {
	scripts := map[string]bool{} // base names
	for _, c := range acceptanceChecks(repo) {
		if m := soleScriptRe.FindStringSubmatch(strings.TrimSpace(c.Cmd)); m != nil {
			scripts[filepath.Base(m[1])] = true
		}
	}
	type nest struct {
		script string
		runs   []string
		all    bool
	}
	var found []nest
	for self := range scripts {
		if !strings.HasSuffix(self, ".sh") {
			continue // checks/test_cpm09.py tests cpm09.sh, and a docstring naming a script runs nothing
		}
		data, ok := readRegularIn(repo, "checks", self)
		if !ok {
			continue
		}
		var code []string
		for _, l := range strings.Split(string(data), "\n") {
			if !strings.HasPrefix(strings.TrimSpace(l), "#") {
				code = append(code, l)
			}
		}
		text, runs := strings.Join(code, "\n"), map[string]bool{}
		for _, m := range checkPathRe.FindAllStringSubmatch(text, -1) {
			fixed := shellVarRe.Split(m[1], -1)
			switch {
			case len(fixed) == 1: // checks/m01.sh
				runs[m[1]] = true
			case strings.Trim(strings.Join(fixed, ""), ".") == strings.TrimPrefix(filepath.Ext(m[1]), "."): // checks/$1.sh: the names are words elsewhere in the script
				for _, w := range fileWordRe.FindAllString(text, -1) {
					runs[w+filepath.Ext(m[1])] = true
				}
			default: // checks/cpm$i.sh
				for s := range scripts {
					if ok, _ := filepath.Match(strings.Join(fixed, "*"), s); ok {
						runs[s] = true
					}
				}
			}
		}
		n := nest{script: self, all: gateCmdRe.MatchString(text)}
		for r := range runs {
			if scripts[r] && r != self {
				n.runs = append(n.runs, r)
			}
		}
		if n.all || len(n.runs) > 0 {
			sort.Strings(n.runs)
			found = append(found, n)
		}
	}
	sort.Slice(found, func(i, j int) bool {
		a, b := found[i], found[j]
		return len(a.runs) > len(b.runs) || len(a.runs) == len(b.runs) && a.script < b.script
	})
	var out []string
	for _, n := range found[:min(len(found), toolDigestTop)] {
		if n.all {
			out = append(out, fmt.Sprintf("`checks/%s` re-runs all of them (openloop gate)", n.script))
			continue
		}
		names := strings.Join(n.runs[:min(len(n.runs), 6)], ", ")
		if len(n.runs) > 6 {
			names += ", ..."
		}
		out = append(out, fmt.Sprintf("`checks/%s` re-runs %d (%s)", n.script, len(n.runs), names))
	}
	return out
}

// recordedChecksDigest gives the lead each acceptance check's latest recorded result, so it re-runs none of them: qwen8080's
// lead looped over every cpm*.sh (timeout 400 each) and spent its session waiting, as the full gate had before it.
func recordedChecksDigest(repo string) string {
	latest := latestRuns(readCheckRuns(repo, 5000))
	var pass int
	var fail, none, tagged []string
	for _, c := range acceptanceChecks(repo) {
		r, ok := latest[c.Name]
		switch {
		case !ok:
			none = append(none, "`"+c.Name+"`")
		case r.Pass:
			pass++
			if r.LocalTag != "" {
				tagged = append(tagged, "`"+c.Name+"`")
			}
		default:
			last := strings.TrimSpace(r.Tail)
			if i := strings.LastIndex(last, "\n"); i >= 0 {
				last = last[i+1:]
			}
			fail = append(fail, fmt.Sprintf("`%s` (%s ago: %s)", c.Name, dur.Format(time.Since(time.Unix(r.Time, 0)).Round(time.Minute)), tail(last, 120)))
		}
	}
	if pass+len(fail) == 0 {
		return ""
	}
	top := func(l []string) string {
		if len(l) > 15 {
			return strings.Join(l[:15], ", ") + fmt.Sprintf(" and %d more", len(l)-15)
		}
		return strings.Join(l, ", ")
	}
	s := fmt.Sprintf("\n\nThe loop's latest recorded check results stand in for running them: %d pass", pass)
	if len(tagged) > 0 {
		s += "; passed with a temporary local release tag: " + top(tagged)
	}
	if len(fail) > 0 {
		s += "; failing: " + top(fail)
	}
	if len(none) > 0 {
		s += "; never run: " + top(none)
	}
	return s + ". Run only a failing or never-run check whose output you need, one at a time; never loop over the checks and never re-run one that passes (the DONE gate re-runs them all)."
}
