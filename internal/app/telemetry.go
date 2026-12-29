package app

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"openloop/internal/logx"
	"openloop/internal/redact"
	"os"
	"strings"
	"time"
)

const telemetryFile = "openloop-metrics.jsonl"

type tokens struct {
	Input      int `json:"input"`
	CacheRead  int `json:"cacheRead"`
	CacheWrite int `json:"cacheWrite"`
	Output     int `json:"output"`
	Reasoning  int `json:"reasoning"`
}

func (t tokens) total() int { return t.Input + t.CacheRead + t.CacheWrite + t.Output + t.Reasoning }

func (t *tokens) add(next tokens) {
	t.Input += next.Input
	t.CacheRead += next.CacheRead
	t.CacheWrite += next.CacheWrite
	t.Output += next.Output
	t.Reasoning += next.Reasoning
}

type editMetric struct {
	ElapsedMS int64   `json:"elapsedMs"`
	Tokens    *tokens `json:"tokensThroughStep,omitempty"`
}

type sessionMetric struct {
	ID             string         `json:"id,omitempty"`
	Role           string         `json:"role"`
	Model          string         `json:"model"`
	Variant        string         `json:"requestedVariant,omitempty"`
	ElapsedMS      int64          `json:"elapsedMs"`
	End            string         `json:"end"`
	Calls          map[string]int `json:"calls,omitempty"`
	Tokens         tokens         `json:"tokens"`
	Steps          int            `json:"steps"`
	ReasoningSteps int            `json:"reasoningSteps"`
	FirstSource    *editMetric    `json:"firstSourceEdit,omitempty"`
	FirstTest      *editMetric    `json:"firstTestEdit,omitempty"`
}

type metricEvent struct {
	Kind      string         `json:"kind"`
	At        time.Time      `json:"at"`
	Commit    string         `json:"commit,omitempty"`
	Milestone string         `json:"milestone,omitempty"`
	Session   *sessionMetric `json:"session,omitempty"`
}

// Appending one line keeps operator play confirmations and worker events independent.
func recordMetric(repo string, e metricEvent) error {
	e.At = time.Now().UTC()
	e.Commit = gitHead(repo)
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(gitSub(repo, telemetryFile), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(b, '\n'))
	return err
}

func logMetric(repo string, e metricEvent, log *logx.Logger) {
	if err := recordMetric(repo, e); err != nil {
		log.Log("could not write performance metric: %v", err)
	}
}

