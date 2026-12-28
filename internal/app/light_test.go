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
		"small ones wait": {`echo fixed > page; rm -f skip`, "2 small fault(s) of earlier parts are due now",
			"choose build play look build play look fix retest look ", `MODE: split\nWHY: two halves\nPART 1: the page\nPART 2: a clock on it`, ""},
		"met":     {`echo fixed > page; rm -f skip`, "goal met (light loop: 2 round(s)", "build play look fix retest look ", "", ""},
		"stuck":   {`echo again >> page; rm -f skip`, "the same fault came back twice: the button covers the clock", "build play look fix retest look fix retest look ", "", ""},
		"cut off": {`echo fixed > page; rm -f skip`, "a fresh session goes on with it", "build go-on build play look fix retest look ", "", ""},
		"late testers": {`echo fixed > page; rm -f skip`, "did not try everything: it did not say what",
			"build play verdict look fix retest verdict play rest look ", "", ""},
		"cannot be tried": {"", "goal met (light loop: 1 round(s)", "build play retest look ", "", ""},
		"in parts": {`echo fixed > page; rm -f skip`, "one session builds part 2 of 2: a clock on it",
			"choose build play look fix retest look build play look fix retest look ", `MODE: split\nWHY: two halves\nPART 1: the page\nPART 2: a clock on it`, ""},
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
    if test "`+name+`" = "small ones wait"; then rm -f skip; fi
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
  *"This is its list of faults"*) printf '%s\n' '{"result":"`+map[bool]string{true: `1: LATER\n2: LATER`, false: "1: KEEP"}[name == "small ones wait"]+`"}'; exit;;
  *"It got stuck"*) printf 'ask ' >> $R/.git/calls; printf '%s\n' '{"result":"`+c.stuck+`"}'; exit;;
esac
printf 'look ' >> $R/.git/calls
case "$prompt" in *look-1-page.png*) ;; *) exit 1;; esac
if grep -q fixed page; then echo '{"result":"none"}'; else echo '{"result":"- the picture is empty"}'; fi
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
			p, _ = os.ReadFile(dir + "/.git/fix-prompt")
			for _, want := range []string{"the button covers the clock", "the picture is empty", "TestPhone"} {
				if want == "TestPhone" && name == "small ones wait" {
					continue
				}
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
			if name == "small ones wait" {
				v := lightViewOf(dir, false)
				if f := v.Steps[1].Faults; len(f) != 2 || f[0].State != "fixed" || strings.Count(string(p), "found these faults") != 1 {
					t.Fatalf("one session repairs what waited: %+v\n%s", f, p)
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
		{lightState{Fixed: true, Round: 1, Open: few(4)}, false},
		{lightState{Fixed: true, Round: 1}, false},
		{lightState{Fixed: true, Open: few(1)}, false}, // a ticket from before the first round: nobody used it all yet
		{lightState{Round: 1, Open: few(1)}, false},
		{lightState{Fixed: true, Round: 1, Blind: true, Open: few(1)}, false},
	} {
		if got := c.st.short(); got != c.want {
			t.Errorf("%d: short is %v", i, got)
		}
	}
	if timeoutFor("retest") != 15*time.Minute {
		t.Error("the prompt promises 15 minutes")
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

func TestLightPostpone(t *testing.T) {
	small, big := lightFault{Text: "a badge over two lines", Small: true}, lightFault{Text: "an old save is read wrongly"}
	for name, c := range map[string]struct {
		found []lightFault
		part  int
		want  bool
	}{
		"small":         {[]lightFault{small, small}, 0, true},
		"one is not":    {[]lightFault{small, big}, 0, false},
		"the last part": {[]lightFault{small}, 1, false},
		"a check":       {[]lightFault{{Key: "check x", Small: true}}, 0, false},
		"nothing":       {nil, 0, false},
		"too many":      {slices.Repeat([]lightFault{small}, lightMaxLater+1), 0, false},
	} {
		st := &lightState{Part: c.part, Steps: []lightStep{{Kind: "round"}}}
		st.record(c.found)
		if got := st.postpone(2); got != c.want || got && (len(st.Open) != 0 || len(st.Later) != len(c.found)) {
			t.Errorf("%s: %v %+v", name, got, st)
		}
	}
	st := &lightState{Steps: []lightStep{{Kind: "round", Part: 0, End: 1, Faults: []int{0}}}}
	st.record([]lightFault{small})
	st.postpone(2)
	if n := st.news([]lightFault{{Text: "again", Seen: 1}, {Text: "new"}}); len(n) != 1 || n[0].Text != "new" {
		t.Errorf("what waits is not news: %v", n)
	}
	if !strings.Contains(st.list(nil), "repaired later") {
		t.Error("the tester is not told")
	}
	st.Part = 1
	st.Steps = append(st.Steps, lightStep{Kind: "build", Part: 1, End: 2}, lightStep{Kind: "round", Part: 1, End: 3})
	if s := faultState(st, 0, 0, true); s != "later" {
		t.Errorf("it waits, not %q", s)
	}
	st.due(2)
	if s := faultState(st, 0, 0, true); s != "fixing" || len(st.Open) != 1 || st.Later != nil {
		t.Errorf("it is due: %q %+v", s, st)
	}
	st.Steps = append(st.Steps, lightStep{Kind: "fix", Part: 1, End: 4}, lightStep{Kind: "round", Part: 1, End: 5})
	if s := faultState(st, 0, 0, true); s != "fixed" {
		t.Errorf("it is repaired, not %q", s)
	}
	if _, s := parseSift("1: LATER\n2: LATER\n2: KEEP\n3: DROP: taste\n3: LATER", 3); len(s) != 1 || !s[0] {
		t.Errorf("only an undisputed one is small: %v", s)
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
