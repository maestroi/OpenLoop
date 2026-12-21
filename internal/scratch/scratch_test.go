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
