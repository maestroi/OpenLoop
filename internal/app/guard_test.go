package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"openloop/internal/logx"
)

// A check that passed before the item and fails after its code change keeps the item open; a docs-only change runs nothing.
func TestGuardKeepsAnItemThatBreaksAPassingCheck(t *testing.T) {
	log := logx.NewLogger(filepath.Join(t.TempDir(), "l"))
	repo := t.TempDir()
	git := func(a ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", repo, "-c", "user.email=t@t", "-c", "user.name=t"}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", a, out)
		}
	}
	git("init", "-q")
	os.WriteFile(filepath.Join(repo, "CHECKS.md"), []byte("# Checks\n- keep | test -f keep.c\n- other | true\n"), 0644)
	os.WriteFile(filepath.Join(repo, "keep.c"), []byte("x\n"), 0644)
	git("add", "-A")
	git("commit", "-q", "-m", "base")
	base := gitHead(repo)
	appendCheckRun(repo, checkRun{Check: "keep", Commit: base, Pass: true, Secs: 1})
	appendCheckRun(repo, checkRun{Check: "other", Commit: base, Pass: true, Secs: 1})

	os.WriteFile(filepath.Join(repo, "NOTES.md"), []byte("only notes\n"), 0644)
	if why := guardRegressions(repo, base, log); why != "" {
		t.Fatalf("docs-only change: want no guard, got %q", why)
	}

	os.Remove(filepath.Join(repo, "keep.c"))
	os.WriteFile(filepath.Join(repo, "main.c"), []byte("y\n"), 0644)
	why := guardRegressions(repo, base, log)
	if !strings.Contains(why, `check "keep"`) || strings.Contains(why, `check "other"`) {
		t.Fatalf("want only the broken check named, got %q", why)
	}
}

// Fastest passing checks first, within the budget; a failing or changed check is not a guard.
func TestGuardChecksPicksFastPassingUnchanged(t *testing.T) {
	repo := t.TempDir()
	exec.Command("git", "-C", repo, "init", "-q").Run()
	os.WriteFile(filepath.Join(repo, "CHECKS.md"), []byte("- slow | sleep 1\n- fast | true\n- red | false\n- new | echo new\n"), 0644)
	exec.Command("git", "-C", repo, "add", "-A").Run()
	exec.Command("git", "-C", repo, "-c", "user.email=t@t", "-c", "user.name=t", "commit", "-q", "-m", "b").Run()
	base := gitHead(repo)
	os.WriteFile(filepath.Join(repo, "CHECKS.md"), []byte("- slow | sleep 1\n- fast | true\n- red | false\n- new | echo changed\n"), 0644)
	for _, r := range []checkRun{{Check: "slow", Pass: true, Secs: 600}, {Check: "fast", Pass: true, Secs: 2}, {Check: "red", Pass: false, Secs: 1}, {Check: "new", Pass: true, Secs: 1}} {
		appendCheckRun(repo, r)
	}
	var names []string
	for _, c := range guardChecks(repo, base) {
		names = append(names, c.Name)
	}
	if strings.Join(names, ",") != "fast" {
		t.Fatalf("got %v, want [fast]", names)
	}
}
