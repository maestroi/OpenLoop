package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// A private project's branch goes out when it is new, when the last push is old, or when pushNow asks; a public one always.
func TestPrivateRepoPushesSeldom(t *testing.T) {
	repo, commit := gitRepo(t)
	bare := filepath.Join(t.TempDir(), "github.com", "me", "priv.git")
	exec.Command("git", "init", "-q", "--bare", bare).Run()
	exec.Command("git", "-C", repo, "remote", "add", "origin", bare).Run()
	exec.Command("git", "-C", repo, "checkout", "-qb", "openloop/x").Run()
	t.Setenv("OPENLOOP_REMOTE", "origin")
	defer func(re *regexp.Regexp) { ghSlugRe = re }(ghSlugRe) // the folder stands in for GitHub, whose address is checked strictly
	ghSlugRe = regexp.MustCompile(`/github\.com/(.+)\.git$`)
	bin := t.TempDir()
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	private := func(v string) {
		privateRepos.Clear()
		os.WriteFile(bin+"/gh", []byte("#!/bin/sh\necho "+v+"\n"), 0755)
	}
	remote := func() string {
		out, _ := exec.Command("git", "-C", bare, "rev-parse", "openloop/x").Output()
		return strings.TrimSpace(string(out))
	}
	private("true")
	if ghSlug(repo) != "me/priv" {
		t.Fatalf("slug %q", ghSlug(repo))
	}
	step := func(what string, want bool) {
		t.Helper()
		os.WriteFile(repo+"/f", []byte(what), 0644)
		gitCommit(repo, what)
		gitPush(repo)
		if got := remote() == gitHead(repo); got != want {
			t.Fatalf("%s: pushed %v, want %v", what, got, want)
		}
	}
	commit(true)
	step("a new branch", true)
	step("the next item", false)
	old := time.Now().Add(-privatePushEvery)
	os.Chtimes(publishedPath(repo), old, old)
	step("the last push is old", true)
	step("again the next item", false)
	if pushNow(repo); remote() != gitHead(repo) {
		t.Fatal("pushNow must not wait")
	}
	private("false")
	step("public", true)
}
