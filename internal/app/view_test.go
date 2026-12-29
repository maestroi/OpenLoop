package app

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParsePlan(t *testing.T) {
	plan := "# Plan\n- [x] 1.1 first thing\n- [ ] 2.12c-iii-d-5a: deep id\n  - [!] P14b.2 nested blocked\n- [ ] regression [works]: check x\n- [ ] [ux] try it\n"
	got := parsePlan(plan)
	if len(got) != 5 {
		t.Fatalf("%+v", got)
	}
	want := []planItem{{"1.1", "first thing", "done", 0, "", false}, {"2.12c-iii-d-5a", "deep id", "open", 0, "", false}, {"P14b.2", "nested blocked", "blocked", 1, "", false}, {"", "regression [works]: check x", "open", 0, "", false}, {"", "[ux] try it", "open", 0, "", false}}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%d: %+v want %+v", i, got[i], want[i])
		}
	}
}

func TestParseTickets(t *testing.T) {
	s := "# Tickets\n\nintro\n\n- [ ] T1 · bug · urgent · 2026-12-10 12:00\n  first line\n  second line\n\n- [~] T2 · feature · normal · 2026-12-10 13:00 -> 3a, 3b\n  add flags\n- [x] T3 · goal change · low · 2026-12-10 14:00\n  old\n"
	got := parseTickets(s)
	if len(got) != 3 {
		t.Fatalf("%+v", got)
	}
	if g := got[0]; g.ID != "T1" || g.Kind != "bug" || g.Urgency != "urgent" || g.When != "2026-12-10 12:00" || g.State != "open" || g.Text != "first line\nsecond line" {
		t.Fatalf("%+v", g)
	}
	if g := got[1]; g.State != "planned" || g.Kind != "feature" || g.Text != "add flags" || len(g.PlanIDs) != 2 || g.PlanIDs[0] != "3a" || g.PlanIDs[1] != "3b" {
		t.Fatalf("%+v", g)
	}
	if got[2].State != "done" || got[2].Kind != "goal change" {
		t.Fatalf("%+v", got[2])
	}
}

func TestParsePlanJoinsWrappedLines(t *testing.T) {
	got := parsePlan("## Phase 1 — boot\n- [ ] 2.1 Fetch the\n  reference image and compare\n\n## Phase 2\n- [x] 2.2 done\n")
	if len(got) != 2 || got[0].Text != "Fetch the reference image and compare" || got[1].Text != "done" || got[0].Section != "Phase 1 — boot" || got[1].Section != "Phase 2" {
		t.Fatalf("%+v", got)
	}
}

func TestParseMilestones(t *testing.T) {
	acc := "# Acceptance\n1. M1: boots\n2. M2 - title screen\n- **M3**: plays\n"
	checks := []check{{"a", "x", "M1"}, {"b", "x", "M1"}, {"c", "x", "M2"}}
	latest := map[string]checkRun{"a": {Pass: true}, "b": {Pass: true}, "c": {Pass: false}}
	got := parseMilestones(acc, checks, latest)
	if len(got) != 3 || got[0].State != "done" || got[1].State != "active" || got[2].State != "todo" || got[0].ID != "M1" || got[1].Title != "title screen" {
		t.Fatalf("%+v", got)
	}
	// prose lines that start with a label are not milestones; order follows the number, not the file
	real := "Status: M1-M6 green (M5 via x;\nM6 strengthened in 3.3\nM7/M8 pending\nM4 NOT fully met\n\nM2: logo\nM1: build\n"
	if g := parseMilestones(real, nil, nil); len(g) != 2 || g[0].ID != "M1" || g[1].ID != "M2" || g[1].Title != "logo" {
		t.Fatalf("prose taken as milestones: %+v", g)
	}
	if parseMilestones("no labels here\n- boots\n", checks, latest) != nil {
		t.Fatal("want nil without M-lines")
	}
}

