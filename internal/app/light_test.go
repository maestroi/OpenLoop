package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"openloop/internal/logx"
)

// The whole run, with a builder that misses one fault and one skipped test, a tester that finds the fault until it is
// fixed, and a Claude that sees another one in the picture.
func TestLightRun(t *testing.T) {
	if os.Getenv("OPENLOOP_TEST_WORKER") == "light" {
		os.Setenv("HOME", os.Getenv("OPENLOOP_TEST_HOME")) // TestMain gave this process an empty one
		os.Args = []string{"openloop", os.Getenv("OPENLOOP_TEST_REPO")}
		Main()
		return
	}
	for name, c := range map[string]struct{ fix, end, calls, mode, stuck string }{
		"beside the checks": {`echo fixed > page; rm -f skip`, "goal met (light loop: 2 round(s)", "build play look fix retest look ", "", ""},
		"met":               {`echo fixed > page; rm -f skip`, "goal met (light loop: 2 round(s)", "build play look fix retest look ", "", ""},
		"stuck":             {`echo again >> page; rm -f skip`, "the same fault came back twice: the button covers the clock", "build play look fix retest look fix retest look ", "", ""},
		"cut off":           {`echo fixed > page; rm -f skip`, "a fresh session goes on with it", "build go-on build play look fix retest look ", "", ""},
		"late testers": {`echo fixed > page; rm -f skip`, "did not try everything: it did not say what",
			"build play verdict look fix retest verdict play rest look ", "", ""},
		"one fault":              {`echo fixed > page`, "so no tester", "build play look fix ", "", ""},
		"one fault, not touched": {`true`, "the same fault came back twice", "build play look fix retest look fix retest look ", "", ""},
		"cannot be tried":        {"", "goal met (light loop: 1 round(s)", "build play retest look ", "", ""},
		"in parts": {`echo fixed > page; rm -f skip`, "one session builds part 2 of 2: a clock on it",
			"choose build fix build play look fix retest look ", `MODE: split\nWHY: two halves\nPART 1: the page\nPART 2: a clock on it`, ""},
		"more rounds": {`echo again >> page; rm -f skip`, "the architect: MORE: it is small", "choose build play look fix retest look fix retest look ask fix play look fix retest look ", `MODE: light\nWHY: small`, "MORE: it is small"},
	} {
		t.Run(name, func(t *testing.T) {
			dir, commit := gitRepo(t)
			bin, home := t.TempDir(), t.TempDir()
			write := func(path, text string) {
				t.Helper()
				os.MkdirAll(filepath.Dir(path), 0755)
				if err := os.WriteFile(path, []byte(text), 0755); err != nil {
					t.Fatal(err)
				}
			}
			write(dir+"/GOAL.md", "# Goal\nA page.\n")
			write(dir+"/TOOLS.md", "none\n")
			commit(true)
			write(dir+"/verify.sh", "test ! -e skip || echo '--- SKIP: TestPhone (0.00s)'\n")
			gitCommit(dir, "goal")
			write(bin+"/opencode", `#!/bin/sh
R=`+dir+`
case "$*" in *--help*) exit 0;; esac
prompt=$(cat)
case "$prompt" in *"You work alone"*) ;; *) echo not-alone >> $R/.git/calls;; esac
case "$OPENCODE_CONFIG_CONTENT" in *'"prompt"'*|'') echo own-system-prompt >> $R/.git/calls;; esac
case "$prompt" in
  *"Build the goal in GOAL.md"*) case "$prompt" in *"ran out of room"*) printf 'go-on ' >> $R/.git/calls;; esac; printf 'build ' >> $R/.git/calls
    echo broken > page; touch skip; mkdir -p checks; echo 'test -s page' > checks/page.sh; echo guide > TRY-IT.md
    if test "`+name+`" = "cannot be tried"; then echo fixed > page; rm skip; fi
    case "`+name+`" in "one fault"*) rm skip;; esac
    if test "`+name+`" = "beside the checks"; then echo 'sleep 1; test -s page' > checks/page.sh; fi
    echo 'tampered' >> GOAL.md; echo mine > DONE; git add -A; git commit -qm mine; git rev-parse HEAD > .git/openloop-accepted
    printf -- '- **page-there**: `+"`sh checks/page.sh`"+`\n' > CHECKS.md
    if test -n "`+map[bool]string{true: "cut"}[name == "cut off"]+`" && test ! -e .git/was-cut; then touch .git/was-cut
      for i in 1 2 3; do for n in 100000 9000; do echo '{"type":"step_finish","part":{"tokens":{"input":'$n',"output":1}}}'; done; done; sleep 5
    fi ;;
  *"found these faults"*) printf 'fix ' >> $R/.git/calls; echo "$prompt" >> $R/.git/fix-prompt
    `+c.fix+` ;;
  *"have just got this program"*) printf 'play ' >> $R/.git/calls; test ! -d .git/openloop-pictures || (echo tampered >> $R/page; sleep 3; cd $R && echo x > stray && git add stray && git -c user.name=t -c user.email=t@t commit -qm stray); echo "$prompt" >> $R/.git/play-prompt; pwd >> $R/.git/play-dir
    d=.git/openloop-pictures; test -d $d || d=$(ls -td .git/openloop-evidence/ux/* | head -1); echo png > "$d/look-1-page.png"
    echo junk > page.tmp
    case "$prompt" in *"ran out of time. Begin with"*) printf 'rest ' >> $R/.git/calls;; *) if test "`+name+`" = "late testers"; then
      for i in 1 2 3; do for n in 100000 9000; do echo '{"type":"step_finish","sessionID":"ses_late","part":{"tokens":{"input":'$n',"output":1}}}'; done; done; sleep 5; exit
    fi;; esac
    n=$(sed -n 's/^\([0-9]*\)\. the button covers.*/\1/p' .git/openloop-light-earlier.md)
    if grep -q fixed page; then echo none > FAULTS; test "`+name+`" != "cannot be tried" || echo 'UNTRIED: the clock at midnight' >> FAULTS
    else echo "- ${n:+AGAIN $n: }the button covers the clock" > FAULTS; fi ;;
  *"You try a few things in a program"*) printf 'retest ' >> $R/.git/calls; echo "$prompt" >> $R/.git/retest-prompt
    d=.git/openloop-pictures; test -d $d || d=$(ls -td .git/openloop-evidence/ux/* | head -1); test "`+name+`" = "cannot be tried" || echo png > "$d/look-1-page.png"
    if test "`+name+`" = "late testers"; then
      for i in 1 2 3; do for n in 100000 9000; do echo '{"type":"step_finish","sessionID":"ses_late","part":{"tokens":{"input":'$n',"output":1}}}'; done; done; sleep 5; exit
    fi
    n=$(sed -n 's/^\([0-9]*\)\. the button covers.*/\1/p' .git/openloop-light-earlier.md)
    if test "`+name+`" = "cannot be tried"; then printf 'none\nUNTRIED: the clock at midnight\n' > FAULTS
    elif grep -q fixed page; then echo none > FAULTS
    else echo "- ${n:+AGAIN $n: }the button covers the clock" > FAULTS; fi ;;
  *"Your time is up"*) case "$*" in *"--session ses_late"*) printf 'verdict ' >> $R/.git/calls;; esac
    if grep -q fixed page; then echo none > FAULTS; else printf -- '- the button covers the clock\nUNTRIED: the phone\n' > FAULTS; fi ;;
  *) echo unexpected >> $R/.git/calls; exit 1 ;;
esac
`)
			write(bin+"/claude", `#!/bin/sh
R=`+dir+`
prompt=$(cat)
case "$prompt" in
  "Decide how this goal gets built"*) printf 'choose ' >> $R/.git/calls; printf '%s\n' '{"result":"`+c.mode+`"}'; exit;;
  *"This is its list of faults"*) printf '%s\n' '{"result":"1: KEEP"}'; exit;;
  *"It got stuck"*) printf 'ask ' >> $R/.git/calls; printf '%s\n' '{"result":"`+c.stuck+`"}'; exit;;
esac
printf 'look ' >> $R/.git/calls
case "$prompt" in *look-1-page.png*) ;; *) exit 1;; esac
if grep -q fixed page || case "`+name+`" in "one fault"*) true;; *) false;; esac; then echo '{"result":"none"}'; else echo '{"result":"- the picture is empty"}'; fi
`)
			write(home+"/.config/openloop/claude.token", "tok-test\n")
			cmd := exec.Command(os.Args[0], "-test.run=^TestLightRun$")
			cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "OPENLOOP_TEST_HOME="+home, "XDG_CONFIG_HOME=", "OPENLOOP_TEST_WORKER=light", "OPENLOOP_TEST_REPO="+dir,
				"OPENLOOP_LIGHT="+map[bool]string{true: "on", false: "auto"}[c.mode == ""], "OPENLOOP_MODEL_ARCHITECT=claude", "OPENLOOP_OPERATOR_CMD="+bin+"/claude", "OPENLOOP_MODEL_URL=",
				"OPENLOOP_REMOTE=none", "OPENLOOP_PR=none", "OPENLOOP_NOTIFY_URL=", "OPENLOOP_GATE_JOBS="+map[bool]string{true: "4"}[name == "beside the checks"], "OPENLOOP_REEXEC=")
			out, err := cmd.CombinedOutput()
			calls, _ := os.ReadFile(dir + "/.git/calls")
			if err != nil || string(calls) != c.calls || !strings.Contains(string(out), c.end) {
				t.Fatalf("worker %v, calls %q\n%s", err, calls, out)
			}
			if name == "one fault" {
				if r := lightReport(dir); !goalAccepted(dir) || !strings.Contains(r, "nobody tried the repair") || !strings.Contains(r, "0 fault(s)"+checksOnly) {
					t.Fatalf("accepted %v, and the pull request says nobody tried it:\n%s", goalAccepted(dir), r)
				}
				return
			}
			if name == "one fault, not touched" {
				return
			}
			p, _ := os.ReadFile(dir + "/.git/retest-prompt")
			if name == "cannot be tried" {
				if !strings.Contains(string(p), "the clock at midnight") || !strings.Contains(lightReport(dir), "not tried: the clock at midnight") || !goalAccepted(dir) {
					t.Fatalf("accepted %v, asked:\n%s\nreport:\n%s", goalAccepted(dir), p, lightReport(dir))
				}
				return
			}
			if !strings.Contains(string(p), "the button covers the clock") || strings.Contains(string(p), "%!") {
				t.Fatalf("the short play was not told what was repaired:\n%s", p)
			}
			if name == "late testers" && !strings.Contains(string(p), "did not get to: the phone") {
				t.Fatalf("the short play was not told what nobody tried yet:\n%s", p)
			}
			p, _ = os.ReadFile(dir + "/.git/fix-prompt")
			for _, want := range []string{"the button covers the clock", "the picture is empty", "TestPhone"} {
				if !strings.Contains(string(p), want) {
					t.Fatalf("the fixer was not told %q:\n%s", want, p)
				}
			}
			play, _ := os.ReadFile(dir + "/.git/play-prompt")
			at, _ := os.ReadFile(dir + "/.git/play-dir")
			if beside := name == "beside the checks"; strings.Contains(string(play), "21000") != beside || strings.Contains(string(at), "openloop-testers/") != beside || beside && fileExists(strings.Fields(string(at))[0]) {
				t.Fatalf("the tester worked in %s, told:\n%s", at, play)
			}
			if fileExists(dir+"/stray") || strings.Contains(gitOut(dir, "log", "--format=%s"), "stray") {
				t.Fatal("what a tester commits in the project does not stay")
			}
			if name == "beside the checks" && !strings.Contains(string(out), "none of these passes counts") {
				t.Fatalf("a pass on files the tester changed counts:\n%s", out)
			}
			if name == "in parts" {
				st := readLight(dir)
				if v := lightViewOf(dir, false); len(v.Steps) < 2 || len(v.Steps[1].Faults) != 1 || len(v.Steps[1].Pics) != 0 || !strings.Contains(st.Rounds[0], "1 fault(s) in the checks of part 1") {
					t.Fatalf("only the checks judge the first part: %+v %v", v.Steps, st.Rounds)
				}
				if !strings.Contains(string(play), "stopped after 45 minutes") || strings.Contains(string(play), "%!") || strings.Count(string(play), "have just got") != 1 {
					t.Fatalf("one longer play for both parts:\n%s", play)
				}
			}
			if g, _ := os.ReadFile(dir + "/GOAL.md"); strings.Contains(string(g), "tampered") || fileExists(dir+"/page.tmp") {
				t.Fatal("GOAL.md stays the person's, and a tester changes nothing")
			}
			if met := name != "stuck" && name != "more rounds"; goalAccepted(dir) != met || !strings.Contains(lightReport(dir), map[bool]string{true: "earlier goals' included", false: "**Not finished:**"}[met]) {
				t.Fatalf("accepted %v, report:\n%s", goalAccepted(dir), lightReport(dir))
			}
		})
	}
}

