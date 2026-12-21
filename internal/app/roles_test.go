package app

import (
	"strings"
	"testing"
)

func TestRoles(t *testing.T) {
	for line, want := range map[string]string{"P3. [ux] run it": "ux", "[devops] CI": "devops", "9a. normal [ux] later": "", "P4. fix ppu": "", "fix: [ux] frozen screen": "", "M14 [ux] Release play": "ux", "M2 [devops] CI": "devops"} {
		if got := roleOf(line); got != want {
			t.Errorf("roleOf(%q)=%q want %q", line, got, want)
		}
	}
	if roleGuard("ux", []string{"NOTES.md", "PLAN.md"}) != "" || roleGuard("ux", []string{"src/a.rs"}) == "" {
		t.Error("ux guard")
	}
	if roleGuard("devops", []string{".github/workflows/ci.yml", "README.md"}) != "" || roleGuard("devops", []string{"src/a.rs"}) == "" || roleGuard("devops", []string{"verify.sh"}) == "" {
		t.Error("devops guard")
	}
	if roleGuard("", []string{"src/a.rs"}) != "" {
		t.Error("no role, no guard")
	}
}

func TestUntick(t *testing.T) {
	base := "- [x] M9 keypad done\n- [ ] M12 [ux] play\n- [ ] fix: centre the screen\n"
	cur := "- [x] M9 keypad done — annotated by tester\n- [ ] M12 [ux] play\n- [x] fix: centre the screen — closed by tester\n- [x] [ux] re-check: new line\n"
	got, n := untick(base, cur)
	want := "- [x] M9 keypad done — annotated by tester\n- [ ] M12 [ux] play\n- [ ] fix: centre the screen — closed by tester\n- [ ] [ux] re-check: new line\n"
	if n != 2 || got != want {
		t.Errorf("untick: n=%d\n%s", n, got)
	}
}

func TestRecheckOnlyJudgesItsFixes(t *testing.T) {
	if !strings.Contains(rolePrompt("ux", "/r", "[ux] re-check: after the fixes", ""), "This is a re-check") || strings.Contains(rolePrompt("ux", "/r", "[ux] play the game", ""), "This is a re-check") {
		t.Error("re-check rule")
	}
}

func TestFixesFirst(t *testing.T) {
	plan := "- [x] M13 done\n- [ ] M14 [ux] final play\n  wrapped\n- [ ] fix: speed\n  more\n- [ ] fix: score\n- [ ] [ux] re-check: the fixes\n- [ ] later item"
	got, n := fixesFirst("- [x] M13 done\n- [ ] M14 [ux] final play\n  wrapped\n- [ ] later item", plan, 1)
	want := "- [x] M13 done\n- [ ] fix: speed\n  more\n- [ ] fix: score\n- [ ] M14 [ux] final play\n  wrapped\n- [ ] later item"
	if n != 2 || got != want {
		t.Errorf("n=%d\n%s", n, got)
	}
}

func TestDevopsReleasePrep(t *testing.T) {
	if !strings.Contains(rolePrompt("devops", "/r", "[devops] Release prep: README covers every feature", ""), "This is the release prep") ||
		strings.Contains(rolePrompt("devops", "/r", "[devops] CI and release pipeline", ""), "This is the release prep") {
		t.Fatal("the release prep instructions go to the release prep item only")
	}
	if roleOf("[devops] Release prep: docs") != "devops" {
		t.Fatal("the release prep item runs as devops")
	}
}
