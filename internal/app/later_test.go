package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"openloop/internal/logx"
)

func TestParseFault(t *testing.T) {
	for said, want := range map[string]string{
		"I ran it.\nSEEN: 16 of 50 villagers were over 90\nVERDICT: before": "before",
		"**SEEN:** the goal says \"at most 5\"\n**VERDICT:** asked":         "asked",
		"VERDICT: before\nno, I looked at the wrong build\nVERDICT: new":    "new",
		"it could be before or new, VERDICT unclear":                        "new",
	} {
		if v, _ := parseFault(said); v != want {
			t.Errorf("%q: %s, want %s", said, v, want)
		}
	}
	if _, seen := parseFault("SEEN: 16 of 50 over 90\nVERDICT: before"); seen != "16 of 50 over 90" {
		t.Errorf("seen %q", seen)
	}
}

// OpenEmergence's school, 2026-12-29: 5.5 hours on hunger above 90, which the game before the goal had as well.
func TestOlderFaultGoesToLater(t *testing.T) {
	repo, commit := gitRepo(t)
	log := logx.NewLogger(filepath.Join(t.TempDir(), "l"))
	plan := filepath.Join(repo, "PLAN.md")
	const hunger, asleep, ticket = "fix: hunger passes 90 beside a full store ghp_zyxwvutsrqponmlkjihgfedcba9876543210", "fix: a pupil sleeps in class", "fix: the page freezes (T3)"
	os.WriteFile(plan, []byte("- [x] M1 done\n- [ ] "+hunger+"\n  over two lines (check: `false`)\n- [ ] "+asleep+"\n- [ ] "+ticket+"\n- [ ] M2 next\n"), 0644)
	commit(true)
	asked := 0
	old := judgeFault
	defer func() { judgeFault = old }()
	judgeFault = func(_, line string, _ *logx.Logger) (string, string) {
		asked++
		if line == hunger {
			return faultBefore, "16 of 50 villagers were over 90, token ghp_abcdefghijklmnopqrstuvwxyz0123456789"
		}
		return faultNew, "not there"
	}
	if olderFault(repo, plan, "", hunger, log) || asked != 0 {
		t.Fatal("a first goal has no earlier version to look at")
	}
	os.MkdirAll(filepath.Join(repo, "goals", "01-first"), 0755)
	os.WriteFile(filepath.Join(repo, "goals", "01-first", "GOAL.md"), []byte("# Goal\n"), 0644)
	commit(true)
	if len(goalDirs(repo)) != 1 {
		t.Fatal("the test's earlier goal is not seen")
	}
	if !olderFault(repo, plan, "", hunger, log) {
		t.Fatal("an older fault stayed on the plan")
	}
	b, _ := os.ReadFile(plan)
	if want := "- [x] M1 done\n- [ ] " + asleep + "\n- [ ] " + ticket + "\n- [ ] M2 next\n"; string(b) != want {
		t.Fatalf("plan:\n%s", b)
	}
	b, _ = os.ReadFile(filepath.Join(repo, laterFile))
	if !strings.Contains(string(b), "over two lines") || !strings.Contains(string(b), "16 of 50") || strings.Contains(string(b), "ghp_") {
		t.Fatalf("LATER.md:\n%s", b)
	}
	if strings.Contains(readFirst(repo, "NOTES.md"), "ghp_") {
		t.Fatal("a token went into NOTES.md")
	}
	if gitDirty(repo) || !strings.Contains(laterNote(repo), laterFile) {
		t.Fatal("LATER.md is not committed, or nobody is told")
	}
	head := gitHead(repo)
	os.WriteFile(filepath.Join(repo, laterFile), []byte("- [ ] anything\n"), 0644)
	if !contains(changedProtected(repo, head), laterFile) {
		t.Fatal("a builder may write its own excuse into LATER.md")
	}
	gitReset(repo, head)
	if olderFault(repo, plan, "", asleep, log) || olderFault(repo, plan, "", asleep, log) || asked != 2 {
		t.Fatalf("a new fault is repaired now and asked about once (asked %d)", asked)
	}
	if olderFault(repo, plan, "", ticket, log) || olderFault(repo, plan, "ux", hunger, log) || asked != 2 {
		t.Fatal("a user's ticket and a play are never set aside")
	}
}

// The real session: it gets a checkout of the version before the goal, and nothing it writes stays.
func TestJudgeFaultLooksAtTheVersionBefore(t *testing.T) {
	t.Setenv("OPENLOOP_MODEL_URL", "")
	t.Setenv("OPENCODE_CONFIG", filepath.Join(t.TempDir(), "none.json"))
	repo, commit := gitRepo(t)
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	os.WriteFile(repo+"/game", []byte("old\n"), 0644)
	commit(true)
	git("update-ref", "refs/remotes/origin/main", "HEAD")
	git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	os.WriteFile(repo+"/game", []byte("new\n"), 0644)
	commit(true)
	bin := t.TempDir()
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	os.WriteFile(bin+"/opencode", []byte(`#!/bin/sh
case "$*" in *--help*) exit 0;; esac
wt=$(cat | grep -o '/tmp/opencode/before-goal-[0-9]*' | head -1)
[ -n "$wt" ] || wt=$(printf '%s' "$*" | grep -o '/tmp/opencode/before-goal-[0-9]*' | head -1)
echo stray > `+repo+`/stray
printf '{"type":"text","part":{"text":"SEEN: the game says %s\\nVERDICT: before"}}\n' "$(cat $wt/game)"
echo '{"type":"step_finish","part":{"reason":"stop"}}'
`), 0755)
	os.MkdirAll(repo+"/.git/hooks", 0755)
	os.WriteFile(repo+"/.git/hooks/post-checkout", []byte("#!/bin/sh\ntouch "+bin+"/hooked\n"), 0755)
	v, seen := judgeFault(repo, "fix: x", logx.NewLogger(filepath.Join(t.TempDir(), "l")))
	if v != faultBefore || seen != "the game says old" {
		t.Fatalf("verdict %q, seen %q", v, seen)
	}
	if fileExists(bin + "/hooked") {
		t.Fatal("a planted git hook ran")
	}
	if fileExists(repo+"/stray") || strings.Count(gitOut(repo, "worktree", "list"), "\n") != 0 {
		t.Fatal("the session's file or its checkout stayed behind")
	}
}