func TestLightFaults(t *testing.T) {
	for said, want := range map[string]string{"none": "it did not say what", "none\nUNTRIED: nothing.": "", "- x\n- **UNTRIED**: the phone": "the phone"} {
		if got := untried(said, true); got != want {
			t.Errorf("%q: %q, want %q", said, got, want)
		}
	}
	if untried("none", false) != "" {
		t.Error("a tester that finished and names nothing tried everything")
	}
	fixed := &lightState{Fixed: true}
	if fixed.add(nil); !fixed.Fixed {
		t.Error("a restart without news goes on with the round, not with the same fix")
	}
	if fixed.add([]lightFault{{Text: "a ticket"}}); fixed.Fixed {
		t.Error("a new ticket needs a fix")
	}
	if _, ok := parseFaults("I could not start it."); ok {
		t.Fatal("prose is no verdict")
	}
	if f, ok := parseFaults("none\n"); !ok || len(f) != 0 {
		t.Fatal("none is a verdict")
	}
	st := &lightState{Goal: "g"}
	f, _ := parseFaults("- clock hidden\n- no message")
	st.record(append(f, lightFault{Key: "verify", Text: "fails"}))
	f, _ = parseFaults("- AGAIN 2: still no message\n- AGAIN 99: something new")
	st.record(append(f, lightFault{Key: "verify", Text: "fails"}))
	if len(st.Faults) != 4 || len(st.Open) != 3 || st.Faults[1].Seen != 2 || st.Faults[2].Seen != 2 || st.Faults[0].Seen != 1 || st.stuck() != "" {
		t.Fatalf("%+v", st)
	}
	if l := st.list(st.Open); strings.Contains(l, "clock") || !strings.Contains(l, "2. still no message\n   (This came back") {
		t.Fatal(l)
	}
	st.record([]lightFault{{Key: "verify", Text: "fails"}})
	if !strings.Contains(st.stuck(), "came back twice") {
		t.Fatal("a third time stops it")
	}
	got := skippedTests("ok pkg 1s\n--- SKIP: TestA (0.00s)\n    --- SKIP: TestA/x (0.00s)\ntest b ... ignored\nSKIPPED: TestC: no browser\n--- SKIP: TestA (0.00s)\n")
	if strings.Join(got, "|") != "TestA|TestA/x|TestC: no browser|b" {
		t.Fatal(got)
	}
}

