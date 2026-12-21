package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// pilotFixture: a config dir with a Claude token and project "demo" on a qwen ladder, an OpenLoop checkout, and fake
// claude/opencode that record their arguments and print a canned stream.
func pilotFixture(t *testing.T) (*controller, string) {
	if pilotUnderSystemd() {
		t.Skip("under a systemd service the pilot would start real scopes")
	}
	cfg, repo, bin := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("OPENLOOP_PILOT_DIR", repo)
	os.MkdirAll(filepath.Join(repo, ".git"), 0755)
	os.MkdirAll(filepath.Join(cfg, "openloop", "projects"), 0700)
	os.WriteFile(filepath.Join(cfg, "openloop", "claude.token"), []byte("tok"), 0600)
	os.WriteFile(filepath.Join(cfg, "openloop", "projects", "demo.env"), []byte("REPO=/srv/demo\nOPENLOOP_LADDER=qwen4/qwen4-35b-a3b\n"), 0600)
	args := filepath.Join(cfg, "args")
	os.WriteFile(filepath.Join(bin, "claude"), []byte(`#!/bin/sh
printf '%s\n' claude "$@" >> `+args+`; echo ---- >> `+args+`
cat >/dev/null
echo '{"type":"system","subtype":"init","model":"claude-fixture"}'
echo '{"type":"assistant","message":{"content":[{"type":"text","text":"on it"},{"type":"tool_use","name":"Bash","input":{"command":"go test ./... | tail -3"}}],"usage":{"input_tokens":10,"cache_read_input_tokens":90,"output_tokens":7}}}'
echo '{"type":"user","message":{"content":[{"type":"tool_result","content":"ok  openloop"}]}}'
echo '{"type":"system","subtype":"permission_denied","tool_name":"Bash","message":"needs approval"}'
echo '{"type":"result","subtype":"success","num_turns":2,"usage":{"input_tokens":120,"output_tokens":40},"modelUsage":{"claude-fixture":{"contextWindow":1000000}},"permission_denials":[{"tool_name":"Bash","tool_input":{"command":"systemctl --user restart openloop@x && echo hi"}}]}'
`), 0755)
	os.WriteFile(filepath.Join(bin, "opencode"), []byte(`#!/bin/sh
printf '%s\n' opencode "$@" >> `+args+`; echo ---- >> `+args+`
cat > `+filepath.Join(cfg, "stdin")+`
echo '{"type":"tool_use","sessionID":"ses_abc123","part":{"tool":"shell","state":{"input":{"command":"date"},"output":"Thu"}}}'
echo '{"type":"text","sessionID":"ses_abc123","part":{"text":"done"}}'
`), 0755)
	t.Setenv("OPENLOOP_OPERATOR_CMD", filepath.Join(bin, "claude"))
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	return &controller{CfgDir: filepath.Join(cfg, "openloop")}, args
}

func pilotWait(id string) {
	for i := 0; pilotBusy(id) && i < 100; i++ {
		time.Sleep(50 * time.Millisecond)
	}
}

func kindsOf(evs []pilotEvent) string {
	var k []string
	for _, e := range evs {
		k = append(k, e.Kind)
	}
	return strings.Join(k, " ")
}

func TestPilotClaudeSessionResumesAndAllows(t *testing.T) {
	c, argsFile := pilotFixture(t)
	res, err := c.pilotSend("", apiBody{Text: "check the loops"})
	if err != nil {
		t.Fatal(err)
	}
	id := res["session"].(string)
	pilotWait(id)
	st := pilotState(id, 0)
	evs := st["events"].([]pilotEvent)
	if kindsOf(evs) != "you model text tool output result denied" {
		t.Fatalf("events %s", kindsOf(evs))
	}
	if evs[1].Kind != "model" || evs[1].Text != "claude-fixture" || evs[5].Ctx != 0 || evs[5].Out != 40 || evs[5].Window != 1000000 || evs[3].Ctx != 100 {
		t.Fatalf("model and usage %q %+v %+v", evs[1].Text, evs[5], evs[3])
	}
	if d := evs[6]; !slices.Equal(d.Allow, []string{"Bash(systemctl --user restart openloop@x)", "Bash(echo hi)"}) {
		t.Fatalf("allow rules %v", d.Allow)
	}
	if _, err := c.pilotSend("", apiBody{ID: id, Allow: evs[6].Allow}); err != nil {
		t.Fatal(err)
	}
	pilotWait(id)
	b, _ := os.ReadFile(argsFile)
	turns := strings.Split(string(b), "----\n")
	if !strings.Contains(turns[0], "--session-id\n"+id+"\n") || !strings.Contains(turns[1], "--resume\n"+id+"\n") {
		t.Fatalf("want --session-id then --resume %s:\n%s", id, b)
	}
	if !strings.Contains(turns[1], "\nBash(systemctl --user restart openloop@x)\n") || strings.Contains(turns[0], "Bash(systemctl --user restart") {
		t.Fatalf("the allowed rule must reach only the later turn:\n%s", b)
	}
	if more := pilotState(id, st["offset"].(int64))["events"].([]pilotEvent); len(more) == 0 || more[0].Text != "The owner allowed what you asked for. Continue." {
		t.Fatalf("the poll from the offset must return only the new turn: %+v", more)
	}
	if l := c.pilotList(workspaceKey)["sessions"].([]pilotSess); len(l) != 1 || l[0].ID != id || l[0].Title != "check the loops" {
		t.Fatalf("list %+v", l)
	}
	if _, err := c.pilotSend("", apiBody{Text: "x", Provider: "Local"}); err == nil {
		t.Fatal("the workspace has no local model")
	}
	if _, err := c.pilotDelete("", apiBody{ID: id}); err != nil || len(c.pilotList(workspaceKey)["sessions"].([]pilotSess)) != 0 {
		t.Fatalf("delete: %v", err)
	}
}

