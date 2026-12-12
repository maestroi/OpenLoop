package main

import (
	"strings"
	"testing"
)

func TestCIVerdict(t *testing.T) {
	no := func(string) string { return "" }
	if v := ciVerdict(nil, no); v != "none" {
		t.Error(v)
	}
	if v := ciVerdict([]ghRun{{Status: "completed", Conclusion: "success"}, {Status: "in_progress"}}, no); v != "pending" {
		t.Error(v)
	}
	if v := ciVerdict([]ghRun{{Status: "completed", Conclusion: "success"}, {Status: "completed", Conclusion: "skipped"}}, no); v != "green" {
		t.Error(v)
	}
	if v := ciVerdict([]ghRun{{Name: "CI", Status: "completed", Conclusion: "failure", HTMLURL: "u"}}, func(string) string { return ": failed step x" }); !strings.Contains(v, `"CI" failure (u): failed step x`) {
		t.Error(v)
	}
	for url, want := range map[string]string{"git@github.com:maestroi/Qwen8080.git": "maestroi/Qwen8080", "https://github.com/a/b": "a/b", "https://gitlab.com/a/b": ""} {
		got := ""
		if m := ghSlugRe.FindStringSubmatch(url); m != nil {
			got = m[1]
		}
		if got != want {
			t.Errorf("%s -> %q", url, got)
		}
	}
}
