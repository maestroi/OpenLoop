package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFeedbackStaysWithItsItem(t *testing.T) {
	plan := filepath.Join(t.TempDir(), "PLAN.md")
	write := func(s string) { os.WriteFile(plan, []byte(s), 0644) }
	var f feedback
	write("- [ ] fix: the key\n- [ ] M2 play it\n")
	f.set("M2 play it", "PLAY-AGAIN")
	if got := f.forItem(plan, "fix: the key"); got != "" {
		t.Fatalf("another item got it: %q", got)
	}
	f.closed(plan, "fix: the key")
	if got := f.forItem(plan, "M2 play it, reworded"); got != "PLAY-AGAIN" {
		t.Fatalf("the item lost it: %q", got)
	}
	write("- [ ] M2a first half\n- [ ] M2b second half\n") // split: the pieces inherit it, and are told whose it is
	if got := f.forItem(plan, "M2a first half"); !strings.Contains(got, "PLAY-AGAIN") || !strings.Contains(got, `"M2 play it"`) {
		t.Fatalf("a piece must see its parent's failure: %q", got)
	}
	f.closed(plan, "M2a first half")
	if f.text != "" {
		t.Fatal("closing the piece it was shown to ends it")
	}
}

func TestFeedbackSaysWhatHappened(t *testing.T) {
	if n := failedNote(false, "R", ""); !strings.Contains(n, "was reverted") {
		t.Fatal(n)
	}
	if n := failedNote(true, "R", "p.patch"); strings.Contains(n, "was reverted") || !strings.Contains(n, "commits are kept") || !strings.Contains(n, "p.patch") {
		t.Fatal(n)
	}
	for _, claimed := range []bool{true, false} {
		if n := progressNote("said", "sh c.sh", "FAIL: 3 of 5", claimed); !strings.Contains(n, "FAIL: 3 of 5") || strings.Contains(n, "claimed") != claimed {
			t.Fatal(n)
		}
	}
	if n := progressNote("said", "", "", false); strings.Contains(n, "own run") {
		t.Fatal(n)
	}
}

func TestReviewerIsShownChangedProofs(t *testing.T) {
	d := t.TempDir()
	os.MkdirAll(d+"/checks", 0755)
	for _, f := range []string{"checks/a.sh", "checks/gone.sh", "x_test.go", "x.go"} {
		writeFile(t, filepath.Join(d, f), "old\n")
	}
	for _, a := range [][]string{{"init", "-q"}, {"add", "-A"}, {"commit", "-qm", "base"}} {
		if out, err := execGit(d, a...); err != nil {
			t.Fatal(out)
		}
	}
	base := gitHead(d)
	if proofNote(d, base) != "" {
		t.Fatal("nothing changed")
	}
	for _, f := range []string{"checks/a.sh", "checks/new.sh", "x.go"} {
		writeFile(t, filepath.Join(d, f), "new\n")
	}
	os.Remove(d + "/checks/gone.sh")
	if got := strings.Join(changedProofs(d, base), " "); got != "checks/a.sh checks/gone.sh" {
		t.Fatalf("got %q", got)
	}
}

// A ruling can excuse a changed check, so the session under review must not be able to write one.
func TestBuilderCannotWriteARuling(t *testing.T) {
	d := t.TempDir()
	writeFile(t, d+"/DIRECTION.md", "**Rulings:**\n")
	for _, a := range [][]string{{"init", "-q"}, {"add", "-A"}, {"commit", "-qm", "base"}} {
		if out, err := execGit(d, a...); err != nil {
			t.Fatal(out)
		}
	}
	base := gitHead(d)
	if p := changedProtected(d, base); len(p) != 0 {
		t.Fatalf("nothing changed: %v", p)
	}
	writeFile(t, d+"/DIRECTION.md", "**Rulings:** the old check was wrong\n")
	if p := changedProtected(d, base); !contains(p, "DIRECTION.md") {
		t.Fatalf("a builder's ruling got through: %v", p)
	}
}
