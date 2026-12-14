package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestArchiveNotes(t *testing.T) {
	dir := t.TempDir()
	entry := func(id string) string { return "## " + id + "\n" + strings.Repeat("x", 300) + "\n\n" }
	var all string
	for _, id := range []string{"1", "2", "3", "4", "5"} {
		all += entry(id)
	}
	os.WriteFile(dir+"/NOTES.md", []byte(all), 0644)
	read := func(f string) string { b, _ := os.ReadFile(dir + "/" + f); return string(b) }

	if n := archiveNotes(dir, 700); n == 0 {
		t.Fatal("nothing archived")
	}
	notes, arch := read("NOTES.md"), read("NOTES-archive.md")
	if !strings.HasPrefix(notes, notesHeader+"## 4\n") || !strings.Contains(notes, "## 5\n") {
		t.Fatalf("NOTES.md should keep whole entries 4 and 5:\n%s", notes)
	}
	if !strings.HasPrefix(arch, "## 1\n") || !strings.HasSuffix(arch, entry("3")) {
		t.Fatalf("archive should hold entries 1-3:\n%s", arch)
	}

	os.WriteFile(dir+"/NOTES.md", []byte(read("NOTES.md")+entry("6")+entry("7")), 0644)
	archiveNotes(dir, 700)
	if a := read("NOTES-archive.md"); strings.Contains(a, notesHeader) || !strings.HasSuffix(a, entry("3")+entry("4")+entry("5")) {
		t.Fatalf("second archive: header must not pile up, entries must stay in order:\n%s", a)
	}

	small := dir + "/small"
	os.Mkdir(small, 0755)
	os.WriteFile(small+"/NOTES.md", []byte(entry("1")), 0644)
	if archiveNotes(small, 700) != 0 {
		t.Fatal("a small NOTES.md must be left alone")
	}
}

func TestArchiveNotesRefusesSymlinks(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()+"/target"
	os.WriteFile(outside, []byte("keep\n"), 0644)
	os.WriteFile(dir+"/NOTES.md", []byte(strings.Repeat("## e\n"+strings.Repeat("x", 300)+"\n", 5)), 0644)
	os.Symlink(outside, dir+"/NOTES-archive.md")
	if archiveNotes(dir, 700) != 0 {
		t.Fatal("archived through a symlink")
	}
	if b, _ := os.ReadFile(outside); string(b) != "keep\n" {
		t.Fatalf("file outside the repo changed: %q", b)
	}
}

func TestArchiveNotesRefusesSymlinkedNotes(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()+"/secret"
	os.WriteFile(outside, []byte(strings.Repeat("## e\n"+strings.Repeat("s", 300)+"\n", 5)), 0644)
	os.Symlink(outside, dir+"/NOTES.md")
	if archiveNotes(dir, 700) != 0 {
		t.Fatal("read a file outside the repo through a NOTES.md symlink")
	}
	if _, err := os.Stat(dir + "/NOTES-archive.md"); err == nil {
		t.Fatal("archive written from a symlinked NOTES.md")
	}
}

