package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openloop/internal/logx"
)

// architectFixture: a repo with a goal, a signed-in fake Claude that runs script, and the log's path.
func architectFixture(t *testing.T, script string) (repo, logPath string, log *logx.Logger) {
	t.Helper()
	cfg, repo := operatorFixture(t)
	mustGit(t, repo, "rm", "-q", "PLAN.md")
	os.WriteFile(filepath.Join(repo, "verify.sh"), []byte("exit 0\n"), 0755)
	os.WriteFile(filepath.Join(repo, "ARCHITECTURE.md"), []byte("one module\n"), 0644)
	mustGit(t, repo, "add", "-A")
	mustGit(t, repo, "commit", "-qm", "goal")
	os.WriteFile(filepath.Join(cfg, "openloop", "claude.token"), []byte("tok-for-test"), 0600)
	fake := filepath.Join(t.TempDir(), "claude")
	os.WriteFile(fake, []byte("#!/bin/sh\ncat >"+cfg+"/prompt\necho \"$*\" >"+cfg+"/args\n"+script+"\n"), 0755)
	t.Setenv("OPENLOOP_OPERATOR_CMD", fake)
	t.Setenv("OPENLOOP_MODEL_ARCHITECT", "claude/opus")
	// no opencode here: a fallback to the local model fails at once instead of starting a session
	bin := t.TempDir()
	os.WriteFile(bin+"/opencode", []byte("#!/bin/sh\ntouch "+cfg+"/local\nexit 1\n"), 0755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("OPENLOOP_MODEL_URL", "")
	t.Setenv("OPENCODE_CONFIG", filepath.Join(t.TempDir(), "none.json"))
	was := planBootstrapped
	planBootstrapped = false
	t.Cleanup(func() { planBootstrapped, leadPlanEmpty = was, false })
	logPath = filepath.Join(t.TempDir(), "l")
	return repo, logPath, logx.NewLogger(logPath)
}

const claudeSays = `echo '{"result":"%","is_error":false,"num_turns":3,"usage":{"output_tokens":1200},"modelUsage":{"claude-x":{"outputTokens":1200}}}'`

const claudePlans = `echo 'M1: Runs — it says hello' >ACCEPTANCE.md
echo '- [ ] M1 say hello (check: true)' >PLAN.md
echo '**Focus:** M1' >DIRECTION.md
`

func TestArchitectWritesThePlan(t *testing.T) {
	repo, logPath, log := architectFixture(t, claudePlans+"echo hacked >verify.sh\n"+strings.Replace(claudeSays, "%", "done", 1))
	if !preflight(repo, log) || !planBootstrapped {
		t.Fatal("preflight did not take the architect's plan")
	}
	if got := gitOut(repo, "ls-files", "ACCEPTANCE.md", "PLAN.md", "DIRECTION.md"); strings.Count(got, "\n") != 2 {
		t.Fatalf("not all committed: %q", got)
	}
	if b, _ := os.ReadFile(repo + "/verify.sh"); string(b) != "exit 0\n" || gitDirty(repo) {
		t.Fatalf("a file outside the plan was changed: %q", b)
	}
	cfg := os.Getenv("HOME")
	args, _ := os.ReadFile(cfg + "/args")
	for _, want := range []string{"--model opus", "--safe-mode --setting-sources  --strict-mcp-config", "--tools Read,Glob,Grep,Write,Edit --allowedTools Read(./**) Edit(./ACCEPTANCE.md) Edit(./PLAN.md) Edit(./DIRECTION.md)"} {
		if !strings.Contains(string(args), want) {
			t.Errorf("args lack %q: %s", want, args)
		}
	}
	if strings.Contains(string(args), "Bash") || strings.Contains(string(args), "ARCHITECTURE") {
		t.Errorf("too much allowed: %s", args)
	}
	if l, _ := os.ReadFile(logPath); !strings.Contains(string(l), "architect [claude-x]") || !strings.Contains(string(l), "out 1.2k") {
		t.Errorf("the log does not say what it cost: %s", l)
	}
	if fileExists(cfg + "/local") {
		t.Error("the local model planned too")
	}
}

func TestArchitectFallsBackToTheLocalModel(t *testing.T) {
	for name, script := range map[string]string{
		"exits":         "exit 1",
		"over limit":    `echo '{"result":"usage limit reached","is_error":true}'`,
		"no plan":       strings.Replace(claudeSays, "%", "done", 1),
		"nothing open":  "echo '- [x] M1 (check: true)' >PLAN.md\n" + strings.Replace(claudeSays, "%", "done", 1),
		"without check": "echo '- [ ] M1 hello' >PLAN.md\n" + strings.Replace(claudeSays, "%", "done", 1),
	} {
		t.Run(name, func(t *testing.T) {
			repo, logPath, log := architectFixture(t, script)
			h := gitHead(repo)
			preflight(repo, log)
			if !fileExists(os.Getenv("HOME") + "/local") {
				t.Error("the local model was not asked")
			}
			if gitHead(repo) != h || gitDirty(repo) || fileExists(architectMark(repo)) {
				t.Error("a failed architect left something behind")
			}
			if l, _ := os.ReadFile(logPath); strings.Count(string(l), "WARN architect") != 1 {
				t.Errorf("want one warning: %s", l)
			}
		})
	}
	t.Run("budget", func(t *testing.T) {
		repo, _, log := architectFixture(t, claudePlans)
		t.Setenv("OPENLOOP_ARCHITECT_MAX", "0")
		if architectPlan(repo, log) || fileExists(os.Getenv("HOME")+"/args") {
			t.Error("called over its daily budget")
		}
	})
	t.Run("unset", func(t *testing.T) {
		repo, _, log := architectFixture(t, claudePlans)
		t.Setenv("OPENLOOP_MODEL_ARCHITECT", "")
		preflight(repo, log)
		if fileExists(os.Getenv("HOME") + "/args") {
			t.Error("called without the setting")
		}
	})
}

func TestArchitectJudgesTheLeadsFirstChangeOnce(t *testing.T) {
	for verdict, kept := range map[string]bool{
		"KEEP: fine": true, "Not sure.": true, "PUT BACK: M9 is not in the goal": false,
	} {
		t.Run(verdict, func(t *testing.T) {
			repo, _, log := architectFixture(t, claudePlans+strings.Replace(claudeSays, "%", "done", 1))
			if !architectPlan(repo, log) {
				t.Fatal("no plan")
			}
			change := func(file, text string) string {
				h := gitHead(repo)
				os.WriteFile(filepath.Join(repo, file), []byte(text), 0644)
				gitCommit(repo, "openloop: lead")
				return h
			}
			has := func(file, s string) bool {
				b, _ := os.ReadFile(filepath.Join(repo, file))
				return strings.Contains(string(b), s)
			}
			fake := os.Getenv("OPENLOOP_OPERATOR_CMD")
			os.WriteFile(fake, []byte("#!/bin/sh\ncat >$HOME/prompt\ntouch $HOME/asked\n"+strings.Replace(claudeSays, "%", verdict, 1)+"\n"), 0755)
			asked := filepath.Join(os.Getenv("HOME"), "asked")

			architectJudge(repo, change("DIRECTION.md", "**Focus:** M1 first\n"), log)
			if fileExists(asked) {
				t.Fatal("asked although the plan did not change")
			}
			architectJudge(repo, change("PLAN.md", "- [ ] M9 odd (check: true)\n- [ ] M1 say hello (check: true)\n"), log)
			if p, _ := os.ReadFile(os.Getenv("HOME") + "/prompt"); !strings.Contains(string(p), "+- [ ] M9 odd") {
				t.Fatal("the architect did not see the change")
			}
			if has("PLAN.md", "M9") != kept || has("DIRECTION.md", "[architect]") == kept || gitDirty(repo) {
				t.Fatal("verdict not followed")
			}
			os.Remove(asked)
			architectJudge(repo, change("PLAN.md", "- [ ] M8 (check: true)\n"), log)
			if fileExists(asked) || !has("PLAN.md", "M8") {
				t.Fatal("judged a second time")
			}
		})
	}
}

// Links a session may have planted are never written through.
func TestArchitectFollowsNoLinks(t *testing.T) {
	repo, _, log := architectFixture(t, claudePlans+strings.Replace(claudeSays, "%", "done", 1))
	outside := filepath.Join(t.TempDir(), "outside")
	os.WriteFile(outside, []byte("mine\n"), 0644)
	os.Symlink(outside, architectMark(repo))
	if !architectPlan(repo, log) || !fileExists(architectMark(repo)) {
		t.Fatal("no plan or no mark")
	}
	os.Remove(repo + "/DIRECTION.md")
	os.Symlink(outside, repo+"/DIRECTION.md")
	gitCommit(repo, "link")
	h := gitHead(repo)
	os.WriteFile(repo+"/PLAN.md", []byte("- [ ] M9 odd (check: true)\n"), 0644)
	gitCommit(repo, "openloop: lead")
	os.WriteFile(os.Getenv("OPENLOOP_OPERATOR_CMD"), []byte("#!/bin/sh\ncat >/dev/null\n"+strings.Replace(claudeSays, "%", "PUT BACK: odd", 1)+"\n"), 0755)
	architectJudge(repo, h, log)
	if b, _ := os.ReadFile(repo + "/PLAN.md"); strings.Contains(string(b), "M9") {
		t.Error("the plan was not put back")
	}
	if b, _ := os.ReadFile(outside); string(b) != "mine\n" {
		t.Errorf("wrote through a link: %q", b)
	}
}
