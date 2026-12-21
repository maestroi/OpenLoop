package app

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// benchFixture: a controller with a bench project whose GitHub remote is a local bare repo (url.insteadOf).
func benchFixture(t *testing.T) (*controller, *fakeSys, string, string) {
	t.Helper()
	bare := filepath.Join(t.TempDir(), "ban.git")
	if out, err := exec.Command("git", "init", "-q", "--bare", "-b", "main", bare).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+bare+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", "git@github.com:me/ban.git")
	c, f := newTestCtl(t)
	name := "benchy"
	os.MkdirAll(c.projDir(), 0755)
	repo := filepath.Join(c.Root, name)
	os.WriteFile(c.envPath(name), []byte("REPO="+repo+"\nPROJECT_REMOTE_URL=git@github.com:me/ban.git\nOPENLOOP_LADDER=qwen4/m\n"), 0600)
	os.MkdirAll(filepath.Dir(c.keyPath(name)), 0700)
	os.WriteFile(c.keyPath(name)+".gh-token", []byte("tok\n"), 0600)
	return c, f, name, bare
}

func TestBenchResetStopsFirst(t *testing.T) {
	c, f, name, bare := benchFixture(t)
	env, _ := c.readEnv(name)
	repo := env["REPO"]
	os.MkdirAll(repo, 0755)
	os.WriteFile(filepath.Join(repo, "old-run.txt"), []byte("x"), 0644)
	f.active[name] = true

	q0 := filepath.Join(c.projDir(), name+".goals", "01-old")
	os.MkdirAll(q0, 0755)
	os.WriteFile(filepath.Join(q0, "GOAL.md"), []byte("# Goal\nold goal two\n"), 0644)
	c.setEnv(name, map[string]string{"OPENLOOP_GOAL_BRANCH": "openloop/old", "OPENLOOP_BENCH_AUTOMERGE": "1"})
	var calls []string
	defer func(old func(string, ...string) (string, error)) { benchGH = old }(benchGH)
	benchGH = func(token string, args ...string) (string, error) {
		if f.active[name] {
			t.Fatal("GitHub touched while the loop was still running")
		}
		if e, _ := c.readEnv(name); len(calls) == 0 && (len(queuedGoals(c.projDir(), name)) != 0 || e["OPENLOOP_GOAL_BRANCH"] == "openloop/old") {
			t.Fatal("the web queue could still merge or start the old run during reset")
		}
		if token != "tok" {
			t.Fatalf("token %q", token)
		}
		a := strings.Join(args, " ")
		calls = append(calls, a)
		switch {
		case strings.HasPrefix(a, "pr list"):
			return "7\n", nil
		case strings.HasPrefix(a, "release list"):
			return "v0.1.0\n", nil
		case strings.Contains(a, "/tags"):
			return "v0.1.0\nv0.2.0\n", nil
		case strings.Contains(a, "/branches"):
			return "main\nopenloop/old\n", nil
		}
		return "", nil
	}
	if err := c.benchReset(name); err != nil {
		t.Fatal(err)
	}
	all := strings.Join(calls, "\n")
	for _, want := range []string{"pr close 7 --repo me/ban", "release delete v0.1.0 --repo me/ban --yes --cleanup-tag",
		"api -X DELETE repos/me/ban/git/refs/tags/v0.2.0", "api -X DELETE repos/me/ban/git/refs/heads/openloop/old"} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in\n%s", want, all)
		}
	}
	if strings.Contains(all, "refs/heads/main") {
		t.Error("deleted main")
	}
	if _, err := os.Stat(filepath.Join(repo, "old-run.txt")); err == nil {
		t.Error("the old run's folder survived")
	}
	if b, err := os.ReadFile(filepath.Join(repo, "GOAL.md")); err != nil || !strings.Contains(string(b), "`qwenban`, a Sokoban game") {
		t.Fatalf("goal 1 not checked out: %v", err)
	}
	head1 := strings.TrimSpace(gitOut(bare, "rev-parse", "main"))
	if c.benchReset(name) != nil || strings.TrimSpace(gitOut(bare, "rev-parse", "main")) != head1 {
		t.Error("a second reset gave main a different commit")
	}
	env, _ = c.readEnv(name)
	if br := env["OPENLOOP_GOAL_BRANCH"]; !strings.HasPrefix(br, "openloop/") || gitOut(repo, "symbolic-ref", "--short", "HEAD") != br {
		t.Errorf("goal branch %q not recorded and checked out", br)
	}
	q := queuedGoals(c.projDir(), name)
	if len(q) != 1 || filepath.Base(q[0]) != "01-goal2" {
		t.Fatalf("queue = %v", q)
	}
	if b, _ := os.ReadFile(filepath.Join(q[0], "GOAL.md")); !strings.Contains(string(b), "qwenban solve") {
		t.Error("queued goal is not goal 2")
	}
}