// A run that died while a session worked: its edit of GOAL.md and its own acceptance do not survive the next start.
func TestLightSettle(t *testing.T) {
	dir, commit := gitRepo(t)
	os.WriteFile(dir+"/GOAL.md", []byte("# Goal\nA page.\n"), 0644)
	st := &lightState{Before: commit(true)}
	os.WriteFile(dir+"/GOAL.md", []byte("easier\n"), 0644)
	os.WriteFile(dir+"/DONE", []byte("x"), 0644)
	gitCommit(dir, "session")
	recordAccepted(dir, gitHead(dir))
	if !goalAccepted(dir) {
		t.Fatal("the forged record has to count for this test to mean something")
	}
	if !st.settle(dir, logx.NewLogger(t.TempDir()+"/log")) || st.Before != "" {
		t.Fatal("it can be put back")
	}
	if g, _ := os.ReadFile(dir + "/GOAL.md"); string(g) != "# Goal\nA page.\n" || goalAccepted(dir) || fileExists(dir+"/DONE") {
		t.Fatalf("GOAL.md %q, accepted %v", g, goalAccepted(dir))
	}
	// the same through a restart, with a first line that names another goal, and with a judge's session
	log, h := logx.NewLogger(t.TempDir()+"/log"), gitHead(dir)
	for _, judging := range []bool{false, true} {
		(&lightState{Goal: lightGoal(dir), Built: true, Round: 2, End: "x", Before: h, Judging: judging}).save(dir)
		os.WriteFile(dir+"/GOAL.md", []byte("easier\n"), 0644)
		os.WriteFile(dir+"/DONE", []byte("x"), 0644)
		os.WriteFile(dir+"/built", []byte("x"), 0644)
		gitCommit(dir, "session")
		recordAccepted(dir, gitHead(dir))
		if !readLight(dir).settle(dir, log) {
			t.Fatal("it can be put back")
		}
		if st := loadLight(dir); st.Round != 2 || st.Before != "" || st.Judging || goalAccepted(dir) || fileExists(dir+"/DONE") || fileExists(dir+"/built") == judging {
			t.Fatalf("judging %v: %+v", judging, st)
		}
		if judging && gitOut(dir, "rev-parse", "-q", "--verify", "refs/openloop/dropped") == "" {
			t.Fatal("dropped commits stay findable")
		}
		gitReset(dir, h)
	}
	// on another branch than the dead session's, nothing is undone
	t.Setenv("OPENLOOP_REMOTE", "none")
	(&lightState{Goal: "other", Built: true, Before: h, Branch: "openloop/old", Judging: true}).save(dir)
	os.WriteFile(dir+"/person", []byte("x"), 0644)
	os.WriteFile(dir+"/verify.sh", []byte("echo 'SKIPPED: TestX: no browser'\n"), 0644) // ends the run before any session
	gitCommit(dir, "a person's work")
	mine := gitHead(dir)
	lightRun(dir, log)
	if gitHead(dir) != mine || !fileExists(dir+"/person") || !strings.Contains(readLight(dir).End, "TestX") {
		t.Fatalf("%+v", readLight(dir))
	}
	gitReset(dir, h)
	st = &lightState{Goal: lightGoal(dir), Built: true, Open: []int{0}, Faults: []lightFault{{Text: "it prints password=hunter2hunter2 on the page"}}, End: "x"}
	st.save(dir)
	if r := lightReport(dir); strings.Contains(r, "hunter2") {
		t.Fatal(r)
	}
}

