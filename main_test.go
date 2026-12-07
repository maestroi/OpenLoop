package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEmptyPlanDetection(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "PLAN.md")
	os.WriteFile(p, []byte("# PLAN\n\n- [x] done\n"), 0644)
	line, _, err := nextIncrement(p)
	if err != nil {
		t.Fatal(err)
	}
	if line != "" {
		t.Fatalf("expected empty, got %q", line)
	}
}
