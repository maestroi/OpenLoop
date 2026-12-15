package main

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
)

// TestGenerateBenchSolutions writes bench/sokoban/solutions.txt (BENCH_GEN=1 only): a push-level BFS solver for the
// small Boxoban levels, used once to make the bench's reference solutions. ponytail: plain BFS with corner deadlocks,
// enough for the 100 unfiltered levels; a hard-level solver is the bench project's job, not ours.
func TestGenerateBenchSolutions(t *testing.T) {
	if os.Getenv("BENCH_GEN") != "1" {
		t.Skip("set BENCH_GEN=1 to regenerate bench/sokoban/solutions.txt")
	}
	ls := boxobanLevels(benchFile(t, "levels/unfiltered-test-000.txt"))
	var b strings.Builder
	for i := 0; i < 100; i++ {
		moves := solveSokoban(ls[i])
		if ok, err := sokobanSolved(ls[i], moves); !ok || err != nil {
			t.Fatalf("level %d: solver gave %q (%v %v)", i+1, moves, ok, err)
		}
		fmt.Fprintf(&b, "%d %s\n", i+1, moves)
	}
	if err := os.WriteFile("bench/sokoban/solutions.txt", []byte(b.String()), 0644); err != nil {
		t.Fatal(err)
	}
}

func solveSokoban(level string) string {
	rows := strings.Split(level, "\n")
	w := 0
	for _, r := range rows {
		w = max(w, len(r))
	}
	n := w * len(rows)
	wall, goal := make([]bool, n), make([]bool, n)
	var boxes []int
	me := 0
	for r, row := range rows {
		for c := 0; c < w; c++ {
			ch := byte('#')
			if c < len(row) {
				ch = row[c]
			}
			p := r*w + c
			switch ch {
			case '#':
				wall[p] = true
			case '.':
				goal[p] = true
			case '$':
				boxes = append(boxes, p)
			case '*':
				boxes, goal[p] = append(boxes, p), true
			case '@':
				me = p
			case '+':
				me, goal[p] = p, true
			}
		}
	}
	dirs := []struct {
		d  int
		ch byte
	}{{-w, 'u'}, {w, 'd'}, {-1, 'l'}, {1, 'r'}}
	dead := make([]bool, n) // a non-goal corner: a box pushed there never moves again
	for p := range n {
		if !wall[p] && !goal[p] {
			v := (p >= w && wall[p-w]) || (p+w < n && wall[p+w])
			h := wall[p-1] || wall[p+1]
			dead[p] = v && h
		}
	}
	// walk: BFS path of LURD letters from a to b avoiding walls and boxes; reach: every cell the player can reach.
	walk := func(a, b int, occ map[int]bool) (string, bool) {
		prev := map[int]int{a: -1}
		how := map[int]byte{}
		q := []int{a}
		for len(q) > 0 {
			p := q[0]
			q = q[1:]
			if p == b {
				var s []byte
				for x := b; x != a; x = prev[x] {
					s = append(s, how[x])
				}
				for i, j := 0, len(s)-1; i < j; i, j = i+1, j-1 {
					s[i], s[j] = s[j], s[i]
				}
				return string(s), true
			}
			for _, d := range dirs {
				x := p + d.d
				if _, seen := prev[x]; !seen && !wall[x] && !occ[x] {
					prev[x], how[x] = p, d.ch
					q = append(q, x)
				}
			}
		}
		return "", false
	}
	type node struct {
		boxes []int
		me    int
		prev  int
		path  string // the moves from the previous node's player position to this one
	}
	key := func(bs []int, me int, occ map[int]bool) string {
		low := me // normalise the player to the lowest reachable cell
		seen := map[int]bool{me: true}
		q := []int{me}
		for len(q) > 0 {
			p := q[0]
			q = q[1:]
			low = min(low, p)
			for _, d := range dirs {
				if x := p + d.d; !seen[x] && !wall[x] && !occ[x] {
					seen[x] = true
					q = append(q, x)
				}
			}
		}
		return fmt.Sprint(bs, low)
	}
	occOf := func(bs []int) map[int]bool {
		m := map[int]bool{}
		for _, b := range bs {
			m[b] = true
		}
		return m
	}
	sort.Ints(boxes)
	nodes := []node{{boxes, me, -1, ""}}
	seen := map[string]bool{key(boxes, me, occOf(boxes)): true}
	for i := 0; i < len(nodes); i++ {
		cur := nodes[i]
		occ := occOf(cur.boxes)
		done := true
		for _, b := range cur.boxes {
			done = done && goal[b]
		}
		if done {
			var parts []string
			for j := i; j > 0; j = nodes[j].prev {
				parts = append(parts, nodes[j].path)
			}
			var s strings.Builder
			for k := len(parts) - 1; k >= 0; k-- {
				s.WriteString(parts[k])
			}
			return s.String()
		}
		for bi, b := range cur.boxes {
			for _, d := range dirs {
				to := b + d.d
				if wall[to] || occ[to] || dead[to] {
					continue
				}
				path, ok := walk(cur.me, b-d.d, occ)
				if !ok {
					continue
				}
				nb := append([]int(nil), cur.boxes...)
				nb[bi] = to
				sort.Ints(nb)
				k := key(nb, b, occOf(nb))
				if seen[k] {
					continue
				}
				seen[k] = true
				nodes = append(nodes, node{nb, b, i, path + string(d.ch-32)})
			}
		}
	}
	return ""
}
