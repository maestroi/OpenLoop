package app

import (
	"strings"
	"testing"
	"time"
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

func TestSinceClose(t *testing.T) {
	now, _ := time.ParseInLocation("2006-01-02T15:04:05", "2026-12-20T12:00:00", time.Local)
	if d := sinceClose("[2026-12-20T08:00:00] progress: x\n", now); d != 0 {
		t.Fatalf("no green: %v", d)
	}
	log := "[2026-12-20T04:58:36] green: a\n[2026-12-20T07:00:00] progress: green: not a close\n[2026-12-20T08:00:00] increment: b\n"
	if d := sinceClose(log, now); d != 7*time.Hour+1*time.Minute+24*time.Second {
		t.Fatalf("green: %v", d)
	}
	if d := sinceClose(log+"[2026-12-20T11:00:00] slow: 6h\n", now); d != time.Hour {
		t.Fatalf("slow resets: %v", d)
	}
}
