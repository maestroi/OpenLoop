package app

import (
	"openloop/internal/logx"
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
	maybeRegress(d, d+"/PLAN.md", &n, logx.NewLogger(d+"/log"))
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
	maybeRegress(d, d+"/PLAN.md", &n, logx.NewLogger(d+"/log"))
	maybeRegress(d, d+"/PLAN.md", &n, logx.NewLogger(d+"/log"))
	runs = readCheckRuns(d, 10)
	if len(runs) != 2 || runs[1].Check != "added" || !runs[1].Pass {
		t.Fatalf("new check not run exactly once: %+v", runs)
	}
}

func TestRetiredChecks(t *testing.T) {
	d := t.TempDir()
	os.MkdirAll(d+"/.git", 0755)
	os.WriteFile(d+"/CHECKS.md", []byte("- **m1** (M1): `./checks/m1.sh`\n- **m11** (M11): `./checks/m11.sh`\n- **x** (M2): `true`\n"+
		"- **m1** retired (superseded by m11): Esc returns to the list, GOAL.md says so\n- **x** retired (superseded by nope): no such check\n"), 0644)
	names := func() string {
		var n []string
		for _, c := range readChecks(d) {
			n = append(n, c.Name)
		}
		return strings.Join(n, ",")
	}
	if got := names(); got != "m1,m11,x" {
		t.Fatalf("m11 never ran: the retirement must not hold yet, got %s", got)
	}
	appendCheckRun(d, checkRun{Check: "m11", Pass: true})
	if got := names(); got != "m11,x" {
		t.Fatalf("m11 passes: m1 retired, x stays (its replacement does not exist), got %s", got)
	}
	os.WriteFile(d+"/PLAN-archive.md", []byte("- [x] M1 the TUI quits on Esc (check: ./checks/m1.sh)\n"), 0644)
	for _, c := range acceptanceChecks(d) {
		if c.Cmd == "./checks/m1.sh" {
			t.Fatal("the done gate still runs the retired check through its plan item")
		}
	}
	// qwen8080: the lead retires a plan item's check by the name the gate reported; it held no CHECKS.md bullet.
	os.WriteFile(d+"/PLAN-archive.md", []byte("- [x] M1 the TUI quits on Esc (check: ./checks/m1.sh)\n- [x] fix: BYE leaves to A>\n  (check: ./checks/bye-old.sh)\n"), 0644)
	f, _ := os.OpenFile(d+"/CHECKS.md", os.O_APPEND|os.O_WRONLY, 0644)
	f.WriteString("- **plan fix: BYE leaves to A>** retired (superseded by m11): GOAL.md now says it leaves to the shell\n")
	f.Close()
	for _, c := range acceptanceChecks(d) {
		if c.Cmd == "./checks/bye-old.sh" {
			t.Fatal("the done gate still runs a plan item's check the lead retired by its gate name")
		}
	}
	if r := retired(d)["m1"]; r != "superseded by m11: Esc returns to the list, GOAL.md says so" {
		t.Fatalf("reason = %q", r)
	}
	appendCheckRun(d, checkRun{Check: "m11", Pass: false})
	if got := names(); got != "m1,m11,x" {
		t.Fatalf("m11 fails: m1 must run again, got %s", got)
	}
}

func TestMaybeRegressLeavesEarlierGoalChecksToTheGate(t *testing.T) {
	d := t.TempDir()
	sh := func(args ...string) {
		c := exec.Command("git", append([]string{"-C", d, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "core.hooksPath=/dev/null"}, args...)...)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
	}
	sh("init", "-q")
	os.WriteFile(d+"/CHECKS.md", []byte("- **old** (M1): `true`\n"), 0644)
	os.WriteFile(d+"/GOAL.md", []byte("# Goal\nfirst\n"), 0644)
	os.WriteFile(d+"/PLAN.md", []byte("- [ ] next\n"), 0644)
	sh("add", "-A")
	sh("commit", "-qm", "goal 1")
	os.WriteFile(d+"/GOAL.md", []byte("# Goal\nsecond\n"), 0644)
	sh("commit", "-qam", "goal 2")
	os.WriteFile(d+"/CHECKS.md", []byte("- **old** (M1): `true`\n- **new** (M1): `true`\n"), 0644)
	sh("commit", "-qam", "new check")
	n := triageEvery
	maybeRegress(d, d+"/PLAN.md", &n, logx.NewLogger(d+"/log"))
	var ran []string
	for _, r := range readCheckRuns(d, 10) {
		ran = append(ran, r.Check)
	}
	if strings.Join(ran, ",") != "new" {
		t.Fatalf("milestone round ran %v, want only the current goal's check", ran)
	}
	if len(acceptanceChecks(d)) != 2 {
		t.Fatal("the DONE gate must still run the earlier goal's check")
	}
}

// OpenEmergence 2026-12-22: a plan item's name cut at 60 characters ended in a space, so nothing could retire its check.
func TestAnyPlanItemsCheckCanBeRetired(t *testing.T) {
	d := t.TempDir()
	os.MkdirAll(d+"/.git", 0755)
	cut := strings.Repeat("a", 59) + " and more" // the 60th character is the space
	os.WriteFile(d+"/PLAN.md", []byte("- [x] "+cut+" (check: `false`)\n- [x] M2 a **bold** item (check: `test -f no`)\n"), 0644)
	os.WriteFile(d+"/CHECKS.md", []byte("- **new** (M1): `true`\n"), 0644)
	appendCheckRun(d, checkRun{Check: "new", Pass: true})
	names := []string{}
	for _, c := range acceptanceChecks(d) {
		names = append(names, c.Name)
	}
	if len(names) != 3 {
		t.Fatalf("want new and both items' checks, got %q", names)
	}
	if f := failingChecks(d, "plan "+cut[:60]); len(f) != 1 || f[0].Cmd != "false" {
		t.Fatalf("an item filed with the raw name must still find its check, got %v", f)
	}
	f, _ := os.OpenFile(d+"/CHECKS.md", os.O_APPEND|os.O_WRONLY, 0644)
	for _, n := range names[1:] {
		f.WriteString("- **" + n + "** retired (superseded by new): GOAL.md changed it\n")
	}
	f.Close()
	if cs := acceptanceChecks(d); len(cs) != 1 || cs[0].Name != "new" {
		t.Fatalf("both retired by the names the gate reports, got %v", cs)
	}
}
