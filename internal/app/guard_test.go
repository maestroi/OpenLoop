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

// OpenGB 2026-12-23: 24 retirements under made-up names closed four items and retired nothing.
func TestARetirementUnderAnUnknownNameKeepsTheItemOpen(t *testing.T) {
	repo := t.TempDir()
	exec.Command("git", "-C", repo, "init", "-q", "-b", "main").Run()
	log := logx.NewLogger(filepath.Join(t.TempDir(), "l"))
	checks := "- **stack**: `true`\n- **older** retired (superseded by gone): from before this item\n"
	os.WriteFile(repo+"/CHECKS.md", []byte(checks), 0644)
	os.WriteFile(repo+"/PLAN.md", []byte("- [x] M3a Wire the whole stack end to end (check: `gb-cli --frames 3`)\n"), 0644)
	gitCommit(repo, "base")
	base := gitHead(repo)
	if why := closeGuard(repo, base, base, log); why != "" {
		t.Fatalf("an old note is not this item's: %s", why)
	}
	appendCheckRun(repo, checkRun{Check: "plan M3a Wire the whole stack end to end (check: `gb-cli --frames"})
	name := acceptanceChecks(repo)[1].Name
	appendCheckRun(repo, checkRun{Check: name})
	write := func(old, by string) string {
		os.WriteFile(repo+"/CHECKS.md", []byte(checks+"- **"+old+"** retired (superseded by "+by+"): renamed\n"), 0644)
		gitCommit(repo, "retire")
		return closeGuard(repo, base, base, log)
	}
	if why := write("M3a `gb-cli --frames 3`", "`stack`"); !strings.Contains(why, "no check has this name") || !strings.Contains(why, "- `"+name+"` runs `gb-cli --frames 3`") {
		t.Fatalf("a made-up name must be refused with the exact one: %s", why)
	}
	if why := write(name, "`stack` and the 60-frame leg"); !strings.Contains(why, "not in the form below") {
		t.Fatalf("two successors must be refused: %s", why)
	}
	if why := write(name, "`stack-frames`"); !strings.Contains(why, "not the name of one active") {
		t.Fatalf("a made-up successor must be refused: %s", why)
	}
	if why := write(name, "`stack`"); why != "" {
		t.Fatalf("the exact names must pass: %s", why)
	}
}
