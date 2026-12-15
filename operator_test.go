package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func operatorFixture(t *testing.T) (cfgHome, repo string) {
	t.Helper()
	cfgHome = t.TempDir()
	t.Setenv("HOME", cfgHome) // isolate from the developer's ~/.claude login
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	if err := os.MkdirAll(filepath.Join(cfgHome, "openloop"), 0700); err != nil {
		t.Fatal(err)
	}
	repo = t.TempDir()
	mustGit(t, repo, "init")
	mustGit(t, repo, "config", "user.email", "t@example.com")
	mustGit(t, repo, "config", "user.name", "t")
	os.WriteFile(filepath.Join(repo, "GOAL.md"), []byte("# Goal\n\nBuild something useful enough.\n"), 0644)
	os.WriteFile(filepath.Join(repo, "PLAN.md"), []byte("# Plan\n\n- [ ] P1. first step (check: true)\n"), 0644)
	os.WriteFile(filepath.Join(repo, "NOTES.md"), []byte("# Notes\n\nfailed again on P1\n"), 0644)
	mustGit(t, repo, "add", "-A")
	mustGit(t, repo, "commit", "-m", "seed")
	return cfgHome, repo
}

func mustGit(t *testing.T, repo string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func writeFakeClaude(t *testing.T, answer string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "fake-claude")
	script := "#!/bin/sh\necho '" + strings.ReplaceAll(answer, "'", "") + "'\n"
	if err := os.WriteFile(p, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestBuildOperatorPrompt(t *testing.T) {
	if _, err := buildOperatorPrompt("", ""); err == nil {
		t.Fatal("empty ask must fail")
	}
	if _, err := buildOperatorPrompt("nope", "x"); err == nil {
		t.Fatal("bad kind must fail")
	}
	p, err := buildOperatorPrompt("stuck", "")
	if err != nil || !strings.Contains(p, "stuck") {
		t.Fatalf("stuck: %v %q", err, p)
	}
	p, err = buildOperatorPrompt("harness", "more detail")
	if err != nil || !strings.Contains(p, "harness itself") || !strings.Contains(p, "more detail") {
		t.Fatalf("harness: %v %q", err, p)
	}
	p, err = buildOperatorPrompt("setup", "")
	if err != nil || !strings.Contains(p, "set up or refine") {
		t.Fatalf("setup: %v %q", err, p)
	}
}

func TestOperatorTokenMissing(t *testing.T) {
	_, repo := operatorFixture(t)
	t.Setenv("OPENLOOP_OPERATOR_CMD", writeFakeClaude(t, "should not run"))
	if operatorReady() {
		t.Fatal("fixture must not look ready without login or token")
	}
	if _, err := runOperator(repo, "alpha", "stuck", ""); err == nil {
		t.Fatal("expected missing auth")
	} else if ae, ok := err.(apiErr); !ok || ae.Code != 503 {
		t.Fatalf("want 503, got %v", err)
	}
}

func TestOperatorUsesExistingLogin(t *testing.T) {
	cfg, repo := operatorFixture(t)
	os.MkdirAll(filepath.Join(cfg, ".claude"), 0700)
	os.WriteFile(filepath.Join(cfg, ".claude", ".credentials.json"), []byte(`{"ok":true}`), 0600)
	t.Setenv("OPENLOOP_OPERATOR_CMD", writeFakeClaude(t, "from stored login"))
	if !operatorReady() {
		t.Fatal("credentials file should make operator ready")
	}
	ans, err := runOperator(repo, "alpha", "stuck", "")
	if err != nil || ans != "from stored login" {
		t.Fatalf("got %q %v", ans, err)
	}
}

func TestOperatorBudgetAndRedaction(t *testing.T) {
	cfg, repo := operatorFixture(t)
	token := "sk-ant-secret-token-for-test-ABCDEF"
	if err := os.WriteFile(filepath.Join(cfg, "openloop", "claude.token"), []byte(token), 0600); err != nil {
		t.Fatal(err)
	}
	// Fake CLI that prints the token (must be scrubbed) plus a diagnosis.
	fake := filepath.Join(t.TempDir(), "fake-claude")
	os.WriteFile(fake, []byte("#!/bin/sh\necho \"leak "+token+"\"; echo \"root cause: P1 check flaky\"\n"), 0755)
	t.Setenv("OPENLOOP_OPERATOR_CMD", fake)
	t.Setenv("OPENLOOP_OPERATOR_MAX", "1")

	ans, err := runOperator(repo, "alpha", "stuck", "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(ans, token) {
		t.Fatalf("token leaked in answer: %q", ans)
	}
	if !strings.Contains(ans, "P1") {
		t.Fatalf("answer missing diagnosis: %q", ans)
	}
	if _, err := os.Stat(filepath.Join(repo, ".git", "openloop-operator")); err != nil {
		t.Fatal("expected operator transcript under .git")
	}

	if _, err := runOperator(repo, "alpha", "stuck", ""); err == nil {
		t.Fatal("second call must hit daily budget")
	} else if ae, ok := err.(apiErr); !ok || ae.Code != 429 {
		t.Fatalf("want 429, got %v", err)
	}
}

func TestOperatorAPIGates(t *testing.T) {
	cfg, repo := operatorFixture(t)
	os.WriteFile(filepath.Join(cfg, "openloop", "claude.token"), []byte("tok"), 0600)
	fake := writeFakeClaude(t, "ok from api")
	t.Setenv("OPENLOOP_OPERATOR_CMD", fake)

	c, _ := newTestCtl(t)
	os.MkdirAll(c.projDir(), 0755)
	name := "opproj"
	os.WriteFile(c.envPath(name), []byte("REPO="+repo+"\n"), 0600)

	h := newHandler(webCfg{Projects: func() []project { return loadProjects(c.projDir()) }, Token: "viewer-token", AdminToken: "admin-token-0123456789", Ctl: c})
	srv := httptest.NewServer(h)
	defer srv.Close()

	post := func(bearer string, body string) (int, map[string]any) {
		req, _ := http.NewRequest("POST", srv.URL+"/api/projects/"+name+"/operator", bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer "+bearer)
		req.Header.Set("X-OpenLoop", "1")
		req.Header.Set("Content-Type", "application/json")
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		var m map[string]any
		json.NewDecoder(r.Body).Decode(&m)
		return r.StatusCode, m
	}

	if code, _ := post("viewer-token", `{"kind":"stuck"}`); code != 403 {
		t.Fatalf("viewer: %d", code)
	}
	code, m := post("admin-token-0123456789", `{"kind":"stuck"}`)
	if code != 200 {
		t.Fatalf("admin: %d %v", code, m)
	}
	if m["answer"] != "ok from api" {
		t.Fatalf("answer: %v", m)
	}
}
