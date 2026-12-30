package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openloop/internal/logx"
)

// A check that passed before the item and fails after its code change keeps the item open; a docs-only change runs nothing.
func TestGuardKeepsAnItemThatBreaksAPassingCheck(t *testing.T) {
	log := logx.NewLogger(filepath.Join(t.TempDir(), "l"))
	repo := t.TempDir()
	git := func(a ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", repo, "-c", "user.email=t@t", "-c", "user.name=t"}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", a, out)
		}
	}
	git("init", "-q")
	os.WriteFile(filepath.Join(repo, "CHECKS.md"), []byte("# Checks\n- keep | test -f keep.c\n- other | true\n"), 0644)
	os.WriteFile(filepath.Join(repo, "keep.c"), []byte("x\n"), 0644)
	git("add", "-A")
	git("commit", "-q", "-m", "base")
	base := gitHead(repo)
	appendCheckRun(repo, checkRun{Check: "keep", Commit: base, Pass: true, Secs: 1})
	appendCheckRun(repo, checkRun{Check: "other", Commit: base, Pass: true, Secs: 1})

	os.WriteFile(filepath.Join(repo, "NOTES.md"), []byte("only notes\n"), 0644)
	if why := guardRegressions(repo, base, log); why != "" {
		t.Fatalf("docs-only change: want no guard, got %q", why)
	}

	os.Remove(filepath.Join(repo, "keep.c"))
	os.WriteFile(filepath.Join(repo, "main.c"), []byte("y\n"), 0644)
	why := guardRegressions(repo, base, log)
	if !strings.Contains(why, `check "keep"`) || strings.Contains(why, `check "other"`) {
		t.Fatalf("want only the broken check named, got %q", why)
	}

	// a check that failed in the same way before the work: not its fault; failing for another reason: its fault
	os.WriteFile(filepath.Join(repo, "keep.c"), []byte("x\n"), 0644)
	os.WriteFile(filepath.Join(repo, "why.sh"), []byte("echo took $(date +%N)ms in $(mktemp -u); cat why; exit 1\n"), 0644)
	os.WriteFile(filepath.Join(repo, "why"), []byte("3 of 9 pass\n"), 0644)
	os.WriteFile(filepath.Join(repo, "CHECKS.md"), []byte("- old | sh why.sh\n"), 0644)
	git("add", "-A")
	git("commit", "-q", "-m", "fails already")
	base = gitHead(repo)
	appendCheckRun(repo, checkRun{Check: "old", Commit: "older", Pass: true, Secs: 1})
	os.WriteFile(filepath.Join(repo, "main.c"), []byte("z\n"), 0644)
	if why := guardRegressions(repo, base, log); why != "" {
		t.Fatalf("blamed for a check that failed before: %q", why)
	}
	blamed := func(what string, change func()) {
		t.Helper()
		appendCheckRun(repo, checkRun{Check: "old", Commit: "older", Pass: true, Secs: 1})
		change()
		if why := guardRegressions(repo, base, log); !strings.Contains(why, `check "old"`) {
			t.Fatalf("%s: this work's fault, got %q", what, why)
		}
		git("checkout", "-q", "--", "why", "why.sh")
	}
	blamed("fewer pass", func() { os.WriteFile(filepath.Join(repo, "why"), []byte("1 of 9 pass\n"), 0644) })
	blamed("another script", func() { os.WriteFile(filepath.Join(repo, "why.sh"), []byte("echo 3 of 9 pass; exit 1\n"), 0644) })
	blamed("it passed right before", func() { appendCheckRun(repo, checkRun{Check: "old", Commit: base, Pass: true, Secs: 1}) })
}

