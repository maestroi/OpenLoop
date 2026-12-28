package app

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"openloop/internal/dur"
	"openloop/internal/logx"
	"openloop/internal/redact"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

type stats struct {
	start                               time.Time
	steps, tools, toolErrs, compactions int
	peakCtx, lastCtx, outTok            int
	stepStart                           int64 // ms
	stepToolMs                          int64 // tool run time inside the current step: not generation
	genMs                               int64
	lastErr                             string   // last error event or abort reason
	think, retries                      int      // reasoning tokens; consecutive transport retries
	thinkChars                          int      // text of the `reasoning` events (opencode run --thinking)
	sinceEdit, noEditLimit              int      // tool calls since the last edit; abort threshold for it
	ctxCap                              int      // abort once the context passes this many tokens (0 = no cap)
	calls                               []string // the last few tool calls, for the live view
	sessionID, text                     string   // opencode session id; the agent's visible reply text
	usage                               tokens
	pendingRetry                        string // a model call opencode is still retrying (cleared when a step finishes)
	reasoningSteps                      int
	endReason                           string
	toolBuckets                         map[string]int
	commands                            []string // every shell command, for the lead's tool digest
	firstSource, firstTest              *editMetric
	onTool                              func(*stats)
	answered                            *atomic.Bool // the last event was the model's final answer: no more work follows
	onEvent                             func(*stats) // called after each tool call and step (live view)
}

// pulse: the session's state in one line, for the heartbeat log line: steps, context, and its last words (or last tool call).
func (s *stats) pulse() string {
	last := ""
	if t := strings.TrimSpace(s.text); t != "" {
		last = strings.TrimSpace(t[strings.LastIndex(t, "\n")+1:])
	} else if len(s.calls) > 0 {
		last = s.calls[len(s.calls)-1]
	}
	if r := []rune(last); len(r) > 120 { // text parts arrive glued together: the newest words are at the end
		last = "…" + string(r[len(r)-120:])
	}
	return fmt.Sprintf("%d steps, ctx %s | last: %s", s.steps, k(s.lastCtx), last)
}

func (s *stats) elapsed() time.Duration { return time.Since(s.start).Round(time.Second) }

func (s *stats) String() string {
	r := fmt.Sprintf("%d steps, %d tools (%d err) | ctx peak %s | compactions %d", s.steps, s.tools, s.toolErrs, k(s.peakCtx), s.compactions)
	if s.genMs > 0 {
		r += fmt.Sprintf(" | out %s (think %s) @ %.0f tok/s gen, %.0f wall", k(s.outTok), k(s.thinkTokens()), float64(s.outTok)/(float64(s.genMs)/1000), float64(s.outTok)/time.Since(s.start).Seconds())
	}
	return r
}

func k(n int) string {
	if n >= 1000 {
		return fmt.Sprintf("%.1fk", float64(n)/1000)
	}
	return fmt.Sprint(n)
}

type event struct {
	Type      string                         `json:"type"`
	SessionID string                         `json:"sessionID"`
	Timestamp int64                          `json:"timestamp"`
	Error     struct{ Type, Message string } `json:"error"`
	Part      struct {
		Tool   string `json:"tool"`
		Reason string `json:"reason"`
		Text   string `json:"text"` // a text part's delta
		State  struct {
			Status string
			Input  json.RawMessage
			Time   struct{ Start, End, Ran, Completed int64 } // opencode 2.4 start/end, later ran/completed
		} `json:"state"`
		Tokens struct {
			Input, Output int
			Reasoning     *int
			Cache         struct{ Read, Write int }
		} `json:"tokens"`
	} `json:"part"`
}

const (
	maxNoEditing = 50 // tool calls without any edit = exploring, not fixing
)

// noEditLimitFor is how many tool calls in a row a session may make without an edit.
func noEditLimitFor(name string) int {
	switch name {
	case "analyze", "review", "qa", "play", "retest": // read-only roles: no edits is their normal state
		return 1 << 30
	case "handoff": // answer from memory: the first tool call ends it
		return 1
	case "solo": // the light loop builds a whole goal at once and reads for it first: the writing goal was stopped after 5 of its 90 minutes (2026-12-27)
		return 4 * maxNoEditing
	}
	return maxNoEditing
}

