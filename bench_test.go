package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

func TestScoreQwenban(t *testing.T) {
	one := "#####\n#@$.#\n#####"
	defer func(r func() ([]string, map[int]string), h func() []string) { benchReplaySet, benchHardSet = r, h }(benchReplaySet, benchHardSet)
	benchReplaySet = func() ([]string, map[int]string) {
		return []string{one, one, one, one, one}, map[int]string{1: "R", 2: "R", 3: "R", 4: "u", 5: "R"}
	}
	benchHardSet = func() []string {
		return []string{one, "######\n#@$ .#\n######", "#######\n#@$  .#\n#######"}
	}
	bin := filepath.Join(t.TempDir(), "qwenban")
	// says solved for levels 1-4 (4 is a lie: its moves walk into a wall), not 5; solves the first hard level, answers
	// the second wrong and hangs on the third
	os.WriteFile(bin, []byte(`#!/bin/sh
if [ "$1" = solve ]; then
  case "$(sed -n 2p "$2")" in
    "#@\$.#") echo r ;;
    "#@\$ .#") echo r ;;
    *) sleep 5 ;;
  esac
  exit 0
fi
[ -n "$5" ] && [ "$3" -le 4 ] && echo solved || echo "not solved"
`), 0755)
	start := time.Now()
	got := scoreQwenban(bin, time.Second, 200*time.Millisecond)
	if got != (benchScore{Replay: 3, ReplayOf: 5, Solve: 1, SolveOf: 3}) {
		t.Fatalf("score = %+v", got)
	}
	if time.Since(start) > 3*time.Second {
		t.Fatalf("a hanging solve was not cut off: %v", time.Since(start))
	}
}

func TestScoreQwenbanAlwaysSolvedScoresNothing(t *testing.T) {
	one := "#####\n#@$.#\n#####"
	defer func(r func() ([]string, map[int]string), h func() []string) { benchReplaySet, benchHardSet = r, h }(benchReplaySet, benchHardSet)
	benchReplaySet = func() ([]string, map[int]string) { return []string{one, one}, map[int]string{1: "R", 2: "R"} }
	benchHardSet = func() []string { return nil }
	bin := filepath.Join(t.TempDir(), "qwenban")
	// ignores the moves and always claims solved; also reports what it can see of the scorer's environment
	os.WriteFile(bin, []byte("#!/bin/sh\nenv > \"$(dirname \"$0\")/env.txt\"\necho solved\n"), 0755)
	t.Setenv("OPENLOOP_SECRET_PROBE", "x")
	if got := scoreQwenban(bin, time.Second, time.Second); got.Replay != 0 {
		t.Fatalf("a game that always says solved scored %+v", got)
	}
	if env, _ := os.ReadFile(filepath.Join(filepath.Dir(bin), "env.txt")); strings.Contains(string(env), "OPENLOOP_SECRET_PROBE") {
		t.Error("the scored binary saw the scorer's environment")
	}
}
