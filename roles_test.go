package main

import "testing"

func TestRoles(t *testing.T) {
	for line, want := range map[string]string{"P3. [ux] run it": "ux", "[devops] CI": "devops", "9a. normal [ux] later": "", "P4. fix ppu": ""} {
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
