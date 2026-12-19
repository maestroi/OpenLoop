package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProjectVersionReadsVersionFile(t *testing.T) {
	dir := t.TempDir()
	for in, want := range map[string]string{"0.2.0\n": "0.2.0", "v1.4.2\nnotes\n": "1.4.2", "next\n": "", "1.0.0-rc1": "1.0.0-rc1"} {
		os.WriteFile(filepath.Join(dir, "VERSION"), []byte(in), 0644)
		if got := projectVersion(dir, ""); got != want {
			t.Errorf("VERSION %q: got %q, want %q", in, got, want)
		}
	}
}
