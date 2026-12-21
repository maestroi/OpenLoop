package app

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"openloop/internal/logx"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// `openloop sst` runs SingleStepTests per-instruction cases (MIT; state before, state after, ~1000 cases per opcode file)
// through one long-running adapter the project writes, and prints the first case that differs. qwen8080's Z80 goal
// (2026-12-14) chased ZEXDOC CRC mismatches by hand: 3 compactions in 29 minutes. A CRC names a group of hundreds of
// instructions; this names the opcode, the input state and the differing register bits. Ground truth, no hint of a cause.
// ponytail: one set (z80); 8088 (gzipped, other register names) is added when its goal starts.
const sstUsage = `usage: openloop sst [--set z80|DIR] [--all] [--op NAME]... -- ADAPTER [ARGS...]

Runs SingleStepTests cases through ADAPTER, a command of this project that stays running: for each case it reads one
JSON line on stdin, {"name":..., "initial":{"pc":..,"a":..,"f":..,...,"ram":[[addr,val],...]}, "ports":[[port,val,"r"],...]}
(the values IN must return), executes ONE instruction from that state and answers one JSON line with the state after:
{"pc":..,"a":..,...,"ram":[[addr,val],...] (at least the addresses of initial.ram),"ports":[[port,val,"w"],...] (OUT writes)}.
Keys it leaves out are not compared (and listed once). Register keys (z80): pc sp a b c d e f h l i r ix iy af_ bc_ de_
hl_ im iff1 iff2 ei wz q p.
  --op NAME  an opcode file: "00", "dd 09", "ed 4a", "dd cb __ 06" (__ = the displacement byte), or a prefix ("dd",
             "cb"); repeatable. Default: stop at the first failing case.
  --all      every file (or every --op file), reporting each failing file's pass count, not stopping
Test files are fetched on first use into ~/.cache/openloop/sst/<set>/ (z80 is 1604 files, ~0.9 MB each).
Exit 0 all pass, 1 a case failed, 2 bad usage or no adapter answer.`

var sstSets = map[string]string{"z80": "https://raw.githubusercontent.com/SingleStepTests/z80/main/v1/"}

const sstIndexURL = "https://api.github.com/repos/SingleStepTests/z80/git/trees/main?recursive=1"

func runSST(args []string) { os.Exit(sst(args, os.Stdout)) }

var z80GoalRe = regexp.MustCompile(`(?i)\bz80\b`)

// sstNote names the tool in the increment prompt only when the goal is about a Z80, so other projects pay no context.
// ponytail: keyed on the goal text; a per-tool "applies when" list if more sets arrive.
func sstNote(repo string) string {
	goal, _ := os.ReadFile(filepath.Join(repo, "GOAL.md"))
	if !z80GoalRe.Match(goal) {
		return ""
	}
	return "\n\nFor a Z80 instruction bug use per-instruction ground truth instead of guessing from a ZEXDOC/ZEXALL CRC: `" + selfExe() + " sst --op \"dd 09\" -- <adapter>` (run `" + selfExe() + " sst` once for the protocol) runs ~1000 SingleStepTests cases for that opcode (or a prefix such as \"ed\") through a small adapter command of this project that executes one instruction per JSON line, and prints the first case that differs: the input state and each wrong register, flag bit or memory byte. Write the adapter once as part of the project's tests (a test-only binary or subcommand, not a user feature) and keep it in TOOLS.md."
}