func TestParseTimeline(t *testing.T) {
	log := strings.Join([]string{
		"[2026-12-10T10:00:00] branch: openloop/x (push remote: origin)",
		"[2026-12-10T10:01:00] increment: 1.1 do it",
		"[2026-12-10T10:05:00] increment [m] 4m | 10 steps, 5 tools (0 err) | ctx peak 30.0k | compactions 0 | session ses_inc1",
		"[2026-12-10T10:05:30] green: 1.1 do it",
		"[2026-12-10T10:06:00] increment: 1.2 next",
		"[2026-12-10T10:09:00] ABORT: context 95000 over cap",
		"[2026-12-10T10:09:30] handoff [m] 20s | 1 steps, 0 tools (0 err) | ctx peak 1.0k | compactions 0 | session ses_x",
		"[2026-12-10T10:10:00] lead [m] 2m | 3 steps | session ses_lead",
		"[2026-12-10T10:10:10] lead: Focus: wire it",
		"[2026-12-10T10:11:00] attempt 1 failed: tests red",
	}, "\n")
	got := parseTimeline(log, 20)
	kinds := []string{}
	for _, e := range got {
		kinds = append(kinds, e.Kind)
	}
	if strings.Join(kinds, ",") != "fail,lead,lead,handoff,abort,green,start" {
		t.Fatal(kinds)
	}
	if got[3].Session != "ses_x" || got[5].Session != "ses_inc1" || !strings.HasPrefix(got[5].Time, "2026-12-10T10:05:30") || len(got[5].Time) <= 19 { // with the zone
		t.Fatalf("%+v", got)
	}
	if len(parseTimeline(log, 2)) != 2 {
		t.Fatal("n not honoured")
	}
}

func TestParseTimelineLight(t *testing.T) {
	got := parseTimeline(strings.Join([]string{
		"[2026-12-29T01:20:18] light loop: one session builds part 1 of 3: learning",
		"[2026-12-29T01:51:08] solo [glimmer15] 30m40s | 95 steps, 152 tools (1 err) | session ses_a",
		"[2026-12-29T01:51:08] light loop: round 1 of at most 4: checks, then a fresh play",
		"[2026-12-29T02:10:48] play [glimmer15] 19m40s | 79 steps, 81 tools (1 err) | session ses_b",
		"[2026-12-29T04:22:51] light loop: fault 1: the roof floats",
		"[2026-12-29T06:54:01] light loop got stuck (4 rounds and still 5 fault(s)); the architect: PLAN",
	}, "\n"), 20)
	var kinds []string
	for _, e := range got {
		kinds = append(kinds, e.Kind)
	}
	if strings.Join(kinds, ",") != "light,light,play,build,light" || got[2].Session != "ses_b" || got[1].Text != "fault 1: the roof floats" {
		t.Fatalf("%+v", got)
	}
}

// A long command gives no events; the card must not call its session over. A session that has ended stays ended.
func TestTouchLive(t *testing.T) {
	repo := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	old := time.Now().Add(-time.Hour).Unix()
	writeLive(repo, liveState{Role: "increment", Started: old, Updated: old, Steps: 49})
	if _, on := readLive(repo); on {
		t.Fatal("an hour without news still counts as running")
	}
	touchLive(repo)
	if ls, on := readLive(repo); !on || ls.Steps != 49 || ls.Started != old {
		t.Fatalf("on=%v %+v", on, ls)
	}
	os.Remove(gitSub(repo, "openloop-live.json"))
	touchLive(repo)
	if _, on := readLive(repo); on {
		t.Fatal("an ended session came back")
	}
}

func TestReadTailBounded(t *testing.T) {
	p := t.TempDir() + "/big.log"
	var b strings.Builder
	for b.Len() < 2<<20 {
		b.WriteString("[2026-12-10T10:00:00] a line of log text that is fairly ordinary\n")
	}
	os.WriteFile(p, []byte(b.String()), 0644)
	got := readTail(p, 64<<10)
	if len(got) > 64<<10 || len(got) < 60<<10 || !strings.HasPrefix(got, "[2026-12-10T10:00:00] a line") {
		t.Fatalf("len %d, starts %q", len(got), got[:30])
	}
	if readTail(t.TempDir()+"/missing", 10) != "" {
		t.Fatal("missing file should be empty")
	}
}

