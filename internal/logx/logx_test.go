package logx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLogRedactsEveryLine(t *testing.T) {
	p := filepath.Join(t.TempDir(), "log")
	l := NewLogger(p)
	l.Log("provider said: Authorization: Bearer sk-SENTINEL123 and api_key=SENTINEL456")
	l.Close()
	b, _ := os.ReadFile(p)
	if strings.Contains(string(b), "SENTINEL") {
		t.Fatalf("secret reached the log: %s", b)
	}
}
