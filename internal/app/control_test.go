package app

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type fakeSys struct{ active map[string]bool }

func (f *fakeSys) run(args ...string) (string, error) {
	unit := ""
	if len(args) > 1 {
		unit = strings.TrimPrefix(args[1], "openloop@")
	}
	switch args[0] {
	case "is-active":
		if f.active[unit] {
			return "active", nil
		}
		return "inactive", &exec.ExitError{}
	case "start":
		f.active[unit] = true
	case "stop":
		delete(f.active, unit)
	}
	return "", nil
}

func newTestCtl(t *testing.T) (*controller, *fakeSys) {
	f := &fakeSys{active: map[string]bool{}}
	cfg := t.TempDir()
	return &controller{Root: filepath.Join(t.TempDir(), "projects"), CfgDir: cfg, Audit: filepath.Join(cfg, "audit.log"), Slots: map[string]int{}, Sys: f.run}, f
}

const brief = "Build a Sega Master System emulator in Rust that boots a test ROM."

func TestParseEnvAndLoadProjects(t *testing.T) {
	m := parseEnv("# c\nREPO=/a/b\nGIT_SSH_COMMAND=\"ssh -i /k -o X=y\"\n\nBAD\n")
	if m["REPO"] != "/a/b" || m["GIT_SSH_COMMAND"] != "ssh -i /k -o X=y" || len(m) != 2 {
		t.Fatalf("%v", m)
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "zeta.env"), []byte("REPO=/z\n"), 0600)
	os.WriteFile(filepath.Join(dir, "alpha.env"), []byte("REPO=/a\n"), 0600)
	os.WriteFile(filepath.Join(dir, "norepo.env"), []byte("X=1\n"), 0600)
	os.WriteFile(filepath.Join(dir, "Bad Name.env"), []byte("REPO=/b\n"), 0600)
	ps := loadProjects(dir)
	if len(ps) != 2 || ps[0].Name != "alpha" || ps[1].Name != "zeta" {
		t.Fatalf("%v", ps)
	}
}

func TestCreateValidation(t *testing.T) {
	c, _ := newTestCtl(t)
	for name, args := range map[string][4]string{
		"bad name":        {"Bad!Name", brief, "", ""},
		"path in name":    {"../evil", brief, "", ""},
		"short brief":     {"ok", "too short", "", ""},
		"https remote":    {"ok", brief, "https://github.com/o/r.git", ""},
		"injected remote": {"ok", brief, "git@github.com:o/r.git; rm -rf /", ""},
		"other host":      {"ok", brief, "git@evil.com:o/r.git", ""},
		"bad ladder":      {"ok", brief, "", "p/m; reboot"},
	} {
		if _, err := c.create(args[0], args[1], args[2], args[3]); err == nil {
			t.Errorf("%s: must be rejected", name)
		} else if ae, ok := err.(apiErr); !ok || ae.Code != 400 {
			t.Errorf("%s: want 400, got %v", name, err)
		}
	}
	if !remoteRe.MatchString("git@github.com:maestroi/QwenSega.git") || !ladderRe.MatchString("a/b#medium,a/b#xhigh") {
		t.Fatal("valid values rejected")
	}
}

