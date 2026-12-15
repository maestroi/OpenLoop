package main

import (
	"strings"
	"testing"
)

func benchFile(t *testing.T, name string) string {
	t.Helper()
	b, err := benchFS.ReadFile("bench/sokoban/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestBoxobanLevels(t *testing.T) {
	ls := boxobanLevels(benchFile(t, "levels/unfiltered-test-000.txt"))
	if len(ls) != 1000 || strings.Count(ls[0], "\n") != 9 || strings.Count(ls[0], "$") != 4 || strings.Count(ls[0], ".") != 4 {
		t.Fatalf("levels=%d first=%q", len(ls), ls[0])
	}
}

func TestSokobanSolved(t *testing.T) {
	lvl := "#####\n#@$.#\n#####"
	for moves, want := range map[string]bool{"r": true, "R": true, "": false} {
		got, err := sokobanSolved(lvl, moves)
		if err != nil || got != want {
			t.Errorf("%q: %v %v", moves, got, err)
		}
	}
	if _, err := sokobanSolved(lvl, "l"); err == nil {
		t.Error("walking into a wall must be an error")
	}
	if _, err := sokobanSolved(lvl, "rr"); err == nil {
		t.Error("pushing a box into a wall must be an error")
	}
	if _, err := sokobanSolved(lvl, "x"); err == nil {
		t.Error("unknown move letter must be an error")
	}
	// box already on a goal (*) and player on a goal (+) count as goals
	if ok, err := sokobanSolved("######\n#+$ *#\n######", "rRl"); err == nil || ok {
		t.Errorf("push into box must error: %v %v", ok, err)
	}
	if ok, err := sokobanSolved("#####\n#. $@#\n#####", "ll"); err != nil || !ok {
		t.Errorf("two-step push: %v %v", ok, err)
	}
}

func TestBenchSolutionsSolve(t *testing.T) {
	ls, sol := boxobanLevels(benchFile(t, "levels/unfiltered-test-000.txt")), benchSolutions()
	for i := 0; i < 100; i++ {
		moves, ok := sol[i+1]
		if !ok {
			t.Fatalf("no solution for level %d", i+1)
		}
		if solved, err := sokobanSolved(ls[i], moves); err != nil || !solved {
			t.Fatalf("level %d: %v %v", i+1, solved, err)
		}
	}
}