// thrash reports why a session looks hopeless, from its tool-call stream alone. Identical calls in a row are not
// counted: that guard was for a model sampled at the wrong temperature, and it stopped sessions polling a long gate.
func (s *stats) thrash(tool, input string) string {
	if strings.Contains(tool, "edit") || strings.Contains(tool, "write") || strings.Contains(tool, "patch") ||
		(tool == "shell" || tool == "bash") && (strings.Contains(input, "sed -i") || strings.Contains(input, ">")) {
		s.sinceEdit = 0
	} else {
		s.sinceEdit++
	}
	if s.sinceEdit == s.noEditLimit {
		return fmt.Sprintf("thrashing: %d tool calls without an edit", s.sinceEdit)
	}
	return ""
}

// readEvents consumes opencode's --format json stream. Compactions are logged live
// (explicit event, or context size dropping by more than half between steps).
func readEvents(r io.Reader, log *logx.Logger, stop func(), opts ...func(*stats)) *stats {
	st := &stats{start: time.Now(), noEditLimit: maxNoEditing, toolBuckets: map[string]int{}}
	for _, o := range opts {
		o(st)
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 16<<20) // tool outputs can be big
	compacted := func(from, to int) {
		st.compactions++
		log.Log("WARN compaction #%d (ctx %s -> %s)", st.compactions, k(from), k(to))
		if st.compactions == maxCompactions && stop != nil {
			log.Log("ABORT: %d compactions, the task does not fit the context; stopping session", maxCompactions)
			st.endReason = "compaction_limit"
			st.lastErr = fmt.Sprintf("aborted after %d context compactions", maxCompactions)
			stop()
		}
	}
	for sc.Scan() {
		var e event
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			continue
		}
		if e.SessionID != "" {
			st.sessionID = e.SessionID
		}
		if st.answered != nil {
			switch e.Type {
			case "step_finish":
				st.answered.Store(e.Part.Reason == "stop")
			case "step_start", "text", "reasoning", "tool_use", "retry", "error":
				st.answered.Store(false)
			}
		}
		switch e.Type {
		case "text":
			st.text += e.Part.Text
		case "reasoning":
			st.thinkChars += len(e.Part.Text)
		case "step_start":
			st.stepStart, st.stepToolMs = e.Timestamp, 0
		case "tool_use":
			st.tools++
			tm := e.Part.State.Time
			st.stepToolMs += max(tm.End-tm.Start, tm.Completed-tm.Ran, 0)
			st.toolBuckets[metricCommand(metricTool(e.Part.Tool), string(e.Part.State.Input))]++
			if metricTool(e.Part.Tool) == "command" {
				var in struct{ Command string }
				if json.Unmarshal(e.Part.State.Input, &in) == nil && in.Command != "" {
					st.commands = append(st.commands, in.Command)
				}
			}
			if st.onTool != nil {
				st.onTool(st)
			}
			st.calls = append(st.calls, fmtCall(e.Part.Tool, e.Part.State.Input)) // shown on the dashboard: no secrets
			if len(st.calls) > 8 {
				st.calls = st.calls[1:]
			}
			if e.Part.State.Status == "error" {
				st.toolErrs++
			}
			if why := st.thrash(e.Part.Tool, string(e.Part.State.Input)); why != "" && stop != nil {
				st.endReason = "tool_guard"
				st.lastErr = why
				log.Log("ABORT: %s", why)
				stop()
			}
		case "retry":
			if m := strings.ToLower(e.Error.Message); strings.Contains(m, "image input is not supported") || strings.Contains(m, "mmproj") {
				// the model is up but has no vision: not an outage (qwen8080's release play opened a screenshot on
				// Glimmer and waited "for the model" forever); later sessions are told not to open images
				if !visionless(sessionModel) {
					log.Log("the model cannot read images; its sessions from now on use text output only")
				}
				if sessionModel == "" {
					noVision = true
				} else {
					blind[modelBase(sessionModel)] = true // this model only: a text-only reviewer must not blind the builder
				}
				st.endReason, st.lastErr = "no_vision", "no_vision: the model cannot read images"
				if stop != nil {
					stop()
				}
				continue
			}
			st.pendingRetry = e.Error.Type
			if st.retries++; st.retries == 1 {
				log.Log("WARN model call failing, opencode is retrying: %s: %s", e.Error.Type, tail(redact.RedactBare(e.Error.Message), 120)) // redact before the cut drops a label
			}
			if st.retries >= maxRetries && stop != nil {
				st.endReason = "provider_retry_limit"
				st.lastErr = e.Error.Type + ": " + tail(redact.RedactBare(e.Error.Message), 120)
				log.Log("ABORT: %d retries in a row; model unreachable", st.retries)
				stop()
			}
		case "error":
			log.Log("ERROR event: %s", tail(redact.RedactBare(sc.Text()), 300))
			st.lastErr = e.Error.Type + ": " + e.Error.Message
			errKind := strings.ToLower(st.lastErr)
			if strings.Contains(errKind, "output-limit") || strings.Contains(errKind, "outputlength") || strings.Contains(errKind, "output-length") || strings.Contains(errKind, "max_output_tokens") {
				st.endReason = "output_limit"
			}
		case "compaction":
			compacted(st.lastCtx, 0)
			st.lastCtx = 0 // counted: the next step's smaller context is this same compaction (engineering review OL-24)
		case "step_finish":
			if e.Part.Reason == "length" || e.Part.Reason == "max_tokens" {
				st.endReason = "output_limit"
			}
			st.steps++
			t := e.Part.Tokens
			ctx := t.Input + t.Cache.Read + t.Cache.Write
			if st.lastCtx > 0 && ctx < st.lastCtx/2 {
				compacted(st.lastCtx, ctx)
			}
			st.lastCtx = ctx
			st.peakCtx = max(st.peakCtx, ctx)
			if st.ctxCap > 0 && ctx > st.ctxCap && stop != nil && !strings.HasPrefix(st.lastErr, "aborted after") {
				st.endReason = "context_cap"
				st.lastErr = fmt.Sprintf("aborted after the context passed %s (cap %s): the increment is too big for one session", k(ctx), k(st.ctxCap))
				log.Log("ABORT: %s", st.lastErr)
				stop()
			}
			st.outTok += t.Output
			st.usage.add(tokens{Input: t.Input, CacheRead: t.Cache.Read, CacheWrite: t.Cache.Write, Output: t.Output})
			if t.Reasoning != nil {
				st.think += *t.Reasoning
				st.usage.Reasoning += *t.Reasoning
				st.reasoningSteps++
			}
			for _, edit := range []*editMetric{st.firstSource, st.firstTest} {
				if edit != nil && edit.Tokens == nil {
					atEdit := st.usage
					edit.Tokens = &atEdit
				}
			}
			st.retries, st.pendingRetry = 0, ""
			if st.stepStart > 0 {
				st.genMs += max(e.Timestamp-st.stepStart-st.stepToolMs, 0)
			}
		}
		if st.onEvent != nil && (e.Type == "tool_use" || e.Type == "step_finish") {
			st.onEvent(st)
		}
	}
	return st
}