func TestLocalProjectLifecycleAndSlots(t *testing.T) {
	c, f := newTestCtl(t)
	if _, err := c.create("alpha", brief, "", "p1/m#medium"); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(c.Root, "alpha")
	goal, _ := os.ReadFile(filepath.Join(repo, "GOAL.md"))
	if !strings.Contains(string(goal), "Sega Master System") || !repoReady(repo) {
		t.Fatalf("project not seeded: %q", goal)
	}
	if out, _ := exec.Command("git", "-C", repo, "log", "--oneline").Output(); !strings.Contains(string(out), "project brief") {
		t.Fatal("brief not committed")
	}
	if _, err := c.create("alpha", brief, "", ""); err == nil {
		t.Fatal("duplicate must be rejected")
	}
	if _, err := c.create("beta", brief, "", "p1/other"); err != nil { // same provider p1
		t.Fatal(err)
	}
	if _, err := c.start("alpha"); err != nil || !f.active["alpha"] {
		t.Fatalf("start: %v", err)
	}
	if _, err := c.start("alpha"); err == nil {
		t.Fatal("double start must be rejected")
	}
	if _, err := c.start("beta"); err == nil || !strings.Contains(err.Error(), "busy") {
		t.Fatalf("endpoint p1 is held by alpha: %v", err)
	}
	c.Slots["p1"] = 2
	if _, err := c.start("beta"); err != nil {
		t.Fatalf("with 2 slots beta must start: %v", err)
	}
	if _, err := c.stop("alpha"); err != nil || f.active["alpha"] {
		t.Fatal("stop failed")
	}
	if _, err := c.setLadder("alpha", "p2/x#high"); err != nil {
		t.Fatal(err)
	}
	env, _ := c.readEnv("alpha")
	if env["OPENLOOP_LADDER"] != "p2/x#high" || env["REPO"] != repo {
		t.Fatalf("env rewrite lost keys: %v", env)
	}
	if _, err := c.setLadder("alpha", "p; x"); err == nil {
		t.Fatal("bad ladder accepted")
	}
	if _, err := c.start("nope"); err == nil {
		t.Fatal("unknown project")
	}
	if _, err := c.archive("beta"); err == nil || !strings.Contains(err.Error(), "stop") {
		t.Fatalf("a running project must not be archived: %v", err)
	}
	if _, err := c.archive("alpha"); err != nil {
		t.Fatal(err)
	}
	if ps := loadProjects(c.projDir()); len(ps) != 1 || ps[0].Name != "beta" || !repoReady(repo) {
		t.Fatalf("archived project still listed or repo lost: %v", ps)
	}
}