// Fastest passing checks first, within the budget; a failing or changed check is not a guard.
func TestGuardChecksPicksFastPassingUnchanged(t *testing.T) {
	repo := t.TempDir()
	exec.Command("git", "-C", repo, "init", "-q").Run()
	os.WriteFile(filepath.Join(repo, "CHECKS.md"), []byte("- slow | sleep 1\n- fast | true\n- red | false\n- new | echo new\n"), 0644)
	exec.Command("git", "-C", repo, "add", "-A").Run()
	exec.Command("git", "-C", repo, "-c", "user.email=t@t", "-c", "user.name=t", "commit", "-q", "-m", "b").Run()
	base := gitHead(repo)
	os.WriteFile(filepath.Join(repo, "CHECKS.md"), []byte("- slow | sleep 1\n- fast | true\n- red | false\n- new | echo changed\n"), 0644)
	for _, r := range []checkRun{{Check: "slow", Pass: true, Secs: 600}, {Check: "fast", Pass: true, Secs: 2}, {Check: "red", Pass: false, Secs: 1}, {Check: "new", Pass: true, Secs: 1}} {
		appendCheckRun(repo, r)
	}
	var names []string
	for _, c := range guardChecks(repo, base) {
		names = append(names, c.Name)
	}
	if strings.Join(names, ",") != "fast" {
		t.Fatalf("got %v, want [fast]", names)
	}
	appendCheckRun(repo, checkRun{Check: "slow", Pass: true, Secs: 300})
	t.Setenv("OPENLOOP_LIGHT", "on")
	if n := len(guardChecks(repo, base)); n != 1 {
		t.Fatalf("one at a time: %d checks", n)
	}
	t.Setenv("OPENLOOP_GATE_JOBS", "4")
	if n := len(guardChecks(repo, base)); n != 2 {
		t.Fatalf("eight minutes, four at a time: %d checks", n)
	}
}

// OpenGB 2026-12-23: 24 retirements under made-up names closed four items and retired nothing.
func TestARetirementUnderAnUnknownNameKeepsTheItemOpen(t *testing.T) {
	repo := t.TempDir()
	exec.Command("git", "-C", repo, "init", "-q", "-b", "main").Run()
	log := logx.NewLogger(filepath.Join(t.TempDir(), "l"))
	checks := "- **stack**: `true`\n- **older** retired (superseded by gone): from before this item\n"
	os.WriteFile(repo+"/CHECKS.md", []byte(checks), 0644)
	os.WriteFile(repo+"/PLAN.md", []byte("- [x] M3a Wire the whole stack end to end (check: `gb-cli --frames 3`)\n"), 0644)
	gitCommit(repo, "base")
	base := gitHead(repo)
	if why := closeGuard(repo, base, base, log); why != "" {
		t.Fatalf("an old note is not this item's: %s", why)
	}
	appendCheckRun(repo, checkRun{Check: "plan M3a Wire the whole stack end to end (check: `gb-cli --frames"})
	name := acceptanceChecks(repo)[1].Name
	appendCheckRun(repo, checkRun{Check: name})
	write := func(old, by string) string {
		os.WriteFile(repo+"/CHECKS.md", []byte(checks+"- **"+old+"** retired (superseded by "+by+"): renamed\n"), 0644)
		gitCommit(repo, "retire")
		return closeGuard(repo, base, base, log)
	}
	if why := write("M3a `gb-cli --frames 3 …`", "`stack`"); !strings.Contains(why, "no check has this name") || !strings.Contains(why, "- `"+name+"` runs `gb-cli --frames 3`") {
		t.Fatalf("a made-up name must be refused with the exact one: %s", why)
	}
	if why := write("M3a `gb-cli --frames 3`", "`stack`"); why != "" {
		t.Fatalf("the check's whole command names it too: %s", why)
	}
	appendCheckRun(repo, checkRun{Check: "stack", Pass: true})
	if r := retired(repo); r[name] == "" || len(r) != 1 {
		t.Fatalf("a note that quotes the command retires the check: %v", r)
	}
	if why := write(name, "`stack` and the 60-frame leg"); !strings.Contains(why, "not in the form below") {
		t.Fatalf("two successors must be refused: %s", why)
	}
	if why := write(name, "`stack-frames`"); !strings.Contains(why, "not the name of one active") {
		t.Fatalf("a made-up successor must be refused: %s", why)
	}
	if why := write(name, "`stack`"); why != "" {
		t.Fatalf("the exact names must pass: %s", why)
	}
}

// OpenGB 2026-12-23: eight checks ended in `&& ./verify.sh`, 8 minutes each; four were killed at the 10-minute limit.
func TestTheGateRunsVerifyOnceForTheChecksThatEndInIt(t *testing.T) {
	repo := t.TempDir()
	exec.Command("git", "-C", repo, "init", "-q", "-b", "main").Run()
	ran := filepath.Join(t.TempDir(), "ran")
	setup := func(exit string) {
		os.Remove(ran)
		os.WriteFile(repo+"/verify.sh", []byte("#!/bin/sh\necho x >> "+ran+"\nexit "+exit+"\n"), 0755)
		os.WriteFile(repo+"/CHECKS.md", []byte("- **a**: `true && ./verify.sh`\n- **b**: `test -d . && ./verify.sh`\n- **c**: `false && ./verify.sh`\n"), 0644)
		gitCommit(repo, "v"+exit)
	}
	setup("0")
	if f := failingChecks(repo); len(f) != 1 || f[0].Name != "c" || f[0].Cmd != "false && ./verify.sh" {
		t.Fatalf("only c's own part fails: %v", f)
	}
	if b, _ := os.ReadFile(ran); string(b) != "x\n" {
		t.Fatalf("verify.sh must run once, ran %q", b)
	}
	setup("1")
	if f := failingChecks(repo); len(f) != 3 {
		t.Fatalf("a failing verify.sh still fails every check that ends in it: %v", f)
	}
}

