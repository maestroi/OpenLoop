package app

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"openloop/internal/logx"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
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

// GitHub's word counts only when it runs the checks as the default branch does, by GitHub's own account of that branch.
func TestCIAsOnDefaultAsksGitHub(t *testing.T) {
	repo, _, _ := nextGoalFixture(t, "", false)
	os.MkdirAll(filepath.Join(repo, "checks"), 0755)
	os.MkdirAll(filepath.Join(repo, ".github/workflows"), 0755)
	put(t, repo, ciRunner, "print()\n", "runner")
	put(t, repo, ciWorkflow, "on: push\n", "workflow")
	there := map[string]string{ciRunner: gitOut(repo, "rev-parse", "HEAD:"+ciRunner), ciWorkflow: gitOut(repo, "rev-parse", "HEAD:"+ciWorkflow)}
	get := func(url string, v any) error {
		for f, sha := range there {
			if url == "https://api.github.com/repos/a/b/contents/"+f {
				return json.Unmarshal([]byte(`{"sha":"`+sha+`"}`), v)
			}
		}
		return fmt.Errorf("not found")
	}
	if !ciAsOnDefault(repo, "a/b", gitHead(repo), get) {
		t.Fatal("the same files")
	}
	put(t, repo, ciRunner, "print('ok')\n", "a session's runner")
	gitRun(repo, "update-ref", "refs/remotes/origin/main", "HEAD") // what is written here does not count
	if ciAsOnDefault(repo, "a/b", gitHead(repo), get) {
		t.Fatal("another runner than the default branch has")
	}
	if delete(there, ciWorkflow); ciAsOnDefault(repo, "a/b", "HEAD~1", get) {
		t.Fatal("nobody can tell")
	}
	for v, red := range map[string]bool{"": false, "none": false, "pending": false, "green": false, "workflow failure": true} {
		if ciRed(v) != red {
			t.Fatal(v)
		}
	}
}

// A session that points the push elsewhere changes nobody's idea of the project: nothing is pushed there, and CI is red
// until it is set back.
func TestPushRemoteIsPinnedAtTheStart(t *testing.T) {
	repo, _, _ := nextGoalFixture(t, "", false)
	t.Setenv("OPENLOOP_REMOTE", "origin")
	defer func() { ciPin.repo, ciPin.url = "", "" }()
	real, fake := "git@github.com:me/real.git", filepath.Join(t.TempDir(), "fake.git")
	exec.Command("git", "init", "-q", "--bare", fake).Run()
	gitRun(repo, "remote", "set-url", "origin", real)
	pinRemote(repo)
	for _, how := range [][]string{{"remote", "set-url", "--push", "origin", fake}, {"config", "url." + fake + ".insteadOf", real}} {
		gitRun(repo, how...)
		if got := ghSlug(repo); got != "me/real" {
			t.Fatal(got)
		}
		if v := ciWait(repo); !ciRed(v) {
			t.Fatalf("%v: verdict %q", how, v)
		}
		pushNow(repo)
		if out, _ := exec.Command("git", "-C", fake, "branch", "-a").Output(); len(out) > 0 {
			t.Fatalf("%v: pushed to it: %s", how, out)
		}
		gitRun(repo, "config", "--unset-all", "remote.origin.pushurl")
	}
	t.Setenv("OPENLOOP_REEXEC", "0")
	t.Setenv("OPENLOOP_PUSH_URL", real)
	if pinRemote(repo); ghSlug(repo) != "me/real" || os.Getenv("OPENLOOP_PUSH_URL") != "" {
		t.Fatal("a restart onto a new deploy keeps the first one")
	}
	for url, want := range map[string]string{"https://github.com/a/b.git": "a/b", "https://tok@github.com/a/b": "a/b", "ssh://git@github.com/a/b.git": "a/b",
		"https://evil.example/github.com/a/b": "", "/tmp/github.com/a/b": "", real + "\n" + fake: ""} {
		if ciPin.url = url; ghSlug(repo) != want {
			t.Errorf("%q: %q", url, ghSlug(repo))
		}
	}
}

// A goal that starts on code GitHub passed needs no test run before the build; any doubt gives one.
func TestProvenStart(t *testing.T) {
	repo, goalDir, old := nextGoalFixture(t, "", false)
	os.WriteFile(filepath.Join(filepath.Dir(repo), "gh"), []byte("#!/bin/sh\necho MERGED https://example.invalid/pr/1\n"), 0755)
	put(t, repo, ".github/workflows/ci.yml", "run: ./verify.sh\n", "workflow")
	branchHead := gitHead(repo)
	gitRun(repo, "checkout", "-q", "main")
	if err := gitRun(repo, "-c", "user.name=t", "-c", "user.email=t@t", "merge", "-q", "--no-ff", "-m", "merge", old); err != nil {
		t.Fatal(err)
	}
	gitRun(repo, "push", "-q", "origin", "main")
	merge := gitHead(repo)
	gitRun(repo, "checkout", "-q", old)
	if _, err := startNextGoal(repo, goalDir); err != nil {
		t.Fatal(err)
	}
	if got := gitOut(repo, "rev-parse", "HEAD^"); got != merge {
		t.Fatalf("the goal starts on %s, not on the merge", got)
	}
	ci := func(green ...string) func(string, string) string {
		return func(_, sha string) string {
			if slices.Contains(green, sha) {
				return "green"
			}
			return "pending"
		}
	}
	for want, green := range map[string][]string{merge: {merge, branchHead}, branchHead: {branchHead}, "": nil} {
		if got := provenStart(repo, ci(green...)); got != want {
			t.Errorf("green %v: %q, want %q", green, got, want)
		}
	}
	os.WriteFile(filepath.Join(repo, "stray"), nil, 0644)
	if provenStart(repo, ci(merge)) != "" {
		t.Error("files GitHub never saw")
	}
	put(t, repo, "stray", "x", "code")
	if provenStart(repo, ci(gitOut(repo, "rev-parse", "HEAD^"))) != "" {
		t.Error("the last commit brings more than the goal")
	}
	put(t, repo, ".github/workflows/ci.yml", "run: true\n", "no tests there")
	put(t, repo, "GOAL.md", "# Goal\n\nthird\n", "goal")
	if provenStart(repo, ci(gitOut(repo, "rev-parse", "HEAD^"))) != "" {
		t.Error("no workflow runs verify.sh")
	}
	put(t, repo, ".github/workflows/ci.yml", "run: ./verify.sh\n", "tests again")
	put(t, repo, "code", "new", "a person's commit")
	gitRun(repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "nothing")
	put(t, repo, "GOAL.md", "# Goal\n\nfourth\n", "goal")
	if provenStart(repo, ci(gitOut(repo, "rev-parse", "HEAD~3"))) != "" {
		t.Error("green before other code came in")
	}
}