func sst(args []string, out io.Writer) int {
	set, all, ops := "z80", false, []string{}
	var adapter []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--":
			adapter = args[i+1:]
			i = len(args)
		case a == "--all":
			all = true
		case (a == "--set" || a == "--op") && i+1 < len(args):
			i++
			if a == "--set" {
				set = args[i]
			} else {
				ops = append(ops, strings.ToLower(strings.TrimSuffix(args[i], ".json")))
			}
		default:
			fmt.Fprintln(out, sstUsage)
			return 2
		}
	}
	if len(adapter) == 0 || (len(ops) == 0 && !all) {
		fmt.Fprintln(out, sstUsage)
		return 2
	}
	files, err := sstFiles(set, ops)
	if err != nil {
		fmt.Fprintf(out, "sst: %v\n", err)
		return 2
	}
	ad, err := startAdapter(adapter)
	if err != nil {
		fmt.Fprintf(out, "sst: cannot start the adapter: %v\n", err)
		return 2
	}
	defer ad.stop()
	skipped := map[string]bool{}
	failedFiles, total, passed := 0, 0, 0
	for _, f := range files {
		cases, err := f.load()
		if err != nil {
			fmt.Fprintf(out, "sst: %v\n", err)
			return 2
		}
		ok, first := 0, ""
		for _, c := range cases {
			got, err := ad.ask(c)
			if err != nil {
				fmt.Fprintf(out, "sst: %s case %q: %v\n", sstName(f.path), c.Name, err)
				return 2
			}
			diffs := sstCompare(c, got, skipped)
			if len(diffs) == 0 {
				ok++
				continue
			}
			if first == "" {
				first = sstReport(sstName(f.path), c, diffs, ok)
			}
			if !all {
				fmt.Fprint(out, first)
				sstSkippedNote(out, skipped)
				return 1
			}
		}
		total, passed = total+len(cases), passed+ok
		if ok < len(cases) {
			failedFiles++
			fmt.Fprintf(out, "FAIL %-14s %4d/%d  first: %s\n", sstName(f.path), ok, len(cases), strings.SplitN(strings.TrimSpace(first), "\n", 2)[0])
		}
	}
	sstSkippedNote(out, skipped)
	fmt.Fprintf(out, "sst: %d/%d cases pass in %d files, %d files fail\n", passed, total, len(files), failedFiles)
	if failedFiles > 0 {
		return 1
	}
	return 0
}

type sstCase struct {
	Name    string                     `json:"name"`
	Initial map[string]json.RawMessage `json:"initial"`
	Final   map[string]json.RawMessage `json:"final"`
	Ports   [][3]any                   `json:"ports"`
}

func sstName(f string) string { return strings.TrimSuffix(filepath.Base(f), ".json") }

// sstFiles resolves --op names (exact or prefix) to local files, fetching what is missing. DIR as --set is used as is.
func sstFiles(set string, ops []string) ([]sstFile, error) {
	base, remote := sstSets[set]
	dir := set
	if remote {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".cache", "openloop", "sst", set)
		os.MkdirAll(dir, 0755)
	}
	names, err := sstIndex(dir, remote)
	if err != nil {
		return nil, err
	}
	var pick []string
	for _, n := range names {
		for _, op := range ops {
			if n == op || strings.HasPrefix(n, op+" ") {
				pick = append(pick, n)
				break
			}
		}
	}
	if len(ops) == 0 {
		pick = names
	}
	if len(pick) == 0 {
		var near []string
		for _, n := range names {
			if strings.HasPrefix(n, strings.Fields(ops[0])[0]) && len(near) < 8 {
				near = append(near, n)
			}
		}
		return nil, fmt.Errorf("no test file %q in set %s; names look like: %s", ops[0], set, strings.Join(near, ", "))
	}
	var files []sstFile
	for _, n := range pick {
		f := sstFile{path: filepath.Join(dir, n+".json")}
		if remote {
			f.url = base + strings.ReplaceAll(n, " ", "%20") + ".json"
		}
		files = append(files, f)
	}
	return files, nil
}

// sstFile is fetched only when its turn comes: a prefix such as "dd cb" names 256 files (~280 MB) and the default run
// stops at the first failing case.
type sstFile struct{ path, url string }

func (f sstFile) load() ([]sstCase, error) {
	if _, err := os.Stat(f.path); err != nil && f.url != "" {
		if err := download(f.url, f.path); err != nil {
			return nil, fmt.Errorf("fetch %s: %v", sstName(f.path), err)
		}
	}
	return sstLoad(f.path)
}

// sstIndex lists the set's opcode names, sorted; for a remote set from GitHub's tree API once, then from index.txt.
func sstIndex(dir string, remote bool) ([]string, error) {
	idx := filepath.Join(dir, "index.txt")
	if data, err := os.ReadFile(idx); err == nil {
		return strings.Split(strings.TrimSpace(string(data)), "\n"), nil // one name per line: names hold spaces
	}
	var names []string
	if remote {
		tmp := idx + ".json"
		if err := download(sstIndexURL, tmp); err != nil {
			return nil, fmt.Errorf("list the test files: %v", err)
		}
		var tree struct {
			Tree []struct{ Path string } `json:"tree"`
		}
		data, _ := os.ReadFile(tmp)
		os.Remove(tmp)
		if err := json.Unmarshal(data, &tree); err != nil {
			return nil, fmt.Errorf("list the test files: %v", err)
		}
		for _, t := range tree.Tree {
			if n, ok := strings.CutPrefix(t.Path, "v1/"); ok && strings.HasSuffix(n, ".json") {
				names = append(names, strings.TrimSuffix(n, ".json"))
			}
		}
	} else {
		m, _ := filepath.Glob(filepath.Join(dir, "*.json"))
		for _, p := range m {
			names = append(names, sstName(p))
		}
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("no test files in %s", dir)
	}
	sort.Strings(names)
	if remote {
		os.WriteFile(idx, []byte(strings.Join(names, "\n")+"\n"), 0644)
	}
	return names, nil
}