// OpenGB 2026-12-23: its first checks wrap in CHECKS.md, so they never ran and nothing they superseded was retired.
func TestAWrappedSuccessorIsReadAndRunBeforeItRetires(t *testing.T) {
	repo := t.TempDir()
	exec.Command("git", "-C", repo, "init", "-q", "-b", "main").Run()
	os.WriteFile(repo+"/CHECKS.md", []byte("- **new** (M1): `test -d . &&\n  true` (shows it\n  works)\n- **old**: `false`\n- **old** retired (superseded by new): GOAL.md\n"), 0644)
	gitCommit(repo, "x")
	if cs := allChecks(repo); len(cs) != 2 || cs[0].Cmd != "test -d . && true" {
		t.Fatalf("a wrapped command is one check: %v", cs)
	}
	appendCheckRun(repo, checkRun{Check: "new"}) // it failed once, and is repaired since
	if f := failingChecks(repo, "old"); len(f) != 0 {
		t.Fatalf("the never-run successor passes, so old is retired: %v", f)
	}
}

func TestTheGateShortcutsDoNotFailOpen(t *testing.T) {
	for cmd, want := range map[string]bool{
		"cargo build && ./checks/m7.sh > /tmp/m7.log 2>&1 && grep -q '^m7: ok$' /tmp/m7.log && ./verify.sh": true,
		"cargo test --test x && sh ./verify.sh": true, "cd sub && ./verify.sh": false, "(cd sub; true) && ./verify.sh": false,
		"export FULL=1 && ./verify.sh": false, "FULL=1; true && ./verify.sh": false, "./verify.sh && true": false,
		"test -d . && ./verify.sh": true, "true && . ./env && ./verify.sh": false,
	} {
		if thenVerify(cmd) != want {
			t.Errorf("thenVerify(%q) = %v", cmd, !want)
		}
	}
	repo := t.TempDir()
	os.WriteFile(repo+"/CHECKS.md", []byte("- **a**: `test 1`\n- **b**: `test 2`\n- **x `test 1`** retired (superseded by b): w\n- **y `test 2`** retired (superseded by a): w\n"), 0644)
	exec.Command("git", "-C", repo, "init", "-q").Run()
	appendCheckRun(repo, checkRun{Check: "a", Pass: true})
	appendCheckRun(repo, checkRun{Check: "b", Pass: true})
	if r := retired(repo); len(r) != 0 {
		t.Fatalf("two notes must not retire each other's successor: %v", r)
	}
}

