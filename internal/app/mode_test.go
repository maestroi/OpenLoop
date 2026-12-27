package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openloop/internal/logx"
)

func TestParseMode(t *testing.T) {
	for reply, want := range map[string]string{
		"MODE: light\nWHY: one page along known patterns.":                                "light 0",
		"**MODE:** split\n**WHY:** two halves\nPART 1: the archive\nPART 2: reading back": "light 2",
		"MODE: plan\nWHY: hours of balance work\nPART: ignored":                           "plan 0",
		"MODE: split\nWHY: only one part\nPART: all":                                      "",
		"I would take light.": "",
	} {
		c, ok := parseMode(reply)
		got := ""
		if ok {
			got = c.Mode + " " + string(rune('0'+len(c.Parts)))
		}
		if got != want {
			t.Errorf("%q: got %q, want %q", reply, got, want)
		}
	}
}

func TestLightModeChoice(t *testing.T) {
	dir, commit := gitRepo(t)
	os.WriteFile(dir+"/GOAL.md", []byte("# Goal\nA page.\n"), 0644)
	commit(true)
	is := func(env string, want bool) {
		t.Helper()
		t.Setenv("OPENLOOP_LIGHT", env)
		if lightMode(dir) != want {
			t.Fatalf("OPENLOOP_LIGHT=%q with %+v: light %v, want %v", env, goalMode(dir), !want, want)
		}
	}
	is("on", true)
	is("auto", false) // nobody chose: a full plan
	setMode(dir, modeChoice{Mode: "light", By: "architect"})
	is("auto", true)
	is("", false) // the switch is off: only a person's choice counts
	setMode(dir, modeChoice{Mode: "light", By: "person"})
	is("", true)
	setMode(dir, modeChoice{Mode: "plan", By: "person"})
	is("on", false)
	os.WriteFile(dir+"/GOAL.md", []byte("# Goal\nAnother page.\n"), 0644)
	is("auto", false) // another goal's choice is none
	is("on", true)
	os.WriteFile(dir+"/PLAN.md", []byte("- [ ] M1\n"), 0644)
	is("on", false)
}

func TestPartNote(t *testing.T) {
	parts := []string{"the archive", "reading back"}
	if partNote(nil, 0, true) != "" {
		t.Fatal("a goal in one piece needs no note")
	}
	if b := partNote(parts, 0, true); !strings.Contains(b, "2. reading back (not built yet)") || !strings.Contains(b, "Build part 1 now") {
		t.Fatal(b)
	}
	if p := partNote(parts, 0, false); !strings.Contains(p, "missing is not a fault") {
		t.Fatal(p)
	}
	if p := partNote(parts, 1, false); strings.Contains(p, "not built yet") || strings.Contains(p, "is not a fault") {
		t.Fatal(p)
	}
}

func TestLightView(t *testing.T) {
	dir, commit := gitRepo(t)
	os.WriteFile(dir+"/GOAL.md", []byte("# Goal\nA page.\n"), 0644)
	base := commit(true)
	if lightViewOf(dir, true) != nil {
		t.Fatal("no light run yet")
	}
	pics := filepath.Join(evidenceRoot(dir), "ux", "r1")
	os.MkdirAll(pics, 0755)
	os.WriteFile(pics+"/look-1-page.png", []byte("x"), 0644)
	os.WriteFile(pics+"/look-1-terminal.txt", []byte("x"), 0644)
	st := &lightState{Goal: lightGoal(dir), Base: base, Built: true, Round: 2,
		Faults: []lightFault{{Text: "a"}, {Text: "b, later words"}}, Rounds: []string{"2 fault(s)", "1 fault(s)"},
		Steps: []lightStep{
			{Kind: "build", Start: 10, End: 20},
			{Kind: "round", N: 1, Start: 20, End: 30, Faults: []int{0, 1}, Texts: []string{"a", "b"}, Pics: "ux/r1"},
			{Kind: "fix", Start: 30, End: 40},
			{Kind: "round", N: 2, Start: 40, End: 50, Faults: []int{1}, Texts: []string{"b, later words"}},
			{Kind: "fix", Start: 50}}}
	st.save(dir)
	v := lightViewOf(dir, true)
	r1, r2 := v.Steps[1], v.Steps[3]
	if len(v.Steps) != 5 || r1.Faults[0].State != "fixed" || r1.Faults[1] != (lightFaultView{"b", "back"}) || r2.Faults[0].State != "fixing" ||
		len(r1.Pics) != 1 || r1.Pics[0] != "ux/r1/look-1-page.png" || v.Steps[4].State != "running" || v.Line != "light · fixing what round 2 found" {
		t.Fatalf("%+v", v)
	}
	if v = lightViewOf(dir, false); v.Steps[4].State != "cut" || v.Steps[3].Faults[0].State != "open" {
		t.Fatalf("stopped: %+v", v)
	}
	st.Steps = st.Steps[3:] // a run that began before the steps were kept
	st.save(dir)
	if v = lightViewOf(dir, true); v.Steps[0].Note != "2 fault(s)" || len(v.Steps) != 3 {
		t.Fatalf("older run: %+v", v)
	}
}

