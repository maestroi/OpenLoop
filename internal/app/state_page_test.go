package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"openloop/internal/logx"
)

// Three failures on a milestone, counted over all its items: one session adds them up, the lead is sent to the page, and
// the diary it replaces moves to the archive.
func TestStatePageBeforeTheLead(t *testing.T) {
	log := logx.NewLogger(filepath.Join(t.TempDir(), "l"))
	repo, _ := gitRepo(t)
	put := func(name, s string) {
		os.MkdirAll(filepath.Dir(repo+"/"+name), 0755)
		os.WriteFile(repo+"/"+name, []byte(s), 0644)
	}
	put("PLAN.md", "- [!] M1e old\n- [ ] M1 village\n- [x] M3 done\n")
	put("wiki/INDEX.md", "- [[Diary]] — x\n")
	put("wiki/Diary.md", "# Diary\nintro\n"+strings.Repeat("\n## a session\n"+strings.Repeat("words ", 100)+"\n", 80))
	put("wiki/Short.md", "# Short\n\n## a\nb\n")
	gitCommit(repo, "x")
	for _, l := range []string{"M1 village", "M3 done", "M3 done", "M3 done", "M1e old"} {
		countFailure(repo, l)
	}
	if d := stateDue(repo); d != "" {
		t.Fatalf("due too early or for a finished milestone: %q", d)
	}
	countFailure(repo, "M1-r2 another")
	bin := t.TempDir()
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("OPENLOOP_MODEL_URL", "")
	t.Setenv("OPENLOOP_ANALYZE", "")
	session := func(page string) {
		os.WriteFile(bin+"/opencode", []byte("#!/bin/sh\ncase \"$*\" in *--help*) exit 0;; esac\ncat >/dev/null\necho hacked > "+repo+"/x.go\nprintf '"+page+"' > '"+repo+"/wiki/State of M1.md'\n"), 0755)
	}
	session("no sections")
	writeStatePage(repo, log)
	if hasStatePage(repo, "M1") || stateNote(repo, "M1e old") != "" || leadStateNote(repo) != "" || gitDirty(repo) {
		t.Fatal("an unusable page was kept")
	}
	if stateDue(repo) != "" {
		t.Fatal("a failed session is tried again at once")
	}
	for range stateAfter {
		countFailure(repo, "M1 village")
	}
	session("# State\\n## Causes\\nx\\n")
	writeStatePage(repo, log)
	if _, err := os.Stat(repo + "/x.go"); err == nil || gitDirty(repo) || !hasStatePage(repo, "M1") {
		t.Fatal("want the page and nothing else the session wrote")
	}
	if !strings.Contains(stateNote(repo, "M1e old"), "State of M1.md") || stateNote(repo, "M10 x") != "" || !strings.Contains(leadStateNote(repo), "State of M1.md") {
		t.Fatal("sessions are not sent to the page")
	}
	idx, _ := os.ReadFile(repo + "/wiki/INDEX.md")
	diary, _ := os.ReadFile(repo + "/wiki/Diary.md")
	old, _ := os.ReadFile(repo + "/wiki/Diary archive.md")
	if !strings.Contains(string(idx), "[[State of M1]]") || len(diary) > wikiKeep+300 || !strings.HasPrefix(string(diary), "# Diary\nintro\n") ||
		strings.Count(string(diary), "## a session")+strings.Count(string(old), "## a session") != 80 {
		t.Fatalf("index %q, diary %d bytes, archive %d bytes", idx, len(diary), len(old))
	}
	if _, err := os.Stat(repo + "/wiki/Short archive.md"); err == nil {
		t.Fatal("a short article was archived")
	}
}