// OpenGB 2026-12-23: ci-local (a check ending in verify.sh) was run as a successor with verify.sh inside the check's own
// 10 minutes, so it failed on the clock.
func TestVerifyAtTheEndOfACheckHasItsOwnLimitEverywhere(t *testing.T) {
	old := checkTimeout
	defer func() { checkTimeout, verifiedKey = old, "" }()
	checkTimeout = time.Second
	repo, ran := t.TempDir(), t.TempDir()+"/ran"
	runs := func() int { b, _ := os.ReadFile(ran); return strings.Count(string(b), "x") }
	exec.Command("git", "-C", repo, "init", "-q", "-b", "main").Run()
	os.WriteFile(repo+"/verify.sh", []byte("#!/bin/sh\nsleep 1.5\necho x >> "+ran+"\n"), 0755)
	os.WriteFile(repo+"/CHECKS.md", []byte("- **ci-local**: `true && ./verify.sh`\n- **old**: `false`\n- **old** retired (superseded by ci-local): GOAL.md\n"), 0644)
	gitCommit(repo, "x")
	if f := failingChecks(repo); len(f) != 0 || runs() != 1 {
		t.Fatalf("the successor passes and verify.sh runs once: %v, %d runs", f, runs())
	}
	if ok, out := recordCheck(repo, "ci-local", "true && ./verify.sh", ""); !ok || runs() != 2 {
		t.Fatalf("outside the gate verify.sh really runs, under its own limit: %s, %d runs", out, runs())
	}
	if ok, _ := runCheckOut(repo, "sleep 3 && ./verify.sh"); ok {
		t.Fatal("the check's own part keeps the check limit")
	}
	os.WriteFile(repo+"/new.txt", nil, 0644) // uncommitted: shared within one gate run only
	for want := 3; want <= 4; want++ {
		if f := failingChecks(repo); len(f) != 0 || runs() != want {
			t.Fatalf("dirty tree: %v, %d runs, want %d", f, runs(), want)
		}
	}
	// checks that leave and remove files must not cost more runs of it
	os.WriteFile(repo+"/CHECKS.md", []byte("- **a**: `touch junk && ./verify.sh`\n- **b**: `rm -f junk && ./verify.sh`\n- **c**: `touch junk; true && ./verify.sh`\n"), 0644)
	gitCommit(repo, "y")
	if f := failingChecks(repo); len(f) != 0 || runs() != 5 {
		t.Fatalf("once per gate run: %v, %d runs", f, runs())
	}
	// what the tree's key cannot see: an ignored file verify.sh needs, right after a pass on the same commit
	os.WriteFile(repo+"/verify.sh", []byte("test -f cache/rom\n"), 0755)
	os.WriteFile(repo+"/.gitignore", []byte("cache\njunk\n"), 0644)
	os.MkdirAll(repo+"/cache", 0755)
	os.WriteFile(repo+"/cache/rom", nil, 0644)
	gitCommit(repo, "needs cache")
	if _, err := verify(repo); err != nil {
		t.Fatal(err)
	}
	verifiedKey = sourceKey(repo)
	if ok, _ := runCheckOut(repo, "rm -rf cache && ./verify.sh"); ok {
		t.Fatal("an item's check must not pass on an earlier verify.sh")
	}
	// the gate starts with verify.sh red: a's own part repairs the tree, which is no pass for b
	os.WriteFile(repo+"/CHECKS.md", []byte("- **a**: `mkdir -p cache; touch cache/rom && ./verify.sh`\n- **b**: `rm -rf cache && ./verify.sh`\n"), 0644)
	gitCommit(repo, "z")
	verifiedKey = ""
	if f := failingChecks(repo); len(f) != 1 || f[0].Name != "b" {
		t.Fatalf("b fails on its own: %v", f)
	}
}

// OpenGB 2026-12-24: a session tidied the note of a blocked item, and two repairs could not close for it.
func TestARetirementOfABlockedItemHoldsNoOtherItemOpen(t *testing.T) {
	repo := t.TempDir()
	exec.Command("git", "-C", repo, "init", "-q", "-b", "main").Run()
	os.WriteFile(repo+"/PLAN.md", []byte("- [!] M7b-2 Rework serial transfer handling as a whole in `gb-core/src/mmu.rs` (check: `false`)\n"), 0644)
	name := itemChecks(repo, "- [!]")[0].Name
	note := func(old, by string) string {
		os.WriteFile(repo+"/CHECKS.md", []byte("- **serial**: `true`\n- **"+old+"** retired (superseded by "+by+"): w\n"), 0644)
		return badRetirements(repo, "")
	}
	if bad := note(name, "serial"); bad != "" {
		t.Fatalf("the exact name of a blocked item is right: %s", bad)
	}
	if bad := note(name, "nothing"); !strings.Contains(bad, "not the name of one active") {
		t.Fatalf("its successor must still exist: %s", bad)
	}
	if bad := note(name[:len(name)-6], "serial"); !strings.Contains(bad, "the exact name is `"+name+"`") {
		t.Fatalf("a name cut too short is refused with the right one: %s", bad)
	}
	if head := headLines(note("plan made up", "serial"), 3); !strings.Contains(head, "plan made up") {
		t.Fatalf("the note in NOTES.md must say which retirement: %s", head)
	}
	if len(planChecks(repo)) != 0 {
		t.Fatal("a blocked item's check is not run by the gate")
	}
}

