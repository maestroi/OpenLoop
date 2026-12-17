package app

import (
	"openloop/internal/logx"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSessionMetricEditAndBudget(t *testing.T) {
	dir, commit := gitRepo(t)
	base := commit(true)
	events := strings.Join([]string{
		`{"type":"tool_use","part":{"tool":"read"}}`,
		`{"type":"step_finish","part":{"tokens":{"input":10,"output":6}}}`,
		`{"type":"tool_use","part":{"tool":"shell"}}`,
		`{"type":"step_finish","part":{"reason":"length","tokens":{"input":20,"output":8,"reasoning":0,"cache":{"read":10}}}}`,
	}, "\n")
	probe := trackMetricEdits(dir, base)
	log := logx.NewLogger(filepath.Join(t.TempDir(), "log"))
	defer log.Close()
	st := readEvents(strings.NewReader(events), log, nil, func(s *stats) {
		s.onTool = func(s *stats) {
			if s.tools == 2 {
				if err := os.WriteFile(filepath.Join(dir, "impl.go"), []byte("package example\n"), 0644); err != nil {
					t.Fatal(err)
				}
			}
			probe(s)
		}
	})
	if st.firstSource == nil || st.firstSource.Tokens == nil || st.firstSource.Tokens.total() != 54 || st.firstTest != nil {
		t.Fatalf("unexpected edit sample: %#v, test=%#v", st.firstSource, st.firstTest)
	}
	if st.reasoningSteps != 1 || st.endReason != "output_limit" || st.toolBuckets["readSearch"] != 1 || st.toolBuckets["command"] != 1 {
		t.Fatalf("unexpected session metrics: %#v", *st)
	}
}

func TestMetricsChargesFailedAndUnclosedWork(t *testing.T) {
	start := time.Unix(1000, 0)
	events := []metricEvent{
		{Kind: "run-start", At: start},
		{Kind: "session", Milestone: "play", Session: &sessionMetric{End: "timeout", Tokens: tokens{Output: 10}, Calls: map[string]int{"readSearch": 2}}},
		{Kind: "session", Milestone: "play", Session: &sessionMetric{End: "finished", Tokens: tokens{Output: 20}, Calls: map[string]int{"editWrite": 2}}},
		{Kind: "session", Milestone: "still open", Session: &sessionMetric{End: "finished", Tokens: tokens{Output: 5}}},
		{Kind: "milestone-verified", Milestone: "play"},
		{Kind: "human-playable", At: start.Add(time.Minute)},
		{Kind: "goal-verified", At: start.Add(2 * time.Minute)},
	}
	r := summarizeMetrics(events)
	if r.Closed != 1 || *r.TokensPerPass != 35 || r.Milestones["play"].Tokens.total() != 30 || r.Milestones["still open"].Verified {
		t.Fatalf("unexpected milestone costs: %#v", r)
	}
	if *r.FirstPlayable != 60000 || *r.Completed != 120000 || r.ToolPct["readSearch"] != 50 || r.BudgetStops != 1 {
		t.Fatalf("unexpected timeline or counters: %#v", r)
	}
}

func TestFirstPlayTestPassed(t *testing.T) {
	start := time.Unix(1000, 0)
	r := summarizeMetrics([]metricEvent{{Kind: "run-start", At: start}, {Kind: "ux-verified", At: start.Add(time.Hour)}, {Kind: "ux-verified", At: start.Add(2 * time.Hour)}})
	if r.FirstUX == nil || *r.FirstUX != time.Hour.Milliseconds() {
		t.Fatalf("first play-test passed should be the first ux close, got %v", r.FirstUX)
	}
}

// tok/s gen must not count the time a step waited on its tools (a slow check made the lead look like 10 tok/s).
func TestGenTimeExcludesToolRuns(t *testing.T) {
	events := strings.Join([]string{
		`{"type":"step_start","timestamp":1000}`,
		`{"type":"tool_use","part":{"tool":"bash","state":{"status":"completed","time":{"start":2000,"end":8000}}}}`,
		`{"type":"tool_use","part":{"tool":"read","state":{"status":"completed","time":{"created":8000,"ran":8100,"completed":9100}}}}`,
		`{"type":"step_finish","timestamp":11000,"part":{"tokens":{"output":100}}}`,
	}, "\n")
	log := logx.NewLogger(filepath.Join(t.TempDir(), "log"))
	defer log.Close()
	if st := readEvents(strings.NewReader(events), log, nil); st.genMs != 3000 {
		t.Fatalf("genMs = %d, want 3000 (10 s step minus 7 s of tools)", st.genMs)
	}
}

func TestThinkingCountedFromReasoningEvents(t *testing.T) {
	events := `{"type":"reasoning","part":{"type":"reasoning","text":"` + strings.Repeat("a", 400) + `"}}
{"type":"step_finish","timestamp":2000,"part":{"tokens":{"output":150,"reasoning":0}}}`
	log := logx.NewLogger(filepath.Join(t.TempDir(), "log"))
	defer log.Close()
	if st := readEvents(strings.NewReader(events), log, nil); st.thinkTokens() != 100 {
		t.Fatalf("thinkTokens = %d, want 100 (400 chars of reasoning)", st.thinkTokens())
	}
}
