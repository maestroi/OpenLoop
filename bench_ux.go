package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// uxQwenban plays the bench game the way the play-test in HANDOFF.md did by hand: replay and solve scores were 100/100
// on run F while the game cleared the whole screen on every move (flicker) and `--level 0` opened the list in a terminal
// (GOAL.md: one-line error, exit 1). It returns the names of the failed checks; each check is one GOAL.md statement.
// ponytail: four fixed checks for this one bench goal; make them data if a second bench project appears.
func uxQwenban(bin string) (passed, of int, failed string) {
	dir := filepath.Dir(bin)
	env := []string{"PATH=/usr/bin:/bin", "HOME=" + dir, "TERM=xterm-256color"}
	checks := []struct {
		name string
		ok   func() bool
	}{
		{"level-0-one-line-error", func() bool { return oneLineError(env, dir, true, bin, "--level", "0") }},
		{"unknown-flag-one-line-error", func() bool { return oneLineError(env, dir, false, bin, "--bogus") }},
		{"no-full-clear-per-move", func() bool { return noClearPerMove(env, dir, bin) }},
		{"keys-work-after-esc", func() bool {
			// Down opens another level whether the list is a column (2) or a grid (11).
			steps := "sleep 1\nkey Enter\nwait Level 1/100\nkey Escape\ngone Level 1/100\nkey Down\nkey Enter\nwait moves 0\nabsent Level 1/100\nkey q\nended\n"
			return play([]string{"--timeout", "5s", "--", bin}, strings.NewReader(steps), io.Discard) == 0
		}},
	}
	for _, c := range checks {
		if c.ok() {
			passed++
		} else {
			failed = strings.TrimPrefix(failed+","+c.name, ",")
		}
	}
	return passed, len(checks), failed
}

// inTTY runs args in a pseudo-terminal (util-linux script), stdin written by feed, and returns the exit code and output.
func inTTY(env []string, dir string, timeout time.Duration, feed func(w io.Writer, size func() int64), args ...string) (int, string) {
	f, err := os.CreateTemp(dir, "tty-*")
	if err != nil {
		return -1, ""
	}
	defer os.Remove(f.Name())
	defer f.Close()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "script", "-q", "-e", "-c", shellJoin(args), "/dev/null")
	cmd.Env, cmd.Dir, cmd.Stdout, cmd.Stderr = env, dir, f, f
	cmd.WaitDelay = time.Second
	in, err := cmd.StdinPipe()
	if err != nil || cmd.Start() != nil {
		return -1, ""
	}
	feed(in, func() int64 { st, _ := f.Stat(); return st.Size() })
	in.Close()
	cmd.Wait()
	b, _ := os.ReadFile(f.Name())
	if ctx.Err() != nil {
		return -1, string(b)
	}
	return cmd.ProcessState.ExitCode(), string(b)
}

var ttyEscRe = regexp.MustCompile(`\x1b(\[[0-9;?]*[A-Za-z]|[()][A-Za-z0-9]|[=>c78])`)

// oneLineError: exit code 1 and exactly one non-empty line of output (no level list, no usage screen).
func oneLineError(env []string, dir string, tty bool, args ...string) bool {
	var code int
	var out string
	if tty {
		code, out = inTTY(env, dir, 5*time.Second, func(io.Writer, func() int64) {}, args...)
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, args[0], args[1:]...)
		cmd.Env, cmd.Dir = env, dir
		b, _ := cmd.CombinedOutput()
		code, out = cmd.ProcessState.ExitCode(), string(b)
	}
	return code == 1 && nonEmptyLines(ttyEscRe.ReplaceAllString(out, "")) == 1
}

func nonEmptyLines(s string) int {
	n := 0
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r", "\n"), "\n") {
		if strings.TrimSpace(l) != "" {
			n++
		}
	}
	return n
}

// fullClearRe: erase the whole display or reset the terminal; one at start is fine, one per move flickers over SSH.
var fullClearRe = regexp.MustCompile(`\x1b\[[23]J|\x1bc|\x1b\[(1;1)?H\x1b\[0?J`)

// noClearPerMove opens level 1 from the list, makes three moves and checks the output of those moves redraws something
// without clearing the whole screen.
func noClearPerMove(env []string, dir, bin string) bool {
	var from, to int64
	_, out := inTTY(env, dir, 10*time.Second, func(w io.Writer, size func() int64) {
		pause := func(d time.Duration) { time.Sleep(d) }
		pause(time.Second)
		w.Write([]byte("\r"))
		pause(time.Second)
		from = size()
		for range 3 {
			w.Write([]byte("\x1b[A"))
			pause(400 * time.Millisecond)
		}
		pause(500 * time.Millisecond)
		to = size()
		w.Write([]byte("q"))
		pause(500 * time.Millisecond)
	}, bin)
	if to <= from || int(to) > len(out) {
		return false // the moves drew nothing
	}
	return !fullClearRe.MatchString(out[from:to])
}

func uxSummary(s benchScore) string {
	if s.UXOf == 0 {
		return "-"
	}
	return fmt.Sprintf("%d/%d", s.UX, s.UXOf)
}