func TestOverviewGoalsUsesUsedBy(t *testing.T) {
	proj := t.TempDir()
	t.Setenv("OPENLOOP_PROJECTS_DIR", proj)
	repo := t.TempDir()
	os.MkdirAll(repo+"/goals/01-i8080", 0755)
	os.WriteFile(repo+"/goals/01-i8080/RESULT.md", []byte("# Result\n\nFinished: 2026-12-13\nPR: https://example.invalid/pr/1\n"), 0644)
	os.WriteFile(proj+"/alpha.env", []byte("REPO="+repo+"\nOPENLOOP_USES=chip\n"), 0600)
	os.WriteFile(proj+"/chip.env", []byte("REPO="+t.TempDir()+"\n"), 0600)
	os.WriteFile(proj+"/emu.env", []byte("REPO="+t.TempDir()+"\nOPENLOOP_USES=alpha,other\n"), 0600)

	o := overviewOf(project{"alpha", repo})
	if len(o.Goals) != 1 || o.Goals[0].NN != "01" || o.Goals[0].Slug != "i8080" || o.Goals[0].Finished != "2026-12-13" || o.Goals[0].PR != "https://example.invalid/pr/1" {
		t.Fatalf("goals: %+v", o.Goals)
	}
	if len(o.Uses) != 1 || o.Uses[0] != "chip" {
		t.Fatalf("uses: %v", o.Uses)
	}
	if len(o.UsedBy) != 1 || o.UsedBy[0] != "emu" {
		t.Fatalf("usedBy: %v", o.UsedBy)
	}
}

func TestOverviewStaleLiveIsStopped(t *testing.T) {
	d := t.TempDir()
	os.MkdirAll(d+"/.git", 0755)
	os.WriteFile(d+"/PLAN.md", []byte("- [x] 1 a\n- [ ] 2 b\n- [ ] 3 c\n- [!] 4 d\n"), 0644)
	writeLive(d, liveState{Role: "increment", Started: time.Now().Unix() - 60, Updated: time.Now().Unix(), Steps: 3})
	o := overviewOf(project{"x", d})
	if o.State != "stopped" || o.Now != nil {
		t.Fatalf("%s %+v", o.State, o.Now)
	}
	if b, _ := json.Marshal(o); !strings.Contains(string(b), `"tickets":[]`) || !strings.Contains(string(b), `"timeline":[]`) || !strings.Contains(string(b), `"logTail":[]`) || !strings.Contains(string(b), `"milestones":null`) {
		t.Fatalf("lists must be [] (milestones null = no chips): %s", b)
	}
	if o.Done != 1 || o.Open != 2 || o.Blocked != 1 || len(o.Next) != 2 || o.Next[0].ID != "2" {
		t.Fatalf("%+v", o)
	}
}

func TestOverviewRedactsBareTokens(t *testing.T) {
	tok := "ghp_abcdefghijklmnopqrstuvwxyz0123456789"
	d := t.TempDir()
	os.MkdirAll(d+"/.git", 0755)
	os.WriteFile(d+"/PLAN.md", []byte("- [ ] 1 use "+tok+" here\n"), 0644)
	os.WriteFile(d+"/TICKETS.md", []byte("- [ ] T1 · bug · normal · 2026-12-10 12:00\n  see "+tok+"\n"), 0644)
	os.WriteFile(d+"/openloop.log", []byte("[2026-12-10T10:00:00] green: 1 "+tok+"\n[2026-12-10T10:00:01] other "+tok+"\n"), 0644)
	writeLive(d, liveState{Role: "increment", Increment: "do " + tok, Started: time.Now().Unix(), Updated: time.Now().Unix(), Calls: []string{"cat " + tok}})
	old := loopPIDOf
	loopPIDOf = func(string) int { return 1 }
	defer func() { loopPIDOf = old }()
	b, _ := json.Marshal(overviewOf(project{"x", d}))
	if strings.Contains(string(b), tok) {
		t.Fatalf("bare token in the overview: %s", b)
	}
	if p, _ := json.Marshal(parsePlan("- [ ] 1 use " + tok)); strings.Contains(string(p), tok) {
		t.Fatal("plan text")
	}
}