var ctxRe = regexp.MustCompile(`ctx peak (\d+(?:\.\d+)?)(k?)`)

var sessRe = regexp.MustCompile(`\] ([a-z][a-z-]*) \[([^\]]+)\] (\S+) \| .*@ (\d+) tok/s gen`)

// roleStat: per role+model averages over the finished sessions in the log.
type roleStat struct {
	Role    string `json:"role"`
	Model   string `json:"model"`
	AvgTime string `json:"avgTime"`
	AvgCtx  string `json:"avgCtx"`
	N       int    `json:"n"`
	AvgTok  int    `json:"avgTok"`
	// added for the overview: per-session averages of steps, tool calls and output tokens; total wall time and tool errors
	AvgSteps  int    `json:"avgSteps"`
	AvgTools  int    `json:"avgTools"`
	AvgOut    string `json:"avgOut"`
	ToolErrs  int    `json:"toolErrs"`
	TotalTime string `json:"totalTime"`
}

var (
	stepsToolsRe = regexp.MustCompile(`(\d+) steps, (\d+) tools \((\d+) err\)`)
	outTokRe     = regexp.MustCompile(`\| out ([\d.]+)(k?) `)
)

// sessionStats averages session duration and generation speed per role and model, from the log lines readEvents' summary produces.
func sessionStats(lines []string) []roleStat {
	type acc struct {
		n, tok, ctx, steps, tools, errs, out int
		dur                                  time.Duration
	}
	m := map[[2]string]*acc{}
	for _, l := range lines {
		g := sessRe.FindStringSubmatch(l)
		if g == nil {
			continue
		}
		d, err := time.ParseDuration(g[3])
		if err != nil {
			continue
		}
		var tok int
		fmt.Sscan(g[4], &tok)
		a := m[[2]string{g[1], g[2]}]
		if a == nil {
			a = &acc{}
			m[[2]string{g[1], g[2]}] = a
		}
		a.n++
		a.dur += d
		a.tok += tok
		if c := ctxRe.FindStringSubmatch(l); c != nil {
			f, _ := strconv.ParseFloat(c[1], 64)
			if c[2] == "k" {
				f *= 1000
			}
			a.ctx += int(f)
		}
		if c := stepsToolsRe.FindStringSubmatch(l); c != nil {
			st, _ := strconv.Atoi(c[1])
			to, _ := strconv.Atoi(c[2])
			er, _ := strconv.Atoi(c[3])
			a.steps, a.tools, a.errs = a.steps+st, a.tools+to, a.errs+er
		}
		if c := outTokRe.FindStringSubmatch(l); c != nil {
			f, _ := strconv.ParseFloat(c[1], 64)
			if c[2] == "k" {
				f *= 1000
			}
			a.out += int(f)
		}
	}
	var out []roleStat
	for key, a := range m {
		out = append(out, roleStat{Role: key[0], Model: key[1], AvgTime: (a.dur / time.Duration(a.n)).Round(time.Second).String(), AvgCtx: k(a.ctx / a.n),
			N: a.n, AvgTok: a.tok / a.n, AvgSteps: a.steps / a.n, AvgTools: a.tools / a.n, AvgOut: k(a.out / a.n), ToolErrs: a.errs, TotalTime: dur.Format(a.dur)})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].N != out[j].N {
			return out[i].N > out[j].N
		}
		return out[i].Role+out[i].Model < out[j].Role+out[j].Model
	})
	return out
}

