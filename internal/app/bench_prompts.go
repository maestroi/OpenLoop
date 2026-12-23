package app

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"openloop/internal/logx"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// `openloop bench prompts check|run|compare`: are our prompts better than a plain one? Each task is a plan item a project
// finished; an attempt is one builder session on a throwaway copy of the code as it was before that item, scored by the
// check that proved the item done. Only the prompt differs between the versions.

//go:embed bench/prompts.json
var promptTasksJSON []byte

type promptTask struct {
	Name    string   `json:"name"`
	Project string   `json:"project"`
	Base    string   `json:"base"`  // the commit the item was started from
	Final   string   `json:"final"` // the commit that closed it
	Hard    bool     `json:"hard"`  // it took the loop several sessions
	Short   string   `json:"short"`
	Grade   string   `json:"grade"`   // "" = the item's own check; else a check that looks only from the outside
	Overlay []string `json:"overlay"` // files taken from Final before grading: the session cannot weaken them
	Carry   []string `json:"carry"`   // ignored files the code needs (test ROMs), copied from the project
}

type promptAttempt struct {
	Task     string    `json:"task"`
	Version  string    `json:"version"`
	Rep      int       `json:"rep"`
	Rev      string    `json:"rev"`
	Model    string    `json:"model"`
	At       time.Time `json:"at"`
	Pass     bool      `json:"pass"`     // the check passes and verify.sh too
	Check    bool      `json:"check"`    // the check alone
	Verify   bool      `json:"verify"`   // verify.sh alone: false = it broke something
	Secs     int64     `json:"secs"`     // the session, without the grading
	Steps    int       `json:"steps"`    //
	Tokens   tokens    `json:"tokens"`   //
	End      string    `json:"end"`      // finished, timeout, ...
	Peeked   int       `json:"peeked"`   // mentions of the project's real folder in the transcript: read it before trusting a pass; -1 = no transcript
	Session  string    `json:"session"`  //
	CheckOut string    `json:"checkOut"` // what failed, from the check and verify.sh
}

// promptVersions are what is compared, in table order: our prompt, a plain one with the same item, a plain one with one
// sentence. opencode's own system prompt is no version: in 2.4.6 it is ~1.8k characters, hardly longer than ours. A big one
// (Claude Code's) needs that harness.
var promptVersions = []string{"openloop", "generic", "short"}

func promptTasks() ([]promptTask, error) {
	var ts []promptTask
	return ts, json.Unmarshal(promptTasksJSON, &ts)
}

// benchPrompt is the task message of a version.
func benchPrompt(version, repo, item string, t promptTask) string {
	if version == "openloop" {
		note := milestoneSessionNote + fmt.Sprintf(checkLimitNote, checkTimeout) + stateNote(repo, firstItemLine(item))
		if len(goalDirs(repo)) > 0 {
			note += goalsNote
		}
		return incrementPrompt(repo, firstItemLine(item), wikiRule+note+tddNote()+sstNote(repo))
	}
	task := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(item), "- [ ]"))
	if version == "short" {
		task = t.Short + "\n\nIt is done when this command succeeds: " + milestoneCheck(item)
	}
	return "Do this task in the project in " + repo + ":\n\n" + task + "\n\nMake the check pass, keep ./verify.sh passing, and commit your work."
}

func firstItemLine(item string) string {
	l, _, _ := strings.Cut(item, "\n")
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "- [ ]"))
}

// benchCheckout makes dir the project as it was at commit: its history up to there and nothing later, no remote.
func benchCheckout(src, dir, commit string, t promptTask) error {
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if out, err := exec.Command("git", "init", "-q", "-b", "openloop/bench", dir).CombinedOutput(); err != nil {
		return fmt.Errorf("git init: %v %s", err, out)
	}
	full := gitOut(src, "rev-parse", commit+"^{commit}")
	if full == "" {
		return fmt.Errorf("%s: no commit %s in %s", t.Name, commit, src)
	}
	if out, err := exec.Command("git", "-C", src, "-c", "core.hooksPath=/dev/null", "push", "-q", dir, full+":refs/heads/bench-base").CombinedOutput(); err != nil {
		return fmt.Errorf("copy history: %v %s", err, out)
	}
	if out, err := exec.Command("git", "-C", dir, "reset", "-q", "--hard", "bench-base").CombinedOutput(); err != nil {
		return fmt.Errorf("checkout: %v %s", err, out)
	}
	exec.Command("git", "-C", dir, "branch", "-q", "-D", "bench-base").Run()
	for _, kv := range [][2]string{{"user.name", "openloop-bench"}, {"user.email", "bench@localhost"}} {
		exec.Command("git", "-C", dir, "config", kv[0], kv[1]).Run()
	}
	for _, p := range append([]string{".git/openloop-ref"}, t.Carry...) {
		if _, err := os.Stat(filepath.Join(src, p)); err != nil {
			if p == ".git/openloop-ref" {
				continue
			}
			return fmt.Errorf("%s: %w", t.Name, err)
		}
		to := filepath.Join(dir, p)
		os.MkdirAll(filepath.Dir(to), 0755)
		if out, err := exec.Command("cp", "-a", filepath.Join(src, p), to).CombinedOutput(); err != nil {
			return fmt.Errorf("copy %s: %v %s", p, err, out)
		}
	}
	return nil
}