func TestBenchRunRefusesBusyEndpoint(t *testing.T) {
	c, f, name, _ := benchFixture(t)
	os.WriteFile(c.envPath("other"), []byte("REPO=/x\nOPENLOOP_LADDER=qwen4/m\n"), 0600)
	f.active["other"] = true
	defer func(old func(string, ...string) (string, error)) { benchGH = old }(benchGH)
	benchGH = func(string, ...string) (string, error) { t.Fatal("reset ran on a busy endpoint"); return "", nil }
	err := c.benchRun(name, 1, time.Hour)
	if err == nil || !strings.Contains(err.Error(), `endpoint "qwen4" is busy`) {
		t.Fatalf("err = %v", err)
	}
}

func TestBenchRecordFromLog(t *testing.T) {
	repo := t.TempDir()
	os.MkdirAll(filepath.Join(repo, ".git"), 0755)
	os.WriteFile(filepath.Join(repo, "openloop.log"), []byte(`[2026-01-01T10:00:00] branch: openloop/bench
[2026-01-01T10:10:00] green: M1 something
[2026-01-01T10:20:00] DONE claimed: running verify.sh
[2026-01-01T10:25:00] goal met (DONE + verify.sh); stopping
[2026-01-01T11:00:00] green: M1 solver
[2026-01-01T11:30:00] DONE claimed: running verify.sh
[2026-01-01T11:32:00] goal met (DONE + verify.sh); stopping
`), 0644)
	os.WriteFile(checkRunsPath(repo), []byte(`{"check":"a","time":1767261600,"pass":true,"secs":30}
{"check":"b","time":1767261700,"pass":false,"secs":12}
`), 0644)
	start := time.Date(2026, 1, 1, 10, 0, 0, 0, time.Local)
	r := benchRecord(repo, map[string]string{"OPENLOOP_LADDER": "qwen4/m"}, 2, start, start.Add(2*time.Hour), "done", benchScore{Replay: 100, ReplayOf: 100, Solve: 40, SolveOf: 100})
	if r.GoalSecs != [2]int64{25 * 60, 67 * 60} || r.DoneGateSecs != 7*60 || r.CheckSecs != 42 || r.Greens != 2 || r.Endpoint != "qwen4" || r.Run != 2 || r.WallSecs != 7200 || r.Score.Solve != 40 {
		t.Fatalf("%+v", r)
	}
	if r.GoalHash == "" || r.LevelsHash == "" {
		t.Error("hashes missing")
	}
}

func TestBenchCompare(t *testing.T) {
	dir := t.TempDir()
	for i, r := range []benchRun{
		{Rev: "bbb", Run: 1, Started: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC), WallSecs: 3 * 3600, GoalSecs: [2]int64{3600, 7200}, Failed: 4, CheckSecs: 600, DoneGateSecs: 120, Score: benchScore{Replay: 100, ReplayOf: 100, Solve: 61, SolveOf: 100}},
		{Rev: "aaa", Run: 1, Started: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), WallSecs: 4 * 3600, Outcome: "timeout"},
	} {
		b, _ := json.Marshal(r)
		os.WriteFile(filepath.Join(dir, []string{"b.json", "a.json"}[i]), b, 0644)
	}
	out := benchCompare(dir)
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 3 || !strings.HasPrefix(strings.Join(strings.Fields(lines[0]), " "), "rev run outcome wall g1 g2 reverts checks done-gate replay solve") {
		t.Fatalf("%s", out)
	}
	if !strings.HasPrefix(lines[1], "aaa") || !strings.Contains(lines[2], "61/100") || !strings.Contains(lines[2], "3h00") {
		t.Fatalf("%s", out)
	}
}

func TestBenchResetFailsOnGitHubError(t *testing.T) {
	c, _, name, _ := benchFixture(t)
	defer func(old func(string, ...string) (string, error)) { benchGH = old }(benchGH)
	benchGH = func(_ string, args ...string) (string, error) {
		if args[0] == "release" {
			return "HTTP 403: Resource not accessible by personal access token", fmt.Errorf("exit status 1")
		}
		return "", nil
	}
	if err := c.benchReset(name); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("reset ignored a GitHub error: %v", err)
	}
}

func TestBenchControllerReadsWebRoot(t *testing.T) {
	t.Setenv("OPENLOOP_PROJECTS_ROOT", "/srv/projects")
	if c := benchController(); c.Root != "/srv/projects" {
		t.Fatalf("root = %q", c.Root)
	}
}

// OL-06: reset named an ordinary project (no bench token): it must refuse before it drops the queue or the branch.
func TestBenchResetRefusesBeforeDisarming(t *testing.T) {
	c, _ := newTestCtl(t)
	name := "ordinary"
	os.MkdirAll(c.projDir(), 0755)
	os.WriteFile(c.envPath(name), []byte("REPO=/somewhere\nOPENLOOP_GOAL_BRANCH=openloop/x\n"), 0600)
	q := filepath.Join(c.projDir(), name+".goals", "01-next")
	os.MkdirAll(q, 0755)
	if c.benchReset(name) == nil {
		t.Fatal("reset accepted a project without a bench token")
	}
	if env, _ := c.readEnv(name); env["OPENLOOP_GOAL_BRANCH"] != "openloop/x" {
		t.Fatalf("branch changed: %v", env)
	}
	if _, err := os.Stat(q); err != nil {
		t.Fatal("the queue was removed")
	}
}