// Claude splits a goal; the first part gets stuck, Claude gives it more rounds, and then plans the rest.
func TestChooseModeAndStuck(t *testing.T) {
	dir, commit := gitRepo(t)
	os.WriteFile(dir+"/GOAL.md", []byte("# Goal\nA page.\n"), 0644)
	commit(true)
	bin, home := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("OPENLOOP_LIGHT", "auto")
	t.Setenv("OPENLOOP_MODEL_ARCHITECT", "claude")
	log := logx.NewLogger(t.TempDir() + "/log")
	chooseMode(dir, log) // nobody signed in
	if goalMode(dir).Mode != "" {
		t.Fatal("no answer is no choice")
	}
	st := &lightState{Goal: lightGoal(dir), Asked: true}
	if lightStuck(dir, st, "x", log) != "" {
		t.Fatal("it is asked once per goal")
	}
	os.MkdirAll(home+"/.config/openloop", 0755)
	os.WriteFile(home+"/.config/openloop/claude.token", []byte("tok-test\n"), 0600)
	os.WriteFile(bin+"/claude", []byte("#!/bin/sh\ncat > /dev/null; echo '{\"result\":\"PLAN: the approach is wrong\"}'\n"), 0755)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("OPENLOOP_OPERATOR_CMD", bin+"/claude")
	st = &lightState{Goal: lightGoal(dir), Base: gitHead(dir), Built: true, Faults: []lightFault{{Text: "the clock is wrong", Seen: 3}}, Open: []int{0}}
	st.save(dir)
	if lightStuck(dir, st, "x", log) != "plan" || goalMode(dir).Why != "the approach is wrong" || lightMode(dir) {
		t.Fatalf("it goes on with a plan: %+v", goalMode(dir))
	}
	os.WriteFile(dir+"/page", []byte("x"), 0644)
	commit(true)
	if l := lightLeft(dir); !strings.Contains(l, "the clock is wrong") || !strings.Contains(l, "page") {
		t.Fatalf("the planner is told what there is and what is wrong: %q", l)
	}
}

func TestSetModeFromThePage(t *testing.T) {
	c, _ := newTestCtl(t)
	dir, commit := gitRepo(t)
	os.WriteFile(dir+"/GOAL.md", []byte("# Goal\nA page.\n"), 0644)
	commit(true)
	os.MkdirAll(c.projDir(), 0755)
	os.WriteFile(filepath.Join(c.projDir(), "page.env"), []byte("REPO="+dir+"\n"), 0600)
	setMode(dir, modeChoice{Mode: "light", By: "architect", Why: "small", Parts: []string{"a", "b"}})
	if _, err := c.setMode("page", "fast"); err == nil || err.(apiErr).Code != 400 {
		t.Fatalf("an unknown mode: %v", err)
	}
	if _, err := c.setMode("page", "plan"); err != nil {
		t.Fatal(err)
	}
	if m := goalMode(dir); m.Mode != "plan" || m.By != "person" || m.Parts != nil || m.Why != "" {
		t.Fatalf("%+v", m)
	}
	os.WriteFile(dir+"/PLAN.md", []byte("- [ ] M1\n"), 0644)
	if _, err := c.setMode("page", "light"); err == nil || err.(apiErr).Code != 409 {
		t.Fatalf("a plan is under way: %v", err)
	}
}