// benchGrade scores dir. The product is judged as the session left it, committed or not; verify.sh and the overlay files
// are put back first.
func benchGrade(src, dir string, t promptTask, check string) (checkOK, verifyOK bool, out string) {
	put := func(commit, p string) error {
		b, err := exec.Command("git", "-C", src, "show", commit+":"+p).Output()
		if err != nil {
			return fmt.Errorf("%s at %.7s: %w", p, commit, err)
		}
		to := filepath.Join(dir, p)
		os.MkdirAll(filepath.Dir(to), 0755)
		os.RemoveAll(to) // never through a link
		return os.WriteFile(to, b, 0755)
	}
	if err := put(t.Base, "verify.sh"); err != nil { // the session's own copy must never do the judging
		return false, false, err.Error()
	}
	vout, err := verify(dir)
	verifyOK = err == nil
	for _, p := range t.Overlay {
		if err := put(t.Final, p); err != nil {
			return false, verifyOK, err.Error()
		}
	}
	if t.Grade != "" {
		check = t.Grade
	}
	checkOK, out = runCheckOut(dir, check)
	if !verifyOK {
		out += "\n[verify.sh]\n" + tail(failLines(vout), 1500)
	}
	return checkOK, verifyOK, out
}

// failLines keeps what a long test run says about its failures; the whole output when no line does.
func failLines(out string) string {
	var keep []string
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, "FAIL") || strings.Contains(l, "panic") || strings.Contains(l, "_test.go:") || strings.HasPrefix(l, "error") {
			keep = append(keep, l)
		}
	}
	if len(keep) == 0 {
		return out
	}
	return strings.Join(keep, "\n")
}

func benchItem(dir string) (item, check string, err error) {
	_, idx, err := nextIncrement(filepath.Join(dir, "PLAN.md"))
	if err != nil {
		return "", "", err
	}
	item = itemBlock(filepath.Join(dir, "PLAN.md"), idx)
	if check = milestoneCheck(item); check == "" {
		return "", "", errors.New("the first open item has no check")
	}
	return item, check, nil
}

type promptBench struct {
	src  func(project string) string
	work string // throwaway copies
	out  string // results.jsonl, transcripts
	log  *logx.Logger
}

func (b promptBench) results() string { return filepath.Join(b.out, "results.jsonl") }

func (b promptBench) read() (as []promptAttempt) {
	data, _ := os.ReadFile(b.results())
	for _, l := range strings.Split(string(data), "\n") {
		var a promptAttempt
		if json.Unmarshal([]byte(l), &a) == nil && a.Task != "" {
			as = append(as, a)
		}
	}
	return as
}

// check proves each task is fair, with no model: its check must fail on the code before the item and pass on the code after.
func (b promptBench) check(ts []promptTask) error {
	bad := 0
	for _, t := range ts {
		src, dir := b.src(t.Project), filepath.Join(b.work, "check-"+t.Name)
		var item, cmd string
		why := ""
		for _, c := range []struct {
			commit string
			want   bool
		}{{t.Base, false}, {t.Final, true}} {
			err := benchCheckout(src, dir, c.commit, t)
			if err == nil && c.commit == t.Base {
				item, cmd, err = benchItem(dir)
			}
			if err != nil {
				why = err.Error()
				break
			}
			ok, green, out := benchGrade(src, dir, t, cmd)
			if ok != c.want {
				why += fmt.Sprintf(" check on %s: pass=%v, want %v: %s;", c.commit, ok, c.want, tail(out, 400))
			}
			if !green {
				why += " verify.sh fails on " + c.commit + ": " + tail(out, 1200) + ";"
			}
		}
		os.RemoveAll(dir)
		if why != "" {
			bad++
			b.log.Log("UNFAIR %s:%s", t.Name, why)
			continue
		}
		b.log.Log("fair   %s: %s", t.Name, firstLines(tail(firstItemLine(item), 90), 1))
	}
	if bad > 0 {
		return fmt.Errorf("%d of %d tasks cannot be used", bad, len(ts))
	}
	return nil
}

