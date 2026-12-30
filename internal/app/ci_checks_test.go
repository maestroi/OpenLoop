package app

import (
	"crypto/sha256"
	"fmt"
	"openloop/internal/logx"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCIChecks(t *testing.T) {
	dir, commit := gitRepo(t)
	os.WriteFile(dir+"/CHECKS.md", []byte("- **a**: `true && echo '<a>'`\n- **b**: `sh b.sh`\n"), 0644)
	commit(true)
	if writeCIList(dir); fileExists(dir + "/" + ciListName) {
		t.Fatal("a project without the file has no workflow that reads it")
	}
	os.Mkdir(dir+"/checks", 0755)
	os.WriteFile(dir+"/"+ciListName, []byte(`[{"name":"b","cmd":"sh b.sh","secs":7,"here":"8 cores"},{"name":"gone","cmd":"false","secs":1}]`), 0644)
	writeCIList(dir)
	b, _ := os.ReadFile(dir + "/" + ciListName)
	if want := `[
{"name":"a","cmd":"true && echo '<a>'","secs":0},
{"name":"b","cmd":"sh b.sh","secs":7,"here":"8 cores"}
]
`; string(b) != want {
		t.Fatalf("%s", b)
	}
	if got := onlyHere(dir); !reflect.DeepEqual(got, []string{"b"}) {
		t.Fatal(got)
	}
	// sha256 of `sh b.sh`, as `gh run view --log` prints the line; a line that only quotes one proves nothing
	h := "6780dffdb333248e0cd52eb49d8233f79f5ef5fce19d60ed967a38ed778927c5"
	passed := map[string]bool{}
	readPasses("part (1)\tPart 1 of 8\t2026-12-27T20:00:00.1Z OPENLOOP-CHECK ok "+h+"\npart (1)\tPart 1 of 8\t2026-12-27T20:00:00.1Z said OPENLOOP-CHECK ok "+strings.Repeat("0", 64)+"\n", passed)
	if got := notOnCI(dir, passed); len(passed) != 1 || !reflect.DeepEqual(got, []string{"a"}) {
		t.Fatalf("%v, left %v", passed, got)
	}
}

// The DONE gate repeats nothing GitHub proved, and at a red verdict it runs nothing more.
func TestBesideCIRunsOnlyWhatGitHubDidNotProve(t *testing.T) {
	repo, _, _ := nextGoalFixture(t, "", false)
	t.Setenv("OPENLOOP_REMOTE", "none")
	runs := filepath.Join(t.TempDir(), "runs")
	cmd := func(n string) string { return "echo " + n + " >> " + runs }
	put(t, repo, "CHECKS.md", "- **proven**: `"+cmd("proven")+"`\n- **missing**: `"+cmd("missing")+"`\n- **here**: `"+cmd("here")+"`\n", "checks")
	os.MkdirAll(filepath.Join(repo, "checks"), 0755)
	put(t, repo, ciListName, `[{"name":"here","cmd":"`+cmd("here")+`","secs":1,"here":"8 cores"}]`, "list")
	log := logx.NewLogger(filepath.Join(t.TempDir(), "l"))
	round := func(verdict string) string {
		os.Remove(runs)
		os.Remove(gitSub(repo, "openloop-gate-passed"))
		proven := map[string]bool{fmt.Sprintf("%x", sha256.Sum256([]byte(cmd("proven")))): true}
		failed, ci := besideCI(repo, true, log, func(string) string { return verdict }, func() map[string]bool { return proven })
		if len(failed) > 0 || ci != verdict {
			t.Fatalf("%v %q", failed, ci)
		}
		b, _ := os.ReadFile(runs)
		return strings.Join(strings.Fields(string(b)), " ")
	}
	if got := round("green"); got != "here missing" {
		t.Fatalf("green: ran %q", got)
	}
	if got := round("workflow failure"); got != "here" {
		t.Fatalf("red: ran %q", got)
	}
}