// fmtCall turns a tool call into one readable line for the dashboard: "bash cargo test -p core", "read src/lib.rs"
// (the main argument only, the repo path stripped), redacted and cut at 90 characters.
func fmtCall(tool string, input []byte) string {
	var in map[string]any
	arg := string(input)
	if json.Unmarshal(input, &in) == nil {
		arg = ""
		for _, k := range []string{"command", "filePath", "path", "pattern", "url", "query", "description"} {
			if v, ok := in[k].(string); ok && v != "" {
				arg = v
				if p := strings.Split(v, "/"); (k == "filePath" || k == "path") && len(p) > 4 && strings.HasPrefix(v, "/") {
					arg = "…/" + strings.Join(p[len(p)-3:], "/") // a long absolute path: its last three parts say enough
				}
				break
			}
		}
		if wd, _ := in["workdir"].(string); wd != "" {
			arg = strings.ReplaceAll(arg, strings.TrimRight(wd, "/")+"/", "")
		}
	}
	if wd, err := os.Getwd(); err == nil {
		arg = strings.ReplaceAll(arg, wd+"/", "")
	}
	s := redact.Redact(strings.Join(strings.Fields(tool+" "+arg), " "))
	if r := []rune(s); len(r) > 90 {
		s = string(r[:89]) + "…"
	}
	return s
}

// thinkTokens: llama.cpp reports reasoning 0 (it counts it inside output), so estimate from the reasoning text.
// ponytail: ~4 characters a token; read the tokenizer if this number ever drives a decision.
func (s *stats) thinkTokens() int {
	if s.think > 0 {
		return s.think
	}
	return s.thinkChars / 4
}
