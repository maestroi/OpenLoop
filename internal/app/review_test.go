package app

import (
	"fmt"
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

// A review that did not happen is no approval (qwen8080 2026-12-21: a killed reviewer let a change through).
func TestFailedReviewIsNoApproval(t *testing.T) {
	dir, bin := t.TempDir(), t.TempDir()
	exec.Command("git", "-C", dir, "init", "-q", "-b", "main").Run()
	os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0644)
	gitCommit(dir, "base")
	base := gitHead(dir)
	os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0644)
	gitCommit(dir, "change")
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("OPENLOOP_MODEL_URL", "")
	t.Setenv("OPENLOOP_REVIEW", "on")
	n := filepath.Join(bin, "n")
	run := func(failures int) string {
		os.Remove(n)
		os.WriteFile(filepath.Join(bin, "opencode"), []byte(fmt.Sprintf("#!/bin/sh\ncase \"$*\" in *--help*) exit 0;; esac\ncat >/dev/null\necho x >>%s\n[ $(wc -l <%s) -gt %d ]\n", n, n, failures)), 0755)
		return review(dir, base, "x", logx.NewLogger(filepath.Join(t.TempDir(), "log")))
	}
	if why := run(1); why != "" {
		t.Fatalf("the second try reviewed it: %s", why)
	}
	if why := run(99); !strings.Contains(why, "nobody could review") {
		t.Fatalf("no review must not accept: %q", why)
	}
}

// The terminal example holds a printf '%s\n' of its own: pasted into a format it swallowed QA's vision note and the
// tester's last failure (prompt review 2026-12-22).
func TestJudgePromptsRenderWhole(t *testing.T) {
	example := `printf '%s\n' 'wait A>'`
	p := rolePrompt("ux", "/repo", "M1 [ux] play", "LAST-FAILURE")
	if strings.Contains(p, "%!") || !strings.Contains(p, example) || !strings.HasSuffix(strings.TrimSpace(p), "LAST-FAILURE") {
		t.Fatalf("ux prompt is garbled: …%s", tail(p, 200))
	}
	dir, bin := t.TempDir(), t.TempDir()
	exec.Command("git", "-C", dir, "init", "-q", "-b", "main").Run()
	os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\n"), 0644)
	gitCommit(dir, "base")
	base := gitHead(dir)
	os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a // x\n"), 0644)
	gitCommit(dir, "change")
	got := filepath.Join(bin, "prompt")
	os.WriteFile(filepath.Join(bin, "opencode"), []byte("#!/bin/sh\ncase \"$*\" in *--help*) exit 0;; esac\ncat >"+got+"\necho ok >"+dir+"/QA-PASS\n"), 0755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("OPENLOOP_MODEL_URL", "")
	t.Setenv("OPENLOOP_QA", "")
	if why := qa(dir, base, "M1 x", logx.NewLogger(filepath.Join(t.TempDir(), "log"))); why != "" {
		t.Fatal(why)
	}
	q, _ := os.ReadFile(got)
	if strings.Contains(string(q), "%!") || !strings.Contains(string(q), example) || !strings.Contains(string(q), visionNote()+" Never edit") {
		t.Fatalf("qa prompt is garbled (%d bytes)", len(q))
	}
}
