package main

import (
	"context"
	"embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// The Sokoban bench (docs/superpowers/specs/2026-12-15-sokoban-bench-design.md): levels, reference solutions and goal
// files, built into the binary so `openloop bench` needs nothing else on the VM. Nothing here is ever copied into the
// bench project: the score must come from a checker the loop cannot see or change.
//
//go:embed bench/sokoban
var benchFS embed.FS

// boxobanLevels splits a Boxoban file ("; N" header, then the rows) into levels of newline-joined rows.
func boxobanLevels(text string) []string {
	var out, rows []string
	flush := func() {
		if len(rows) > 0 {
			out = append(out, strings.Join(rows, "\n"))
			rows = nil
		}
	}
	for _, l := range strings.Split(text, "\n") {
		l = strings.TrimRight(l, "\r")
		switch {
		case strings.HasPrefix(l, ";"):
			flush()
		case strings.TrimSpace(l) != "":
			rows = append(rows, l)
		}
	}
	flush()
	return out
}

// sokobanSolved plays LURD moves (either case) on level and reports whether every box ends on a goal. A move into a
// wall, a push into a wall or box, or a letter that is no move is an error: a solution must be exactly right.
func sokobanSolved(level, moves string) (bool, error) {
	rows := strings.Split(level, "\n")
	type pt struct{ r, c int }
	wall, goal, box := map[pt]bool{}, map[pt]bool{}, map[pt]bool{}
	var me pt
	for r, row := range rows {
		for c, ch := range row {
			p := pt{r, c}
			switch ch {
			case '#':
				wall[p] = true
			case '.':
				goal[p] = true
			case '$':
				box[p] = true
			case '*':
				box[p], goal[p] = true, true
			case '@':
				me = p
			case '+':
				me, goal[p] = p, true
			}
		}
	}
	dirs := map[rune]pt{'l': {0, -1}, 'u': {-1, 0}, 'r': {0, 1}, 'd': {1, 0}}
	for i, m := range strings.ToLower(moves) {
		d, ok := dirs[m]
		if !ok {
			return false, fmt.Errorf("move %d: %q is not one of LURD", i+1, m)
		}
		next := pt{me.r + d.r, me.c + d.c}
		if wall[next] {
			return false, fmt.Errorf("move %d walks into a wall", i+1)
		}
		if box[next] {
			to := pt{next.r + d.r, next.c + d.c}
			if wall[to] || box[to] {
				return false, fmt.Errorf("move %d pushes a box into a wall or box", i+1)
			}
			delete(box, next)
			box[to] = true
		}
		me = next
	}
	for b := range box {
		if !goal[b] {
			return false, nil
		}
	}
	return len(box) > 0, nil
}

// benchSolutions reads the reference solutions: level number (1-based, as `--level N`) to LURD moves.
func benchSolutions() map[int]string {
	b, _ := benchFS.ReadFile("bench/sokoban/solutions.txt")
	out := map[int]string{}
	for _, l := range strings.Split(string(b), "\n") {
		var n int
		var moves string
		if _, err := fmt.Sscan(l, &n, &moves); err == nil {
			out[n] = moves
		}
	}
	return out
}

// benchScore is what the bench's own checker found: goal 1 levels the game reports solved for the reference solution
// (and the checker agrees), goal 2 hard levels its solver answered correctly in time.
type benchScore struct {
	Replay   int    `json:"replay"`
	ReplayOf int    `json:"replayOf"`
	Solve    int    `json:"solve"`
	SolveOf  int    `json:"solveOf"`
	UX       int    `json:"ux,omitempty"` // uxQwenban: GOAL.md statements a person sees, which replay and solve miss
	UXOf     int    `json:"uxOf,omitempty"`
	UXFailed string `json:"uxFailed,omitempty"` // comma-separated check names
}

// The level sets the scorer uses; variables so tests can use small fixtures.
var (
	benchReplaySet = func() ([]string, map[int]string) {
		b, _ := benchFS.ReadFile("bench/sokoban/levels/unfiltered-test-000.txt")
		return boxobanLevels(string(b))[:100], benchSolutions()
	}
	benchHardSet = func() []string {
		b, _ := benchFS.ReadFile("bench/sokoban/levels/hard-000.txt")
		return boxobanLevels(string(b))[:100]
	}
)

// buildQwenban builds the bench project's game the way its goal says (`go build -o qwenban .` at the repo root) into a
// temporary directory, so the repo stays clean.
func buildQwenban(repo string) (string, error) {
	dir, err := os.MkdirTemp("", "qwenban-score-*")
	if err != nil {
		return "", err
	}
	bin := filepath.Join(dir, "qwenban")
	if out, err := run(repo, nil, 10*time.Minute, "go", "build", "-o", bin, "."); err != nil {
		return "", fmt.Errorf("go build: %v: %s", err, firstLines(out, 3))
	}
	return bin, nil
}

// scoreQwenban runs the game's headless replay and its solver against the bench's levels. A run that hangs is killed at
// its timeout and counts as unsolved; an answer counts only when the independent checker agrees.
func scoreQwenban(bin string, replayTimeout, solveTimeout time.Duration) benchScore {
	out := func(timeout time.Duration, args ...string) string {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, args...)
		// the game is model-written code: it gets a bare environment and its own directory, nothing of the scorer's
		cmd.Env, cmd.Dir = []string{"PATH=/usr/bin:/bin", "HOME=" + filepath.Dir(bin), "TERM=dumb"}, filepath.Dir(bin)
		cmd.WaitDelay = time.Second // a child the program started must not keep the pipe open past the timeout
		b, _ := cmd.Output()
		if ctx.Err() != nil {
			return ""
		}
		return strings.TrimSpace(string(b))
	}
	var s benchScore
	levels, sol := benchReplaySet()
	s.ReplayOf = len(levels)
	for i, lvl := range levels {
		// the game must say solved for the solution AND not solved for the solution without its last move, which the
		// checker confirms leaves the level unsolved: a game that always says "solved" scores nothing
		moves := sol[i+1]
		ok, err := sokobanSolved(lvl, moves)
		if !ok || err != nil || moves == "" {
			continue
		}
		short := moves[:len(moves)-1]
		if done, _ := sokobanSolved(lvl, short); done {
			continue
		}
		last := func(m string) string {
			lines := strings.Split(out(replayTimeout, "--headless", "--level", fmt.Sprint(i+1), "--moves", m), "\n")
			return strings.TrimSpace(lines[len(lines)-1])
		}
		if last(moves) == "solved" && last(short) == "not solved" {
			s.Replay++
		}
	}
	hard := benchHardSet()
	s.SolveOf = len(hard)
	dir, err := os.MkdirTemp("", "qwenban-hard-*")
	if err != nil {
		return s
	}
	defer os.RemoveAll(dir)
	for i, lvl := range hard {
		f := filepath.Join(dir, fmt.Sprintf("hard-%03d.xsb", i+1))
		os.WriteFile(f, []byte(lvl+"\n"), 0644)
		moves, _, _ := strings.Cut(out(solveTimeout, "solve", f), "\n")
		if ok, err := sokobanSolved(lvl, strings.TrimSpace(moves)); ok && err == nil {
			s.Solve++
		}
	}
	return s
}
