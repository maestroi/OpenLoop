package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOperatorChat(t *testing.T) {
	home, repo := operatorFixture(t)
	c, _ := newTestCtl(t)
	os.MkdirAll(c.projDir(), 0700)
	os.WriteFile(c.envPath("demo"), []byte("REPO="+repo+"\n"), 0600)
	t.Setenv("CODEX_HOME", home)
	t.Setenv("OPENLOOP_OPERATOR_MAX", "2")
	os.WriteFile(filepath.Join(home, "auth.json"), []byte("{}"), 0600)
	os.WriteFile(filepath.Join(home, "openloop", "claude.token"), []byte("private-token"), 0600)
	fake := filepath.Join(home, "codex")
	os.WriteFile(fake, []byte(`#!/bin/sh
test ! -f GOAL.md || exit 1
body=$(cat)
echo "$body" | grep -q earlier || exit 1
echo "$body" | grep -q 'failed again' || exit 1
extra=$(echo "$body" | grep -o Service-wide | head -1)
echo '{"type":"result","result":"earlier failed again ghp_1234567890123456789012345 '"$extra"'"}'
`), 0700)
	t.Setenv("PATH", home+":"+os.Getenv("PATH"))
	t.Setenv("OPENLOOP_OPERATOR_CMD", fake)
	before := gitOut(repo, "rev-parse", "HEAD")
	b := apiBody{Provider: "unknown", Scope: "Project", History: [][2]string{{"earlier", "answer"}}, Text: "why?"}
	if _, err := c.chat("demo", b); err == nil {
		t.Fatal("accepted unknown provider")
	}
	for _, p := range []string{"Codex", "Claude"} {
		b.Provider = p
		if p == "Claude" {
			b.Scope = "Benchmark"
		}
		res, err := c.chat("demo", b)
		if err != nil {
			t.Fatal(err)
		}
		got := res["answer"].(string)
		if !strings.Contains(got, "earlier") || !strings.Contains(got, "failed again") || strings.Contains(got, "ghp_") || strings.Contains(got, "Service-wide") != (p == "Claude") {
			t.Fatalf("bad snapshot %s", got)
		}
	}
	if _, err := c.chat("demo", b); err == nil {
		t.Fatal("missed budget")
	}
	if !repoClean(repo) || gitOut(repo, "rev-parse", "HEAD") != before {
		t.Fatal("chat touched worker checkout")
	}
	var out bytes.Buffer
	err := c.serveEvidence("demo", strings.NewReader(`{"id":1,"method":"initialize"}
{"method":"notifications/initialized"}
{"id":2,"method":"tools/call","params":{"name":"project_snapshot"}}
{"id":3,"method":"tools/call","params":{"name":"project_snapshot","arguments":{"repo":"/"}}}
`), &out)
	if err != nil || strings.Count(out.String(), "\n") != 3 || !strings.Contains(out.String(), "failed again") || !strings.Contains(out.String(), "-32602") {
		t.Fatalf("MCP %v %s", err, out.String())
	}
}

func TestWorkspaceGoalWithoutProject(t *testing.T) {
	home, _ := operatorFixture(t)
	c, _ := newTestCtl(t)
	os.WriteFile(filepath.Join(home, "openloop", "claude.token"), []byte("private-token"), 0600)
	fake := filepath.Join(home, "claude")
	os.WriteFile(fake, []byte(`#!/bin/sh
body=$(cat)
echo "$body" | grep -q 'How a person uses it' || exit 1
echo "$body" | grep -Eq 'Service-wide|failed again' && exit 1
echo '{"type":"result","result":"How a person uses it"}'
`), 0700)
	t.Setenv("OPENLOOP_OPERATOR_CMD", fake)
	t.Setenv("OPENLOOP_OPERATOR_MAX", "1")
	b := apiBody{Provider: "Claude", Text: "Draft a project", Scope: "Benchmark"}
	result, err := c.workspaceChat("ignored", b)
	if err != nil {
		t.Fatal(err)
	}
	got := result["answer"].(string)
	if !strings.Contains(got, "How a person uses it") || strings.Contains(got, "Service-wide") || strings.Contains(got, "failed again") {
		t.Fatal("workspace should use the skill without project data")
	}
	if _, err := c.workspaceChat("", b); err == nil {
		t.Fatal("expected independent workspace budget")
	}
}