func TestEveryEndpointOfAProjectTakesASlot(t *testing.T) {
	c, _ := newTestCtl(t)
	for name, ladder := range map[string]string{"alpha": "desk/g", "beta": "xtx/q"} {
		if _, err := c.create(name, brief, "", ladder); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.setEnv("beta", map[string]string{"OPENLOOP_MODEL_REVIEW": "desk/g"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.start("alpha"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.start("beta"); err == nil || !strings.Contains(err.Error(), `"desk" is busy`) {
		t.Fatalf("beta's reviewer sits on alpha's endpoint: %v", err)
	}
	c.Slots["desk"] = 2
	if _, err := c.start("beta"); err != nil {
		t.Fatal(err)
	}
	c.stop("alpha")
	c.Slots["desk"] = 0
	if _, err := c.start("alpha"); err == nil || !strings.Contains(err.Error(), "running beta") {
		t.Fatalf("beta's reviewer holds the endpoint: %v", err)
	}
	if p := providersOf(map[string]string{"OPENLOOP_LADDER": "a/1,b/2#x,a/3", "OPENLOOP_MODEL_UX": "b/2"}); strings.Join(p, " ") != "a b" {
		t.Fatalf("%v", p)
	}
}

func TestRemoteProjectGetsOwnDeployKey(t *testing.T) {
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("no ssh-keygen")
	}
	c, f := newTestCtl(t)
	res, err := c.create("sega", brief, "git@github.com:maestroi/QwenSega.git", "")
	if err != nil {
		t.Fatal(err)
	}
	if pub, _ := res["pubkey"].(string); !strings.HasPrefix(pub, "ssh-ed25519 ") || res["state"] != "awaiting-key" {
		t.Fatalf("%v", res)
	}
	env, _ := c.readEnv("sega")
	if !strings.Contains(env["GIT_SSH_COMMAND"], c.keyPath("sega")) || !strings.Contains(env["GIT_SSH_COMMAND"], "IdentitiesOnly=yes") {
		t.Fatalf("project must use only its own key: %v", env)
	}
	if fi, _ := os.Stat(c.keyPath("sega")); fi == nil || fi.Mode().Perm() != 0600 {
		t.Fatal("private key must be mode 600")
	}
	if _, err := c.start("sega"); err == nil || len(f.active) != 0 {
		t.Fatal("a project awaiting its key must not start")
	}
}

func TestAPIGates(t *testing.T) {
	c, _ := newTestCtl(t)
	h := newHandler(webCfg{Projects: func() []project { return loadProjects(c.projDir()) }, Token: "viewer-token", AdminToken: "admin-token-0123456789", Ctl: c})
	srv := httptest.NewServer(h)
	defer srv.Close()
	post := func(path, bearer string, hdr map[string]string, body string) int {
		req, _ := http.NewRequest("POST", srv.URL+path, bytes.NewBufferString(body))
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return r.StatusCode
	}
	create := `{"name":"gamma","brief":"` + brief + `"}`
	ok := map[string]string{"X-OpenLoop": "1"}
	if got := post("/api/projects", "", ok, create); got != 403 {
		t.Fatalf("anonymous: %d", got)
	}
	if got := post("/api/projects", "viewer-token", ok, create); got != 403 {
		t.Fatalf("read-only token must not write: %d", got)
	}
	if got := post("/api/projects", "admin-token-0123456789", nil, create); got != 403 {
		t.Fatalf("missing X-OpenLoop header (CSRF): %d", got)
	}
	if got := post("/api/projects", "admin-token-0123456789", map[string]string{"X-OpenLoop": "1", "Origin": "https://evil.example"}, create); got != 403 {
		t.Fatalf("foreign Origin: %d", got)
	}
	if got := post("/api/projects", "admin-token-0123456789", ok, create); got != 200 {
		t.Fatalf("admin create: %d", got)
	}
	if got := post("/api/projects/gamma/start", "admin-token-0123456789", ok, ""); got != 200 {
		t.Fatalf("admin start: %d", got)
	}
	if got := post("/api/projects/..%2fx/start", "admin-token-0123456789", ok, ""); got == 200 {
		t.Fatal("traversal name must not work")
	}
	if r, _ := http.Get(srv.URL + "/api/projects"); r.StatusCode == 200 {
		t.Fatal("GET must not reach the write API")
	}
	if a, _ := os.ReadFile(c.Audit); !strings.Contains(string(a), "create gamma") {
		t.Fatalf("no audit line: %q", a)
	}
	// no token is accepted in a URL
	if r, _ := http.Get(srv.URL + "/projects?token=admin-token-0123456789"); r.StatusCode == 200 {
		t.Fatal("admin token must not be accepted in a URL")
	}
	if r, _ := http.Get(srv.URL + "/projects?token=viewer-token"); r.StatusCode == 200 {
		t.Fatal("viewer token must not be accepted in a URL")
	}
}

func TestNextGoalAPI(t *testing.T) {
	c, f := newTestCtl(t)
	repo, _, _ := nextGoalFixture(t, "MERGED https://example.invalid/pr/1", true)
	name := "nexty"
	os.MkdirAll(c.projDir(), 0755)
	if err := os.WriteFile(c.envPath(name), []byte("REPO="+repo+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	nextBrief := "Build the next thing for this project with clear acceptance."

	res, err := c.nextGoal(name, nextBrief)
	if err != nil {
		t.Fatal(err)
	}
	msg, _ := res["message"].(string)
	if !strings.Contains(msg, "openloop/") {
		t.Fatalf("message should contain the new branch: %v", res)
	}
	if !f.active[name] {
		t.Fatal("expected start openloop@" + name)
	}
	env, _ := c.readEnv(name)
	if env["OPENLOOP_GOAL"] == "" {
		t.Fatalf("OPENLOOP_GOAL not set: %v", env)
	}

	_, err = c.nextGoal(name, nextBrief)
	if ae, ok := err.(apiErr); !ok || ae.Code != 409 || !strings.Contains(ae.Msg, "stop the loop first") {
		t.Fatalf("running project: want 409 stop the loop first, got %v", err)
	}

	// Soft-succeed: archive lands and OPENLOOP_GOAL is set even when systemctl start fails.
	c2, f2 := newTestCtl(t)
	repo2, _, _ := nextGoalFixture(t, "MERGED https://example.invalid/pr/2", true)
	name2 := "softy"
	os.MkdirAll(c2.projDir(), 0755)
	if err := os.WriteFile(c2.envPath(name2), []byte("REPO="+repo2+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	c2.Sys = func(args ...string) (string, error) {
		if args[0] == "start" {
			return "unit failed", &exec.ExitError{}
		}
		return f2.run(args...)
	}
	res, err = c2.nextGoal(name2, nextBrief)
	if err != nil {
		t.Fatalf("start failure must soft-succeed: %v", err)
	}
	msg, _ = res["message"].(string)
	if !strings.Contains(msg, "start failed") || !strings.Contains(msg, "openloop/") {
		t.Fatalf("want soft-start message, got %v", res)
	}
	if f2.active[name2] {
		t.Fatal("unit must not be marked active when start failed")
	}
	env, _ = c2.readEnv(name2)
	if env["OPENLOOP_GOAL"] == "" {
		t.Fatalf("OPENLOOP_GOAL must be set after archive: %v", env)
	}
}

func TestWithProjectSSHSetsAndRestores(t *testing.T) {
	t.Setenv("GIT_SSH_COMMAND", "ssh -i web")
	sshOf := func(c *exec.Cmd) string {
		for _, kv := range c.Env {
			if v, ok := strings.CutPrefix(kv, "GIT_SSH_COMMAND="); ok {
				return v
			}
		}
		return "(inherited)"
	}
	restore := withProjectSSH(map[string]string{"REPO": "/p", "GIT_SSH_COMMAND": "ssh -i /keys/p"})
	if got := sshOf(netGit("/p", "fetch")); !strings.HasPrefix(got, "ssh -i /keys/p ") || !strings.Contains(got, "BatchMode=yes") {
		t.Fatalf("during: %q", got)
	}
	// nothing else sees the key: not this process's environment (every child inherits it), not another repo (OL-15)
	if os.Getenv("GIT_SSH_COMMAND") != "ssh -i web" || sshOf(netGit("/other", "fetch")) != "(inherited)" {
		t.Fatalf("leaked: env %q, other repo %q", os.Getenv("GIT_SSH_COMMAND"), sshOf(netGit("/other", "fetch")))
	}
	restore()
	if got := sshOf(netGit("/p", "fetch")); got != "(inherited)" {
		t.Fatalf("after: %q", got)
	}
}

func TestIdeasAPI(t *testing.T) {
	c, _ := newTestCtl(t)
	srv := httptest.NewServer(newHandler(webCfg{Projects: func() []project { return nil }, Token: "viewer-token", AdminToken: "admin-token-0123456789", Ctl: c}))
	defer srv.Close()
	do := func(method, bearer, body string) (int, string) {
		req, _ := http.NewRequest(method, srv.URL+"/api/workspace/ideas", bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer "+bearer)
		req.Header.Set("X-OpenLoop", "1")
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(r.Body)
		return r.StatusCode, string(b)
	}
	if code, _ := do("POST", "viewer-token", `{"text":"x"}`); code != 403 {
		t.Fatalf("viewer must not write ideas: %d", code)
	}
	if code, _ := do("GET", "viewer-token", ""); code != 403 {
		t.Fatalf("viewer must not read ideas: %d", code)
	}
	if code, body := do("POST", "admin-token-0123456789", `{"text":"- Game Boy CPU\n"}`); code != 200 {
		t.Fatalf("admin save: %d %s", code, body)
	}
	if code, body := do("GET", "admin-token-0123456789", ""); code != 200 || !strings.Contains(body, "Game Boy CPU") {
		t.Fatalf("admin read: %d %s", code, body)
	}
}

// OL-07: a first goal's branch was never recorded, so the queue could never advance a new project.
func TestStartRecordsTheFirstGoalBranch(t *testing.T) {
	c, f := newTestCtl(t)
	if _, err := c.create("alpha", brief, "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := c.start("alpha"); err != nil || !f.active["alpha"] {
		t.Fatalf("start: %v", err)
	}
	env, _ := c.readEnv("alpha")
	br := env["OPENLOOP_GOAL_BRANCH"]
	if !strings.HasPrefix(br, "openloop/") || currentBranch(env["REPO"]) != br || env["OPENLOOP_GOAL"] == "" {
		t.Fatalf("recorded %q, repo on %q, goal %q", br, currentBranch(env["REPO"]), env["OPENLOOP_GOAL"])
	}
}
