package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openloop/internal/logx"
)

func TestCloseTickets(t *testing.T) {
	const two = "-> (T2) a; (T2) b"
	for name, c := range map[string]struct {
		ticket, plan, archive string
		want                  bool
	}{
		"all done":          {"- [~] T2 · goal change · urgent · d " + two, "- [x] (T2) a\n- [ ] M1 x (T20)\n", "- [x] (T2) b\n", true},
		"one open":          {"- [~] T2 · feature · low · d " + two, "- [x] (T2) a\n- [ ] (T2) b\n", "- [x] (T2) c\n", false},
		"one blocked":       {"- [~] T2 · feature · low · d " + two, "- [x] (T2) a\n- [x] (T2) c\n- [!] (T2) b\n", "", false},
		"one missing":       {"- [~] T2 · feature · low · d " + two, "- [x] (T2) a\n", "", false},
		"items not named":   {"- [~] T2 · feature · low · d", "- [x] (T2) a\n", "", false},
		"not filed yet":     {"- [ ] T2 · feature · low · d " + two, "- [x] (T2) a\n- [x] (T2) b\n", "", false},
		"bug, not replayed": {"- [~] T2 · bug · low · d " + two, "- [x] (T2) a\n- [x] (T2) b\n", "", false},
		"bug, replayed":     {"- [~] T2 · bug · low · d " + two, "- [x] (T2) a\n- [x] [ux] re-check (T2): b\n", "", true},
	} {
		repo, _ := gitRepo(t)
		body := "# Tickets\n\n" + c.ticket + "\n  text\n\n- [ ] T3 · bug · low · d\n  follow-up by the reporter: other\n"
		os.WriteFile(repo+"/TICKETS.md", []byte(body), 0644)
		os.WriteFile(repo+"/PLAN.md", []byte(c.plan), 0644)
		os.WriteFile(repo+"/PLAN-archive.md", []byte(c.archive), 0644)
		gitCommit(repo, "x")
		got := closeTickets(repo)
		b, _ := os.ReadFile(repo + "/TICKETS.md")
		if (len(got) == 1) != c.want || strings.Contains(string(b), "- [x] T2") != c.want || gitDirty(repo) || !strings.Contains(string(b), "- [ ] T3") {
			t.Errorf("%s: closed %v\n%s", name, got, b)
		}
	}
	// a follow-up from the person, through the real inbox path, keeps the ticket for the lead
	repo, _ := gitRepo(t)
	os.WriteFile(repo+"/TICKETS.md", []byte("- [~] T1 · feature · low · d -> (T1) a\n  text\n"), 0644)
	os.WriteFile(repo+"/PLAN.md", []byte("- [x] (T1) a\n"), 0644)
	if !editTicket(repo, "note", "T1", "also on the phone", logx.NewLogger(filepath.Join(t.TempDir(), "l"))) || closeTickets(repo) != nil {
		t.Error("a ticket with an unread follow-up was closed")
	}
}

// The lead ticks a ticket and also edits a source file: the ticket stays ticked, the source edit goes and is named.
func TestLeadKeepsItsPlanWhenItStrays(t *testing.T) {
	repo, _ := gitRepo(t)
	os.WriteFile(repo+"/PLAN.md", []byte("- [ ] M1 x\n"), 0644)
	os.WriteFile(repo+"/main.go", []byte("package main\n"), 0644)
	gitCommit(repo, "x")
	bin, logf := t.TempDir(), filepath.Join(t.TempDir(), "l")
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("OPENLOOP_MODEL_URL", "")
	t.Setenv("OPENLOOP_TRIAGE", "")
	os.WriteFile(bin+"/opencode", []byte("#!/bin/sh\ncase \"$*\" in *--help*) exit 0;; esac\ncat >/dev/null\ncd '"+repo+"'\necho hacked > main.go\necho new > stray.txt\necho '- [ ] M2 y' >> PLAN.md\n"), 0755)
	log := logx.NewLogger(logf)
	greens := triageEvery
	maybeTriage(repo, &greens, log)
	plan, _ := os.ReadFile(repo + "/PLAN.md")
	src, _ := os.ReadFile(repo + "/main.go")
	_, err := os.Stat(repo + "/stray.txt")
	l, _ := os.ReadFile(logf)
	if !strings.Contains(string(plan), "M2 y") || string(src) != "package main\n" || err == nil || gitDirty(repo) || leadIdle || !strings.Contains(string(l), "dropped its edits to main.go, stray.txt") {
		t.Fatalf("plan %q src %q stray %v idle %v log %s", plan, src, err, leadIdle, l)
	}
}