func sstLoad(path string) ([]sstCase, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cases []sstCase
	if err := json.Unmarshal(data, &cases); err != nil {
		return nil, fmt.Errorf("%s: %v", path, err)
	}
	return cases, nil
}

type sstAdapter struct {
	cmd   *exec.Cmd
	in    io.WriteCloser
	lines chan string
}

func startAdapter(argv []string) (*sstAdapter, error) {
	c := exec.Command(argv[0], argv[1:]...)
	c.Stderr = os.Stderr
	in, err := c.StdinPipe()
	if err != nil {
		return nil, err
	}
	outp, err := c.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := c.Start(); err != nil {
		return nil, err
	}
	a := &sstAdapter{cmd: c, in: in, lines: make(chan string)}
	go func() {
		sc := bufio.NewScanner(outp)
		sc.Buffer(make([]byte, 1<<20), 1<<24)
		for sc.Scan() {
			a.lines <- sc.Text()
		}
		close(a.lines)
	}()
	return a, nil
}

func (a *sstAdapter) ask(c sstCase) (map[string]json.RawMessage, error) {
	req, _ := json.Marshal(map[string]any{"name": c.Name, "initial": c.Initial, "ports": c.Ports})
	if _, err := a.in.Write(append(req, '\n')); err != nil {
		return nil, fmt.Errorf("the adapter stopped reading: %v", err)
	}
	select {
	case line, ok := <-a.lines:
		if !ok {
			return nil, fmt.Errorf("the adapter exited without an answer")
		}
		var got map[string]json.RawMessage
		if err := json.Unmarshal([]byte(line), &got); err != nil {
			return nil, fmt.Errorf("the adapter's answer is not one JSON object per line: %.120s", line)
		}
		return got, nil
	case <-time.After(5 * time.Second):
		return nil, fmt.Errorf("no answer from the adapter within 5s (one JSON line per case, flushed?)")
	}
}

func (a *sstAdapter) stop() {
	a.in.Close()
	done := make(chan struct{})
	go func() { a.cmd.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		a.cmd.Process.Kill()
	}
}

// sstCompare lists the differences between the expected final state and the adapter's; keys it does not report go to skipped.
func sstCompare(c sstCase, got map[string]json.RawMessage, skipped map[string]bool) []string {
	var diffs []string
	compared := 0 // a case passes only on state the adapter actually reported: `{}` once counted as a pass
	keys := make([]string, 0, len(c.Final))
	for k := range c.Final {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if k == "ram" {
			continue
		}
		g, ok := got[k]
		if !ok {
			skipped[k] = true
			continue
		}
		compared++
		var want, have int
		json.Unmarshal(c.Final[k], &want)
		if json.Unmarshal(g, &have) != nil {
			diffs = append(diffs, fmt.Sprintf("%s: got %s, not a number", k, g))
		} else if want != have {
			d := fmt.Sprintf("%s: want %#x got %#x", k, want, have)
			if k == "f" || k == "af_" {
				d += "  flags SZYHXPNC want " + fmt.Sprintf("%08b", want&0xff) + " got " + fmt.Sprintf("%08b", have&0xff) + " (differ: " + sstFlags(want^have) + ")"
			}
			diffs = append(diffs, d)
		}
	}
	var wantRAM, gotRAM [][2]int
	json.Unmarshal(c.Final["ram"], &wantRAM)
	if g, ok := got["ram"]; !ok {
		skipped["ram"] = true
	} else {
		compared++
		json.Unmarshal(g, &gotRAM)
		have := map[int]int{}
		for _, p := range gotRAM {
			have[p[0]] = p[1]
		}
		for _, p := range wantRAM {
			if v, ok := have[p[0]]; !ok {
				diffs = append(diffs, fmt.Sprintf("ram[%#04x]: want %#x, not reported", p[0], p[1]))
			} else if v != p[1] {
				diffs = append(diffs, fmt.Sprintf("ram[%#04x]: want %#x got %#x", p[0], p[1], v))
			}
		}
	}
	var wantW []string
	for _, p := range c.Ports {
		if fmt.Sprint(p[2]) == "w" {
			wantW = append(wantW, fmt.Sprintf("%v=%v", p[0], p[1]))
		}
	}
	if g, ok := got["ports"]; !ok {
		if len(wantW) > 0 {
			skipped["ports"] = true
		}
	} else {
		compared++
		var gp [][3]any
		json.Unmarshal(g, &gp)
		var gotW []string
		for _, p := range gp {
			if fmt.Sprint(p[2]) == "w" {
				gotW = append(gotW, fmt.Sprintf("%v=%v", p[0], p[1]))
			}
		}
		if strings.Join(wantW, ",") != strings.Join(gotW, ",") {
			diffs = append(diffs, fmt.Sprintf("port writes: want [%s] got [%s]", strings.Join(wantW, " "), strings.Join(gotW, " ")))
		}
	}
	if compared == 0 {
		diffs = append(diffs, "the adapter reported none of the expected state (registers, ram, ports)")
	}
	return diffs
}