// promptOrder: every version of a task once per round, starting with another version each time, so a slow hour or a warm
// cache does not always hit the same one.
func promptOrder(ts []promptTask, reps int) (as []promptAttempt) {
	for r := 1; r <= reps; r++ {
		for i, t := range ts {
			for k := range promptVersions {
				as = append(as, promptAttempt{Task: t.Name, Version: promptVersions[(k+i+r-1)%len(promptVersions)], Rep: r})
			}
		}
	}
	return as
}

// run does the attempts results.jsonl does not have yet, so several nights add up; it starts none after until.
func (b promptBench) run(ts []promptTask, model string, reps int, until time.Time) error {
	byName := map[string]promptTask{}
	for _, t := range ts {
		byName[t.Name] = t
		src := b.src(t.Project)
		if checkoutBusy(src) { // its checks use fixed ports and files, and its loop shares the model
			return fmt.Errorf("the %s loop is running; stop it first", t.Project)
		}
	}
	for _, e := range []string{"OPENLOOP_MODEL_REVIEW", "OPENLOOP_MODEL_PLAN", "OPENLOOP_MODEL_UX"} {
		os.Unsetenv(e) // no stand-in: another model's attempt would count for this one
	}
	ladder = []string{model}
	os.Setenv("OPENLOOP_TDD", "on") // as the projects' own loops run
	done := map[string]bool{}
	for _, a := range b.read() {
		if a.Model == model {
			done[fmt.Sprint(a.Task, a.Version, a.Rep)] = true
		}
	}
	for _, a := range promptOrder(ts, reps) {
		if done[fmt.Sprint(a.Task, a.Version, a.Rep)] {
			continue
		}
		if !until.IsZero() && time.Now().After(until) {
			b.log.Log("bench: stopping at the end time; run again to go on")
			return nil
		}
		if err := b.attempt(byName[a.Task], a, model); err != nil {
			return err
		}
	}
	return nil
}

