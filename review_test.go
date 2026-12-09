package main

import (
	"os"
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