func TestFmtCall(t *testing.T) {
	got := fmtCall("bash", []byte(`{"command":"sed -n '762,795p' /repo/PLAN.md","workdir":"/repo"}`))
	if got != "bash sed -n '762,795p' PLAN.md" {
		t.Fatal(got)
	}
	if got := fmtCall("read", []byte(`{"filePath":"/home/x/projects/q/chip8-core/src/lib.rs"}`)); got != "read …/chip8-core/src/lib.rs" {
		t.Fatal(got)
	}
}

// Each closed milestone carries the run time it took (first `green: M<n>` after the first start); a goal-met line adds DONE.
func TestMilestoneTimes(t *testing.T) {
	log := "\n  ◯ OPENLOOP  started 2026-12-11 10:33  rev x  ladder: m\n" +
		"[2026-12-11T10:50:00] green: M6a sub-step, not M6\n" +
		"[2026-12-11T11:00:00] green: M1 Workspace builds\n" +
		"  ◯ OPENLOOP  started 2026-12-11 12:00  rev y  ladder: m\n" +
		"[2026-12-11T12:33:00] green: M1 again after a reopen\n" +
		"[2026-12-11T13:03:00] green: M6 Br8kout plays\n" +
		"[2026-12-11T14:00:00] goal met (DONE + verify.sh green); stopping\n"
	ms := addMilestoneTimes([]milestone{{ID: "M1", State: "done"}, {ID: "M6", State: "done"}, {ID: "M7", State: "todo"}}, log, nil, nil, nil)
	got := []string{}
	for _, m := range ms {
		got = append(got, m.ID+"="+m.At)
	}
	if want := "M1=27m M6=2h30m M7= DONE=3h27m"; strings.Join(got, " ") != want {
		t.Fatalf("got %q, want %q", strings.Join(got, " "), want)
	}
}

// The loop logs `green: [M1] ...`; a close makes the milestone done even when CHECKS.md last ran (and failed) before it,
// but a check that fails after the close keeps it open. The first milestone not done is the active one.
func TestMilestoneClosedInLog(t *testing.T) {
	at := func(s string) int64 {
		tm, _ := time.ParseInLocation("2006-01-02T15:04:05", s, time.Local)
		return tm.Unix()
	}
	log := "  ◯ OPENLOOP  started 2026-12-11 10:33  rev x  ladder: m\n" +
		"[2026-12-11T12:39:13] green: [M1] The workspace builds\n" +
		"[2026-12-11T12:44:16] green: [M2] The ROM list\n" +
		"[2026-12-11T12:50:00] green: [M3] Br8kout\n"
	checks := []check{{"verify", "./verify.sh", "M1"}, {"m3", "./check.sh m3", "M3"}}
	latest := map[string]checkRun{"verify": {Pass: false, Time: at("2026-12-11T10:50:00")}, "m3": {Pass: false, Time: at("2026-12-11T13:00:00")}}
	ms := parseMilestones("M1: build\nM2: list\nM3: br8kout\nM4: danm8ku\nM5: roms\n", checks, latest)
	ms = addMilestoneTimes(ms, log, checks, latest, nil)
	got := []string{}
	for _, m := range ms {
		got = append(got, m.ID+"="+m.State+"@"+m.At)
	}
	if want := "M1=done@2h06m M2=done@2h11m M3=active@2h17m M4=todo@ M5=todo@"; strings.Join(got, " ") != want {
		t.Fatalf("got %q, want %q", strings.Join(got, " "), want)
	}
	// the lead ticked M4 in PLAN.md (its check already passed): no green line, still done
	if m := tickedMilestoneRe.FindStringSubmatch("- [ ] M3 x\n- [x] M4 The first ten (check: sh checks/m4.sh)\n"); m == nil || m[1] != "M4" {
		t.Fatalf("ticked: %v", m)
	}
	ms = addMilestoneTimes(parseMilestones("M1: build\nM2: list\nM3: br8kout\nM4: danm8ku\nM5: roms\n", checks, latest), log, checks, latest, map[string]bool{"M4": true})
	if ms[3].State != "done" || ms[4].State != "todo" {
		t.Fatalf("ticked M4: %+v", ms)
	}
}

