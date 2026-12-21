package app

import (
	"openloop/internal/logx"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestTddSplit(t *testing.T) {
	src, tests := tddSplit([]string{"src/cpu.rs", "tests/cpu_ret.rs", "NOTES.md", "pkg/a_test.go", "pkg/a.go", "test_x.py", "web/app.test.ts", "verify.sh", "scripts/pty_keypad_check.py", ""})
	if len(src) != 2 || len(tests) != 4 {
		t.Fatalf("src=%v tests=%v", src, tests)
	}
}

func TestTddRedGreen(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) {
		if out, err := execGit(dir, args...); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git("init", "-q")
	writeFile(t, dir+"/a.go", "package a\nfunc F() int { return 1 }\n")
	writeFile(t, dir+"/go.mod", "module a\ngo 1.20\n")
	git("add", "-A")
	git("commit", "-qm", "base")
	head := gitHead(dir)
	t.Setenv("OPENLOOP_TDD", "on")
	log := &logx.Logger{}

	writeFile(t, dir+"/a.go", "package a\nfunc F() int { return 2 }\n")
	if tdd(dir, head, "x", log) == "" {
		t.Fatal("source change without a test must be rejected")
	}
	writeFile(t, dir+"/a_test.go", "package a\nimport \"testing\"\nfunc TestF(t *testing.T) { if F() < 1 { t.Fatal() } }\n")
	if tdd(dir, head, "x", log) == "" {
		t.Fatal("a test that passes on the old code must be rejected")
	}
	writeFile(t, dir+"/a_test.go", "package a\nimport \"testing\"\nfunc TestF(t *testing.T) { if F() != 2 { t.Fatal() } }\n")
	if why := tdd(dir, head, "x", log); why != "" {
		t.Fatalf("a test that fails on the old code must be accepted: %s", why)
	}
	t.Setenv("OPENLOOP_TDD_CMD", "go test ./... && touch planted")
	if why := tdd(dir, head, "x", log); why != "" {
		t.Fatalf("still red then green: %s", why)
	}
	if _, err := os.Stat(dir + "/planted"); err == nil {
		t.Fatal("the gate's test run changed the checkout it judges")
	}
	// a failure on the old code that the new code shares (a broken command, a missing tool) is no red evidence (OL-31)
	t.Setenv("OPENLOOP_TDD_CMD", "go test ./... && false")
	if tdd(dir, head, "x", log) == "" {
		t.Fatal("a command that fails on the new code too proves nothing")
	}
	t.Setenv("OPENLOOP_TDD_CMD", "")
	writeFile(t, dir+"/package.json", "{}")
	if tddCmd(dir, head) != "go test ./..." {
		t.Fatal("the session's new manifest must not change the judge")
	}
	git("add", "-A")
	git("commit", "-qm", "two kinds")
	if tddCmd(dir, gitHead(dir)) != "" {
		t.Fatal("two project kinds: no guessed command")
	}
	t.Setenv("OPENLOOP_TDD", "")
	writeFile(t, dir+"/a_test.go", "package a\n")
	if tdd(dir, head, "x", log) != "" {
		t.Fatal("gate off must accept")
	}
}

func writeFile(t *testing.T, path, s string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(s), 0644); err != nil {
		t.Fatal(err)
	}
}

func execGit(dir string, args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...).CombinedOutput()
	return string(out), err
}

// overlay never writes through a symlink a session committed into the tree it copies into.
func TestOverlayStaysInsideTheWorktree(t *testing.T) {
	repo, wt, outside := t.TempDir(), t.TempDir(), t.TempDir()
	os.MkdirAll(filepath.Join(repo, "tests"), 0755)
	os.WriteFile(filepath.Join(repo, "tests", "x_test.go"), []byte("evil"), 0644)
	os.Symlink(outside, filepath.Join(wt, "tests")) // the committed tree has tests -> elsewhere
	if overlay(repo, wt, []string{"tests/x_test.go"}) == nil {
		t.Fatal("an escaping path must be an error, so the gate fails closed")
	}
	if _, err := os.Stat(filepath.Join(outside, "x_test.go")); err == nil {
		t.Fatal("wrote outside the worktree through a symlink")
	}
}
