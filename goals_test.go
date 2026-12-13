package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGoalSlug(t *testing.T) {
	for in, want := range map[string]string{"CP/M 2.2 boot": "cp-m-2-2-boot", "../x": "x", "  ": "goal", "Ünïcode": "n-code"} {
		if got := goalSlug(in); got != want {
			t.Errorf("%q: %q want %q", in, got, want)
		}
	}
}

func TestGoalDirsAndNumber(t *testing.T) {
	d := t.TempDir()
	os.MkdirAll(d+"/goals/02-cpm", 0755)
	os.MkdirAll(d+"/goals/01-i8080", 0755)
	os.WriteFile(d+"/goals/README", nil, 0644)
	if g := goalDirs(d); len(g) != 2 || filepath.Base(g[0]) != "01-i8080" {
		t.Fatal(g)
	}
	if n := nextGoalNumber(d); n != 3 {
		t.Fatal(n)
	}
}

func TestAcceptanceChecksReadGoalPlans(t *testing.T) {
	d := t.TempDir()
	os.MkdirAll(d+"/goals/01-x", 0755)
	os.WriteFile(d+"/goals/01-x/PLAN.md", []byte("- [x] M1 old (check: `./checks/m01.sh`)\n- [x] M2 note (check: `grep -q x NOTES.md`)\n"), 0644)
	cs := acceptanceChecks(d)
	if len(cs) != 1 || cs[0].Cmd != "./checks/m01.sh" {
		t.Fatalf("%+v", cs)
	}
}