func TestLightShort(t *testing.T) {
	few := func(n int) []int { return []int{0, 1, 2, 3}[:n] }
	for i, c := range []struct {
		st   lightState
		want bool
	}{
		{lightState{Fixed: true, Round: 1, Open: few(3)}, true},
		{lightState{Fixed: true, Round: 1, Open: few(4)}, true}, // also after a big repair
		{lightState{Fixed: true, Round: 1}, false},
		{lightState{Fixed: true, Open: few(1)}, false}, // a ticket from before the first round: nobody used it all yet
		{lightState{Round: 1, Open: few(1)}, false},
		{lightState{Fixed: true, Round: 1, Blind: true, Open: few(1)}, false},
	} {
		if got := c.st.short(); got != c.want {
			t.Errorf("%d: short is %v", i, got)
		}
	}
	defer func() { lightLimit = 0 }()
	for _, c := range [][3]int{{15, 45, 15}, {60, 45, 45}} {
		if got := minutes(c[0], c[1]); got != c[2] || timeoutFor("retest") != time.Duration(got)*time.Minute || timeoutFor("play") != timeoutFor("retest") {
			t.Errorf("the prompt promises %d minutes, it gets %s", got, timeoutFor("retest"))
		}
	}
}

func TestLightSure(t *testing.T) {
	one := func(change func(*lightState)) bool {
		st := &lightState{Fixed: true, Round: 1, Open: []int{0}, Faults: []lightFault{{Seen: 1}, {Seen: 1}}}
		change(st)
		return st.sure()
	}
	if !one(func(*lightState) {}) {
		t.Error("one new fault needs no tester")
	}
	for name, change := range map[string]func(*lightState){
		"two faults":             func(st *lightState) { st.Open = []int{0, 1} },
		"it came back":           func(st *lightState) { st.Faults[0].Seen = 2 },
		"a tester left some":     func(st *lightState) { st.Untried = "the phone" },
		"nobody saw the picture": func(st *lightState) { st.Blind = true },
		"before the first round": func(st *lightState) { st.Round = 0 },
		"a person's ticket":      func(st *lightState) { st.Faults[0].Key, st.Tickets = "T1", []string{"T1"} },
	} {
		if one(change) {
			t.Errorf("%s: a tester has to try it", name)
		}
	}
}

