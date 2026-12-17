package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMCPScopeAndQueue(t *testing.T) {
	_, repo := operatorFixture(t)
	c, sys := newTestCtl(t)
	os.MkdirAll(c.projDir(), 0700)
	os.WriteFile(c.envPath("demo"), []byte("REPO="+repo+"\nPROJECT_REMOTE_URL=git@github.com:example/demo.git\n"), 0600)
	server := mcpServer{controller: c, project: "demo"}
	_, tools := server.tools()
	for _, blocked := range []string{"list_projects", "compare_benchmarks", "queue_goal", "file_ticket", "start_worker", "create_project"} {
		if _, ok := tools[blocked]; ok {
			t.Fatalf("exposed %s", blocked)
		}
	}
	if _, ok := tools["read_project_file"].validate(mcpObject{"key": "goal", "project": "other"}); ok {
		t.Fatal("project override")
	}
	if _, err := server.call(tools["read_project_file"], map[string]string{"key": "../.env"}); err == nil {
		t.Fatal("path accepted")
	}
	if snap, err := server.call(tools["project_snapshot"], map[string]string{"max": "300"}); err != nil || len(snap.(string)) > 307 {
		t.Fatal("max not honoured", err, len(snap.(string)))
	}
	if _, err := server.call(tools["project_snapshot"], map[string]string{"max": "abc"}); err == nil {
		t.Fatal("bad max accepted")
	}
	server.project = ""
	_, tools = server.tools()
	if _, ok := tools["compare_benchmarks"]; !ok {
		t.Fatal("missing comparison")
	}
	if _, ok := tools["file_ticket"]; ok {
		t.Fatal("workspace writes on by default")
	}
	server.manage = true
	_, tools = server.tools()
	a := map[string]string{"project": "demo", "kind": "bug", "text": "Issue", "confirm": "other"}
	if _, err := server.call(tools["file_ticket"], a); err == nil {
		t.Fatal("wrong confirmation")
	}
	a["confirm"] = "demo"
	if _, err := server.call(tools["file_ticket"], a); err != nil {
		t.Fatal(err)
	}
	if inboxCount(repo) != 1 || sys.active["demo"] {
		t.Fatal("ticket must only enqueue")
	}
	a["brief"] = "Add support for offline CSV round trips."
	if _, err := server.call(tools["queue_goal"], a); err != nil {
		t.Fatal(err)
	}
	if len(queuedGoals(c.projDir(), "demo")) != 1 || sys.active["demo"] {
		t.Fatal("goal should only be queued")
	}
	if _, err := server.call(tools["start_worker"], a); err != nil || !sys.active["demo"] {
		t.Fatal("fake start", err)
	}
	if _, err := server.call(tools["stop_worker"], a); err != nil || sys.active["demo"] {
		t.Fatal("fake stop", err)
	}
}

func TestMCPHTTPEndpoint(t *testing.T) {
	_, repo := operatorFixture(t)
	c, _ := newTestCtl(t)
	os.MkdirAll(c.projDir(), 0700)
	os.WriteFile(c.envPath("demo"), []byte("REPO="+repo+"\n"), 0600)
	h := newHandler(webCfg{Projects: func() []project { return loadProjects(c.projDir()) }, Token: "viewer-token", AdminToken: "admin-token-0123456789", Ctl: c})
	post := func(tok, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/mcp", bytes.NewReader([]byte(body)))
		if tok != "" {
			r.Header.Set("Authorization", "Bearer "+tok)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := post("", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`); w.Code != http.StatusUnauthorized {
		t.Fatalf("no token: %d", w.Code)
	}
	if w := post("admin-token-0123456789", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"name":"openloop"`) {
		t.Fatalf("initialize: %d %s", w.Code, w.Body.String())
	}
	if w := post("admin-token-0123456789", `{"jsonrpc":"2.0","method":"notifications/initialized"}`); w.Code != 200 || strings.TrimSpace(w.Body.String()) != "" {
		t.Fatalf("notification: %d %q", w.Code, w.Body.String())
	}
	list := post("admin-token-0123456789", `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`).Body.String()
	if !strings.Contains(list, "list_projects") || !strings.Contains(list, "file_ticket") {
		t.Fatalf("admin tools/list: %s", list)
	}
	if viewer := post("viewer-token", `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`).Body.String(); !strings.Contains(viewer, "list_projects") || strings.Contains(viewer, "file_ticket") {
		t.Fatalf("viewer must get read-only tools: %s", viewer)
	}
	r := httptest.NewRequest("GET", "/mcp", nil)
	r.Header.Set("Authorization", "Bearer admin-token-0123456789")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET: %d", w.Code)
	}
}

func TestChatEvents(t *testing.T) {
	m := chatModel{}
	out := `{"type":"system","model":"claude-opus-5-5"}
{"type":"rate_limit_event","rate_limit_info":{"unifiedWindows":{"five_hour":{"utilization":0.23,"resetsAt":1234}}}}
{"type":"result","result":"ok","usage":{"input_tokens":2,"cache_read_input_tokens":9,"cache_creation_input_tokens":4,"output_tokens":5}}`
	answer, u, l := decodeChat([]byte(out), &m)
	if answer != "ok" || m.Model != "claude-opus-5-5" || u.Input != 15 || u.Cached != 9 || u.Output != 5 || len(l.Windows) != 1 || l.Windows[0].Used != 23 {
		t.Fatal(m, u, l)
	}
	out = `{"type":"item.completed","item":{"type":"mcp_tool_call","text":"private"}}
{"type":"item.completed","item":{"type":"agent_message","text":"done"}}
{"type":"turn.completed","usage":{"input_tokens":70,"cached_input_tokens":30,"output_tokens":11}}`
	answer, u, _ = decodeChat([]byte(out), &m)
	if answer != "done" || u.Input != 70 || u.Cached != 30 || u.Output != 11 {
		t.Fatal(answer, u)
	}
	dir := t.TempDir()
	t.Setenv("CODEX_HOME", dir)
	os.WriteFile(filepath.Join(dir, "config.toml"), []byte("model = \"gpt-6.3-astra\"\nmodel_reasoning_effort = \"low\"\n[profiles.alt]\nmodel = \"other\""), 0600)
	if got := chatPreference("Codex"); !strings.Contains(got.Model, "astra") || got.Effort != "low" {
		t.Fatal(got)
	}
}
