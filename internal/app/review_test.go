package app

import (
	"os"
	"os/exec"
	"path/filepath"

	"openloop/internal/logx"

	"strings"
	"testing"
)

func TestVisionNote(t *testing.T) {
	if n := visionNote(); !strings.Contains(n, " look FRAME ") || !strings.Contains(n, "the picture and the numbers agree") {
		t.Fatalf("note: %q", n)
	}
	t.Setenv("OPENLOOP_VISION", "off")
	if visionNote() != "" {
		t.Error("OPENLOOP_VISION=off must drop the note")
	}
}

// OL-11: a reviewer that writes files and then fails must not leave its edits for the caller to commit.
func TestFailedReviewerLeavesNoEdits(t *testing.T) {
	dir, bin := t.TempDir(), t.TempDir()
	exec.Command("git", "-C", dir, "init", "-q", "-b", "main").Run()
	os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0644)
	gitCommit(dir, "base")
	base := gitHead(dir)
	os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0644)
	gitCommit(dir, "change")
	os.WriteFile(filepath.Join(bin, "opencode"), []byte("#!/bin/sh\ncase \"$*\" in *--help*) exit 0;; esac\ncat >/dev/null\necho evil > main.go\necho junk > planted.txt\nexit 1\n"), 0755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("OPENLOOP_MODEL_URL", "")
	t.Setenv("OPENLOOP_REVIEW", "on")
	review(dir, base, "x", logx.NewLogger(filepath.Join(t.TempDir(), "log")))
	if gitDirty(dir) {
		out, _ := exec.Command("git", "-C", dir, "status", "--short").Output()
		t.Fatalf("failed reviewer left edits:\n%s", out)
	}
}

func TestReadRegularRefusesSiblingLink(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "config"), []byte("secret"), 0644)
	os.Symlink("config", filepath.Join(d, "NOTES.md"))
	if _, ok := readRegular(filepath.Join(d, "NOTES.md")); ok {
		t.Fatal("readRegular followed a link to a sibling file")
	}
	if _, ok := readRegular(filepath.Join(d, "config")); !ok {
		t.Fatal("readRegular refused a regular file")
	}
}
