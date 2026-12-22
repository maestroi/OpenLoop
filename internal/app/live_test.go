package app

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"openloop/internal/logx"
	"openloop/internal/ppm"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNotifyOnlyNotableLinesAndFormats(t *testing.T) {
	var got []string
	var ctypes []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, string(b))
		ctypes = append(ctypes, r.Header.Get("Content-Type"))
	}))
	defer srv.Close()
	l := logx.NewLogger(filepath.Join(t.TempDir(), "l"))
	l.Project = "cavenes"
	t.Setenv("OPENLOOP_NOTIFY_URL", srv.URL+"/api/webhooks/1/abc")
	l.Log("green: P1")               // not notable
	l.Log("increment: P2")           // not notable
	l.Log("attempt 2 failed: x")     // not yet
	l.Log("attempt 3 failed: stuck") // notable
	l.Log("blocked: P9 api_key=sk-abcdefghijklmnopqrstuvwxyz0123456789")
	if len(got) != 2 || !strings.Contains(got[0], `"content":"[cavenes] attempt 3 failed`) || ctypes[0] != "application/json" {
		t.Fatalf("discord post wrong: %q %q", got, ctypes)
	}
	if strings.Contains(got[1], "sk-abcdefghijklmnopqrstuvwxyz0123456789") {
		t.Fatalf("secret leaked into the notification: %s", got[1])
	}
	got, ctypes = nil, nil
	t.Setenv("OPENLOOP_NOTIFY_URL", srv.URL+"/topic") // ntfy-style: plain body
	l.Log("goal met (DONE + verify.sh green); stopping")
	if len(got) != 1 || !strings.HasPrefix(got[0], "[cavenes] goal met") || ctypes[0] != "text/plain" {
		t.Fatalf("plain post wrong: %q %q", got, ctypes)
	}
	t.Setenv("OPENLOOP_NOTIFY_URL", "")
	l.Log("blocked: nothing configured, must not panic")
	t.Setenv("OPENLOOP_NOTIFY_URL", "http://127.0.0.1:1/dead")
	l.Log("stuck: unreachable URL must not hang or panic")
}

func TestPPMToPNGAndEvidenceNames(t *testing.T) {
	raw := append([]byte("P6\n2 1\n255\n"), 255, 0, 0, 0, 255, 0)
	var out bytes.Buffer
	if err := ppm.ToPNG(bytes.NewReader(raw), &out); err != nil || !bytes.HasPrefix(out.Bytes(), []byte("\x89PNG")) {
		t.Fatalf("convert: %v", err)
	}
	if ppm.ToPNG(strings.NewReader("P6\n99999 1\n255\n"), io.Discard) == nil || ppm.ToPNG(strings.NewReader("junk"), io.Discard) == nil {
		t.Fatal("bad ppm must be refused")
	}
	for _, bad := range []string{"../x.txt", "a/../b.txt", ".git/b.txt", "a/b/c/d.txt", "x.sh", ".png", "x.txt.sh", ""} {
		if evidenceNameRe.MatchString(bad) {
			t.Errorf("%q must not be servable", bad)
		}
	}
}

