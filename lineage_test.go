package main

import (
	"os"
	"strings"
	"testing"
)

func TestLineage(t *testing.T) {
	for line, want := range map[string]string{"2.12c-iii-d x": "2.12", "4.1-i x": "4.1", "12. fix": "12", "re-verify: 2.12a": ""} {
		if got := lineageRoot(line); got != want {
			t.Errorf("lineageRoot(%q) = %q, want %q", line, got, want)
		}
	}
	repo := t.TempDir()
	os.Mkdir(repo+"/.git", 0755)
	for i := 1; i <= 2*stallEvery; i++ {
		lvl := lineageTick(repo, "2.12c-"+strings.Repeat("i", i)+" x")
		if i < stallEvery {
			lineageTick(repo, "3.1 other") // another root stays below the limit
		}
		lineageTick(repo, "re-verify: no root")
		want := 0
		if i%stallEvery == 0 {
			want = i / stallEvery
		}
		if lvl != want {
			t.Fatalf("tick %d: level %d, want %d", i, lvl, want)
		}
	}
	if p := parkedRoots(repo); len(p) != 1 || p[0] != "2.12" {
		t.Fatalf("parked %v", p)
	}
	plan := repo + "/PLAN.md"
	os.WriteFile(plan, []byte("- [x] 2.12a done\n- [ ] 2.12c-iii a\n  more text\n- [ ] 2.13 keep\n- [ ] 2.12d b\n- [!] 2.12e c\n"), 0644)
	if n := parkLineage(plan, "2.12"); n != 2 {
		t.Fatalf("parked %d", n)
	}
	got, _ := os.ReadFile(plan)
	if string(got) != "- [x] 2.12a done\n- [!] 2.12c-iii a\n  more text\n- [ ] 2.13 keep\n- [!] 2.12d b\n- [!] 2.12e c\n" {
		t.Fatalf("plan:\n%s", got)
	}
}
