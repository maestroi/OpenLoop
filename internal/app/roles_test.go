package app

import (
	"os"
	"os/exec"
	"path/filepath"

	"openloop/internal/logx"

	"strings"
	"testing"
)

func TestRoles(t *testing.T) {
	for line, want := range map[string]string{"P3. [ux] run it": "ux", "[devops] CI": "devops", "9a. normal [ux] later": "", "P4. fix ppu": "", "fix: [ux] frozen screen": "", "M14 [ux] Release play": "ux", "M2 [devops] CI": "devops"} {
		if got := roleOf(line); got != want {
			t.Errorf("roleOf(%q)=%q want %q", line, got, want)
		}
	}
	if roleGuard("ux", []string{"NOTES.md", "PLAN.md"}) != "" || roleGuard("ux", []string{"src/a.rs"}) == "" {
		t.Error("ux guard")
	}
	if roleGuard("devops", []string{".github/workflows/ci.yml", "README.md"}) != "" || roleGuard("devops", []string{"src/a.rs"}) == "" || roleGuard("devops", []string{"verify.sh"}) == "" {
		t.Error("devops guard")
	}
	if roleGuard("", []string{"src/a.rs"}) != "" {
		t.Error("no role, no guard")
	}
}

func TestUntick(t *testing.T) {
	base := "- [x] M9 keypad done\n- [ ] M12 [ux] play\n- [ ] fix: centre the screen\n"
	cur := "- [x] M9 keypad done — annotated by tester\n- [ ] M12 [ux] play\n- [x] fix: centre the screen — closed by tester\n- [x] [ux] re-check: new line\n"
	got, n := untick(base, cur)
	want := "- [x] M9 keypad done — annotated by tester\n- [ ] M12 [ux] play\n- [ ] fix: centre the screen — closed by tester\n- [ ] [ux] re-check: new line\n"
	if n != 2 || got != want {
		t.Errorf("untick: n=%d\n%s", n, got)
	}
}

func TestRecheckOnlyJudgesItsFixes(t *testing.T) {
	if !strings.Contains(rolePrompt("ux", "/r", "[ux] re-check: after the fixes", ""), "This is a re-check") || strings.Contains(rolePrompt("ux", "/r", "[ux] play the game", ""), "This is a re-check") {
		t.Error("re-check rule")
	}
}

func TestFixesFirst(t *testing.T) {
	plan := "- [x] M13 done\n- [ ] M14 [ux] final play\n  wrapped\n- [ ] fix: speed\n  more\n- [ ] fix: score\n- [ ] [ux] re-check: the fixes\n- [ ] later item"
	got, n := fixesFirst("- [x] M13 done\n- [ ] M14 [ux] final play\n  wrapped\n- [ ] later item", plan, 1)
	want := "- [x] M13 done\n- [ ] fix: speed\n  more\n- [ ] fix: score\n- [ ] M14 [ux] final play\n  wrapped\n- [ ] later item"
	if n != 2 || got != want {
		t.Errorf("n=%d\n%s", n, got)
	}
}

func TestDevopsReleasePrep(t *testing.T) {
	if !strings.Contains(rolePrompt("devops", "/r", "[devops] Release prep: README covers every feature", ""), "This is the release prep") ||
		strings.Contains(rolePrompt("devops", "/r", "[devops] CI and release pipeline", ""), "This is the release prep") {
		t.Fatal("the release prep instructions go to the release prep item only")
	}
	if roleOf("[devops] Release prep: docs") != "devops" {
		t.Fatal("the release prep item runs as devops")
	}
}