func TestLiveStateAndEventHook(t *testing.T) {
	repo := t.TempDir()
	os.MkdirAll(filepath.Join(repo, ".git"), 0755)
	writeLive(repo, liveState{Role: "increment", Updated: time.Now().Unix(), Tools: 3})
	if ls, ok := readLive(repo); !ok || ls.Role != "increment" || ls.Tools != 3 {
		t.Fatalf("live: %+v %v", ls, ok)
	}
	writeLive(repo, liveState{Role: "old", Updated: time.Now().Add(-time.Hour).Unix()})
	if _, ok := readLive(repo); ok {
		t.Fatal("a stale live file must not show")
	}
	ev := `{"type":"tool_use","part":{"tool":"bash","state":{"status":"completed","input":{"command":"ls"}}}}
{"type":"step_finish","timestamp":3000,"part":{"tokens":{"input":10,"output":6,"cache":{"read":500}}}}
`
	n, last := 0, ""
	readEvents(strings.NewReader(ev), logx.NewLogger(filepath.Join(t.TempDir(), "l")), nil, func(s *stats) {
		s.onEvent = func(s *stats) { n++; last = strings.Join(s.calls, "|") }
	})
	if n != 2 || !strings.HasPrefix(last, "bash ") {
		t.Fatalf("hook: n=%d last=%q", n, last)
	}
	sec := `{"type":"tool_use","part":{"tool":"bash","state":{"input":{"command":"curl -H 'Authorization: Bearer abcdef1234567890' api_key=sk-zzzzzzzzzzzzzzzzzzzz"}}}}` + "\n"
	readEvents(strings.NewReader(sec), logx.NewLogger(filepath.Join(t.TempDir(), "l")), nil, func(s *stats) {
		s.onEvent = func(s *stats) { last = strings.Join(s.calls, "|") }
	})
	long := `{"type":"tool_use","part":{"tool":"bash","state":{"input":{"command":"` + strings.Repeat("x", 60) + ` api_key=sk-yyyyyyyyyyyyyyyyyyyy"}}}}` + "\n" // the secret straddles the 90-char cut
	readEvents(strings.NewReader(long), logx.NewLogger(filepath.Join(t.TempDir(), "l")), nil, func(s *stats) {
		s.onEvent = func(s *stats) { last = strings.Join(s.calls, "|") }
	})
	if strings.Contains(last, "sk-yyyy") {
		t.Fatalf("truncation exposed a secret: %q", last)
	}
	if strings.Contains(last, "abcdef1234567890") || strings.Contains(last, "sk-zzzz") {
		t.Fatalf("secret in the live calls: %q", last)
	}
}

func inboxRepo(t *testing.T) string {
	repo := t.TempDir()
	for _, c := range [][]string{{"init", "-q"}, {"checkout", "-q", "-b", "openloop/test"}} {
		exec.Command("git", append([]string{"-C", repo}, c...)...).Run()
	}
	os.WriteFile(repo+"/PLAN.md", []byte("# plan\n- [x] A1. done\n- [ ] B1. first\n- [ ] B2. second\n"), 0644)
	exec.Command("git", "-C", repo, "add", "-A").Run()
	exec.Command("git", "-C", repo, "commit", "-qm", "init").Run()
	return repo
}

