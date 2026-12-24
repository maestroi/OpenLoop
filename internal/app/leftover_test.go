package app

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"openloop/internal/logx"
)

// A server that a check started and did not stop ends with the check.
func TestCheckLeavesNothingRunning(t *testing.T) {
	dir := t.TempDir()
	if ok, out := runCheckOut(dir, "( sleep 60 >/dev/null 2>&1 & echo $! >pid; wait ) >/dev/null 2>&1 & until [ -s pid ]; do sleep 0.1; done; kill $!"); !ok {
		t.Fatal(out)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "pid"))
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	for range 50 {
		stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
		if syscall.Kill(pid, 0) != nil || err == nil && strings.Contains(string(stat), ") Z ") {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	syscall.Kill(pid, syscall.SIGKILL)
	t.Fatal("the check's background process still runs")
}

// A bootstrap session that is cut off gets one more try, so the goal does not go on without its acceptance list.
func TestCutOffBootstrapIsTriedAgain(t *testing.T) {
	t.Setenv("OPENLOOP_MODEL_URL", "")
	t.Setenv("OPENCODE_CONFIG", filepath.Join(t.TempDir(), "none.json"))
	repo, _ := gitRepo(t)
	for _, f := range []string{"verify.sh", "GOAL.md", "ARCHITECTURE.md", "PLAN.md"} {
		os.WriteFile(filepath.Join(repo, f), []byte("x\n"), 0755)
	}
	bin := t.TempDir()
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	os.WriteFile(bin+"/opencode", []byte(`#!/bin/sh
case "$*" in *--help*) exit 0;; esac
cat >/dev/null
if [ ! -e `+bin+`/first ]; then touch `+bin+`/first; exit 1; fi
echo "M1: Runs" >`+repo+`/ACCEPTANCE.md
echo '{"type":"text","part":{"text":"done"}}'
echo '{"type":"step_finish","part":{"reason":"stop"}}'
`), 0755)
	if !preflight(repo, logx.NewLogger(filepath.Join(t.TempDir(), "l"))) {
		t.Fatal("preflight failed")
	}
	if gitOut(repo, "ls-files", "ACCEPTANCE.md") == "" {
		t.Fatal("ACCEPTANCE.md was not written and committed on the second try")
	}
}