func TestWaitingOnlyForTheModel(t *testing.T) {
	if !waitingRe.MatchString("[2026-12-11T09:46:43] model unavailable; waiting for it (not counted as a dead session)") {
		t.Fatal("the model-down line must read as waiting")
	}
	if waitingRe.MatchString("[2026-12-11T10:54:08] tdd: red on old source as required (warning: build failed, waiting for other jobs to finish...)") {
		t.Fatal("cargo output quoted in a log line is not waiting")
	}
}

func TestGoalLogStartsAtTheGoalsRun(t *testing.T) {
	d := t.TempDir()
	exec.Command("git", "-C", d, "init", "-q").Run()
	os.WriteFile(d+"/GOAL.md", []byte("g"), 0644)
	exec.Command("git", "-C", d, "add", "GOAL.md").Run()
	cmd := exec.Command("git", "-C", d, "commit", "-qm", "goal")
	cmd.Env = append(os.Environ(), "GIT_COMMITTER_DATE=2026-12-13T09:05:30Z")
	cmd.Run()
	loc := time.Local
	time.Local = time.UTC
	defer func() { time.Local = loc }()
	log := "  ◯ OPENLOOP  started 2026-12-12 08:00  rev x\n[2026-12-13T09:00:29] goal met\n  ◯ OPENLOOP  started 2026-12-13 09:05  rev y\n[2026-12-13T09:06:16] PLAN.md missing\n"
	os.WriteFile(d+"/openloop.log", []byte(log), 0644)
	got, cut := goalLog(d)
	if !cut || strings.Contains(got, "goal met") || !strings.Contains(got, "started 2026-12-13 09:05") {
		t.Fatalf("%v %q", cut, got)
	}
	os.WriteFile(d+"/CHECKS.md", []byte("- **old** (M3): `true`\n"), 0644)
	ms := goalMilestones(d, "M1: a\nM3: b\n", readChecks(d), map[string]checkRun{"old": {Pass: true}})
	if ms[1].State == "done" {
		t.Fatalf("an earlier goal's M3 check made this goal's M3 done: %+v", ms)
	}
}

func TestProofRowsMarkEarlierGoal(t *testing.T) {
	d := t.TempDir()
	git := func(a ...string) { exec.Command("git", append([]string{"-C", d}, a...)...).Run() }
	git("init", "-q")
	os.WriteFile(d+"/CHECKS.md", []byte("- **old** (M3): `true`\n"), 0644)
	os.WriteFile(d+"/GOAL.md", []byte("next goal"), 0644)
	git("add", "-A")
	git("commit", "-qm", "goal")
	os.WriteFile(d+"/CHECKS.md", []byte("- **old** (M3): `true`\n- **new** (M1): `true`\n"), 0644)
	got := map[string]bool{}
	for _, r := range proofRows(d) {
		got[r.Check] = r.Earlier
	}
	if !got["old"] || got["new"] {
		t.Fatalf("%v", got)
	}
}

