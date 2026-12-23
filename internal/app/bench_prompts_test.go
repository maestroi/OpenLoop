package app

import (
	"openloop/internal/logx"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A finished item replayed: the copy holds nothing of the solution, and a task whose check cannot tell before from after
// is refused.
func TestPromptBenchTasksAreFair(t *testing.T) {
	src := t.TempDir()
	git := func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", src, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q", "-b", "main")
	os.WriteFile(src+"/verify.sh", []byte("exit 0\n"), 0644)
	os.WriteFile(src+"/PLAN.md", []byte("- [x] a\n- [ ] M2 say hello\n  in a file (check: `sh check.sh`)\n"), 0644)
	os.WriteFile(src+"/check.sh", []byte("grep -q hello out\n"), 0644)
	git("add", "-A")
	git("commit", "-qm", "base")
	base := git("rev-parse", "HEAD")
	os.WriteFile(src+"/out", []byte("hello\n"), 0644)
	git("add", "-A")
	git("commit", "-qm", "solution")
	final := git("rev-parse", "HEAD")

	b := promptBench{src: func(string) string { return src }, work: t.TempDir(), out: t.TempDir(), log: logx.NewLogger(filepath.Join(t.TempDir(), "l"))}
	good := promptTask{Name: "good", Base: base, Final: final, Overlay: []string{"check.sh"}}
	if err := b.check([]promptTask{good}); err != nil {
		t.Fatal(err)
	}
	bad := good
	bad.Grade = "true"
	if b.check([]promptTask{bad}) == nil {
		t.Fatal("a check that passes before the work was accepted")
	}

	dir := filepath.Join(b.work, "x")
	if err := benchCheckout(src, dir, base, good); err != nil {
		t.Fatal(err)
	}
	if exec.Command("git", "-C", dir, "cat-file", "-e", final).Run() == nil {
		t.Fatal("the solution is in the copy's history")
	}
	os.WriteFile(dir+"/check.sh", []byte("exit 0\n"), 0644) // a session that weakens its check
	if ok, _, _ := benchGrade(src, dir, good, "sh check.sh"); ok {
		t.Fatal("a weakened check counted")
	}

	item, check, err := benchItem(dir)
	if err != nil || check != "sh check.sh" {
		t.Fatalf("%q %v", check, err)
	}
	good.Short = "Write hello."
	generic := benchPrompt("generic", dir, item, good)
	short := benchPrompt("short", dir, item, good)
	ours := benchPrompt("openloop", dir, item, good)
	if !strings.Contains(generic, "in a file (check:") || strings.Contains(short, "in a file") || !strings.Contains(short, "sh check.sh") || !strings.Contains(ours, "MILESTONE-MET") {
		t.Fatalf("prompts:\n%s\n---\n%s", generic, short)
	}
}

func TestPromptBenchTasksAndOrder(t *testing.T) {
	ts, err := promptTasks()
	if err != nil || len(ts) != 8 {
		t.Fatalf("%d tasks, %v", len(ts), err)
	}
	as := promptOrder(ts, 3)
	seen := map[string]bool{}
	for i := range as {
		seen[as[i].Task+as[i].Version+string(rune('0'+as[i].Rep))] = true
		as[i].At, as[i].Verify, as[i].Pass = time.Now(), true, as[i].Version == "short"
	}
	if len(as) != 72 || len(seen) != 72 || as[0].Version == as[3].Version {
		t.Fatalf("%d attempts, %d different, %s %s", len(as), len(seen), as[0].Version, as[3].Version)
	}
	if out := promptCompare(ts, as); !strings.Contains(out, "24/24") || !strings.Contains(out, "0/24") || !strings.Contains(out, "18/18") {
		t.Fatal(out)
	}
}
