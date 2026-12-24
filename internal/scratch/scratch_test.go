package scratch

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPruneScratch(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "opencode")
	old, fresh, oldSub := filepath.Join(dir, "old-build"), filepath.Join(dir, "fresh"), filepath.Join(sub, "parked")
	active := filepath.Join(dir, "active-build") // old top-level dir, but a build is writing deep inside it
	for _, d := range []string{old + "/target", fresh, oldSub, active + "/target"} {
		os.MkdirAll(d, 0o755)
	}
	os.WriteFile(active+"/target/out.o", []byte("x"), 0o644)
	day := time.Now().Add(-25 * time.Hour)
	for _, p := range []string{old + "/target", old, oldSub, sub, active + "/target", active} {
		os.Chtimes(p, day, day)
	}
	Prune(MaxAge, dir, sub)
	for p, want := range map[string]bool{old: false, oldSub: false, fresh: true, sub: true, active: true} {
		if _, err := os.Stat(p); (err == nil) != want {
			t.Errorf("%s exists=%v, want %v", p, err == nil, want)
		}
	}
}

func TestScratchAge(t *testing.T) {
	if a := Age(t.TempDir()); a != MaxAge && a != 3*time.Hour {
		t.Fatalf("scratchAge = %v", a)
	}
	if Age("/nonexistent-dir") != MaxAge {
		t.Fatal("an unreadable dir must keep the long age")
	}
}

// Checks read these daily and nothing writes them (OpenEmergence lost playwright, 2026-12-24).
func TestPruneKeepsInstalledTools(t *testing.T) {
	dir := t.TempDir()
	day := time.Now().Add(-25 * time.Hour)
	for _, p := range []string{"uitest/node_modules/pw", "node_modules/pw", "clone/node_modules/pw", "clone/.git"} {
		os.MkdirAll(filepath.Join(dir, p), 0o755)
	}
	filepath.WalkDir(dir, func(p string, _ os.DirEntry, _ error) error { return os.Chtimes(p, day, day) })
	Prune(MaxAge, dir)
	for p, want := range map[string]bool{"uitest": true, "node_modules": true, "clone": false} {
		if _, err := os.Stat(filepath.Join(dir, p)); (err == nil) != want {
			t.Errorf("%s exists=%v, want %v", p, err == nil, want)
		}
	}
	Prune(3*time.Hour, dir)
	if _, err := os.Stat(filepath.Join(dir, "uitest")); err == nil {
		t.Error("a nearly full disk takes them too")
	}
}
