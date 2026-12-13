package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestCheckRunsAppendReadLatest(t *testing.T) {
	d := t.TempDir()
	os.MkdirAll(d+"/.git", 0755)
	for i, r := range []checkRun{{Check: "a", Commit: "1", Time: 1, Pass: true}, {Check: "b", Commit: "1", Time: 2}, {Check: "a", Commit: "2", Time: 3}} {
		if err := appendCheckRun(d, r); err != nil {
			t.Fatal(i, err)
		}
	}
	got := readCheckRuns(d, 2)
	if len(got) != 2 || got[0].Check != "b" || got[1].Commit != "2" {
		t.Fatalf("%+v", got)
	}
	l := latestRuns(readCheckRuns(d, 10))
	if len(l) != 2 || l["a"].Commit != "2" || l["b"].Commit != "1" {
		t.Fatalf("%+v", l)
	}
}

func TestParseMetric(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	for _, c := range []struct {
		in   string
		want *float64
	}{{"x\nmetric: 160\n", f(160)}, {"metric: -3.5", f(-3.5)}, {"nothing", nil}, {"metric: abc", nil}, {"metric: 1\nmetric: 2\n", f(2)}} {
		got := parseMetric(c.in)
		if (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
			t.Fatalf("%q: %v", c.in, got)
		}
	}
}

func TestMaybeRegressRecordsRuns(t *testing.T) {
	d := t.TempDir()
	sh := func(args ...string) {
		c := exec.Command("git", append([]string{"-C", d}, args...)...)
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
	}
	sh("init", "-q")
	os.WriteFile(d+"/CHECKS.md", []byte("- **ok**: `echo metric: 7`\n"), 0644)
	os.WriteFile(d+"/PLAN.md", []byte("- [ ] next\n"), 0644)
	sh("add", "-A")
	sh("commit", "-qm", "x")
	n := triageEvery
	maybeRegress(d, d+"/PLAN.md", &n, newLogger(d+"/log"))
	runs := readCheckRuns(d, 10)
	if len(runs) != 1 || runs[0].Check != "ok" || !runs[0].Pass || runs[0].Metric == nil || *runs[0].Metric != 7 {
		t.Fatalf("%+v", runs)
	}
	st, _ := os.ReadFile(d + "/.git/openloop-checks")
	if !strings.HasPrefix(string(st), "ok\t"+gitHead(d)) {
		t.Fatal(string(st))
	}
	// mid-milestone (not due): only a check added since runs, once
	os.WriteFile(d+"/CHECKS.md", []byte("- **ok**: `echo metric: 7`\n- **added** (M2): `true`\n"), 0644)
	n = 0
	maybeRegress(d, d+"/PLAN.md", &n, newLogger(d+"/log"))
	maybeRegress(d, d+"/PLAN.md", &n, newLogger(d+"/log"))
	runs = readCheckRuns(d, 10)
	if len(runs) != 2 || runs[1].Check != "added" || !runs[1].Pass {
		t.Fatalf("new check not run exactly once: %+v", runs)
	}
}