func TestInboxValidationAndApply(t *testing.T) {
	repo := inboxRepo(t)
	for _, bad := range []inboxItem{{"hint", "../x", "t"}, {"hint", "B1", ""}, {"add", "", "two\nlines"}, {"skip", "a b", ""}, {"skip", "-x", ""}, {"rm", "B1", "x"}, {"hint", "B1", strings.Repeat("x", 5000)}} {
		if queueInbox(repo, bad) == nil {
			t.Errorf("%+v must be rejected", bad)
		}
	}
	if inboxCount(repo) != 0 {
		t.Fatal("rejected items must not be queued")
	}
	for _, it := range []inboxItem{{"hint", "B1", "edit line 60 only; token=sk-abcdefghijklmnopqrstuvwxyz0123456789"}, {"add", "", "Z0. urgent thing"}, {"skip", "B2", ""}} {
		if err := queueInbox(repo, it); err != nil {
			t.Fatal(err)
		}
	}
	if inboxCount(repo) != 3 || !first(applyInbox(repo, logx.NewLogger(filepath.Join(t.TempDir(), "l")))) || inboxCount(repo) != 0 {
		t.Fatal("inbox not applied and emptied")
	}
	plan, _ := os.ReadFile(repo + "/PLAN.md")
	lines := strings.Split(string(plan), "\n")
	if lines[2] != "- [ ] Z0. urgent thing" || !strings.Contains(string(plan), "- [!] B2. second") || !strings.Contains(string(plan), "- [ ] B1. first") {
		t.Fatalf("plan wrong:\n%s", plan)
	}
	h, _ := os.ReadFile(repo + "/HINTS.md")
	if !strings.Contains(string(h), "## B1 (from the web UI)") || strings.Contains(string(h), "sk-abcdefghijklmnopqrstuvwxyz0123456789") {
		t.Fatalf("hint wrong: %s", h)
	}
	if gitDirty(repo) {
		t.Fatal("applying the inbox must leave a clean, committed tree")
	}
	if c, r := applyInbox(repo, logx.NewLogger(filepath.Join(t.TempDir(), "l"))); c || r {
		t.Fatal("empty inbox must be a no-op")
	}
	// a ticket lands in TICKETS.md (not the plan: the lead places it), clears DONE, asks for a re-plan, and blocks DONE until closed
	os.WriteFile(repo+"/DONE", []byte("x"), 0644)
	for _, it := range []inboxItem{{"bug", "urgent", "Br8kout draws one brick\nexpected a wall"}, {"feature", "", "SUPER-CHIP"}} {
		if err := queueInbox(repo, it); err != nil {
			t.Fatal(err)
		}
	}
	planBefore, _ := os.ReadFile(repo + "/PLAN.md")
	if c, r := applyInbox(repo, logx.NewLogger(filepath.Join(t.TempDir(), "l"))); !c || !r {
		t.Fatal("ticket not applied as a re-plan")
	}
	tk, _ := os.ReadFile(repo + "/TICKETS.md")
	plan, _ = os.ReadFile(repo + "/PLAN.md")
	if !strings.Contains(string(tk), "- [ ] T1 · bug · urgent · ") || !strings.Contains(string(tk), "\n  expected a wall") || !strings.Contains(string(tk), "- [ ] T2 · feature · normal · ") || string(plan) != string(planBefore) {
		t.Fatalf("tickets/plan wrong:\n%s\n%s", tk, plan)
	}
	if _, err := os.Stat(repo + "/DONE"); err == nil || openTickets(repo) != 2 {
		t.Fatal("DONE must go and both tickets count as open")
	}
	os.WriteFile(repo+"/DONE", []byte("x"), 0644)
	if goalMet(repo, logx.NewLogger(filepath.Join(t.TempDir(), "l"))) {
		t.Fatal("open tickets must block DONE")
	}
	// the reporter's note on a closed ticket reopens it (the fix did not work for them), clears DONE and asks for a re-plan
	tk, _ = os.ReadFile(repo + "/TICKETS.md")
	os.WriteFile(repo+"/TICKETS.md", []byte(strings.Replace(string(tk), "- [ ] T1 ", "- [x] T1 ", 1)), 0644)
	gitCommit(repo, "close T1")
	queueInbox(repo, inboxItem{"note", "T1", "still broken in kitty"})
	if c, r := applyInbox(repo, logx.NewLogger(filepath.Join(t.TempDir(), "l"))); !c || !r {
		t.Fatal("a note on a closed ticket must reopen it and re-plan")
	}
	tk, _ = os.ReadFile(repo + "/TICKETS.md")
	if !strings.Contains(string(tk), "- [ ] T1 ") || !strings.Contains(string(tk), "reopened by the reporter: still broken in kitty") {
		t.Fatalf("T1 not reopened:\n%s", tk)
	}
	if _, err := os.Stat(repo + "/DONE"); err == nil {
		t.Fatal("a reopened ticket must clear DONE")
	}
	for _, bad := range []inboxItem{{"feature", "", ""}, {"bug", "asap", "x"}} {
		if queueInbox(repo, bad) == nil {
			t.Fatalf("%v must be rejected", bad)
		}
	}
	// follow-ups: note, urgency, wontfix on an existing ticket; bad ids rejected
	for _, bad := range []inboxItem{{"note", "B1", "x"}, {"urgency", "T1", "asap"}, {"wontfix", "T99", ""}, {"note", "T1", ""}} {
		if queueInbox(repo, bad) == nil {
			t.Fatalf("%v must be rejected", bad)
		}
	}
	if err := queueInbox(repo, inboxItem{"note", "T1", "also on FX65"}); err != nil {
		t.Fatal(err)
	}
	if err := queueInbox(repo, inboxItem{"urgency", "T2", "urgent"}); err != nil {
		t.Fatal(err)
	}
	if !first(applyInbox(repo, logx.NewLogger(filepath.Join(t.TempDir(), "l")))) {
		t.Fatal("note/urgency not applied")
	}
	tk, _ = os.ReadFile(repo + "/TICKETS.md")
	if !strings.Contains(string(tk), "\n  follow-up by the reporter: also on FX65") || !strings.Contains(string(tk), "T2 · feature · urgent ·") {
		t.Fatalf("note/urgency wrong:\n%s", tk)
	}
	if openTickets(repo) != 2 {
		t.Fatal("note/urgency must leave tickets open")
	}
	if err := queueInbox(repo, inboxItem{"wontfix", "T1", "out of scope"}); err != nil {
		t.Fatal(err)
	}
	if !first(applyInbox(repo, logx.NewLogger(filepath.Join(t.TempDir(), "l")))) {
		t.Fatal("wontfix not applied")
	}
	tk, _ = os.ReadFile(repo + "/TICKETS.md")
	if !strings.Contains(string(tk), "- [x] T1 · bug · urgent ·") || !strings.Contains(string(tk), "wontfix: out of scope") || openTickets(repo) != 1 {
		t.Fatalf("wontfix wrong:\n%s", tk)
	}
}

