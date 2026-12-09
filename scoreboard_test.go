package main

import (
	"strings"
	"testing"
)

func TestScoreOf(t *testing.T) {
	lines := strings.Split(`[2026-12-09T10:00:00] increment: 1.1 a
[2026-12-09T10:10:00] increment [m] 1m0s | 3 steps, 4 tools (2 err) | ctx peak 20.0k | compactions 0 | out 1k (think 0) @ 80 tok/s gen, 70 wall
[2026-12-09T10:10:30] attempt 1 failed: x
[2026-12-09T10:20:00] green: 1.1 a
[2026-12-09T10:30:00] lead: focus here
[2026-12-09T10:40:00] tdd: red on old source as required (error: test failed)
[2026-12-09T11:00:00] green: 1.2 b
[2026-12-09T11:00:01] curate produced no usable LESSONS.md (missing or over 6000 bytes); keeping the old one`, "\n")
	s := scoreOf(lines)
	if s.Greens != 2 || s.Failed != 1 || s.Leads != 1 || s.TDDRed != 1 || s.CurateFails != 1 || s.Err != 2 || s.CtxPeak != 20000 {
		t.Fatalf("%+v", s)
	}
	out := s.String()
	for _, want := range []string{"greens    2 (2.0/h)", "attempts per green 1.50", "lead   "} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
}
