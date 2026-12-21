package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openloop/internal/logx"
)

// verify.sh and the checks run model-written code: they see what a session sees, no secrets (OL-15).
func TestVerifyAndChecksGetNoSecrets(t *testing.T) {
	t.Setenv("OPENLOOP_NOTIFY_URL", "https://hook.invalid/s3cret")
	t.Setenv("DEPLOY_TOKEN", "s3cret")
	t.Setenv("PLAIN_SETTING", "kept")
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "verify.sh"), []byte("env\n"), 0644)
	vout, err := verify(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, cout := runCheckOut(dir, `echo "[$OPENLOOP_NOTIFY_URL$DEPLOY_TOKEN]" $PLAIN_SETTING`)
	for _, out := range []string{vout, cout} {
		if strings.Contains(out, "s3cret") || !strings.Contains(out, "kept") {
			t.Fatalf("a secret passed, or a plain variable was lost: %q", cout)
		}
	}
}

func TestTailBufKeepsTheEnd(t *testing.T) {
	b := tailBuf{max: 4}
	for _, s := range []string{"ab", "cdefghijkl", "m"} {
		b.Write([]byte(s))
	}
	if b.String() != "jklm" || len(b.b) > 8 {
		t.Fatalf("%q, %d bytes held", b.String(), len(b.b))
	}
}

// A gh that hangs ends at the deadline, its children too (OL-14).
func TestHungGhEnds(t *testing.T) {
	bin := t.TempDir()
	os.WriteFile(filepath.Join(bin, "gh"), []byte("#!/bin/sh\nsleep 60 & sleep 60\n"), 0755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	old := ghTimeout
	ghTimeout = 200 * time.Millisecond
	defer func() { ghTimeout = old }()
	t0 := time.Now()
	if prMerged(t.TempDir(), "o/r", "openloop/x") || mergePR(t.TempDir(), "o/r", "openloop/x", "abc", "tok") == nil {
		t.Fatal("a hung gh is no success")
	}
	if d := time.Since(t0); d > 8*time.Second {
		t.Fatalf("took %s", d)
	}
}

func TestExplicitCompactionCountsOnce(t *testing.T) {
	ev := `{"type":"step_finish","part":{"tokens":{"input":100000,"output":1}}}
{"type":"compaction"}
{"type":"step_finish","part":{"tokens":{"input":9000,"output":1}}}
`
	if st := readEvents(strings.NewReader(ev), logx.NewLogger(filepath.Join(t.TempDir(), "l")), nil); st.compactions != 1 {
		t.Fatalf("compactions = %d, want 1", st.compactions)
	}
}