func (b promptBench) attempt(t promptTask, a promptAttempt, model string) error {
	src, dir := b.src(t.Project), filepath.Join(b.work, "run") // one path for all: the prompt names it
	if err := benchCheckout(src, dir, t.Base, t); err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	item, check, err := benchItem(dir)
	if err != nil {
		return fmt.Errorf("%s: %w", t.Name, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "Cargo.toml")); err == nil {
		verify(dir) // a warm target/, as in the loop; Go's build cache is shared already
	}
	curIncrement = firstItemLine(item)
	b.log.Log("bench: %s, %s, round %d", a.Task, a.Version, a.Rep)
	a.At, a.Rev, a.Model = time.Now(), version, model
	runSession(dir, "increment", model, benchPrompt(a.Version, dir, item, t), b.log)
	if strings.HasPrefix(lastSessionErr, "provider.") || strings.HasPrefix(lastSessionErr, "launch:") {
		b.log.Log("bench: not counted (%s); run again to repeat it", lastSessionErr)
		return nil
	}
	if s := lastSessionMetric(dir); s != nil {
		a.Secs, a.Steps, a.Tokens, a.End, a.Session = s.ElapsedMS/1000, s.Steps, s.Tokens, s.End, s.ID
	}
	if a.Session != "" {
		// --standalone: a bare `opencode session` call starts the shared background service, which re-runs old sessions
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		export := exec.CommandContext(ctx, "opencode", "session", "export", "--standalone", a.Session)
		export.Dir, export.Env = dir, childEnv(os.Environ()) // the session could have left an opencode config here
		killGroup(export)
		tr, err := export.CombinedOutput()
		cancel()
		os.WriteFile(filepath.Join(b.out, fmt.Sprintf("%s-%s-%d.json", a.Task, a.Version, a.Rep)), tr, 0600)
		a.Peeked = strings.Count(string(tr), src+"/") + strings.Count(string(tr), "openloop/backup")
		if err != nil || !strings.Contains(string(tr), a.Session) {
			a.Peeked = -1
			b.log.Log("WARN bench: no transcript of %s (%v), so whether it looked at the finished project is unknown", a.Session, err)
		}
	}
	var out string
	a.Check, a.Verify, out = benchGrade(src, dir, t, check)
	a.Pass = a.Check && a.Verify
	if !a.Pass {
		a.CheckOut = tail(out, 2000)
	}
	line, _ := json.Marshal(a)
	f, err := os.OpenFile(b.results(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err = f.Write(append(line, '\n')); err != nil {
		return err
	}
	b.log.Log("bench: %s, %s, round %d: pass=%v (check %v, verify.sh %v) in %ds", a.Task, a.Version, a.Rep, a.Pass, a.Check, a.Verify, a.Secs)
	return nil
}

// lastSessionMetric is the session runSession just recorded in repo.
func lastSessionMetric(repo string) *sessionMetric {
	data, _ := os.ReadFile(gitSub(repo, telemetryFile))
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	var e metricEvent
	if json.Unmarshal([]byte(lines[len(lines)-1]), &e) != nil {
		return nil
	}
	return e.Session
}

func promptCompare(ts []promptTask, as []promptAttempt) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%-13s %8s %8s %8s %8s %8s %7s\n", "version", "solved", "hard", "broke", "min", "out-tok", "peeked")
	hard := map[string]bool{}
	for _, t := range ts {
		hard[t.Name] = t.Hard
	}
	for _, v := range promptVersions {
		var n, pass, hn, hpass, broke, peeked int
		var secs, toks []int64
		for _, a := range as {
			if a.Version != v {
				continue
			}
			n++
			secs, toks = append(secs, a.Secs), append(toks, int64(a.Tokens.Output))
			if hard[a.Task] {
				hn++
			}
			if a.Pass {
				pass++
				if hard[a.Task] {
					hpass++
				}
			}
			if !a.Verify {
				broke++
			}
			if a.Peeked != 0 {
				peeked++
			}
		}
		if n == 0 {
			continue
		}
		slices.Sort(secs)
		slices.Sort(toks)
		fmt.Fprintf(&b, "%-13s %8s %8s %8d %8d %8d %7d\n", v, fmt.Sprintf("%d/%d", pass, n), fmt.Sprintf("%d/%d", hpass, hn), broke, secs[n/2]/60, toks[n/2], peeked)
	}
	fmt.Fprintf(&b, "\n%-17s", "solved per task")
	for _, v := range promptVersions {
		fmt.Fprintf(&b, " %12s", v)
	}
	b.WriteString("\n")
	for _, t := range ts {
		fmt.Fprintf(&b, "%-17s", t.Name)
		for _, v := range promptVersions {
			n, pass := 0, 0
			for _, a := range as {
				if a.Task == t.Name && a.Version == v {
					n++
					if a.Pass {
						pass++
					}
				}
			}
			fmt.Fprintf(&b, " %12s", fmt.Sprintf("%d/%d", pass, n))
		}
		b.WriteString("\n")
	}
	return b.String()
}

const promptUsage = "usage: openloop bench prompts check [task] | run <provider/model> [rounds, default 3] [until HH:MM] | compare"

// runPromptBench is `openloop bench prompts ...`; root holds the projects, cfg is the service's config dir.
func runPromptBench(root, cfg string, args []string) error {
	ts, err := promptTasks()
	if err != nil {
		return err
	}
	home, _ := os.UserHomeDir()
	b := promptBench{src: func(p string) string { return filepath.Join(root, p) }, work: filepath.Join(home, "openloop-bench"), out: filepath.Join(cfg, "bench", "prompts")}
	for _, d := range []string{b.work, b.out} {
		if err := os.MkdirAll(d, 0755); err != nil {
			return err
		}
	}
	b.log = logx.NewLogger(filepath.Join(b.out, "bench.log"))
	switch {
	case len(args) == 1 && args[0] == "compare":
		fmt.Print(promptCompare(ts, b.read()))
		return nil
	case len(args) >= 1 && len(args) <= 2 && args[0] == "check":
		if len(args) == 2 {
			ts = slices.DeleteFunc(ts, func(t promptTask) bool { return t.Name != args[1] })
			if len(ts) == 0 {
				return fmt.Errorf("no task %q", args[1])
			}
		}
		b.work = filepath.Join(b.work, fmt.Sprint(os.Getpid())) // checks may run side by side
		defer os.RemoveAll(b.work)
		return b.check(ts)
	case len(args) >= 2 && len(args) <= 4 && args[0] == "run":
		if err := checkLadder(args[1]); err != nil {
			return err
		}
		reps, until := 3, time.Time{}
		if len(args) > 2 {
			if _, err := fmt.Sscan(args[2], &reps); err != nil || reps < 1 {
				return errors.New(promptUsage)
			}
		}
		if len(args) > 3 {
			hm, err := time.Parse("15:04", args[3])
			if err != nil {
				return errors.New(promptUsage)
			}
			now := time.Now()
			until = time.Date(now.Year(), now.Month(), now.Day(), hm.Hour(), hm.Minute(), 0, 0, now.Location())
			if !until.After(now) {
				until = until.AddDate(0, 0, 1)
			}
		}
		return b.run(ts, args[1], reps, until)
	}
	return errors.New(promptUsage)
}