func sstFlags(x int) string {
	var s []string
	for i, n := range []string{"S", "Z", "Y", "H", "X", "P", "N", "C"} {
		if x&(0x80>>i) != 0 {
			s = append(s, n)
		}
	}
	return strings.Join(s, ",")
}

func sstReport(file string, c sstCase, diffs []string, passedBefore int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "FAIL %s case %q (%d cases passed before it)\n  initial:", file, c.Name, passedBefore)
	keys := make([]string, 0, len(c.Initial))
	for k := range c.Initial {
		if k != "ram" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		var v int
		json.Unmarshal(c.Initial[k], &v)
		fmt.Fprintf(&b, " %s=%#x", k, v)
	}
	var ram [][2]int
	json.Unmarshal(c.Initial["ram"], &ram)
	b.WriteString("\n  ram:")
	for _, p := range ram {
		fmt.Fprintf(&b, " %04x=%02x", p[0], p[1])
	}
	if len(c.Ports) > 0 {
		fmt.Fprintf(&b, "\n  ports: %v", c.Ports)
	}
	for _, d := range diffs {
		b.WriteString("\n  " + d)
	}
	b.WriteString("\n")
	return b.String()
}

func sstSkippedNote(out io.Writer, skipped map[string]bool) {
	if len(skipped) == 0 {
		return
	}
	var k []string
	for n := range skipped {
		k = append(k, n)
	}
	sort.Strings(k)
	fmt.Fprintf(out, "sst: not compared (the adapter does not report them): %s\n", strings.Join(k, " "))
}

// The loop runs the project's whole reference suite itself: qwen8080's wiki recorded "every schedule opcode passes sst
// 1000/1000" from the opcodes the sessions chose to run, while LDIR (ed b0) failed its very first case; 14+ hours went to
// theories built on that. A run is ~150 s, so the lead and the investigator get the failing files of a fresh run at HEAD.
var (
	sstRunRe = regexp.MustCompile(`^(.*\bsst\b.*?)\s--\s(.+)$`)
	sstSetRe = regexp.MustCompile(`--set\s+(\S+)`)
)

// codeSpans returns the `inline code` spans of markdown text, line by line.
func codeSpans(text string) []string {
	var spans []string
	for _, line := range strings.Split(text, "\n") {
		parts := strings.Split(line, "`")
		for i := 1; i < len(parts)-1; i += 2 {
			spans = append(spans, parts[i])
		}
	}
	return spans
}

