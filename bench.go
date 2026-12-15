package main

import (
	"embed"
	"fmt"
	"strings"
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