func TestNewGoalMilestonesUseThisGoalsRuns(t *testing.T) {
	dir, commit := gitRepo(t)
	os.WriteFile(filepath.Join(dir, "GOAL.md"), []byte("# Goal 2\n"), 0644)
	commit(true)
	later := time.Now().Add(time.Minute).Format("2006-01-02 15:04")
	os.WriteFile(filepath.Join(dir, "openloop.log"), []byte("  ◯ OPENLOOP  started 2000-01-01 00:00  rev x\n  ◯ OPENLOOP  started "+later+"  rev x\n"), 0644)
	acc := "M1: First thing — details\nM2: Second thing — details\n"
	checks := []check{{Name: "m1", Cmd: "sh checks/m1.sh", Milestone: "M1"}, {Name: "m2", Cmd: "sh checks/m2.sh", Milestone: "M2"}}
	now := time.Now().Unix()
	latest := map[string]checkRun{"m1": {Pass: true, Time: now + 5}, "m2": {Pass: true, Time: 946684800}} // m2: the earlier goal's run
	ms := goalMilestones(dir, acc, checks, latest)
	if ms[0].State != "done" || ms[1].State == "done" {
		t.Fatalf("want M1 done from this goal's run and M2 not from the earlier goal's: %+v", ms)
	}
}

func TestEarlierGoalChecksDoNotLightNewMilestones(t *testing.T) {
	d := t.TempDir()
	git := func(a ...string) { exec.Command("git", append([]string{"-C", d}, a...)...).Run() }
	git("init", "-q")
	os.WriteFile(d+"/CHECKS.md", []byte("- **old1** (M1): `true`\n- **old2** (M2): `true`\n- **old3** (M3): `true`\n"), 0644)
	os.WriteFile(d+"/GOAL.md", []byte("next goal"), 0644)
	git("add", "-A")
	git("commit", "-qm", "goal")
	later := time.Now().Add(time.Minute).Format("2006-01-02 15:04")
	os.WriteFile(d+"/openloop.log", []byte("  ◯ OPENLOOP  started 2000-01-01 00:00  rev x\n  ◯ OPENLOOP  started "+later+"  rev x\n"), 0644)
	now := time.Now().Unix() + 5 // the earlier goal's checks ran again during this goal, and pass
	latest := map[string]checkRun{"old1": {Pass: true, Time: now}, "old2": {Pass: true, Time: now}, "old3": {Pass: true, Time: now}}
	ms := goalMilestones(d, "M1: a\nM2: b\nM3: c\n", readChecks(d), latest)
	if ms[0].State != "active" || ms[1].State != "todo" || ms[2].State != "todo" {
		t.Fatalf("want only M1 active: %+v", ms)
	}
}

// qwengb 2026-12-17: helper checks tagged M3/M4 (ROMs downloaded, PNG compare works) passed before either milestone's own
// check existed, so both chips showed done while PLAN.md still had them open. An open plan item keeps it from done.
func TestOpenPlanItemKeepsMilestoneOpen(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(d+"/CHECKS.md", []byte("- **roms** (M3): `true`\n- **m2** (M2): `true`\n"), 0644)
	os.WriteFile(d+"/PLAN.md", []byte("- [x] M2 Info\n- [x] M3a Wire it\n- [ ] M3 Screenshot matches reference\n"), 0644)
	now := time.Now().Unix()
	ms := goalMilestones(d, "M2: info\nM3: screenshot\n", readChecks(d), map[string]checkRun{"roms": {Pass: true, Time: now}, "m2": {Pass: true, Time: now}})
	if ms[0].State != "done" || ms[1].State != "active" {
		t.Fatalf("want M2 done, M3 active (open in PLAN.md): %+v", ms)
	}
}

func TestLetteredMilestoneTicked(t *testing.T) {
	repo := t.TempDir()
	os.WriteFile(filepath.Join(repo, "PLAN.md"), []byte("- [x] M4c rework — gate as a whole (check: sh checks/G3M4.sh)\n- [x] M7a Autosave, rung 1\n- [ ] M7 Autosave — completes M7\n- [!] M1b-2 ask budget\n- [x] M1a skeleton\n"), 0o644)
	ms := goalMilestones(repo, "M1: a\nM4: b\nM7: c\n", nil, nil)
	got := ""
	for _, m := range ms {
		got += m.ID + "=" + m.State + " "
	}
	if !strings.Contains(got, "M4=done") || strings.Contains(got, "M7=done") || strings.Contains(got, "M1=done") {
		t.Fatalf("got %q", got)
	}
}