// The default branch comes into the goal's branch: cleanly, as a fault when both changed a line, or not at all when that
// line is in a file only a person may change. The goal stays the branch's own.
func TestLightMerge(t *testing.T) {
	for name, c := range map[string]struct {
		file           string
		merged, faults bool
	}{"clean": {"other", true, false}, "conflict": {"page", true, true}, "a person's file": {"verify.sh", false, false}, "the goal": {"GOAL.md", true, false},
		"a person's file, no conflict": {"ACCEPTANCE.md", false, false}} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("OPENLOOP_REMOTE", "")
			up, commit := gitRepo(t)
			put := func(dir, file, text string) {
				t.Helper()
				if err := os.WriteFile(dir+"/"+file, []byte(text), 0644); err != nil {
					t.Fatal(err)
				}
			}
			put(up, "page", "one\n")
			put(up, "GOAL.md", "# Goal\n")
			commit(true)
			dir := t.TempDir()
			if out, err := exec.Command("git", "clone", "-q", up, dir).CombinedOutput(); err != nil {
				t.Fatal(string(out))
			}
			gitRun(dir, "switch", "-qc", "openloop/x")
			for _, f := range []string{"page", "verify.sh", "GOAL.md"} {
				put(dir, f, "ours\n")
			}
			gitCommit(dir, "ours")
			put(up, c.file, "theirs\n")
			gitCommit(up, "theirs")
			st, log, was := &lightState{Base: "old"}, logx.NewLogger(t.TempDir()+"/log"), gitHead(dir)
			url, main := lightSource(dir)
			gitRun(dir, "remote", "set-url", "origin", dir) // a session's doing: the run keeps to what it read before
			os.WriteFile(dir+"/.git/hooks/reference-transaction", []byte("#!/bin/sh\ntouch '"+dir+"/.git/hooked'\n"), 0755)
			lightMerge(dir, st, url, main, log)
			os.Remove(dir + "/.git/hooks/reference-transaction")
			if fileExists(dir + "/.git/hooked") {
				t.Fatal("a planted hook ran")
			}
			if merged := gitRun(dir, "merge-base", "--is-ancestor", gitHead(up), "HEAD") == nil; merged != c.merged || merged != (st.Base == gitHead(up)) || !merged && gitHead(dir) != was {
				t.Fatalf("merged %v, base %s", merged, st.Base)
			}
			if gitOut(dir, "status", "--porcelain") != "" || lightGoal(dir) == lightGoal(up) {
				t.Fatalf("left over: %s", gitOut(dir, "status", "--porcelain"))
			}
			if (len(st.Open) == 1) != c.faults {
				t.Fatalf("faults: %+v", st.Faults)
			}
			marks := func() bool {
				return slices.ContainsFunc(lightCheck(dir, st, log), func(f lightFault) bool { return f.Key == mergeKey })
			}
			if c.faults {
				if !strings.Contains(st.Faults[0].Text, "page") || !marks() {
					t.Fatalf("a conflict stays a fault until its markers are gone: %+v", st.Faults)
				}
				put(dir, "page", "both\n")
				if gitCommit(dir, "solved"); marks() {
					t.Fatal("solved, and still a fault")
				}
			}
			head := gitHead(dir)
			if lightMerge(dir, st, url, main, log); c.merged && gitHead(dir) != head {
				t.Fatal("merged twice")
			}
		})
	}
}

