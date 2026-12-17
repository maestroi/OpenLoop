package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestPilotTurnsResumeAndAllow(t *testing.T) {
	if pilotUnderSystemd() {
		t.Skip("under a systemd service the pilot would start a real scope")
	}
	cfg, repo := t.TempDir(), t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("OPENLOOP_PILOT_DIR", repo)
	os.MkdirAll(filepath.Join(repo, ".git"), 0755)
	os.MkdirAll(filepath.Join(cfg, "openloop"), 0700)
	os.WriteFile(filepath.Join(cfg, "openloop", "claude.token"), []byte("tok"), 0600)
	argsFile := filepath.Join(cfg, "args")
	fake := filepath.Join(cfg, "claude")
	os.WriteFile(fake, []byte(`#!/bin/sh
printf '%s\n' "$@" >> `+argsFile+`
echo ---- >> `+argsFile+`
cat >/dev/null
echo '{"type":"system","subtype":"init"}'
echo '{"type":"assistant","message":{"content":[{"type":"text","text":"on it"},{"type":"tool_use","name":"Bash","input":{"command":"go test ./... | tail -3"}}]}}'
echo '{"type":"user","message":{"content":[{"type":"tool_result","content":"ok  openloop"}]}}'
echo '{"type":"system","subtype":"permission_denied","tool_name":"Bash","message":"needs approval"}'
echo '{"type":"result","subtype":"success","num_turns":2,"permission_denials":[{"tool_name":"Bash","tool_input":{"command":"systemctl --user restart openloop@x && echo hi"}}]}'
`), 0755)
	t.Setenv("OPENLOOP_OPERATOR_CMD", fake)
	c := &controller{}
	wait := func() {
		for i := 0; pilotBusy() && i < 100; i++ {
			time.Sleep(50 * time.Millisecond)
		}
	}
	if _, err := c.pilotSend("", apiBody{Text: "check the loops"}); err != nil {
		t.Fatal(err)
	}
	wait()
	st := pilotState(0)
	evs := st["events"].([]pilotEvent)
	var kinds []string
	for _, e := range evs {
		kinds = append(kinds, e.Kind)
	}
	if strings.Join(kinds, " ") != "you text tool output result denied" {
		t.Fatalf("events %v", kinds)
	}
	if d := evs[5]; !slices.Equal(d.Allow, []string{"Bash(systemctl --user restart openloop@x)", "Bash(echo hi)"}) {
		t.Fatalf("allow rules %v", d.Allow)
	}
	if evs[2].Text != "$ go test ./... | tail -3" {
		t.Fatalf("tool %q", evs[2].Text)
	}
	// the owner allows the denied rules: the next turn resumes the same session with them allowed
	if _, err := c.pilotSend("", apiBody{Allow: evs[5].Allow}); err != nil {
		t.Fatal(err)
	}
	wait()
	b, _ := os.ReadFile(argsFile)
	turns := strings.Split(string(b), "----\n")
	id := st["session"].(string)
	if !strings.Contains(turns[0], "--session-id\n"+id+"\n") || !strings.Contains(turns[1], "--resume\n"+id+"\n") {
		t.Fatalf("want --session-id then --resume %s:\n%s", id, b)
	}
	if !strings.Contains(turns[1], "\nBash(systemctl --user restart openloop@x)\n") || strings.Contains(turns[0], "Bash(systemctl --user restart") {
		t.Fatalf("the allowed rule must reach only the later turn:\n%s", b)
	}
	if more := pilotState(st["offset"].(int64))["events"].([]pilotEvent); len(more) == 0 || more[0].Text != "The owner allowed what you asked for. Continue." {
		t.Fatalf("the poll from the offset must return only the new turn: %+v", more)
	}
	// a new session starts with --session-id again and a fresh log
	if _, err := c.pilotSend("", apiBody{Text: "hi", Kind: "new"}); err != nil {
		t.Fatal(err)
	}
	wait()
	if id2 := pilotSession(false); id2 == id || len(id2) != 36 {
		t.Fatalf("new session id %q", id2)
	}
}