func TestArchiveNotesFifoDoesNotHang(t *testing.T) {
	dir := t.TempDir()
	if err := syscall.Mkfifo(dir+"/NOTES.md", 0644); err != nil {
		t.Skip("no mkfifo:", err)
	}
	done := make(chan int, 1)
	go func() { done <- archiveNotes(dir, 700) }()
	select {
	case n := <-done:
		if n != 0 {
			t.Fatal("archived a FIFO")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("archiveNotes hung on a FIFO named NOTES.md")
	}
}

func TestUndoChecker(t *testing.T) {
	repo := inboxRepo(t)
	head := gitHead(repo)
	// the increment's change: an edited tracked file and a new untracked one, not committed
	os.WriteFile(repo+"/PLAN.md", []byte("# plan\n- [x] A1. done\n- [x] B1. first\n- [ ] B2. second\n"), 0644)
	os.WriteFile(repo+"/new.rs", []byte("fn main() {}\n"), 0644)
	before, snap := treePrint(repo, head), snapshotTree(repo)
	log := newLogger(t.TempDir() + "/log")
	if !undoChecker(repo, head, before, snap, "qa", log) {
		t.Fatal("nothing changed: must pass")
	}
	// a misbehaving checker: edits, deletes, adds a stray file and commits
	os.WriteFile(repo+"/PLAN.md", []byte("qa was here\n"), 0644)
	os.Remove(repo + "/new.rs")
	os.WriteFile(repo+"/qa-frame.png", []byte("x"), 0644)
	exec.Command("git", "-C", repo, "add", "-A").Run()
	exec.Command("git", "-C", repo, "-c", "user.email=t@t", "-c", "user.name=t", "commit", "-qm", "qa").Run()
	if !undoChecker(repo, head, before, snap, "qa", log) {
		st, _ := exec.Command("git", "-C", repo, "status", "--porcelain").Output()
		t.Fatalf("restore failed; status:\n%s", st)
	}
	plan, _ := os.ReadFile(repo + "/PLAN.md")
	if _, err := os.Stat(repo + "/qa-frame.png"); err == nil || !strings.Contains(string(plan), "- [x] B1") || !fileExists(repo+"/new.rs") || gitHead(repo) != head {
		t.Fatalf("not restored: plan %q head %s", plan, gitHead(repo))
	}
}

func TestPRSummary(t *testing.T) {
	items := parsePlan("- [x] M1 Workspace builds. More detail here (check: x)\n- [x] fix: a thing\n- [x] [ux] play it\n- [x] regression [ci]: CI red\n- [!] M2 stuck item\n- [ ] M3 open")
	s := prSummary(items, 7)
	for _, want := range []string{"- **M1** Workspace builds\n", "7 commits; besides the milestones, 1 fix items, 1 play tests and 1 regression", "## Blocked\n- M2 stuck item"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in\n%s", want, s)
		}
	}
	if strings.Contains(s, "M3") {
		t.Error("open item listed")
	}
}

func TestNewSinceLeavesOutEarlierGoals(t *testing.T) {
	dir := t.TempDir()
	exec.Command("git", "-C", dir, "init", "-q", "-b", "main").Run()
	os.WriteFile(filepath.Join(dir, "PLAN-archive.md"), []byte("- [x] M1 old goal skeleton\n- [x] M2 old goal game\n"), 0644)
	os.WriteFile(filepath.Join(dir, "PLAN.md"), []byte("- [ ] M1 new goal boots\n"), 0644)
	gitCommit(dir, "base")
	exec.Command("git", "-C", dir, "checkout", "-q", "-b", "openloop/next").Run()
	os.WriteFile(filepath.Join(dir, "PLAN.md"), []byte("- [x] M1 new goal boots\n- [ ] M2 new goal tools\n"), 0644)
	gitCommit(dir, "work")
	var got []string
	for _, it := range newSince(dir, "main") {
		got = append(got, it.State+" "+it.ID+" "+it.Text)
	}
	if strings.Join(got, "|") != "done M1 new goal boots|open M2 new goal tools" {
		t.Fatalf("got %q", got)
	}
}

// qwen8080 2026-12-13: QA ran after "check already passes, no session" with nothing committed for the item.
func TestQASkipsUnchangedItem(t *testing.T) {
	dir := t.TempDir()
	exec.Command("git", "-C", dir, "init", "-q", "-b", "main").Run()
	os.WriteFile(filepath.Join(dir, "a"), []byte("x"), 0644)
	gitCommit(dir, "base")
	if why := qa(dir, gitHead(dir), "item", newLogger(dir+"/log")); why != "" {
		t.Fatalf("qa on an unchanged item: %q", why)
	}
	if b, _ := os.ReadFile(dir + "/log"); !strings.Contains(string(b), "qa: skipped") {
		t.Fatalf("log: %s", b)
	}
}