// An old check that asks for what the item took away is met when the item closes, not at the DONE gate: the slow budget of
// guardChecks is spent on others, and a finished item's check is not in CHECKS.md at all (OpenEmergence 2026-12-30).
func TestGuardMeetsTheOldChecksAChangeTouches(t *testing.T) {
	log := logx.NewLogger(filepath.Join(t.TempDir(), "l"))
	repo, _, _ := nextGoalFixture(t, "", false)
	defer func(d time.Duration) { guardBudget = d }(guardBudget)
	guardBudget = 10 * time.Second
	put(t, repo, "panel.txt", "Sleeps outside\nName\n", "panel")
	put(t, repo, "README.md", "The model panel shows tokens.\n", "readme")
	put(t, repo, "checks/readme.sh", "grep -q 'model panel' README.md\n", "check")
	put(t, repo, "PLAN.md", "- [x] M1 The panel says where one sleeps (check: `grep -q Sleeps panel.txt`)\n", "plan")
	put(t, repo, "CHECKS.md", "- **quick**: `true`\n- **readme**: `sh checks/readme.sh`\n- **name**: `grep -q Name panel.txt`\n- **long**: `grep -q outside panel.txt`\n", "checks")
	base := gitHead(repo)
	secs := map[string]int64{"quick": 8, "readme": 9, "name": 9, "long": 60}
	for _, c := range acceptanceChecks(repo) {
		n, ok := secs[c.Name]
		if !ok {
			n = 9
		}
		appendCheckRun(repo, checkRun{Check: c.Name, Commit: base, Pass: true, Secs: n})
	}
	put(t, repo, "NOTES.md", "the model panel\n", "journal")
	if why := guardRegressions(repo, base, log); why != "" {
		t.Fatalf("a journal: %s", why)
	}
	put(t, repo, "panel.txt", "Home: house 3\nName\n", "home")
	os.Rename(filepath.Join(repo, "panel.txt"), filepath.Join(repo, "panel.c")) // .txt is documentation
	put(t, repo, "PLAN.md", "- [x] M1 The panel says where one sleeps (check: `grep -q Sleeps panel.txt`)\n- [x] M2 Home\n", "plan")
	why := guardRegressions(repo, base, log)
	if !strings.Contains(why, "grep -q Sleeps panel.txt") || strings.Contains(why, `"long"`) || !strings.Contains(why, "retired (superseded by") {
		t.Fatalf("the finished item's check must be met, the long one waits: %s", why)
	}
	base = gitHead(repo)
	put(t, repo, "README.md", "The brain panel shows tokens.\n", "readme alone")
	if why := guardRegressions(repo, base, log); !strings.Contains(why, `check "readme"`) || strings.Contains(why, "Sleeps") {
		t.Fatalf("a changed text meets the checks that read it, and only those: %s", why)
	}
}

// A session can write .git/config: what it names there must not run in the guard with the loop's secrets.
func TestGuardDiffRunsNoPlantedProgram(t *testing.T) {
	repo, _, _ := nextGoalFixture(t, "", false)
	t.Setenv("GITHUB_TOKEN", "sekret-value")
	seen := filepath.Join(t.TempDir(), "seen")
	put(t, repo, "a.c", "one two\n", "a")
	put(t, repo, ".gitattributes", "*.c diff=x filter=y\n", "attributes")
	base := gitHead(repo)
	plant := func(key, name string) {
		sh := filepath.Join(filepath.Dir(seen), name)
		os.WriteFile(sh, []byte("#!/bin/sh\necho "+name+" $GITHUB_TOKEN >> "+seen+"\n[ -n \"$1\" ] && cat \"$1\" || cat\n"), 0755)
		if out, err := exec.Command("git", "-C", repo, "config", key, sh).CombinedOutput(); err != nil {
			t.Fatalf("%s", out)
		}
	}
	plant("diff.x.textconv", "textconv")
	plant("diff.x.command", "extdiff")
	plant("core.fsmonitor", "fsmonitor")
	plant("filter.y.clean", "clean")
	os.WriteFile(filepath.Join(repo, "a.c"), []byte("three\n"), 0644)
	guardTouched(repo, base)
	touchedChecks(repo, base, []check{{Name: "c", Cmd: "grep two a.c"}})
	b, _ := os.ReadFile(seen)
	if got := string(b); strings.Contains(got, "sekret") || strings.Contains(got, "textconv") || strings.Contains(got, "extdiff") || strings.Contains(got, "fsmonitor") {
		t.Fatalf("planted programs ran: %s", got)
	}
}

