package app

import (
	"openloop/internal/logx"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Which change ends a check's pass: the product always, a text or a check script only when the check uses it.
func TestCheckKeysFollowWhatACheckUses(t *testing.T) {
	repo, _, _ := nextGoalFixture(t, "", false)
	for f, s := range map[string]string{
		"game.go": "package game // no files named\n", "page_test.go": "package game // reads GUIDE.md\n",
		"README.md": "r\n", "GUIDE.md": "g\n", "OTHER.md": "o\n", "wiki/Big map.md": "w\n",
		"checks/a.sh": "go build ./...\n", "checks/b.sh": "grep -q x README.md\n", "checks/c.sh": "sh checks/b.sh\n",
		"checks/all.sh": "for f in checks/*.sh; do sh -n $f; done\n",
	} {
		put(t, repo, f, s, "add")
	}
	cmds := []string{"sh checks/a.sh", "sh checks/b.sh", "sh checks/c.sh", "sh checks/all.sh", "go test ./...", "grep -c . GUIDE.md", "ls wiki", "git ls-files | wc -l", "f=OTHER; cat $f.md"}
	keys := func() map[string]string {
		k, m := newCheckKeys(repo), map[string]string{}
		for _, c := range cmds {
			if m[c] = k.of(c); m[c] == "" {
				t.Fatalf("no key for %s", c)
			}
		}
		return m
	}
	was := keys()
	for _, change := range []struct{ file, runs string }{
		{"game.go", strings.Join(cmds, "|")},
		{"README.md", "sh checks/b.sh|sh checks/c.sh|sh checks/all.sh|git ls-files | wc -l|f=OTHER; cat $f.md"},
		{"GUIDE.md", "go test ./...|grep -c . GUIDE.md|sh checks/all.sh|git ls-files | wc -l|f=OTHER; cat $f.md"},
		{"wiki/Big map.md", "ls wiki|sh checks/all.sh|git ls-files | wc -l|f=OTHER; cat $f.md"},
		{"checks/b.sh", "sh checks/b.sh|sh checks/c.sh|sh checks/all.sh|git ls-files | wc -l|f=OTHER; cat $f.md"},
		{"NOTES.md", ""}, {"DONE", ""},
	} {
		old, _ := os.ReadFile(filepath.Join(repo, change.file))
		put(t, repo, change.file, string(old)+"# more\n", "change")
		now := keys()
		for _, c := range cmds {
			if runs := strings.Contains("|"+change.runs+"|", "|"+c+"|"); runs != (now[c] != was[c]) {
				t.Errorf("%s changed: %q runs again = %v, want %v", change.file, c, now[c] != was[c], runs)
			}
		}
		was = now
	}
	put(t, repo, "verify.sh", "#!/bin/sh\n# go test ./...\necho\n", "no tests in it")
	was = keys()
	put(t, repo, "GUIDE.md", "v1\n", "change")
	if keys()["go test ./..."] == was["go test ./..."] {
		t.Error("nobody else runs the tests: they must meet the new text")
	}
	put(t, repo, "verify.sh", "go vet ./...\ngo test ./...\n", "tests in verify.sh")
	was = keys()
	put(t, repo, "GUIDE.md", "v2\n", "change")
	if keys()["go test ./..."] != was["go test ./..."] {
		t.Error("verify.sh ran the tests on the new text already")
	}
	os.WriteFile(filepath.Join(repo, "game.go"), []byte("dirty"), 0644)
	if newCheckKeys(repo).of("true") != "" {
		t.Error("an uncommitted tree has no keys")
	}
}

// The DONE gate after a repair of one text: the check that reads it runs, the others keep their pass.
func TestGateRepeatsOnlyWhatChanged(t *testing.T) {
	repo, _, _ := nextGoalFixture(t, "", false)
	runs := filepath.Join(t.TempDir(), "runs")
	put(t, repo, "verify.sh", "echo verify >> "+runs+"\n", "verify")
	put(t, repo, "README.md", "old\n", "readme")
	put(t, repo, "TRY-IT.md", "try\n", "try")
	put(t, repo, "CHECKS.md", "- **slow**: `echo slow >> "+runs+"`\n- **reads**: `echo reads >> "+runs+"; grep -q new README.md`\n", "checks")
	t.Setenv("OPENLOOP_REMOTE", "none")
	t.Setenv("OPENLOOP_CI", "off")
	log := logx.NewLogger(filepath.Join(t.TempDir(), "l"))
	gate := func(want ...string) {
		t.Helper()
		os.Remove(runs)
		failingChecks(repo)
		b, _ := os.ReadFile(runs)
		for _, w := range []string{"slow", "reads"} {
			ran := strings.Contains(string(b), w)
			if ran != strings.Contains(strings.Join(want, " "), w) {
				t.Fatalf("ran %q, want %v", b, want)
			}
		}
	}
	gate("slow", "reads") // reads fails
	put(t, repo, "README.md", "new\n", "repair")
	gate("reads") // slow kept its pass
	if gateKept == 0 {
		t.Fatal("the kept checks are not counted")
	}
	put(t, repo, "game.txt", "x\n", "the product changed")
	gate("slow", "reads")
	os.Remove(runs)
	put(t, repo, "DONE", "done once more\n", "done")
	if goalMet(repo, log); !strings.Contains(read(t, runs), "verify") {
		t.Fatal("verify.sh must run on every DONE claim")
	}
}