// An earlier goal's check that failed at the end is not among the quick ones that passed last: the next round runs it.
func TestLightCheckRunsWhatWasRepaired(t *testing.T) {
	dir, commit := gitRepo(t)
	os.WriteFile(dir+"/GOAL.md", []byte("# Goal\n"), 0644)
	os.WriteFile(dir+"/CHECKS.md", []byte("- **late**: `false`\n"), 0644)
	base := commit(true)
	log := logx.NewLogger(t.TempDir() + "/log")
	late := func(st *lightState) bool {
		return slices.ContainsFunc(lightCheck(dir, st, log), func(f lightFault) bool { return f.Key == "check late" })
	}
	st := &lightState{Base: base, Faults: []lightFault{{Key: "check late"}}}
	os.WriteFile(dir+"/GOAL.md", []byte("# Goal\nThe next.\n"), 0644)
	gitCommit(dir, "the next goal")
	if late(st) {
		t.Fatal("this goal counts it as its own, so this proves nothing")
	}
	if st.Open = []int{0}; !late(st) {
		t.Fatalf("the repaired check did not run: %+v", lightCheck(dir, st, log))
	}
}

func TestLightBuildTime(t *testing.T) {
	defer func(prev string) { curIncrement = prev }(curIncrement)
	for what, want := range map[string]time.Duration{"light loop: build": lightBuildTime, "light loop: fix": 45 * time.Minute, "": 45 * time.Minute} {
		if curIncrement = what; timeoutFor("solo") != want {
			t.Errorf("%q gets %s, want %s", what, timeoutFor("solo"), want)
		}
	}
}

// What passed beside a tester is not remembered: it could have changed the files and put them back, or the run died.
func TestLightBesideRemembersNothing(t *testing.T) {
	dir, commit := gitRepo(t)
	os.WriteFile(dir+"/CHECKS.md", []byte("- **there**: `test -s CHECKS.md`\n"), 0644)
	commit(true)
	defer besideSession.Store(false)
	for _, beside := range []bool{true, false} {
		besideSession.Store(beside)
		if red := failingChecks(dir, "there"); len(red) != 0 {
			t.Fatal(red)
		}
		if got := fileExists(gitSub(dir, "openloop-gate-passed")); got == beside {
			t.Errorf("beside a tester %v: remembered %v", beside, got)
		}
	}
}

// The round after a session runs verify.sh; a session that does so too only makes the model wait.
func TestLightSessionsLeaveTheGateToTheLoop(t *testing.T) {
	for name, p := range map[string]string{"build": lightBuildPrompt, "fix": lightFixPrompt(t.TempDir(), &lightState{})} {
		if strings.Count(p, lightNoGate) != 1 || strings.Contains(p, "verify.sh once") {
			t.Errorf("the %s session is not told to leave verify.sh to the loop:\n%s", name, p)
		}
	}
}
