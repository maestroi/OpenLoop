package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"openloop/internal/logx"
)

func TestMilestoneCheckReadsShellQuotes(t *testing.T) {
	for item, want := range map[string]string{
		"- [ ] M1 x (check: `go test ./...`)":                                        "go test ./...",
		"- [ ] M1 x (check: go test ./... )":                                         "go test ./...",
		"- [ ] M1 x (check: `cmd` prints what it's told (OK))":                       "cmd",
		"- [ ] M1 it's old (check: `a`) and now (check: `b`)":                        "b",
		"- [ ] M1 x (check: `sh -c '(exit 0)' && f(){ :; }; case a in a) f;; esac`)": "sh -c '(exit 0)' && f(){ :; }; case a in a) f;; esac",
		"- [ ] M1 x (check: `gate 'All print `Passed` (check: ./che' 'b (the'`)":     "gate 'All print `Passed` (check: ./che' 'b (the'",
		"- [ ] M1 x (check: `gate \"it's (b\" 'c'\\''d'`)":                           "gate \"it's (b\" 'c'\\''d'",
		"- [ ] M1 x (check: `grep -q 'a.*(b by' F`)":                                 "grep -q 'a.*(b by' F",
		"- [ ] M1 x (check: it's fine)":                                              "it's fine",
		"- [ ] fix: no check":                                                        "",
	} {
		if got := milestoneCheck(item); got != want {
			t.Errorf("%s\n got %q\nwant %q", item, got, want)
		}
	}
}

// The whole way a failed final check goes: filed as an item, read back, run by sh, and closed by a retirement. OpenGB's
// repairs failed at every one of these steps in turn (2026-12-23).
func TestAFailedFinalCheckCanAlwaysBeFiledReadAndClosed(t *testing.T) {
	repo := t.TempDir()
	exec.Command("git", "-C", repo, "init", "-q", "-b", "main").Run()
	items := []string{
		"M3a Wire the whole stack (the CLI is a stub today) end to end, really (check: `false 1`)",
		"M3b The PPU draws acid2's \"picture\": real $HOME tiles and shades appear (check: `false 2`)",
		"M5b All 11 individual CPU tests print `Passed` (check: `false 3`)",
		"(T4-c) fix (urgent): kitty *help* line \\ drawn in two pieces (half (check: `false 4 | grep -q '^(x'`)",
	}
	var plan string
	for _, it := range items {
		plan += "- [x] " + it + "\n"
	}
	plan += "- [x] regression [ci]: GitHub CI fails (check: `/x/openloop ci`)\n"
	os.WriteFile(repo+"/PLAN.md", []byte(plan), 0644)
	os.WriteFile(repo+"/CHECKS.md", []byte("- **new**: `true`\n"), 0644)
	gitCommit(repo, "base")
	failed := failingChecks(repo)
	if len(failed) != len(items) {
		t.Fatalf("four checks fail and `openloop ci` is the gate's own step: %v", failed)
	}
	queueGateFailures(repo, failed)
	text, _ := os.ReadFile(repo + "/PLAN.md")
	var item string
	for _, l := range strings.Split(string(text), "\n") {
		if strings.HasPrefix(l, "- [ ]") {
			item = l
		}
	}
	cmd := milestoneCheck(item)
	if why := unreadableCheck("", item, cmd); why != "" {
		t.Fatal(why)
	}
	out, err := exec.Command("sh", "-c", strings.Replace(cmd, selfExe()+" gate", `printf '%s\n'`, 1)).Output()
	names := strings.Split(strings.TrimSpace(string(out)), "\n")
	if err != nil || len(names) != len(failed) {
		t.Fatalf("sh must hand the gate each name: %v %q from %s", err, names, cmd)
	}
	if f := failingChecks(repo, append([]string{}, names...)...); len(f) != len(items) {
		t.Fatalf("each name must find its check: %v", f)
	}
	var notes string
	for i, n := range names {
		if i == 0 { // written before names lost their punctuation
			n = "plan M3a Wire the whole stack (the CLI is a stub today) end to end"
			n = n[:min(len(n), 65)]
		}
		notes += "- **" + n + "** retired (superseded by new): GOAL.md\n"
	}
	os.WriteFile(repo+"/CHECKS.md", []byte("- **new**: `true`\n"+notes), 0644)
	gitCommit(repo, "retire")
	if f := failingChecks(repo, append(names, "plan regression [ci]: GitHub CI fails (check: `/x/openloop ci`)")...); len(f) != 0 {
		t.Fatalf("retired by name, each is closed: %v\n%s", f, badRetirements(repo, ""))
	}
	if why := closeGuard(repo, gitHead(repo), "HEAD~1", logx.NewLogger(filepath.Join(t.TempDir(), "l"))); why != "" {
		t.Fatal(why)
	}
}