func readMetrics(repo string) ([]metricEvent, error) {
	f, err := os.Open(gitSub(repo, telemetryFile))
	if errors.Is(err, os.ErrNotExist) {
		return []metricEvent{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	events := []metricEvent{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var e metricEvent
		if json.Unmarshal(sc.Bytes(), &e) == nil {
			events = append(events, e)
		}
	}
	return events, sc.Err()
}

type metricTotals struct {
	Sessions  int    `json:"sessions"`
	ElapsedMS int64  `json:"sessionMs"`
	Tokens    tokens `json:"tokens"`
}

func (m *metricTotals) add(s *sessionMetric) {
	m.Sessions++
	m.ElapsedMS += s.ElapsedMS
	m.Tokens.add(s.Tokens)
}

type milestoneMetrics struct {
	metricTotals
	Verified bool `json:"verified"`
}

type metricsReport struct {
	StartedAt *time.Time `json:"startedAt,omitempty"`
	metricTotals
	Closed        int                          `json:"verifiedMilestones"`
	TokensPerPass *int                         `json:"tokensPerVerifiedMilestone,omitempty"`
	BudgetStops   int                          `json:"budgetStops"`
	BudgetPct     *float64                     `json:"budgetStopPct,omitempty"`
	EndReasons    map[string]int               `json:"endReasons"`
	ToolCalls     map[string]int               `json:"toolCalls"`
	ToolPct       map[string]float64           `json:"toolCallPct"`
	Milestones    map[string]*milestoneMetrics `json:"milestones"`
	FirstPlayable *int64                       `json:"firstHumanPlayableMs,omitempty"`
	FirstUX       *int64                       `json:"firstPlayTestPassedMs,omitempty"`
	Completed     *int64                       `json:"fullAcceptanceMs,omitempty"`
	Events        []metricEvent                `json:"events"`
}

func summarizeMetrics(events []metricEvent) metricsReport {
	r := metricsReport{
		EndReasons: map[string]int{}, ToolCalls: map[string]int{},
		ToolPct: map[string]float64{}, Milestones: map[string]*milestoneMetrics{}, Events: events,
	}
	var calls int
	for _, e := range events {
		if e.Kind == "run-start" && r.StartedAt == nil {
			r.StartedAt = &e.At
		}
		var milestone *milestoneMetrics
		if e.Milestone != "" {
			milestone = r.Milestones[e.Milestone]
			if milestone == nil {
				milestone = &milestoneMetrics{}
				r.Milestones[e.Milestone] = milestone
			}
		}
		switch {
		case e.Kind == "session" && e.Session != nil:
			s := e.Session
			r.metricTotals.add(s)
			if milestone != nil {
				milestone.add(s)
			}
			r.EndReasons[s.End]++
			for name, n := range s.Calls {
				r.ToolCalls[name] += n
				calls += n
			}
			switch s.End {
			case "timeout", "context_cap", "compaction_limit", "output_limit":
				r.BudgetStops++
			}
		case e.Kind == "milestone-verified" && milestone != nil && !milestone.Verified:
			milestone.Verified = true
			r.Closed++
		case e.Kind == "human-playable" && r.StartedAt != nil && r.FirstPlayable == nil:
			ms := e.At.Sub(*r.StartedAt).Milliseconds()
			r.FirstPlayable = &ms
		case e.Kind == "ux-verified" && r.StartedAt != nil && r.FirstUX == nil:
			ms := e.At.Sub(*r.StartedAt).Milliseconds()
			r.FirstUX = &ms
		case e.Kind == "goal-verified" && r.StartedAt != nil:
			ms := e.At.Sub(*r.StartedAt).Milliseconds()
			r.Completed = &ms
		}
	}
	if r.Closed > 0 {
		n := r.Tokens.total() / r.Closed
		r.TokensPerPass = &n
	}
	if r.Sessions > 0 {
		pct := 100 * float64(r.BudgetStops) / float64(r.Sessions)
		r.BudgetPct = &pct
	}
	for name, n := range r.ToolCalls {
		r.ToolPct[name] = 100 * float64(n) / float64(calls)
	}
	return r
}

func metricsCommand(action, repo string) error {
	events, err := readMetrics(repo)
	if err != nil {
		return err
	}
	if action == "record-playable" {
		if err := recordPlayable(repo, events); err != nil {
			return err
		}
		fmt.Println("Recorded human-confirmed play for", gitHead(repo))
		return nil
	}
	out := json.NewEncoder(os.Stdout)
	out.SetIndent("", "  ")
	return out.Encode(summarizeMetrics(events))
}

// recordPlayable stamps a person-confirmed play of the current commit (CLI and the Overview's button).
func recordPlayable(repo string, events []metricEvent) error {
	if len(events) == 0 || gitHead(repo) == "" {
		return errors.New("no run metrics yet: the loop records them from its next start")
	}
	if gitDirty(repo) { // the event names HEAD, and what was played may not be HEAD (engineering review OL-34)
		return errors.New("the project has uncommitted changes, so this play cannot be tied to a commit: record it once they are committed (a running loop commits between items)")
	}
	return recordMetric(repo, metricEvent{Kind: "human-playable"})
}

func metricMilestone(role, line string) string {
	switch role {
	case "increment", "qa", "review", "handoff", "analyze", "split", "rethink", "fault":
		return redact.Redact(line)
	}
	return ""
}

// metricCommand splits shell calls that drive a terminal UI by hand (tmux) from ones that use `openloop play`, so a run
// shows whether the models take up the tool (firstdiff, named in every increment prompt, went unused on qwen8080).
func metricCommand(bucket, input string) string {
	switch {
	case bucket != "command":
		return bucket
	case strings.Contains(input, "openloop play") || strings.Contains(input, "openloop\" play"):
		return "play"
	case strings.Contains(input, "openloop sst") || strings.Contains(input, "openloop\" sst"):
		return "sst"
	case strings.Contains(input, "tmux "):
		return "tmux"
	}
	return bucket
}

func metricTool(tool string) string {
	switch strings.ToLower(tool) {
	case "read", "grep", "glob", "list", "ls", "search", "webfetch", "websearch":
		return "readSearch"
	case "edit", "write", "patch", "apply_patch", "multiedit", "str_replace_edit":
		return "editWrite"
	case "shell", "bash", "terminal", "exec":
		return "command"
	default:
		return "other"
	}
}

// Observe workspace changes after tools, including source written through a shell.
// The token sample is filled after the step containing the observed edit finishes.
func trackMetricEdits(repo, base string) func(*stats) {
	return func(s *stats) {
		if base == "" || s.firstSource != nil && s.firstTest != nil {
			return
		}
		source, tests := tddSplit(changedFiles(repo, base))
		ms := time.Since(s.start).Milliseconds()
		if s.firstSource == nil && len(source) != 0 {
			s.firstSource = &editMetric{ElapsedMS: ms}
		}
		if s.firstTest == nil && len(tests) != 0 {
			s.firstTest = &editMetric{ElapsedMS: ms}
		}
	}
}