func TestPilotLocalProjectSessionContinues(t *testing.T) {
	c, argsFile := pilotFixture(t)
	res, err := c.pilotSend("", apiBody{Name: "demo", Provider: "Local", Text: "what is stuck?"})
	if err != nil {
		t.Fatal(err)
	}
	id := res["session"].(string)
	pilotWait(id)
	if k := kindsOf(pilotState(id, 0)["events"].([]pilotEvent)); k != "you tool output text result" {
		t.Fatalf("events %s", k)
	}
	first, _ := os.ReadFile(filepath.Join(filepath.Dir(argsFile), "stdin"))
	if !strings.Contains(string(first), "about the project demo") || !strings.Contains(string(first), "what is stuck?") {
		t.Fatalf("the first local message must carry the operator prompt and the project: %q", first)
	}
	if _, err := c.pilotSend("", apiBody{ID: id, Text: "and now?"}); err != nil {
		t.Fatal(err)
	}
	pilotWait(id)
	b, _ := os.ReadFile(argsFile)
	turns := slices.DeleteFunc(strings.Split(string(b), "----\n"), func(s string) bool { return !strings.Contains(s, "--standalone") }) // modelArgs probes `run --help` once
	if len(turns) != 2 || !strings.Contains(turns[0], "--model\nqwen4/qwen4-35b-a3b\n") || strings.Contains(turns[0], "--session") || !strings.Contains(turns[1], "--session\nses_abc123\n") {
		t.Fatalf("want the ladder's model, then --session ses_abc123:\n%s", b)
	}
	if l := c.pilotList("demo"); l["local"] != "qwen4/qwen4-35b-a3b" || len(l["sessions"].([]pilotSess)) != 1 || len(c.pilotList(workspaceKey)["sessions"].([]pilotSess)) != 0 {
		t.Fatalf("project list %+v", l)
	}
	if _, err := c.pilotStop("", apiBody{ID: "../../x"}); err == nil {
		t.Fatal("a session id must be a uuid")
	}
}

func TestPilotLocalContextAndClaudeLimits(t *testing.T) {
	if e := parsePilotLine([]byte(`{"type":"step_finish","part":{"tokens":{"input":5000,"cache":{"read":120000,"write":0}}}}`)); len(e) != 1 || e[0].Kind != "usage" || e[0].Ctx != 125000 {
		t.Fatalf("opencode context %+v", e)
	}
	parsePilotLine([]byte(`{"type":"rate_limit_event","rate_limit_info":{"unifiedWindows":{"five_hour":{"utilization":0.56,"resetsAt":4102444800}}}}`))
	if w := accountUsage(t.Context())["Claude"].(chatLimits).Windows; len(w) != 1 || int(w[0].Used+0.5) != 56 {
		t.Fatalf("limits not remembered: %+v", w)
	}
}

func TestPilotCompactBoundary(t *testing.T) {
	e := parsePilotLine([]byte(`{"type":"system","subtype":"compact_boundary","compact_metadata":{"trigger":"manual","pre_tokens":27281,"post_tokens":10696}}`))
	if len(e) != 1 || e[0].Kind != "result" || e[0].Text != "compacted 27k → 10k tokens" || e[0].Ctx != 10696 {
		t.Fatalf("compact %+v", e)
	}
}

// OL-16: simultaneous sends to one session start exactly one turn and append exactly one input.
func TestPilotConcurrentSendsStartOneTurn(t *testing.T) {
	c, _ := pilotFixture(t)
	res, err := c.pilotSend("", apiBody{Text: "first"})
	if err != nil {
		t.Fatal(err)
	}
	id := res["session"].(string)
	pilotWait(id)
	slow := filepath.Join(t.TempDir(), "claude")
	os.WriteFile(slow, []byte("#!/bin/sh\ncat >/dev/null\nsleep 1\n"), 0755)
	t.Setenv("OPENLOOP_OPERATOR_CMD", slow)
	var wg sync.WaitGroup
	var ok atomic.Int32
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := c.pilotSend("", apiBody{ID: id, Text: "again"}); err == nil {
				ok.Add(1)
			}
		}()
	}
	wg.Wait()
	pilotWait(id)
	b, _ := os.ReadFile(pilotLog(id))
	if n := strings.Count(string(b), `"text":"again"`); ok.Load() != 1 || n != 1 {
		t.Fatalf("%d sends started, %d inputs appended", ok.Load(), n)
	}
}