func TestAnUnreadableCheckGoesToTheLead(t *testing.T) {
	for item, bad := range map[string]bool{
		"- [ ] a (check: `true`)": false, "- [ ] fix: a": false,
		"- [ ] a (check: `gate 'x`)": true, "- [ ] a (check: ": true, "- [ ] a (check: `if true; then`)": true,
	} {
		if got := unreadableCheck("", item, milestoneCheck(item)) != ""; got != bad {
			t.Errorf("%s: unreadable=%v", item, got)
		}
	}
	if unreadableCheck("ux", "- [ ] a (check: ", "") != "" {
		t.Error("a play has no check to run")
	}
}

// OpenGB 2026-12-23: the repair was right and was thrown away. It gave the old item's command a named check, after which
// the old name was "no such check", and its two retirements were taken for naming nothing.
func TestAnItemWhoseCommandGetsANamedCheckCanStillClose(t *testing.T) {
	repo := t.TempDir()
	exec.Command("git", "-C", repo, "init", "-q", "-b", "main").Run()
	os.WriteFile(repo+"/PLAN.md", []byte("- [x] (T5) re-check (check: `test -f t5`)\n- [x] regression [ci]: red (check: `openloop ci`)\n"), 0644)
	old := "- **t5-ux**: `test -f t5`\n- **ci-local**: `true`\n"
	os.WriteFile(repo+"/CHECKS.md", []byte(old+"- **plan (T5) re-check (check: `test -f t5`)** retired (superseded by t5-ux): w\n- **plan regression [ci]: red (check: `openloop ci`)** retired (superseded by ci-local): w\n"), 0644)
	gitCommit(repo, "x")
	name := "plan T5 re-check check: test -f t5"
	if f := failingChecks(repo, name); len(f) != 1 || f[0].Name != "t5-ux" {
		t.Fatalf("the old name runs the check that has its command, and that fails: %v", f)
	}
	os.WriteFile(repo+"/t5", nil, 0644)
	if f := failingChecks(repo, name); len(f) != 0 {
		t.Fatalf("it passes now: %v", f)
	}
	if bad := badRetirements(repo, old); bad != "" {
		t.Fatalf("both retirements name a check the gate knows: %s", bad)
	}
	if f := failingChecks(repo, "plan never was"); len(f) != 1 {
		t.Fatalf("an unknown name still fails: %v", f)
	}
	// two items with one name (cut at 60 characters): both commands count
	long := strings.Repeat("same words ", 7)
	os.WriteFile(repo+"/PLAN.md", []byte("- [x] "+long+"one (check: `true`)\n- [x] "+long+"two (check: `false`)\n"), 0644)
	os.WriteFile(repo+"/CHECKS.md", []byte("- **a**: `true`\n- **b**: `false`\n- **z**: `test 1`\n"), 0644)
	name = planChecks(repo)[0].Name
	if f := failingChecks(repo, name); len(f) != 1 || f[0].Name != "b" {
		t.Fatalf("the second item's command must run too: %v", f)
	}
	os.WriteFile(repo+"/PLAN.md", []byte("- [x] old thing (check: `false`)\n"), 0644)
	os.WriteFile(repo+"/CHECKS.md", []byte("- **b**: `false`\n- **z**: `test 1`\n- **plan old thing (check: `x`)** retired (superseded by z): w\n- **plan old thing check: false** retired (superseded by z): w\n"), 0644)
	if bad := badRetirements(repo, ""); !strings.Contains(bad, `the check "b" has its command now`) {
		t.Fatalf("a retirement the gate ignores is reported: %s", bad)
	}
	os.WriteFile(repo+"/CHECKS.md", []byte("- **b**: `false`\n- **z**: `test 1`\n- **b** retired (superseded by z): w\n- **plan old thing check: false** retired (superseded by z): w\n"), 0644)
	if bad := badRetirements(repo, ""); bad != "" {
		t.Fatalf("both are retired, as the message asked: %s", bad)
	}
}