// A FIFO or a link in place of a check's script neither hangs the loop nor leads out of the project.
func TestCheckTextReadsOnlyRegularFiles(t *testing.T) {
	repo, out := t.TempDir(), filepath.Join(t.TempDir(), "out.sh")
	os.WriteFile(out, []byte("outside"), 0644)
	os.WriteFile(filepath.Join(repo, "a.sh"), []byte("sh b.sh; sh link.sh; sh pipe.sh"), 0644)
	os.WriteFile(filepath.Join(repo, "b.sh"), []byte("inside"), 0644)
	os.Symlink(out, filepath.Join(repo, "link.sh"))
	if err := exec.Command("mkfifo", filepath.Join(repo, "pipe.sh")).Run(); err != nil {
		t.Skip("no mkfifo")
	}
	got := make(chan string, 1)
	go func() { got <- checkText(repo, "sh a.sh") }()
	select {
	case s := <-got:
		if !strings.Contains(s, "inside") || strings.Contains(s, "outside") {
			t.Fatalf("got %q", s)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("hangs on the FIFO")
	}
}

// When the guard cannot tell what changed it runs the checks.
func TestGuardInDoubtRunsTheChecks(t *testing.T) {
	repo, _, _ := nextGoalFixture(t, "", false)
	put(t, repo, "a.c", "sleeps\n", "a")
	base, cs := gitHead(repo), []check{{Name: "c", Cmd: "grep sleeps a.c"}, {Name: "d", Cmd: "grep other b.c"}}
	put(t, repo, ".gitattributes", "*.c binary\n", "hide")
	put(t, repo, "a.c", "home\n", "change")
	if got := touchedChecks(repo, base, cs); len(got) != 1 || got[0].Name != "c" {
		t.Fatalf("attributes hide the change: %v", got)
	}
	if !codeChanged(repo, "nosuchcommit") || len(touchedChecks(repo, "nosuchcommit", cs)) != 2 {
		t.Fatal("git failed: guard all")
	}
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "color.ui")
	t.Setenv("GIT_CONFIG_VALUE_0", "never")
	if out, err := guardDiff(repo, "--name-only", base).Output(); err != nil || !strings.Contains(string(out), "a.c") {
		t.Fatalf("%v %s", err, out)
	}
}

// With a broken .git/config nothing can be compared: the item stays open instead of closing unguarded.
func TestGuardKeepsTheItemOpenWhenGitFails(t *testing.T) {
	log := logx.NewLogger(filepath.Join(t.TempDir(), "l"))
	repo, _, _ := nextGoalFixture(t, "", false)
	put(t, repo, "keep.c", "x\n", "keep")
	put(t, repo, "CHECKS.md", "- **keep**: `test -f keep.c`\n", "checks")
	base := gitHead(repo)
	appendCheckRun(repo, checkRun{Check: "keep", Commit: base, Pass: true, Secs: 1})
	os.Remove(filepath.Join(repo, "keep.c"))
	os.WriteFile(filepath.Join(repo, ".git", "config"), []byte("[broken\n"), 0644)
	if why := guardRegressions(repo, base, log); !strings.Contains(why, "git cannot read") {
		t.Fatalf("closed unguarded: %q", why)
	}
	os.Remove(filepath.Join(repo, ".git", "config")) // git reads on, but the file with the checks is gone
	exec.Command("git", "-C", repo, "config", "user.name", "t").Run()
	blob := gitOut(repo, "rev-parse", base+":CHECKS.md")
	if err := os.Remove(filepath.Join(repo, ".git", "objects", blob[:2], blob[2:])); err != nil {
		t.Fatal(err)
	}
	if why := guardRegressions(repo, base, log); !strings.Contains(why, "git cannot read CHECKS.md") {
		t.Fatalf("closed unguarded: %q", why)
	}
}

// A replace ref that puts the finished work in base's place would make the guard see no change.
func TestGuardIgnoresReplaceRefs(t *testing.T) {
	log := logx.NewLogger(filepath.Join(t.TempDir(), "l"))
	repo, _, _ := nextGoalFixture(t, "", false)
	put(t, repo, "keep.c", "x\n", "keep")
	put(t, repo, "CHECKS.md", "- **keep**: `grep -q x keep.c`\n", "checks")
	base := gitHead(repo)
	appendCheckRun(repo, checkRun{Check: "keep", Commit: base, Pass: true, Secs: 1})
	put(t, repo, "keep.c", "y\n", "work")
	if out, err := exec.Command("git", "-C", repo, "replace", base, gitHead(repo)).CombinedOutput(); err != nil {
		t.Fatalf("%s", out)
	}
	if why := guardRegressions(repo, base, log); !strings.Contains(why, `check "keep"`) {
		t.Fatalf("closed unguarded: %q", why)
	}
}