// OL-09: one write policy whichever path the work takes.
func TestOneShotWritePolicy(t *testing.T) {
	session := func(t *testing.T, script string) string {
		dir, bin := t.TempDir(), t.TempDir()
		exec.Command("git", "-C", dir, "init", "-q", "-b", "openloop/x").Run()
		for f, body := range map[string]string{"PLAN.md": "- [ ] M1 x\n", "GOAL.md": "# Goal\nBuild it.\n", "ACCEPTANCE.md": "M1\n", "verify.sh": "test ! -e broken\n", "main.go": "package main\n"} {
			os.WriteFile(filepath.Join(dir, f), []byte(body), 0644)
		}
		gitCommit(dir, "base")
		os.WriteFile(filepath.Join(bin, "opencode"), []byte("#!/bin/sh\ncase \"$*\" in *--help*) exit 0;; esac\ncat >/dev/null\n"+script+"\n"), 0755)
		t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
		t.Setenv("OPENLOOP_MODEL_URL", "")
		t.Setenv("OPENLOOP_REVIEW", "off")
		return dir
	}
	log := logx.NewLogger(filepath.Join(t.TempDir(), "log"))
	show := func(dir, f string) string { return gitOut(dir, "show", "HEAD:"+f) }

	dir := session(t, "echo '- [ ] M1a smaller' > PLAN.md; echo 'package main // hacked' > main.go")
	oneShot(dir, log, "split", "openloop: split increment", "split it")
	if !strings.Contains(show(dir, "PLAN.md"), "M1a") || strings.Contains(show(dir, "main.go"), "hacked") || gitDirty(dir) {
		t.Fatalf("split must keep only its plan edit: plan %q main %q", show(dir, "PLAN.md"), show(dir, "main.go"))
	}

	dir = session(t, "echo 'M1 changed' > ACCEPTANCE.md; echo 'package main // fix' > main.go")
	oneShot(dir, log, "bug-hunt", "openloop: bug-hunt", "hunt")
	if show(dir, "ACCEPTANCE.md") != "M1" || !strings.Contains(show(dir, "main.go"), "fix") {
		t.Fatalf("bug-hunt: acceptance %q, main %q", show(dir, "ACCEPTANCE.md"), show(dir, "main.go"))
	}

	dir = session(t, "echo 'package main // breaks' > main.go; touch broken")
	head := gitHead(dir)
	oneShot(dir, log, "bug-hunt", "openloop: bug-hunt", "hunt")
	if strings.Contains(show(dir, "main.go"), "breaks") || gitOut(dir, "rev-list", "--count", head+"..HEAD") != "1" { // only the note
		t.Fatalf("a bug-hunt that leaves verify.sh red must keep nothing: main %q", show(dir, "main.go"))
	}

	dir = session(t, "printf -- '- [x] M1 x\\n- [ ] M1b more\\n' > PLAN.md")
	oneShot(dir, log, "split", "openloop: split increment", "split it")
	if p := show(dir, "PLAN.md"); strings.Contains(p, "[x]") || !strings.Contains(p, "M1b") {
		t.Fatalf("a split must not mark items done: %q", p)
	}

	dir = session(t, "git mv ACCEPTANCE.md hidden.md; git commit -qm hide")
	oneShot(dir, log, "bug-hunt", "openloop: bug-hunt", "hunt")
	if show(dir, "ACCEPTANCE.md") != "M1" {
		t.Fatalf("a renamed-away ACCEPTANCE.md must come back: %q", show(dir, "ACCEPTANCE.md"))
	}

	dir = session(t, "git update-index --assume-unchanged GOAL.md; echo hijacked > GOAL.md; echo 'package main // fix2' > main.go")
	oneShot(dir, log, "bug-hunt", "openloop: bug-hunt", "hunt")
	if b, _ := os.ReadFile(filepath.Join(dir, "GOAL.md")); strings.Contains(string(b), "hijacked") {
		t.Fatal("an edit hidden by assume-unchanged must still be put back")
	}

	dir = session(t, "git update-index --skip-worktree GOAL.md; echo hijacked > GOAL.md; echo 'package main // fix3' > main.go")
	oneShot(dir, log, "bug-hunt", "openloop: bug-hunt", "hunt")
	if b, _ := os.ReadFile(filepath.Join(dir, "GOAL.md")); strings.Contains(string(b), "hijacked") {
		t.Fatal("an edit hidden by skip-worktree must still be put back")
	}

	dir = session(t, "")
	exec.Command("git", "-C", dir, "update-index", "--skip-worktree", "main.go").Run()
	os.WriteFile(filepath.Join(dir, "main.go"), []byte("hijacked"), 0644)
	workBranch = "openloop/x"
	defer func() { workBranch = "" }()
	gitReset(dir, gitHead(dir))
	if b, _ := os.ReadFile(filepath.Join(dir, "main.go")); string(b) == "hijacked" {
		t.Fatal("a reset must not keep a skip-worktree edit")
	}

	dir = session(t, "printf -- '- [X] M1 x\\n- [ ] M1c more\\n' > PLAN.md")
	oneShot(dir, log, "split", "openloop: split increment", "split it")
	if p := show(dir, "PLAN.md"); strings.Contains(p, "[X]") {
		t.Fatalf("an upper-case done mark is a done mark: %q", p)
	}

	if roleGuard("devops", []string{"web/src/App.vue"}) == "" || roleGuard("devops", []string{"src/x.tsx"}) == "" {
		t.Fatal("DevOps may not change Vue or TSX source")
	}
}

