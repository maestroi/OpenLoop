package app

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"openloop/internal/logx"
)

func TestParseSift(t *testing.T) {
	got, _ := parseSift("1: KEEP\n**2: DROP**: the same before\n3. DROP\n- 4: DROP: taste\n4: KEEP\n9: DROP: no such fault\nI would drop 1: DROP it", 5)
	if want := map[int]string{1: "the same before"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestLightSift(t *testing.T) {
	dir, commit := gitRepo(t)
	os.WriteFile(dir+"/GOAL.md", []byte("# Goal\nA page.\n"), 0644)
	base := commit(true)
	bin, home := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("OPENLOOP_LIGHT", "on")
	t.Setenv("OPENLOOP_MODEL_ARCHITECT", "claude")
	t.Setenv("OPENLOOP_OPERATOR_CMD", bin+"/claude")
	log := logx.NewLogger(t.TempDir() + "/log")
	found := []lightFault{{Text: "no New mark"}, {Text: "names are cut"}}
	st := &lightState{Goal: lightGoal(dir), Base: base, Built: true}
	st.begin(dir, "round", 1)
	if got := lightSift(dir, st, found, log); len(got) != 2 || st.Left != nil {
		t.Fatalf("nobody signed in: everything stays, got %v", got)
	}
	os.MkdirAll(home+"/.config/openloop", 0755)
	os.WriteFile(home+"/.config/openloop/claude.token", []byte("tok-test\n"), 0600)
	os.WriteFile(bin+"/claude", []byte("#!/bin/sh\ncat > /dev/null; cd "+dir+" && grep -q '\"judging\":true' .git/openloop-light.json && echo x > x && git add x && git commit -qm x; printf '%s\\n' '{\"result\":\"1: KEEP\\n2: DROP: the same before this goal\"}'\n"), 0755)
	if got := lightSift(dir, st, found, log); len(got) != 1 || got[0].Text != "no New mark" {
		t.Fatalf("got %v", got)
	}
	if head := gitHead(dir); head != base || st.Before != "" || st.Judging {
		t.Fatalf("the judge's commit stayed, or its guard did: %s %+v", head, st)
	}
	st.save(dir)
	if v := lightViewOf(dir, true); len(v.Steps[0].Left) != 1 || v.Steps[0].Left[0].Why != "the same before this goal" {
		t.Fatalf("the page shows what was dropped: %+v", v.Steps[0])
	}
	if r := lightReport(dir); !strings.Contains(r, "names are cut (the same before this goal)") {
		t.Fatalf("so does the pull request:\n%s", r)
	}
}

func TestLightBuilderMayReadFirst(t *testing.T) {
	for name, calls := range map[string]int{"increment": 50, "solo": 200, "handoff": 1} {
		s := &stats{noEditLimit: noEditLimitFor(name)}
		n := 1
		for ; n < 1000 && s.thrash("read", "{}") == ""; n++ {
		}
		if n != calls {
			t.Errorf("%s: stopped after %d calls without an edit, want %d", name, n, calls)
		}
	}
}
