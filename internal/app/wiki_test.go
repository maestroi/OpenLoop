package app

import (
	"os"
	"strings"
	"testing"
)

// Articles list INDEX first with safe names only; a symlinked wiki/ lists nothing; keepWiki brings back what a reset removed.
func TestWiki(t *testing.T) {
	repo := t.TempDir()
	os.Mkdir(repo+"/wiki", 0755)
	for _, n := range []string{"Tape loader.md", "INDEX.md", "notes.txt", "a/b.md"} {
		os.WriteFile(repo+"/wiki/"+n, []byte("x"), 0644)
	}
	os.Symlink("/etc/hostname", repo+"/wiki/link.md")
	if got := strings.Join(wikiArticles(repo), "|"); got != "INDEX|Tape loader" {
		t.Fatalf("articles %q", got)
	}
	restore := keepWiki(repo)
	os.RemoveAll(repo + "/wiki")
	restore()
	if b, _ := os.ReadFile(repo + "/wiki/Tape loader.md"); string(b) != "x" {
		t.Fatal("keepWiki did not restore the article")
	}
	other := t.TempDir()
	os.Symlink(repo+"/wiki", other+"/wiki")
	if a := wikiArticles(other); a != nil {
		t.Fatalf("a symlinked wiki/ must list nothing, got %v", a)
	}
}