func first(a, _ bool) bool { return a }

func TestDashboardShowsEvidenceLiveAndServesImages(t *testing.T) {
	repo := inboxRepo(t)
	ev := filepath.Join(repo, ".git", "openloop-evidence")
	os.MkdirAll(ev, 0755)
	os.WriteFile(filepath.Join(ev, "evidence.txt"), []byte("evidence: 12 distinct colours"), 0644)
	os.WriteFile(filepath.Join(ev, "frame.ppm"), append([]byte("P6\n1 1\n255\n"), 1, 2, 3), 0644)
	os.WriteFile(filepath.Join(ev, "evil.sh"), []byte("x"), 0644)
	h := serveHandler([]string{repo}, "")
	get := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		r.Host = "localhost:8080"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	name := filepath.Base(repo)
	proof := get("/api/projects/" + name + "/proof").Body.String()
	if !strings.Contains(proof, `"frame.ppm"`) || !strings.Contains(proof, `"evidence.txt"`) || strings.Contains(proof, "evil.sh") {
		t.Fatalf("evidence not listed properly: %s", proof)
	}
	img := "/evidence?p=" + name + "&f="
	if w := get(img + "frame.ppm"); w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || !strings.HasPrefix(w.Body.String(), "\x89PNG") {
		t.Fatalf("png: %d %s", w.Code, w.Header().Get("Content-Type"))
	}
	os.WriteFile(filepath.Join(repo, "secret.txt"), []byte("TOPSECRET"), 0644)
	os.Symlink(filepath.Join(repo, "secret.txt"), filepath.Join(ev, "link.txt"))
	if w := get(img + "link.txt"); w.Code == 200 || strings.Contains(w.Body.String(), "TOPSECRET") {
		t.Fatalf("symlink followed: %d", w.Code)
	}
	if strings.Contains(get("/api/projects/"+name).Body.String(), "TOPSECRET") || strings.Contains(get("/api/projects/"+name+"/proof").Body.String(), "TOPSECRET") {
		t.Fatal("symlink content shown by the API")
	}
	for _, f := range []string{"evil.sh", "../PLAN.md", "missing.png"} {
		if w := get(img + f); w.Code == 200 {
			t.Errorf("%s must not be served", f)
		}
	}
	if w := get("/evidence?p=nope&f=frame.ppm"); w.Code == 200 {
		t.Error("unknown project must not serve")
	}
}