// suiteCommand derives the whole-suite command from the adapter TOOLS.md documents ("" when it names none): the
// documented build line that mentions the adapter, then `sst --all` over every file.
func suiteCommand(repo string) string {
	tools, _ := os.ReadFile(filepath.Join(repo, "TOOLS.md"))
	spans := codeSpans(string(tools))
	for _, sp := range spans {
		m := sstRunRe.FindStringSubmatch(sp)
		if m == nil {
			continue
		}
		adapter := strings.TrimSpace(m[2])
		if adapter == "" || strings.ContainsAny(adapter, "<>") || strings.Contains(adapter, "ADAPTER") {
			continue // the usage line, not a real adapter
		}
		set := "z80"
		if s := sstSetRe.FindStringSubmatch(m[1]); s != nil {
			set = s[1]
		}
		cmd := fmt.Sprintf("%s sst --set %s --all -- %s", selfExe(), set, adapter)
		base := filepath.Base(strings.Fields(adapter)[0])
		for _, b := range spans {
			if strings.Contains(b, "build") && strings.Contains(b, base) && !strings.Contains(b, " sst ") {
				return b + " >/dev/null 2>&1 && " + cmd
			}
		}
		return cmd
	}
	return ""
}

// suiteLines keeps only the sst tool's own report lines, and nothing at all unless the run ended in its summary over at
// least one case: an adapter error ("sst: ... case ...", exit 2) has no FAIL lines and once read as zero failing files,
// passed the guard and replaced the best baseline.
func suiteLines(out string) []string {
	var keep []string
	complete := false
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "FAIL ") || strings.HasPrefix(l, "sst: ") {
			keep = append(keep, l)
		}
		if m := suiteSummaryRe.FindStringSubmatch(l); m != nil && m[1] != "0" {
			complete = true
		}
	}
	if !complete {
		return nil
	}
	return keep
}

var suiteSummaryRe = regexp.MustCompile(`^sst: \d+/(\d+) cases pass in \d+ files, \d+ files fail$`)

func suitePath(repo string) string { return filepath.Join(repo, ".git", "openloop-suite.txt") }

// suiteDigest is the prompt section with the whole suite's result at HEAD, run at most once per commit.
func suiteDigest(repo string, log *logx.Logger) string {
	cmd := suiteCommand(repo)
	if cmd == "" {
		return ""
	}
	head := gitHead(repo)
	oldHead, oldLines := cachedSuite(repo)
	res, _ := os.ReadFile(suitePath(repo))
	if first, rest, _ := strings.Cut(string(res), "\n"); first == "head "+head {
		res = []byte(strings.Join(suiteLines(rest), "\n")) // the cache sits in .git, which sessions can write
	} else {
		// TOOLS.md is written by the sessions, like CHECKS.md, whose commands the loop already runs; run it the way
		// sessions run: secrets stripped from the environment, in a scope, the whole process group killed on timeout.
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
		bin, args := sessionCommand(scopeProps(), "sh", "-c", cmd)
		c := exec.CommandContext(ctx, bin, args...)
		c.Dir, c.Env = repo, childEnv(os.Environ())
		killGroup(c)
		outb, _ := c.CombinedOutput()
		cancel()
		out := string(outb)
		keep := suiteLines(out)
		if len(keep) == 0 { // build failed or no adapter answer: nothing trustworthy to report
			log.Log("reference suite: no result (%s)", firstLines(out, 1))
			return ""
		}
		res = []byte(strings.Join(keep, "\n"))
		os.WriteFile(suitePath(repo), []byte("head "+head+"\n"+string(res)), 0644)
		if _, best := bestSuite(repo); len(best) == 0 || len(parseSuiteFails(keep)) <= len(parseSuiteFails(best)) {
			os.WriteFile(suiteBestPath(repo), []byte("head "+head+"\n"+string(res)), 0644)
		}
		log.Log("reference suite at %s: %s", head[:min(7, len(head))], keep[len(keep)-1])
		if suiteRatchet(repo, oldHead, oldLines, keep, log) {
			gitCommit(repo, "openloop: the reference suite got worse; regression queued")
		}
	}
	return "\n\nThe loop ran the project's whole per-instruction reference suite itself at HEAD (`" + cmd + "`). This is outside ground truth: it outranks the wiki, NOTES.md, HINTS.md, DIRECTION.md's rulings and every blocked or parked item. Any claim that an instruction passes is wrong if the instruction is listed here, and a ruling that an area is exhausted, ruled out or not to be attacked does not hold against a failing case in it: a blocked item whose symptom could come from a listed instruction is open again, with that case as its first evidence. Conformance with this suite is not post-MVP polish when a goal check or a real program runs the instruction. The loop's own `fix: (suite NAME)` items may be reordered but never deleted, merged away or blocked by you. A failing file is either a real instruction bug or a gap in the adapter (state it does not report); find out which before relying on that instruction:\n" + string(res)
}