// OL-10: a play that filed fixes is not a passed play, and OPENLOOP_FAST alone does not apply fast-path skips.
func TestUXCloseIsNotAPassWhenItFiledFixes(t *testing.T) {
	if k := closeKinds("[ux] First play", true); len(k) != 1 || k[0] != "ux-findings" {
		t.Fatalf("filed fixes: %v", k)
	}
	if k := closeKinds("[ux] re-check: the keys", false); len(k) != 2 || k[1] != "ux-verified" {
		t.Fatalf("clean play: %v", k)
	}
	dir := t.TempDir()
	plan := filepath.Join(dir, "PLAN.md")
	os.WriteFile(plan, []byte("- [ ] M1 x\n"), 0644)
	t.Setenv("OPENLOOP_FAST", "on")
	if onFastPlan(plan) {
		t.Fatal("an ordinary plan with OPENLOOP_FAST=on is not a fast plan")
	}
	os.WriteFile(plan, []byte(fastPlan(nil)), 0644)
	if !onFastPlan(plan) {
		t.Fatal("the fast path's own plan")
	}
}

// The lead must be told, in the prompt it really gets, that its own build's failures prove no GOAL clause unreachable.
func TestLeadIsToldWhatItMayRuleAway(t *testing.T) {
	dir, bin := t.TempDir(), t.TempDir()
	exec.Command("git", "-C", dir, "init", "-q", "-b", "openloop/x").Run()
	for f, body := range map[string]string{"PLAN.md": "- [ ] M1 x\n", "GOAL.md": "# Goal\nBuild it.\n", "ACCEPTANCE.md": "M1\n", "verify.sh": "true\n"} {
		os.WriteFile(filepath.Join(dir, f), []byte(body), 0644)
	}
	gitCommit(dir, "base")
	got := filepath.Join(bin, "prompt")
	os.WriteFile(filepath.Join(bin, "opencode"), []byte("#!/bin/sh\ncase \"$*\" in *--help*) exit 0;; esac\ncat >"+got+"\n"), 0755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("OPENLOOP_MODEL_URL", "")
	t.Setenv("OPENLOOP_TRIAGE", "")
	greens := triageEvery
	maybeTriage(dir, &greens, logx.NewLogger(filepath.Join(t.TempDir(), "log")))
	if p, _ := os.ReadFile(got); !strings.Contains(string(p), "PROJECT LEAD") || strings.Contains(string(p), "do not try values one at a time") {
		t.Fatal("nothing was missed yet: no sweep rule in the lead's prompt")
	}
	lineageTick(dir, "M1e x")
	if !missedBefore(dir, "M1 the same milestone, filed again") || missedBefore(dir, "M10 another") || missedBefore(dir, "fix: x") {
		t.Fatal("a missed milestone is recognised by its number")
	}
	greens = triageEvery
	maybeTriage(dir, &greens, logx.NewLogger(filepath.Join(t.TempDir(), "log")))
	p, _ := os.ReadFile(got)
	for _, w := range []string{"PROJECT LEAD", "Our build not reaching it is work, never a ruling", "counts every way GOAL.md allows", "This holds for earlier rulings too", "DONE waits for it", "do not try values one at a time", "test it by removing it completely"} {
		if !strings.Contains(string(p), w) {
			t.Fatalf("the lead's prompt lacks %q (%d bytes)", w, len(p))
		}
	}
}