func TestInboxAndRestartAPI(t *testing.T) {
	c, f := newTestCtl(t)
	if _, err := c.create("alpha", brief, "", "p1/m#medium"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.inbox("alpha", apiBody{Kind: "hint", ID: "B1", Text: "do x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.inbox("alpha", apiBody{Kind: "bogus"}); err == nil {
		t.Fatal("bad kind must be rejected")
	}
	if _, err := c.inbox("../x", apiBody{Kind: "skip", ID: "B1"}); err == nil {
		t.Fatal("bad project must be rejected")
	}
	if inboxCount(filepath.Join(c.Root, "alpha")) != 1 {
		t.Fatal("item not queued")
	}
	if _, err := c.restart("alpha"); err != nil || !f.active["alpha"] { // stopped -> just starts
		t.Fatalf("restart of a stopped project: %v", err)
	}
	if res, err := c.restart("alpha"); err != nil || !strings.Contains(res["message"].(string), "Restarted") {
		t.Fatalf("restart of a running project: %v %v", res, err)
	}
}

// OL-08: an item was removed before it was read; now it goes only after its commit, is applied once even when it
// survives a crash right after that commit, a half-written item is never read, and an unreadable one is kept aside.
func TestInboxSurvivesCrashes(t *testing.T) {
	repo := inboxRepo(t)
	log := logx.NewLogger(filepath.Join(t.TempDir(), "l"))
	if err := queueInbox(repo, inboxItem{"hint", "B1", "look at line 60"}); err != nil {
		t.Fatal(err)
	}
	dir := gitSub(repo, "openloop-inbox")
	name := inboxItems(repo)[0]
	keep, _ := os.ReadFile(filepath.Join(dir, name))
	os.WriteFile(filepath.Join(dir, "9.json.tmp"), []byte(`{"kind":"hi`), 0644) // a writer still at work
	os.WriteFile(filepath.Join(dir, "1.json"), []byte(`not json`), 0644)
	applyInbox(repo, log)
	os.WriteFile(filepath.Join(dir, name), keep, 0644) // as if the process died after the commit, before the removal
	applyInbox(repo, log)
	if h, _ := os.ReadFile(repo + "/HINTS.md"); strings.Count(string(h), "look at line 60") != 1 {
		t.Fatalf("applied %d times:\n%s", strings.Count(string(h), "look at line 60"), h)
	}
	if _, err := os.Stat(filepath.Join(dir, "1.json.bad")); err != nil {
		t.Fatal("an unreadable item must be kept aside")
	}
	if _, err := os.Stat(filepath.Join(dir, "9.json.tmp")); err != nil {
		t.Fatal("a half-written item must be left alone")
	}
	if inboxCount(repo) != 0 {
		t.Fatalf("left: %v", inboxItems(repo))
	}
}

// A split item's id has hyphens (M1b-2); skipping it must leave its siblings alone.
func TestInboxSteersSplitItems(t *testing.T) {
	repo := inboxRepo(t)
	os.WriteFile(repo+"/PLAN.md", []byte("# plan\n- [ ] M1b. parent\n- [ ] M1b-2: split\n- [ ] M1b-2c. deeper\n"), 0644)
	gitCommit(repo, "plan")
	for _, it := range []inboxItem{{"hint", "M1b-2", "look here"}, {"skip", "M1b-2", ""}} {
		if err := queueInbox(repo, it); err != nil {
			t.Fatal(err)
		}
	}
	applyInbox(repo, logx.NewLogger(filepath.Join(t.TempDir(), "l")))
	plan, _ := os.ReadFile(repo + "/PLAN.md")
	if string(plan) != "# plan\n- [ ] M1b. parent\n- [!] M1b-2: split\n- [ ] M1b-2c. deeper\n" {
		t.Fatalf("plan wrong:\n%s", plan)
	}
	if h, _ := os.ReadFile(repo + "/HINTS.md"); !strings.Contains(string(h), "## M1b-2 (from the web UI)") {
		t.Fatalf("hint wrong: %s", h)
	}
}
