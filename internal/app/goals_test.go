package app

import (
	"openloop/internal/logx"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGoalSlug(t *testing.T) {
	for in, want := range map[string]string{"CP/M 2.2 boot": "cp-m-2-2-boot", "../x": "x", "  ": "goal", "Ünïcode": "n-code"} {
		if got := goalSlug(in); got != want {
			t.Errorf("%q: %q want %q", in, got, want)
		}
	}
}

func TestGoalDirsAndNumber(t *testing.T) {
	d := t.TempDir()
	os.MkdirAll(d+"/goals/02-cpm", 0755)
	os.MkdirAll(d+"/goals/01-i8080", 0755)
	os.WriteFile(d+"/goals/README", nil, 0644)
	if g := goalDirs(d); len(g) != 2 || filepath.Base(g[0]) != "01-i8080" {
		t.Fatal(g)
	}
	if n := nextGoalNumber(d); n != 3 {
		t.Fatal(n)
	}
}

func TestAcceptanceChecksReadGoalPlans(t *testing.T) {
	d := t.TempDir()
	os.MkdirAll(d+"/goals/01-x", 0755)
	os.WriteFile(d+"/goals/01-x/PLAN.md", []byte("- [x] M1 old (check: `./checks/m01.sh`)\n- [x] M2 note (check: `grep -q x NOTES.md`)\n"), 0644)
	cs := acceptanceChecks(d)
	if len(cs) != 1 || cs[0].Cmd != "./checks/m01.sh" {
		t.Fatalf("%+v", cs)
	}
}

// nextGoalFixture builds a temp repo with bare origin, main, and openloop/2026-01-01-r1 carrying an old goal.
// ghState is printed by the fake gh for `pr view` (e.g. "MERGED https://example.invalid/pr/1").
func nextGoalFixture(t *testing.T, ghState string, mergeToMain bool) (repo, goalDir, oldBranch string) {
	t.Helper()
	root := t.TempDir()
	remote := filepath.Join(root, "remote.git")
	repo = filepath.Join(root, "repo")
	goalDir = filepath.Join(root, "next-goal")
	oldBranch = "openloop/2026-01-01-r1"

	git := func(d string, args ...string) {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", d, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "core.hooksPath=/dev/null"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}

	os.MkdirAll(remote, 0755)
	os.MkdirAll(repo, 0755)
	os.MkdirAll(goalDir, 0755)
	git(remote, "init", "-q", "--bare")
	git(repo, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(repo, "README"), []byte("init\n"), 0644)
	git(repo, "add", "-A")
	git(repo, "commit", "-qm", "init")
	git(repo, "remote", "add", "origin", remote)
	git(repo, "push", "-q", "origin", "main")
	git(repo, "remote", "set-head", "origin", "main")

	git(repo, "checkout", "-qb", oldBranch)
	os.WriteFile(filepath.Join(repo, "GOAL.md"), []byte("# Goal\n\nold goal\n"), 0644)
	os.WriteFile(filepath.Join(repo, "PLAN.md"), []byte("- [x] M1 a (check: `true`)\n"), 0644)
	os.WriteFile(filepath.Join(repo, "PLAN-archive.md"), []byte("- [x] M0 setup (check: `true`)\n"), 0644)
	os.WriteFile(filepath.Join(repo, "ACCEPTANCE.md"), []byte("M1: a\n"), 0644)
	os.WriteFile(filepath.Join(repo, "HINTS.md"), []byte("## M1\n"), 0644)
	os.WriteFile(filepath.Join(repo, "DONE"), []byte("done\n"), 0644)
	os.WriteFile(filepath.Join(repo, "MILESTONE-MET"), []byte("M1\n"), 0644)
	git(repo, "add", "-A")
	git(repo, "commit", "-qm", "old goal")
	git(repo, "push", "-q", "-u", "origin", oldBranch)
	recordAccepted(repo, gitHead(repo)) // the DONE gate passed on this commit

	if mergeToMain {
		git(repo, "push", "-q", "origin", oldBranch+":main")
		git(repo, "fetch", "-q", "origin")
	}

	os.WriteFile(filepath.Join(goalDir, "GOAL.md"), []byte("# Goal\nnew\n"), 0644)

	gh := filepath.Join(root, "gh")
	script := "#!/bin/sh\n" +
		"case \" $* \" in\n" +
		"*[\" \"]pr[\" \"]view[\" \"]*) echo '" + ghState + "' ;;\n" +
		"*) echo 'unexpected gh:' \"$*\" >&2; exit 1 ;;\n" +
		"esac\n"
	if err := os.WriteFile(gh, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root+":"+os.Getenv("PATH"))
	t.Setenv("OPENLOOP_REMOTE", "origin")
	return repo, goalDir, oldBranch
}

func TestNextGoalMovesTheOldGoal(t *testing.T) {
	repo, goalDir, _ := nextGoalFixture(t, "MERGED https://example.invalid/pr/1", true)
	ev := filepath.Join(repo, ".git", "openloop-evidence")
	os.MkdirAll(ev, 0755)
	os.WriteFile(filepath.Join(ev, "frame.txt"), []byte("old\n"), 0644)

	br, err := startNextGoal(repo, goalDir)
	if err != nil || !strings.HasPrefix(br, "openloop/") || !strings.HasSuffix(br, "-new") {
		t.Fatal(br, err)
	}
	for _, f := range []string{"GOAL.md", "PLAN.md", "ACCEPTANCE.md", "HINTS.md", "RESULT.md"} {
		if _, e := os.Stat(repo + "/goals/01-old-goal/" + f); e != nil {
			t.Error(f, e)
		}
	}
	for _, f := range []string{"DONE", "MILESTONE-MET", "PLAN.md", "ACCEPTANCE.md", "HINTS.md", "PLAN-archive.md"} {
		if _, e := os.Stat(repo + "/" + f); e == nil {
			t.Error("left at root:", f)
		}
	}
	if b, _ := os.ReadFile(repo + "/GOAL.md"); !strings.Contains(string(b), "new") {
		t.Error("new goal not in place")
	}
	if gitDirty(repo) {
		t.Error("not committed")
	}
	if _, e := os.Stat(filepath.Join(ev, "frame.txt")); e == nil {
		t.Error("evidence still at root of openloop-evidence")
	}
	if _, e := os.Stat(filepath.Join(ev, "goals", "01-old-goal", "frame.txt")); e != nil {
		t.Error("evidence not moved under goals/", e)
	}
}

func TestNextGoalRefusesDirty(t *testing.T) {
	repo, goalDir, _ := nextGoalFixture(t, "MERGED https://example.invalid/pr/1", true)
	os.WriteFile(filepath.Join(repo, "dirty.txt"), []byte("x\n"), 0644)
	br, err := startNextGoal(repo, goalDir)
	if err == nil {
		t.Fatal("expected error, got", br)
	}
	if _, e := os.Stat(filepath.Join(repo, "goals")); e == nil {
		t.Error("goals/ should not exist")
	}
}

func TestNextGoalRefusesRunning(t *testing.T) {
	repo, goalDir, _ := nextGoalFixture(t, "MERGED https://example.invalid/pr/1", true)
	if err := os.WriteFile(runMarker(repo), []byte("1\n"), 0644); err != nil {
		t.Fatal(err)
	}
	br, err := startNextGoal(repo, goalDir)
	if err == nil {
		t.Fatal("expected error, got", br)
	}
	if _, e := os.Stat(filepath.Join(repo, "goals")); e == nil {
		t.Error("goals/ should not exist")
	}
}

func TestNextGoalDisambiguatesBranch(t *testing.T) {
	repo, goalDir, oldBranch := nextGoalFixture(t, "MERGED https://example.invalid/pr/1", true)
	collide := "openloop/" + time.Now().Format("2006-01-02") + "-new"
	out, err := exec.Command("git", "-C", repo, "-c", "core.hooksPath=/dev/null", "branch", collide).CombinedOutput()
	if err != nil {
		t.Fatalf("create collide branch: %s", out)
	}
	// stay on the old run branch
	if out, err := exec.Command("git", "-C", repo, "-c", "core.hooksPath=/dev/null", "checkout", "-q", oldBranch).CombinedOutput(); err != nil {
		t.Fatalf("checkout old: %s", out)
	}
	br, err := startNextGoal(repo, goalDir)
	if err != nil {
		t.Fatal(br, err)
	}
	if !strings.HasPrefix(br, "openloop/") || !strings.HasSuffix(br, "-new-2") {
		t.Fatalf("want disambiguated branch ending -new-2, got %q", br)
	}
	if b, _ := os.ReadFile(repo + "/GOAL.md"); !strings.Contains(string(b), "new") {
		t.Error("new goal not in place")
	}
	if gitDirty(repo) {
		t.Error("not committed")
	}
}

func TestNextGoalUnmergedBranchesFromRun(t *testing.T) {
	repo, goalDir, oldBranch := nextGoalFixture(t, "OPEN https://example.invalid/pr/1", false)
	oldHead, err := exec.Command("git", "-C", repo, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	br, err := startNextGoal(repo, goalDir)
	if err != nil {
		t.Fatal(br, err)
	}
	// Archive commit lands on the old branch first; new branch is cut from that tip, then one "goal: new" commit.
	parent, err := exec.Command("git", "-C", repo, "rev-parse", br+"^").Output()
	if err != nil {
		t.Fatal(err)
	}
	oldAfter, err := exec.Command("git", "-C", repo, "rev-parse", oldBranch).Output()
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(parent)) != strings.TrimSpace(string(oldAfter)) {
		t.Fatalf("new branch parent %s != old branch head %s (pre %s)", parent, oldAfter, oldHead)
	}
	if strings.TrimSpace(string(oldAfter)) == strings.TrimSpace(string(oldHead)) {
		t.Fatal("old branch should have gained the archive commit")
	}
}

func TestProjectVersion(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(d+"/Cargo.toml", []byte("[workspace.package]\nversion = \"0.3.1\"\n"), 0644)
	if v := projectVersion(d, ""); v != "0.3.1" {
		t.Fatal(v)
	}
	os.Remove(d + "/Cargo.toml")
	os.WriteFile(d+"/package.json", []byte(`{"version": "1.2.0"}`), 0644)
	if v := projectVersion(d, ""); v != "1.2.0" {
		t.Fatal(v)
	}
}

func TestTagMergedGoal(t *testing.T) {
	root := t.TempDir()
	remote := filepath.Join(root, "remote.git")
	repo := filepath.Join(root, "repo")
	branch := "openloop/2026-01-01-r1"

	git := func(d string, args ...string) {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", d, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "core.hooksPath=/dev/null"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}

	os.MkdirAll(remote, 0755)
	os.MkdirAll(repo, 0755)
	git(remote, "init", "-q", "--bare")
	git(repo, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(repo, "README"), []byte("init\n"), 0644)
	os.WriteFile(filepath.Join(repo, "Cargo.toml"), []byte("[package]\nname = \"x\"\nversion = \"0.3.1\"\n"), 0644)
	git(repo, "add", "-A")
	git(repo, "commit", "-qm", "init")
	git(repo, "remote", "add", "origin", remote)
	git(repo, "push", "-q", "origin", "main")
	git(repo, "remote", "set-head", "origin", "main")

	git(repo, "checkout", "-qb", branch)
	os.WriteFile(filepath.Join(repo, "GOAL.md"), []byte("# Goal\n\ndone goal\n"), 0644)
	git(repo, "add", "-A")
	git(repo, "commit", "-qm", "goal work")
	git(repo, "push", "-q", "-u", "origin", branch)
	// Simulate the PR merge: tip of the run branch lands on main.
	git(repo, "push", "-q", "origin", branch+":main")
	mergeSHA := strings.TrimSpace(string(mustOutput(t, "git", "-C", repo, "rev-parse", "HEAD")))

	gh := filepath.Join(root, "gh")
	script := "#!/bin/sh\n" +
		"case \" $* \" in\n" +
		"*[\" \"]pr[\" \"]list[\" \"]*) echo '" + mergeSHA + "' ;;\n" +
		"*[\" \"]pr[\" \"]view[\" \"]*) echo 'MERGED https://example.invalid/pr/1' ;;\n" +
		"*) echo 'unexpected gh:' \"$*\" >&2; exit 1 ;;\n" +
		"esac\n"
	if err := os.WriteFile(gh, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root+":"+os.Getenv("PATH"))
	t.Setenv("OPENLOOP_REMOTE", "origin")

	logPath := filepath.Join(root, "openloop.log")
	log := logx.NewLogger(logPath)
	defer log.Close()

	got := tagMergedGoal(repo, "", log)
	if got != "v0.3.1" {
		t.Fatalf("first call: got %q want v0.3.1", got)
	}
	tagSHA := strings.TrimSpace(string(mustOutput(t, "git", "-C", remote, "rev-parse", "refs/tags/v0.3.1")))
	if tagSHA != mergeSHA {
		t.Fatalf("tag on origin at %s want %s", tagSHA, mergeSHA)
	}
	if got2 := tagMergedGoal(repo, "", log); got2 != "" {
		t.Fatalf("second call: got %q want \"\"", got2)
	}

	// The next goal merges without a version bump: it is released as goal-NN, not skipped.
	os.WriteFile(filepath.Join(repo, "GOAL.md"), []byte("# Goal\n\nnext goal\n"), 0644)
	git(repo, "add", "-A")
	git(repo, "commit", "-qm", "next goal work")
	git(repo, "push", "-q", "origin", branch, branch+":main")
	mergeSHA = strings.TrimSpace(string(mustOutput(t, "git", "-C", repo, "rev-parse", "HEAD")))
	os.WriteFile(gh, []byte(strings.Replace(script, tagSHA, mergeSHA, 1)), 0755)
	if got3 := tagMergedGoal(repo, "", log); got3 != "goal-01" {
		t.Fatalf("unbumped version: got %q want goal-01", got3)
	}
	if got4 := tagMergedGoal(repo, "", log); got4 != "" {
		t.Fatalf("goal-01 again: got %q want \"\"", got4)
	}
}

func TestTagMergedGoalNumberAtLoopStart(t *testing.T) {
	root := t.TempDir()
	remote := filepath.Join(root, "remote.git")
	repo := filepath.Join(root, "repo")
	branch := "openloop/2026-01-01-r2"

	git := func(d string, args ...string) {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", d, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "core.hooksPath=/dev/null"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}

	os.MkdirAll(remote, 0755)
	os.MkdirAll(repo, 0755)
	git(remote, "init", "-q", "--bare")
	git(repo, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(repo, "README"), []byte("init\n"), 0644)
	os.MkdirAll(filepath.Join(repo, "goals", "01-old"), 0755)
	os.WriteFile(filepath.Join(repo, "goals", "01-old", "GOAL.md"), []byte("# Goal\nold\n"), 0644)
	git(repo, "add", "-A")
	git(repo, "commit", "-qm", "init")
	git(repo, "remote", "add", "origin", remote)
	git(repo, "push", "-q", "origin", "main")
	git(repo, "remote", "set-head", "origin", "main")

	git(repo, "checkout", "-qb", branch)
	os.WriteFile(filepath.Join(repo, "GOAL.md"), []byte("# Goal\n\nsecond goal\n"), 0644)
	git(repo, "add", "-A")
	git(repo, "commit", "-qm", "second goal")
	git(repo, "push", "-q", "-u", "origin", branch)
	git(repo, "push", "-q", "origin", branch+":main")
	mergeSHA := strings.TrimSpace(string(mustOutput(t, "git", "-C", repo, "rev-parse", "HEAD")))

	gh := filepath.Join(root, "gh")
	script := "#!/bin/sh\n" +
		"case \" $* \" in\n" +
		"*[\" \"]pr[\" \"]list[\" \"]*) echo '" + mergeSHA + "' ;;\n" +
		"*) echo 'unexpected gh:' \"$*\" >&2; exit 1 ;;\n" +
		"esac\n"
	if err := os.WriteFile(gh, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root+":"+os.Getenv("PATH"))
	t.Setenv("OPENLOOP_REMOTE", "origin")

	got := tagMergedGoal(repo, "", nil)
	if got != "goal-02" {
		t.Fatalf("got %q want goal-02", got)
	}
	tagSHA := strings.TrimSpace(string(mustOutput(t, "git", "-C", remote, "rev-parse", "refs/tags/goal-02")))
	if tagSHA != mergeSHA {
		t.Fatalf("tag on origin at %s want %s", tagSHA, mergeSHA)
	}
}

func mustOutput(t *testing.T, name string, args ...string) []byte {
	t.Helper()
	out, err := exec.Command(name, args...).Output()
	if err != nil {
		t.Fatalf("%s %v: %v", name, args, err)
	}
	return out
}

// qwen8080 2026-12-14: the goal start was cut off before tagging; once on the next goal's branch (version already
// bumped), the finished goal must still be released, with the version of its merge commit.
func TestTagMergedGoalAfterMovingOn(t *testing.T) {
	root := t.TempDir()
	remote, repo, old := filepath.Join(root, "remote.git"), filepath.Join(root, "repo"), "openloop/2026-01-01-cpm"
	git := func(d string, args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", d, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "core.hooksPath=/dev/null"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	os.MkdirAll(remote, 0755)
	os.MkdirAll(repo, 0755)
	git(remote, "init", "-q", "--bare")
	git(repo, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(repo, "Cargo.toml"), []byte("[workspace.package]\nversion = \"0.2.0\"\n"), 0644)
	git(repo, "add", "-A")
	git(repo, "commit", "-qm", "init")
	git(repo, "remote", "add", "origin", remote)
	git(repo, "checkout", "-qb", old)
	git(repo, "push", "-q", "origin", old, old+":main")
	mergeSHA := strings.TrimSpace(string(mustOutput(t, "git", "-C", repo, "rev-parse", "HEAD")))
	git(repo, "checkout", "-qb", "openloop/2026-01-02-z80") // the next goal, its version bumped already
	os.MkdirAll(filepath.Join(repo, "goals", "01-cpm"), 0755)
	os.WriteFile(filepath.Join(repo, "goals", "01-cpm", "GOAL.md"), []byte("# Goal\ncpm\n"), 0644)
	os.WriteFile(filepath.Join(repo, "Cargo.toml"), []byte("[workspace.package]\nversion = \"0.3.0\"\n"), 0644)
	git(repo, "add", "-A")
	git(repo, "commit", "-qm", "goal: z80")

	gh := filepath.Join(root, "gh") // only the old branch has a merged PR
	os.WriteFile(gh, []byte("#!/bin/sh\ncase \"$*\" in *"+old+"*) echo '"+mergeSHA+"' ;; *) echo null ;; esac\n"), 0755)
	t.Setenv("PATH", root+":"+os.Getenv("PATH"))
	t.Setenv("OPENLOOP_REMOTE", "origin")

	if got := tagMergedGoal(repo, "", nil); got != "" {
		t.Fatalf("the new branch has no merged PR: tagged %q", got)
	}
	git(repo, "tag", "v0.2.0", "HEAD") // a DONE gate cut off mid-run left its temporary local release tag (qwen8080 v0.4.0)
	if got := tagMergedGoal(repo, old, nil); got != "v0.2.0" {
		t.Fatalf("got %q want v0.2.0 (the merge commit's version)", got)
	}
	if at := strings.TrimSpace(string(mustOutput(t, "git", "-C", remote, "rev-parse", "refs/tags/v0.2.0"))); at != mergeSHA {
		t.Fatalf("tag at %s want %s", at, mergeSHA)
	}
}

func TestNextGoalBringsItsOwnPlan(t *testing.T) {
	repo, goalDir, _ := nextGoalFixture(t, "MERGED https://example.invalid/pr/1", true)
	for _, f := range []string{"ACCEPTANCE.md", "PLAN.md", "DIRECTION.md"} {
		os.WriteFile(filepath.Join(goalDir, f), []byte("written beforehand\n"), 0644)
	}
	if _, err := startNextGoal(repo, goalDir); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"ACCEPTANCE.md", "PLAN.md", "DIRECTION.md"} {
		if b, _ := os.ReadFile(filepath.Join(repo, f)); string(b) != "written beforehand\n" {
			t.Errorf("%s is %q", f, b)
		}
	}
	if gitDirty(repo) {
		t.Error("not committed")
	}
}
