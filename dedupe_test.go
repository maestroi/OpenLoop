package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDedupePlan(t *testing.T) {
	p := filepath.Join(t.TempDir(), "PLAN.md")
	os.WriteFile(p, []byte("# Plan\n- [x] M1 done thing\n- [ ] fix: `chip8-cli --help` names the TUI paddle keys '7' and '9' (part 1b:\n  long detail\n- [ ] fix: `chip8-cli --help` names the TUI paddle keys with their directions\n  more detail\n- [ ] M7 Danm8ku headless proof\n"), 0644)
	if n := dedupePlan(p); n != 1 {
		t.Fatalf("dropped %d, want 1", n)
	}
	got, _ := os.ReadFile(p)
	if strings.Contains(string(got), "directions") || strings.Contains(string(got), "more detail") || !strings.Contains(string(got), "long detail") || !strings.Contains(string(got), "M7") {
		t.Fatalf("wrong result:\n%s", got)
	}
}
