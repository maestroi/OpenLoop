package main

import "testing"

func TestSessionStats(t *testing.T) {
	got := sessionStats([]string{
		"[2026-12-09T03:56:49] increment [qwen4-35b-a3b] 2m28s | 25 steps, 28 tools (0 err) | ctx peak 37.4k | compactions 0 | out 9.8k (think 0) @ 86 tok/s gen, 66 wall",
		"[2026-12-09T03:57:41] increment [qwen4-35b-a3b] 4m32s | 1 steps, 1 tools (0 err) | ctx peak 1k | compactions 0 | out 1k (think 0) @ 90 tok/s gen, 66 wall",
		"[2026-12-09T03:58:38] qa [qwen4-35b-a3b] 57s | 6 steps, 7 tools (0 err) | ctx peak 20.0k | compactions 0 | out 3.6k (think 0) @ 83 tok/s gen, 63 wall",
		"[2026-12-09T03:58:39] green: x",
	})
	if len(got) != 2 || got[0].Role != "increment" || got[0].N != 2 || got[0].AvgTime != "3m30s" || got[0].AvgTok != 88 || got[0].AvgCtx != "19.2k" {
		t.Fatalf("%+v", got)
	}
}
