package app

import (
	"strings"
	"testing"
)

func TestPulse(t *testing.T) {
	s := &stats{steps: 7, lastCtx: 12300, calls: []string{"shell: ls", "shell: cargo test"}}
	if got := s.pulse(); got != "7 steps, ctx 12.3k | last: shell: cargo test" {
		t.Fatalf("no text: %q", got)
	}
	s.text = "old line\nverify green." + strings.Repeat("x", 200) + "Rerunning sp07."
	got := s.pulse()
	if !strings.HasSuffix(got, "Rerunning sp07.") || strings.Contains(got, "old line") || len([]rune(got)) > 170 {
		t.Fatalf("text: %q", got)
	}
}