func TestStatePageIsNotWrittenThroughALink(t *testing.T) {
	log := logx.NewLogger(filepath.Join(t.TempDir(), "l"))
	for _, link := range []string{"wiki", "wiki/State of M1.md"} {
		repo, _ := gitRepo(t)
		out := t.TempDir()
		target := out
		if link != "wiki" {
			os.MkdirAll(repo+"/wiki", 0755)
			target = out + "/victim"
			os.WriteFile(target, []byte("mine"), 0644)
		}
		os.WriteFile(repo+"/PLAN.md", []byte("- [ ] M1 x\n"), 0644)
		os.Symlink(target, repo+"/"+link)
		gitCommit(repo, "link")
		for range stateAfter {
			countFailure(repo, "M1 x")
		}
		bin := t.TempDir()
		t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
		t.Setenv("OPENLOOP_MODEL_URL", "")
		t.Setenv("OPENLOOP_ANALYZE", "")
		os.WriteFile(bin+"/opencode", []byte("#!/bin/sh\ncase \"$*\" in *--help*) exit 0;; esac\ncat >/dev/null\nrm -rf "+repo+"/wiki; mkdir "+repo+"/wiki\nprintf '## Causes\\nx\\n' > '"+repo+"/wiki/State of M1.md'\n"), 0755)
		writeStatePage(repo, log)
		ents, _ := os.ReadDir(out)
		if b, _ := os.ReadFile(out + "/victim"); link == "wiki" && len(ents) != 0 || link != "wiki" && string(b) != "mine" {
			t.Fatalf("wrote through the link %s: %v %q", link, ents, b)
		}
	}
}

// A check that was tightened after it passed is no regression; the same check failing on a broken product still is.
func TestStricterCheckIsNoRegression(t *testing.T) {
	repo, _ := gitRepo(t)
	log := logx.NewLogger(filepath.Join(t.TempDir(), "l"))
	step := func(file, s string) string {
		os.MkdirAll(repo+"/checks", 0755)
		os.WriteFile(repo+"/"+file, []byte(s), 0644)
		if out, err := exec.Command("sh", "-c", "cd "+repo+" && git add -A && git commit -qm "+strings.ReplaceAll(file, "/", "_")).CombinedOutput(); err != nil {
			t.Fatalf("%s", out)
		}
		n := triageEvery
		maybeRegress(repo, repo+"/PLAN.md", &n, log)
		plan, _ := os.ReadFile(repo + "/PLAN.md")
		return string(plan)
	}
	step("PLAN.md", "- [ ] next\n")
	step("births", "0\n")
	step("checks/m5.sh", "test -s births\n")
	step("CHECKS.md", "- **born**: `sh checks/m5.sh`\n")
	if p := step("checks/m5.sh", "test -s births && ! grep -qx 0 births\n"); strings.Contains(p, "regression") {
		t.Fatalf("a stricter check was queued as a regression: %s", p)
	}
	step("births", "4\n") // now it is met, also in its strict form
	step("checks/m5.sh", "# reworded\ntest -s births && ! grep -qx 0 births\n")
	if p := step("births", "0\n"); !strings.Contains(p, "regression [born]") {
		t.Fatalf("a real regression was missed: %s", p)
	}
	// a check that cannot run in a fresh worktree proves nothing about its age: the break is still reported
	step(".gitignore", "rom\n")
	os.WriteFile(repo+"/rom", []byte("x"), 0644)
	step("births", "4\n")
	step("PLAN.md", "- [ ] next\n") // drops the regression queued above
	step("checks/m5.sh", "test -s rom && ! grep -qx 0 births\n")
	if p, _ := os.ReadFile(repo + "/PLAN.md"); strings.Contains(string(p), "regression") {
		t.Fatalf("the plan must start clean: %s", p)
	}
	os.WriteFile(repo+"/checks/m5.sh", []byte("# again\ntest -s rom && ! grep -qx 0 births\n"), 0644)
	if p := step("births", "0\n"); !strings.Contains(p, "regression [born]") {
		t.Fatalf("a regression in a check that needs an ignored file was missed: %s", p)
	}
}
