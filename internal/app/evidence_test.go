package app

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestTrimEvidence(t *testing.T) {
	repo := t.TempDir()
	ev := filepath.Join(repo, ".git", "openloop-evidence")
	os.MkdirAll(filepath.Join(ev, "ux", "s1"), 0755)
	raw := strings.Repeat("\x1b[2J\x1b[1;1H⣿⠀frame\r\n", 40000) + "LAST LINE\n" // ~0.7 MB of escape codes
	os.WriteFile(filepath.Join(ev, "m10.txt"), []byte(raw), 0644)
	os.WriteFile(filepath.Join(ev, "dump.bin"), make([]byte, 300<<10), 0644)
	os.WriteFile(filepath.Join(ev, "small.txt"), []byte("ok\n"), 0644)
	for i, name := range []string{"old.ppm", "new.ppm"} { // 2 x 6 MB in one folder: the older goes
		p := filepath.Join(ev, "ux", "s1", name)
		os.WriteFile(p, make([]byte, 6<<20), 0644)
		at := time.Now().Add(time.Duration(i-2) * time.Hour)
		os.Chtimes(p, at, at)
	}
	trimEvidence(repo, nil)
	b, _ := os.ReadFile(filepath.Join(ev, "m10.txt"))
	if len(b) > evidenceTextKeep+200 || strings.Contains(string(b), "\x1b") || !strings.HasSuffix(string(b), "LAST LINE\n") || !strings.HasPrefix(string(b), "[openloop: cut from") || !strings.Contains(string(b), "removed]\n⣿⠀frame\n") {
		t.Errorf("m10.txt not cut to a readable tail: %d bytes, %q", len(b), string(b[:min(80, len(b))]))
	}
	if _, err := os.Stat(filepath.Join(ev, "dump.bin")); err == nil {
		t.Error("a big non-evidence file stayed")
	}
	if _, err := os.Stat(filepath.Join(ev, "small.txt")); err != nil {
		t.Error("a small file went")
	}
	if _, err := os.Stat(filepath.Join(ev, "ux", "s1", "old.ppm")); err == nil {
		t.Error("the over-full folder kept its oldest file")
	}
	if _, err := os.Stat(filepath.Join(ev, "ux", "s1", "new.ppm")); err != nil {
		t.Error("the over-full folder lost its newest file")
	}
	names := []string{}
	for _, e := range listEvidence(repo) {
		names = append(names, e.Name)
	}
	if strings.Join(names, ",") != "m10.txt,small.txt,ux/s1/new.ppm" {
		t.Errorf("listEvidence = %v", names)
	}
}

func TestOpenEvidence(t *testing.T) {
	repo, outside := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("x"), 0644)
	ev := filepath.Join(repo, ".git", "openloop-evidence")
	os.MkdirAll(filepath.Join(ev, "ux", "s1"), 0755)
	for _, n := range []string{"m2.png", "ux/s1/01-start.txt"} {
		os.WriteFile(filepath.Join(ev, n), []byte("x"), 0644)
	}
	os.Symlink(outside, filepath.Join(ev, "ux", "out"))
	os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(ev, "link.txt"))
	os.Symlink("m2.png", filepath.Join(ev, "inside.txt")) // a link that stays inside the root is refused too
	syscall.Mkfifo(filepath.Join(ev, "fifo.txt"), 0644)
	for name, ok := range map[string]bool{"m2.png": true, "ux/s1/01-start.txt": true, "../x.txt": false, "ux/../../x.txt": false,
		"ux/out/secret.txt": false, "link.txt": false, "inside.txt": false, "fifo.txt": false, "/etc/x.txt": false, "a/b/c/d.txt": false} {
		f, got := openEvidence(repo, name)
		if got {
			f.Close()
		}
		if got != ok {
			t.Errorf("openEvidence(%q) allowed=%v, want %v", name, got, ok)
		}
	}
	// a replaced evidence folder pointing out of the checkout opens nothing
	os.RemoveAll(ev)
	os.Symlink(outside, ev)
	if f, ok := openEvidence(repo, "secret.txt"); ok {
		f.Close()
		t.Error("a symlinked evidence folder escaped the checkout")
	}
	if readTailIn(repo, evidenceDir, "secret.txt", 100) != "" {
		t.Error("listEvidence's read escaped the checkout")
	}
}

func TestUxEvidenceDir(t *testing.T) {
	at := time.Date(2026, 12, 13, 15, 4, 0, 0, time.UTC)
	repo := t.TempDir()
	line := "[ux] re-check: fresh blind tester in tmux, boot one image (check: x)"
	if got := uxEvidenceDir(repo, line, at); got != "ux/1213-1504-re-check-fresh-blind-tester" || !evidenceNameRe.MatchString(got+"/01-start.txt") {
		t.Errorf("no PLAN.md: uxEvidenceDir = %q", got)
	}
	os.WriteFile(filepath.Join(repo, "PLAN.md"), []byte("- [x] M5 done\n- [ ] [ux] play it\n- [ ] M6 CP/M tools (check: x)\n- [ ] M7 next\n"), 0644)
	if got := uxEvidenceDir(repo, line, at); got != "ux/M6-1213-1504-re-check-fresh-blind-tester" || milestoneTagRe.FindString(got) != "M6" {
		t.Errorf("uxEvidenceDir = %q", got)
	}
}
