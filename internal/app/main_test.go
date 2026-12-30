package app

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"openloop/internal/logx"
	"openloop/internal/redact"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestMain gives git a committer identity: CI runners have none, and gitCommit makes real commits.
func TestMain(m *testing.M) {
	os.Setenv("OPENCODE_CONFIG", "/nonexistent/opencode.json") // tests must never read the developer's real config
	for _, k := range []string{"GIT_AUTHOR_NAME", "GIT_COMMITTER_NAME"} {
		os.Setenv(k, "openloop-test")
	}
	for _, k := range []string{"GIT_AUTHOR_EMAIL", "GIT_COMMITTER_EMAIL"} {
		os.Setenv(k, "test@example.invalid")
	}
	home, _ := os.MkdirTemp("", "openloop-home") // backupRepo writes under $HOME
	os.Setenv("HOME", home)
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}

func TestBackupRestore(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "proj")
	os.MkdirAll(repo, 0755)
	exec.Command("git", "-C", repo, "init", "-q", "-b", "openloop/x").Run()
	exec.Command("git", "-C", repo, "remote", "add", "origin", "https://example.invalid/r.git").Run()
	os.WriteFile(repo+"/PLAN.md", []byte("- [ ] a\n"), 0644)
	t.Setenv("OPENLOOP_REMOTE", "none") // no real push; the backup still runs
	gitCommit(repo, "one")
	os.RemoveAll(repo)
	restoreBackup(repo)
	b, _ := exec.Command("git", "-C", repo, "symbolic-ref", "--short", "HEAD").Output()
	u, _ := exec.Command("git", "-C", repo, "remote", "get-url", "origin").Output()
	if _, err := os.Stat(repo + "/PLAN.md"); err != nil || strings.TrimSpace(string(b)) != "openloop/x" || strings.TrimSpace(string(u)) != "https://example.invalid/r.git" {
		t.Fatalf("branch %q url %q err %v", b, u, err)
	}
}

func TestBackupPathPerCheckout(t *testing.T) {
	a, b := filepath.Join(t.TempDir(), "proj"), filepath.Join(t.TempDir(), "proj")
	if backupPath(a) == backupPath(b) || backupPath(a) != backupPath(a+"/") {
		t.Fatalf("same-named checkouts must not share a backup: %s %s", backupPath(a), backupPath(b))
	}
}

func TestEmptyPlanDetection(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "PLAN.md")
	os.WriteFile(p, []byte("# PLAN\n\n- [x] done\n"), 0644)
	line, _, err := nextIncrement(p)
	if err != nil {
		t.Fatal(err)
	}
	if line != "" {
		t.Fatalf("expected empty, got %q", line)
	}
}

func TestBlockedSkippedAndResetRestores(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	p := filepath.Join(dir, "PLAN.md")
	os.WriteFile(p, []byte("- [ ] a\n- [ ] b\n"), 0644)
	run("init", "-q")
	run("-c", "user.name=t", "-c", "user.email=t@t", "add", "-A")
	run("-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "init")
	head := gitHead(dir)

	markBlocked(p, 0)
	if line, _, _ := nextIncrement(p); line != "b" {
		t.Fatalf("blocked item not skipped, got %q", line)
	}
	os.WriteFile(filepath.Join(dir, "junk.txt"), []byte("x"), 0644)
	if !gitDirty(dir) {
		t.Fatal("expected dirty")
	}
	gitReset(dir, head)
	if gitDirty(dir) {
		t.Fatal("reset left tree dirty")
	}
	if line, _, _ := nextIncrement(p); line != "a" {
		t.Fatalf("reset should restore PLAN.md, got %q", line)
	}
}

func TestReadEventsStats(t *testing.T) {
	ev := `{"type":"step_start","timestamp":1000}
{"type":"tool_use","part":{"state":{"status":"completed"}}}
{"type":"step_finish","timestamp":3000,"part":{"tokens":{"input":10,"output":60,"cache":{"read":50000}}}}
{"type":"step_start","timestamp":3000}
{"type":"step_finish","timestamp":5000,"part":{"tokens":{"input":9000,"output":60,"cache":{"read":0}}}}
`
	st := readEvents(strings.NewReader(ev), logx.NewLogger(filepath.Join(t.TempDir(), "l")), nil)
	if st.steps != 2 || st.tools != 1 || st.compactions != 1 || st.peakCtx != 50010 || st.outTok != 120 {
		t.Fatalf("bad stats: %+v", st)
	}
	if !strings.Contains(st.String(), "30 tok/s gen") {
		t.Fatalf("tok/s wrong: %s", st)
	}
}

func TestReadEventsCtxCap(t *testing.T) {
	ev := `{"type":"step_finish","part":{"tokens":{"input":90000}}}
{"type":"step_finish","part":{"tokens":{"input":101000}}}
{"type":"step_finish","part":{"tokens":{"input":120000}}}
`
	stops := 0
	st := readEvents(strings.NewReader(ev), logx.NewLogger(filepath.Join(t.TempDir(), "l")), func() { stops++ }, func(s *stats) { s.ctxCap = 100_000 })
	if stops != 1 || !selfAbort(st.lastErr) || !strings.Contains(st.lastErr, "101.0k") {
		t.Fatalf("stops %d, lastErr %q", stops, st.lastErr)
	}
}

// the handoff needs the session id and the reply text (opencode streams text as deltas); a tool call in a handoff stops it.
func TestReadEventsHandoff(t *testing.T) {
	ev := `{"type":"step_start","sessionID":"ses_1"}
{"type":"text","sessionID":"ses_1","part":{"text":"disp waits "}}
{"type":"text","sessionID":"ses_1","part":{"text":"for vblank"}}
{"type":"tool_use","sessionID":"ses_1","part":{"tool":"read","state":{"status":"completed","input":{}}}}
`
	stops := 0
	st := readEvents(strings.NewReader(ev), logx.NewLogger(filepath.Join(t.TempDir(), "l")), func() { stops++ }, func(s *stats) { s.noEditLimit = 1 })
	if st.sessionID != "ses_1" || st.text != "disp waits for vblank" || stops != 1 {
		t.Fatalf("id %q text %q stops %d", st.sessionID, st.text, stops)
	}
}

func TestBranchAndPush(t *testing.T) {
	dir, remote := t.TempDir(), t.TempDir()
	git := func(d string, args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", d, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
		return string(out)
	}
	git(remote, "init", "-q", "--bare")
	git(dir, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "a"), []byte("1"), 0644)
	git(dir, "add", "-A")
	git(dir, "commit", "-qm", "init")
	git(dir, "remote", "add", "origin", remote)

	b := ensureBranch(dir)
	if !strings.HasPrefix(b, "openloop/") {
		t.Fatalf("branch = %q", b)
	}
	os.WriteFile(filepath.Join(dir, "b"), []byte("2"), 0644)
	gitCommit(dir, "feat")
	if got := git(remote, "branch", "--list", b); got != "" {
		t.Fatalf("a commit alone must not publish (OL-05): %q", got)
	}
	gitPush(dir) // between items
	if got := git(remote, "branch", "--list", b); !strings.Contains(got, b) {
		t.Fatalf("branch not pushed: %q", got)
	}

	// someone else moved the remote branch: the loop never overwrites it, though a fetch moved its tracking ref too
	other := t.TempDir()
	git(other, "clone", "-q", "-b", b, remote, ".")
	os.WriteFile(filepath.Join(other, "theirs"), []byte("x"), 0644)
	git(other, "add", "-A")
	git(other, "commit", "-qm", "theirs")
	git(other, "push", "-q", "origin", b)
	git(dir, "fetch", "-q", "origin")
	theirs := strings.TrimSpace(git(remote, "rev-parse", b))
	git(dir, "commit", "-q", "--amend", "-m", "rewritten")
	gitPush(dir)
	if got := strings.TrimSpace(git(remote, "rev-parse", b)); got != theirs {
		t.Fatal("overwrote a commit someone else pushed")
	}

	// a session committed a secret itself: nothing is published while it is in the outgoing history
	git(dir, "reset", "-q", "--hard", "origin/"+b)
	os.WriteFile(filepath.Join(dir, ".env"), []byte("TOKEN=x"), 0644)
	git(dir, "add", "-f", ".env")
	git(dir, "commit", "-qm", "session commit")
	os.WriteFile(publishedPath(dir), []byte(b+" "+theirs+"\n"), 0644) // the lease allows it: only the secret blocks
	gitPush(dir)
	if got := strings.TrimSpace(git(remote, "rev-parse", b)); got != theirs {
		t.Fatal("pushed history carrying .env")
	}
	if got := git(remote, "branch", "--list", "main"); got != "" {
		t.Fatalf("main must not be pushed: %q", got)
	}
}

// OL-04: a session that runs `git checkout main` must not leave the loop committing and resetting on main.
func TestKeepBranchReturnsToTheWorkBranch(t *testing.T) {
	dir := t.TempDir()
	exec.Command("git", "-C", dir, "init", "-q", "-b", "main").Run()
	os.WriteFile(filepath.Join(dir, "a"), []byte("1"), 0644)
	gitCommit(dir, "base")
	b := ensureBranch(dir)
	exec.Command("git", "-C", dir, "checkout", "-q", "main").Run()
	workBranch = b
	defer func() { workBranch = "" }()
	gitCommit(dir, "nothing") // a sink puts it back before acting
	if cur := currentBranch(dir); cur != b {
		t.Fatalf("on %q, want %q", cur, b)
	}
}

func TestSecretsNotCommittedAndNotesRedacted(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
		return string(out)
	}
	git("init", "-q")
	os.WriteFile(filepath.Join(dir, "ok.txt"), []byte("1"), 0644)
	os.WriteFile(filepath.Join(dir, ".env"), []byte("API_KEY=abc"), 0644)
	gitCommit(dir, "x")
	if files := git("ls-tree", "-r", "--name-only", "HEAD"); strings.Contains(files, ".env") || !strings.Contains(files, "ok.txt") {
		t.Fatalf("committed files: %q", files)
	}
	for _, in := range []string{`FAIL api_key=abc123`, `token: abc123`, `{"api_key": "abc123"}`, `Authorization: Bearer abc123`, `git clone https://user:abc123@host/x`, `password='abc123'`, `password="abc123 and more"`, `secret: 'abc123 x y'`, `{"token":"abc123 x"}`} {
		if got := redact.Redact(in); strings.Contains(got, "abc123") {
			t.Fatalf("not redacted: %q -> %q", in, got)
		}
		if got := redact.Redact(in); strings.Contains(got, " and more") || strings.Contains(got, " x y") || strings.Contains(got, "abc123 x") {
			t.Fatalf("tail of quoted value leaked: %q -> %q", in, got)
		}
	}
	// odd filename (quoted by git without -z) must still be caught
	os.WriteFile(filepath.Join(dir, "ünï.pem"), []byte("k"), 0644)
	gitCommit(dir, "y")
	if files := git("-c", "core.quotePath=false", "ls-tree", "-r", "--name-only", "HEAD"); strings.Contains(files, ".pem") {
		t.Fatalf("pem committed: %q", files)
	}
}

func TestLogExcludedLocally(t *testing.T) {
	dir := t.TempDir()
	exec.Command("git", "-C", dir, "init", "-q").Run()
	excludeLog(dir)
	excludeLog(dir) // idempotent
	os.WriteFile(filepath.Join(dir, "openloop.log"), []byte("x"), 0644)
	if gitDirty(dir) {
		t.Fatal("openloop.log should be invisible to git")
	}
}

func TestLogNeverCommittedEvenWithoutExclude(t *testing.T) {
	dir := t.TempDir()
	exec.Command("git", "-C", dir, "init", "-q").Run() // note: no excludeLog
	os.WriteFile(filepath.Join(dir, "ok.txt"), []byte("1"), 0644)
	os.WriteFile(filepath.Join(dir, "openloop.log"), []byte("log"), 0644)
	gitCommit(dir, "x")
	out, _ := exec.Command("git", "-C", dir, "ls-tree", "-r", "--name-only", "HEAD").Output()
	if strings.Contains(string(out), "openloop.log") || !strings.Contains(string(out), "ok.txt") {
		t.Fatalf("committed: %q", out)
	}
}

func TestFindGoalCaseInsensitive(t *testing.T) {
	dir := t.TempDir()
	if g := findGoal(dir); g != "GOAL.md" {
		t.Fatalf("default = %q", g)
	}
	os.WriteFile(filepath.Join(dir, "goals.md"), []byte("x"), 0644)
	if g := findGoal(dir); g != "goals.md" {
		t.Fatalf("got %q", g)
	}
}

func TestGoalMetTrustsDoneOnlyIfVerifyPasses(t *testing.T) {
	dir := t.TempDir()
	exec.Command("git", "-C", dir, "init", "-q").Run()
	log := logx.NewLogger(filepath.Join(t.TempDir(), "l"))
	os.WriteFile(filepath.Join(dir, "verify.sh"), []byte("exit 1\n"), 0644)
	if goalMet(dir, log) {
		t.Fatal("no DONE file: must not be met")
	}
	os.WriteFile(filepath.Join(dir, "DONE"), []byte("trust me"), 0644)
	if goalMet(dir, log) {
		t.Fatal("DONE with failing verify must not count")
	}
	if _, err := os.Stat(filepath.Join(dir, "DONE")); err == nil {
		t.Fatal("false DONE should be removed")
	}
	os.WriteFile(filepath.Join(dir, "verify.sh"), []byte("exit 0\n"), 0644)
	os.WriteFile(filepath.Join(dir, "GOAL.md"), []byte("# Goal\n"), 0644)
	os.WriteFile(filepath.Join(dir, "PLAN.md"), []byte("# Plan\n"), 0644)
	gitCommit(dir, "goal")
	os.WriteFile(filepath.Join(dir, "DONE"), []byte("ok"), 0644)
	if goalMet(dir, log) {
		t.Fatal("DONE without a TRY-IT.md for the person must not count")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "PLAN.md")); !strings.Contains(string(b), "regression [try-it]: write TRY-IT.md") {
		t.Fatalf("no TRY-IT.md item queued: %s", b)
	}
	os.WriteFile(filepath.Join(dir, "TRY-IT.md"), []byte("1. run it\n"), 0644)
	os.WriteFile(filepath.Join(dir, "PLAN.md"), []byte("# Plan\n"), 0644)
	gitCommit(dir, "try it")
	os.WriteFile(filepath.Join(dir, "DONE"), []byte("ok"), 0644)
	if !goalMet(dir, log) {
		t.Fatal("DONE with passing verify and a current TRY-IT.md should count")
	}
	os.WriteFile(filepath.Join(dir, "GOAL.md"), []byte("# Next goal\n"), 0644)
	gitCommit(dir, "next goal")
	if tryItCurrent(dir) {
		t.Fatal("a TRY-IT.md older than GOAL.md is the last goal's")
	}
}

func TestVerifyReportsFailure(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "verify.sh"), []byte("exit 3\n"), 0644)
	if _, err := verify(dir); err == nil {
		t.Fatal("expected failure for exit 3")
	}
}

func TestAbortsAfterMaxCompactions(t *testing.T) {
	var ev strings.Builder
	for i := 0; i < maxCompactions; i++ { // each pair: big ctx, then a drop
		ev.WriteString(`{"type":"step_finish","part":{"tokens":{"input":100000,"output":1}}}` + "\n")
		ev.WriteString(`{"type":"step_finish","part":{"tokens":{"input":9000,"output":1}}}` + "\n")
	}
	stopped := 0
	readEvents(strings.NewReader(ev.String()), logx.NewLogger(filepath.Join(t.TempDir(), "l")), func() { stopped++ })
	if stopped != 1 {
		t.Fatalf("stop called %d times, want 1", stopped)
	}
}

func TestErrorEventCaptured(t *testing.T) {
	ev := `{"type":"error","error":{"type":"output-limit","message":"truncated"}}` + "\n"
	st := readEvents(strings.NewReader(ev), logx.NewLogger(filepath.Join(t.TempDir(), "l")), nil)
	if st.lastErr != "output-limit: truncated" {
		t.Fatalf("lastErr = %q", st.lastErr)
	}
}

func TestTimeoutFor(t *testing.T) {
	if timeoutFor("increment") != incrementTimeout || timeoutFor("refine") != sessionTimeout {
		t.Fatal("wrong timeouts")
	}
}

func TestModelRouting(t *testing.T) {
	old := ladder
	defer func() { ladder = old }()
	ladder = parseLadder("p/low, p/xhigh")
	if modelFor("increment", 0) != "p/low" || modelFor("increment", 1) != "p/xhigh" || modelFor("increment", 5) != "p/xhigh" {
		t.Fatal("increment should climb the ladder and stay on top")
	}
	if modelFor("refine", 0) != "p/xhigh" || modelFor("bug-hunt", 0) != "p/xhigh" || modelFor("split", 0) != "p/xhigh" {
		t.Fatal("planning and bug-hunt use the top rung")
	}
	t.Setenv("OPENLOOP_MODEL_PLAN", "p/plan")
	if modelFor("refine", 0) != "p/plan" || modelFor("bug-hunt", 0) != "p/xhigh" {
		t.Fatal("OPENLOOP_MODEL_PLAN overrides planning roles only")
	}
	if len(parseLadder("")) != 1 {
		t.Fatal("default ladder has one model")
	}
}

func TestRetriesAbortAsInfra(t *testing.T) {
	ev := strings.Repeat(`{"type":"retry","error":{"type":"provider.transport","message":"ECONNREFUSED"}}`+"\n", maxRetries)
	stopped := 0
	st := readEvents(strings.NewReader(ev), logx.NewLogger(filepath.Join(t.TempDir(), "l")), func() { stopped++ })
	if stopped != 1 || !strings.HasPrefix(st.lastErr, "provider.") {
		t.Fatalf("stopped=%d lastErr=%q", stopped, st.lastErr)
	}
}

func TestNoVisionIsNotAnOutage(t *testing.T) {
	defer func(m string) { noVision, sessionModel = false, m }(sessionModel)
	sessionModel = "" // an earlier test's session leaves its model here
	ev := `{"type":"retry","error":{"type":"provider.internal","message":"image input is not supported - hint: provide the mmproj"}}` + "\n"
	stopped := 0
	st := readEvents(strings.NewReader(ev), logx.NewLogger(filepath.Join(t.TempDir(), "l")), func() { stopped++ })
	if stopped != 1 || !noVision || strings.HasPrefix(st.lastErr, "provider.") {
		t.Fatalf("stopped=%d noVision=%v lastErr=%q", stopped, noVision, st.lastErr)
	}
}

func TestThinkTokensCounted(t *testing.T) {
	ev := `{"type":"step_start","timestamp":1000}` + "\n" +
		`{"type":"step_finish","timestamp":2000,"part":{"tokens":{"input":10,"output":500,"reasoning":400}}}` + "\n"
	st := readEvents(strings.NewReader(ev), logx.NewLogger(filepath.Join(t.TempDir(), "l")), nil)
	if st.think != 400 || !strings.Contains(st.String(), "think 400") {
		t.Fatalf("think=%d %s", st.think, st)
	}
}

func TestThrashDetected(t *testing.T) {
	call := `{"type":"tool_use","part":{"tool":"shell","state":{"status":"completed","input":{"command":"cargo test"}}}}` + "\n"
	stopped := 0
	if readEvents(strings.NewReader(strings.Repeat(call, 10)), logx.NewLogger(filepath.Join(t.TempDir(), "l")), func() { stopped++ }); stopped != 0 {
		t.Fatalf("identical calls in a row (a poll) stopped the session")
	}
	var ev strings.Builder // varied reads, never an edit
	for i := 0; i < maxNoEditing; i++ {
		fmt.Fprintf(&ev, `{"type":"tool_use","part":{"tool":"read","state":{"input":{"filePath":"f%d"}}}}`+"\n", i)
	}
	stopped = 0
	readEvents(strings.NewReader(ev.String()), logx.NewLogger(filepath.Join(t.TempDir(), "l")), func() { stopped++ })
	if stopped != 1 {
		t.Fatalf("no-edit run: stopped=%d", stopped)
	}
	ev.Reset() // an edit every 10 calls is fine
	for i := 0; i < 200; i++ {
		tool := "read"
		if i%10 == 0 {
			tool = "edit"
		}
		fmt.Fprintf(&ev, `{"type":"tool_use","part":{"tool":"%s","state":{"input":{"n":%d}}}}`+"\n", tool, i)
	}
	stopped = 0
	readEvents(strings.NewReader(ev.String()), logx.NewLogger(filepath.Join(t.TempDir(), "l")), func() { stopped++ })
	if stopped != 0 {
		t.Fatal("healthy session aborted")
	}
}

func TestDecide(t *testing.T) {
	cases := []struct {
		attempts, rungs           int
		tooBig, split, splittable bool
		want                      action
	}{
		{1, 2, false, false, true, retry},   // wrong answer: climb
		{1, 2, true, false, true, doSplit},  // blew its budget: split at once
		{2, 2, false, false, true, doSplit}, // every rung failed
		{1, 2, true, true, true, retry},     // already split, rungs left
		{2, 2, true, true, true, block},
		{1, 1, false, true, true, block},
		{1, 2, true, false, false, retry}, // too deep to split: top rung first
		{2, 2, true, false, false, block}, // ...then block, never split again
	}
	for _, c := range cases {
		if got := decide(c.attempts, c.rungs, c.tooBig, c.split, c.splittable); got != c.want {
			t.Errorf("%+v: got %v", c, got)
		}
	}
}

func TestCanSplit(t *testing.T) {
	for line, want := range map[string]bool{"6. fix": true, "5c.2. fix": true, "7b.3b. x": true, "7b.3b.2b. x": true, "7b.3b.2b.1. x": false, "7b.3b.2b.2b.2b. x": false, "2.12c-iii x": true, "2.12c-iii-d x": false, "2.12c-iii-d-5d-i-1a-2b-c-4a x": false, "no id here": true} {
		if canSplit(line) != want {
			t.Errorf("canSplit(%q) != %v", line, want)
		}
	}
}

func TestReviewVerdict(t *testing.T) {
	dir := t.TempDir()
	if reviewVerdict(dir) != "" {
		t.Fatal("no REJECT file must accept")
	}
	os.WriteFile(filepath.Join(dir, "REJECT"), []byte("edited expected values\n"), 0644)
	if got := reviewVerdict(dir); got != "edited expected values" {
		t.Fatalf("got %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "REJECT")); err == nil {
		t.Fatal("REJECT must be removed")
	}
	os.WriteFile(filepath.Join(dir, "REJECT"), nil, 0644)
	if reviewVerdict(dir) == "" {
		t.Fatal("empty REJECT still rejects")
	}
}

func TestReviewSkippedWithoutDiff(t *testing.T) {
	dir := t.TempDir()
	exec.Command("git", "-C", dir, "init", "-q").Run()
	exec.Command("git", "-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "i").Run()
	if why := review(dir, gitHead(dir), "x", logx.NewLogger(filepath.Join(t.TempDir(), "l"))); why != "" {
		t.Fatal(why) // would try to start opencode if it didn't skip
	}
}

func TestHasCodeChange(t *testing.T) {
	if hasCodeChange([]string{"PLAN.md", "NOTES.md", ""}) || !hasCodeChange([]string{"PLAN.md", "src/a.rs", ""}) {
		t.Fatal("bookkeeping-only diffs must not count")
	}
}

func TestSelfAbortNotInfra(t *testing.T) {
	if !selfAbort("thrashing: same shell call 4 times in a row") || !selfAbort("aborted after 3 context compactions") || selfAbort("provider.transport: x") || selfAbort("") {
		t.Fatal("selfAbort misclassifies")
	}
}

func TestTreePrintAndUntracked(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) {
		exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...).Run()
	}
	git("init", "-q")
	git("commit", "-q", "--allow-empty", "-m", "i")
	head := gitHead(dir)
	a := treePrint(dir, head)
	os.WriteFile(filepath.Join(dir, "REJECT"), []byte("why"), 0644) // the verdict files must not count as a modification
	os.WriteFile(filepath.Join(dir, "QA-PASS"), []byte("ok"), 0644)
	if treePrint(dir, head) != a {
		t.Fatal("REJECT changed the fingerprint")
	}
	os.WriteFile(filepath.Join(dir, "new.rs"), []byte("x"), 0644)
	if !hasCodeChange(changedFiles(dir, head)) {
		t.Fatal("untracked file must count as a code change")
	}
	b := treePrint(dir, head)
	os.WriteFile(filepath.Join(dir, "new.rs"), []byte("y"), 0644)
	if b == a || treePrint(dir, head) == b {
		t.Fatal("fingerprint must change with untracked content")
	}
}

func TestWaitForModel(t *testing.T) {
	var up atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !up.Load() {
			w.WriteHeader(503)
		} else if r.URL.Path == "/v1/models" {
			w.WriteHeader(401) // alive but wants a key: still counts as up
		}
	}))
	defer srv.Close()
	t.Setenv("OPENLOOP_MODEL_URL", srv.URL+"/v1")
	oldW, oldP := modelWait, modelPoll
	defer func() { modelWait, modelPoll = oldW, oldP }()
	modelWait, modelPoll = 300*time.Millisecond, 20*time.Millisecond
	log := logx.NewLogger(filepath.Join(t.TempDir(), "l"))
	if waitForModel("p/m", log) {
		t.Fatal("503 server must time out")
	}
	go func() { time.Sleep(100 * time.Millisecond); up.Store(true) }()
	modelWait = 2 * time.Second
	if !waitForModel("p/m", log) {
		t.Fatal("should come back")
	}
}

func TestModelURLFromConfig(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "c.json")
	os.WriteFile(cfg, []byte(`{"provider":{"qwen":{"options":{"baseURL":"http://xtx:8002/v1","apiKey":"s"}}}}`), 0644)
	t.Setenv("OPENCODE_CONFIG", cfg)
	if got := modelURL("qwen/caveling#xhigh"); got != "http://xtx:8002/v1" {
		t.Fatalf("got %q", got)
	}
	if modelURL("other/x") != "" {
		t.Fatal("unknown provider must not wait")
	}
}

// A gateway answers for every model it knows; whether ours can take requests is its "ready", which it tells only with the key.
func TestModelUpBehindGateway(t *testing.T) {
	t.Setenv("OPENLOOP_MODEL_URL", "")
	t.Setenv("GW_KEY", "s3")
	status, body, auth := 200, "", ""
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		w.WriteHeader(status)
		io.WriteString(w, body)
	})
	srv, other := httptest.NewServer(h), httptest.NewServer(h)
	defer srv.Close()
	defer other.Close()
	cfg := filepath.Join(t.TempDir(), "c.json")
	os.WriteFile(cfg, []byte(`{"provider":{"gw":{"options":{"baseURL":"`+srv.URL+`/v1","apiKey":"{env:GW_KEY}"},"models":{"desk":{"id":"glimmer-4090"}}}}}`), 0644)
	t.Setenv("OPENCODE_CONFIG", cfg)
	list := `{"data":[{"id":"glimmer","ready":true},{"id":"glimmer-4090","ready":false},{"id":"plain"}]}`
	for _, c := range []struct {
		model, body string
		status      int
		want        bool
	}{
		{"gw/glimmer#high", list, 200, true},
		{"gw/desk", list, 200, false}, // found by the name the config sends
		{"gw/plain", list, 200, true},
		{"gw/unlisted", list, 200, true},
		{"gw/desk", "not json", 200, true},
		{"gw/desk", "", 401, true},
		{"gw/desk", "404 page not found", 404, false},
		{"gw/desk", "", 502, false},
	} {
		status, body = c.status, c.body
		if got := modelUp(c.model); got != c.want {
			t.Errorf("%s with %d %q: up = %v", c.model, c.status, c.body, got)
		}
	}
	if auth != "Bearer s3" {
		t.Errorf("asked with %q", auth)
	}
	t.Setenv("OPENLOOP_MODEL_URL", other.URL+"/v1")
	if modelUp("gw/desk"); auth != "" {
		t.Error("the provider's key went to another address")
	}
}

func TestSummarizeCurrentRunOnly(t *testing.T) {
	logText := `[2026-12-07T10:00:00] branch: x
[2026-12-07T10:01:00] green: old
[2026-12-07T11:00:00] branch: x
[2026-12-07T11:01:00] increment: 7b. Fix it
[2026-12-07T11:02:00] green: a
[2026-12-07T11:03:00] attempt 1 failed: x
[2026-12-07T11:03:01] ABORT: thrashing
[2026-12-07T11:04:00] split [m] 1s | x
[2026-12-07T11:05:00] WARN compaction #1 (ctx 1 -> 2)`
	s := summarize(logText, "- [x] a\n- [ ] b\n- [!] c\n- [ ] d")
	if s.Green != 1 || s.Failed != 1 || s.Aborts != 1 || s.Splits != 1 || s.Compactions != 1 || s.Current != "7b. Fix it" ||
		s.Since != "2026-12-07T11:00:00" || s.Done != 1 || s.Open != 2 || s.Skipped != 1 {
		t.Fatalf("%+v", s)
	}
}

func TestServeTokenAndEscaping(t *testing.T) {
	dir := t.TempDir()
	exec.Command("git", "-C", dir, "init", "-q").Run()
	os.WriteFile(filepath.Join(dir, "openloop.log"), []byte("[2026-12-07T11:00:00] branch: x\n<script>alert(1)</script>\n"), 0644)
	srv := httptest.NewServer(serveHandler([]string{dir}, "tok"))
	defer srv.Close()
	api := srv.URL + "/api/projects/" + filepath.Base(dir)
	if r, _ := http.Get(api); r.StatusCode != 401 {
		t.Fatalf("no token: %d", r.StatusCode)
	}
	req, _ := http.NewRequest("GET", api, nil)
	req.Header.Set("Authorization", "Bearer tok")
	r, _ := http.DefaultClient.Do(req)
	body, _ := io.ReadAll(r.Body)
	if r.StatusCode != 200 || strings.Contains(string(body), "<script>") || !strings.Contains(string(body), `alert(1)`) {
		t.Fatalf("status %d, body not JSON-escaped: %s", r.StatusCode, body)
	}
}

func TestLoopbackHostOnly(t *testing.T) {
	for h, want := range map[string]bool{"127.0.0.1:8080": true, "localhost:80": true, "[::1]:8080": true, "localhost": true,
		"127.0.0.1.evil.com:80": false, "evil.com": false, "0.0.0.0:8080": false, ":8080": false, "192.168.1.5:80": false} {
		if isLoopbackHost(h) != want {
			t.Errorf("isLoopbackHost(%q) != %v", h, want)
		}
	}
	dir := t.TempDir()
	exec.Command("git", "-C", dir, "init", "-q").Run()
	req := httptest.NewRequest("GET", "http://evil.com/", nil) // rebinding: loopback IP, attacker Host
	w := httptest.NewRecorder()
	serveHandler([]string{dir}, "").ServeHTTP(w, req)
	if w.Code != 403 {
		t.Fatalf("foreign Host without token: %d", w.Code)
	}
	w = httptest.NewRecorder()
	serveHandler([]string{dir}, "").ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1:8080/", nil))
	if w.Code != 200 {
		t.Fatalf("loopback Host: %d", w.Code)
	}
}

func TestLoginFlow(t *testing.T) {
	dir := t.TempDir()
	exec.Command("git", "-C", dir, "init", "-q").Run()
	srv := httptest.NewServer(serveHandler([]string{dir}, "tok"))
	defer srv.Close()
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, _ := http.NewRequest("GET", srv.URL+"/login", nil)
	r, _ := noFollow.Do(req)
	body, _ := io.ReadAll(r.Body)
	r.Body.Close()
	html := string(body)
	if r.StatusCode != 200 || !strings.Contains(html, "font-size:16px") || !strings.Contains(html, "safe-area-inset") {
		t.Fatalf("login page should be mobile-safe (16px inputs, safe-area padding): %d %.200s", r.StatusCode, html)
	}
	req, _ = http.NewRequest("GET", srv.URL, nil)
	req.Header.Set("Accept", "text/html")
	if r, _ := noFollow.Do(req); r.StatusCode != 303 || r.Header.Get("Location") != "/login" {
		t.Fatalf("browser without cookie should go to /login: %d", r.StatusCode)
	}
	r, _ = noFollow.PostForm(srv.URL+"/login", url.Values{"token": {"wrong"}})
	if r.StatusCode != 401 || len(r.Cookies()) != 0 {
		t.Fatalf("bad token: %d cookies %v", r.StatusCode, r.Cookies())
	}
	r, _ = noFollow.PostForm(srv.URL+"/login", url.Values{"token": {"tok"}})
	cookies := r.Cookies()
	if r.StatusCode != 303 || len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].Value == "tok" {
		t.Fatalf("login: %d %v", r.StatusCode, cookies)
	}
	req, _ = http.NewRequest("GET", srv.URL, nil)
	req.AddCookie(cookies[0])
	if r, _ := noFollow.Do(req); r.StatusCode != 200 {
		t.Fatalf("with cookie: %d", r.StatusCode)
	}
	req, _ = http.NewRequest("GET", srv.URL, nil)
	req.AddCookie(&http.Cookie{Name: "openloop", Value: "tok"}) // the raw token is not the cookie value
	if r, _ := noFollow.Do(req); r.StatusCode != 401 {
		t.Fatalf("raw token as cookie must not work: %d", r.StatusCode)
	}
}

func TestHintFilesOnlyAndNoEditLimit(t *testing.T) {
	if !hintFilesOnly([]string{"HINTS.md", "NOTES.md", ""}) || hintFilesOnly([]string{"HINTS.md", "src/ppu.rs"}) {
		t.Fatal("investigator may only touch HINTS.md and NOTES.md")
	}
	var ev strings.Builder
	for i := 0; i < maxNoEditing+10; i++ {
		fmt.Fprintf(&ev, `{"type":"tool_use","part":{"tool":"read","state":{"input":{"n":%d}}}}`+"\n", i)
	}
	stopped := 0
	readEvents(strings.NewReader(ev.String()), logx.NewLogger(filepath.Join(t.TempDir(), "l")), func() { stopped++ }, func(s *stats) { s.noEditLimit = 1 << 30 })
	if stopped != 0 {
		t.Fatal("investigator sessions must not be aborted for reading")
	}
}

func TestMaybeCurateSkipsUntilNotesGrow(t *testing.T) {
	dir := t.TempDir()
	exec.Command("git", "-C", dir, "init", "-q").Run()
	log := logx.NewLogger(filepath.Join(t.TempDir(), "l"))
	os.WriteFile(filepath.Join(dir, "NOTES.md"), []byte("small"), 0644)
	var seen int64
	maybeCurate(dir, &seen, log) // would try to start opencode if it did not skip
	if seen != 0 {
		t.Fatalf("seen moved without a curation attempt: %d", seen)
	}
	t.Setenv("OPENLOOP_CURATE", "off")
	os.WriteFile(filepath.Join(dir, "NOTES.md"), []byte(strings.Repeat("x", curateAfter+1)), 0644)
	maybeCurate(dir, &seen, log)
	if seen != 0 {
		t.Fatal("OPENLOOP_CURATE=off must do nothing")
	}
	if !onlyTouches([]string{"LESSONS.md", ""}, "LESSONS.md") || onlyTouches([]string{"LESSONS.md", "a.rs"}, "LESSONS.md") {
		t.Fatal("onlyTouches wrong")
	}
}

func TestFilesEndpointWhitelist(t *testing.T) {
	dir := t.TempDir()
	exec.Command("git", "-C", dir, "init", "-q").Run()
	os.WriteFile(filepath.Join(dir, "PLAN.md"), []byte("- [x] done one\n- [ ] next <b>one</b>\n"), 0644)
	os.WriteFile(filepath.Join(dir, "NOTES.md"), []byte("a note\n"), 0644)
	os.WriteFile(filepath.Join(dir, "secret.txt"), []byte("TOPSECRET"), 0644)
	srv := httptest.NewServer(serveHandler([]string{dir}, ""))
	defer srv.Close()
	get := func(key string) (int, string) {
		req, _ := http.NewRequest("GET", srv.URL+"/api/projects/"+filepath.Base(dir)+"/files/"+key, nil)
		req.Host = "127.0.0.1"
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(r.Body)
		return r.StatusCode, string(b)
	}
	for _, key := range []string{"secret.txt", "..%2fsecret.txt", "%2e%2e%2fsecret.txt", "secret"} {
		if code, body := get(key); code == 200 || strings.Contains(body, "TOPSECRET") {
			t.Fatalf("%s: arbitrary files must never be served (%d)", key, code)
		}
	}
	if code, body := get("notes"); code != 200 || !strings.Contains(body, "a note") {
		t.Fatal("notes view wrong")
	}
	if code, body := get("plan"); code != 200 || !strings.Contains(body, "<b>one</b>") { // raw text, served as text/plain; the UI never renders it as HTML
		t.Fatal("plan must be served raw")
	}
}

func TestRecoverLeftover(t *testing.T) {
	mk := func(branch string, marker bool) string {
		dir := t.TempDir()
		g := func(args ...string) { exec.Command("git", append([]string{"-C", dir}, args...)...).Run() }
		g("init", "-q", "-b", "main")
		os.WriteFile(filepath.Join(dir, "a.txt"), []byte("1"), 0644)
		g("add", "-A")
		g("commit", "-qm", "i")
		g("checkout", "-q", "-b", branch)
		os.WriteFile(filepath.Join(dir, "a.txt"), []byte("dirty"), 0644)
		os.WriteFile(filepath.Join(dir, "new.txt"), []byte("x"), 0644)
		if marker {
			os.WriteFile(runMarker(dir), []byte("t"), 0644)
		}
		return dir
	}
	log := logx.NewLogger(filepath.Join(t.TempDir(), "l"))
	d := mk("openloop/2026-01-01", true)
	recoverLeftover(d, log)
	if gitDirty(d) {
		t.Fatal("marker + openloop branch + dirty: leftovers must be discarded")
	}
	d = mk("openloop/2026-01-01", false)
	recoverLeftover(d, log)
	if !gitDirty(d) {
		t.Fatal("no marker: a dirty tree is the human's, never discard")
	}
	d = mk("feature", true)
	recoverLeftover(d, log)
	if !gitDirty(d) {
		t.Fatal("not an openloop branch: never discard")
	}
}

func TestModelArgsForBothOpencodeGenerations(t *testing.T) {
	join := func(a []string) string { return strings.Join(a, " ") }
	cases := []struct{ style, model, want string }{
		{"suffix", "p/m#xhigh", "--model p/m#xhigh"},
		{"flag", "p/m#xhigh", "--model p/m --variant xhigh"},
		{"none", "p/m#xhigh", "--model p/m"},
		{"flag", "p/m", "--model p/m"},
		{"suffix", "p/m", "--model p/m"},
	}
	for _, c := range cases {
		if got := join(modelArgsFor(c.style, c.model)); got != c.want {
			t.Errorf("%s %s: got %q want %q", c.style, c.model, got, c.want)
		}
	}
	t.Setenv("OPENLOOP_VARIANT_STYLE", "flag")
	if detectVariantStyle() != "flag" {
		t.Fatal("override ignored")
	}
}

func TestReadVerdictRefusesSymlinks(t *testing.T) {
	dir := t.TempDir()
	secret := filepath.Join(dir, "secret")
	os.WriteFile(secret, []byte("api_key=hunter2hunter2"), 0600)
	v := filepath.Join(dir, "QA-PASS")
	os.Symlink(secret, v)
	if got := readVerdict(v); got != "" {
		t.Fatalf("symlink verdict was read: %q", got)
	}
	os.WriteFile(v, []byte("ran it\ntoken=abcdef123456 ok"), 0644)
	if got := readVerdict(v); strings.Contains(got, "abcdef123456") || !strings.Contains(got, "ran it") {
		t.Fatalf("verdict not redacted or lost: %q", got)
	}
	if _, err := os.Lstat(v); err == nil {
		t.Fatal("verdict file must be removed")
	}
}

func TestPauseOutageNeverGivesUp(t *testing.T) {
	outageWait = 0
	defer func() { outageWait = modelPoll; lastSessionErr = "" }()
	lastSessionErr = "provider.unreachable: model endpoint down"
	bad := 0
	for i := 0; i < 3*maxBad; i++ {
		if !pause(&bad, &logx.Logger{}) || bad != 0 {
			t.Fatalf("outage counted or gave up at %d (bad=%d)", i, bad)
		}
	}
}

func TestSessionLineCarriesID(t *testing.T) {
	st := &stats{start: time.Now(), sessionID: "ses_abc123"}
	got := sessionSummary("increment", "m/x", "1m", st)
	if !strings.HasSuffix(got, "| session ses_abc123") || !strings.HasPrefix(got, "increment [x] 1m | ") {
		t.Fatal(got)
	}
	if m := sessionIDRe.FindStringSubmatch(got); m == nil || m[1] != "ses_abc123" {
		t.Fatal(m)
	}
	if got = sessionSummary("increment", "m/x", "1m", &stats{start: time.Now()}); strings.Contains(got, "session") {
		t.Fatal(got)
	}
}

func TestKillGroupEndsChildrenHoldingThePipe(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", "sleep 30 & sleep 30") // like git -> sh -> ssh: a child keeps stdout open
	killGroup(cmd)
	start := time.Now()
	cmd.CombinedOutput()
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("Wait blocked %s after the timeout", d)
	}
}

// Items wrap and carry their check on the last line; DONE is refused while a closed item's own check fails, and that
// failure is queued as a regression item.
func TestGoalMetRunsWrappedItemChecks(t *testing.T) {
	dir := t.TempDir()
	exec.Command("git", "-C", dir, "init", "-q").Run()
	log := logx.NewLogger(filepath.Join(t.TempDir(), "l"))
	plan := "## Phase 3\n\n- [x] [M1] The workspace builds and the gate\n  is green.\n  (check: `test -f built`)\n\n- [ ] [M2] list\n"
	os.WriteFile(filepath.Join(dir, "PLAN.md"), []byte(plan), 0644)
	if got := milestoneCheck(itemBlock(filepath.Join(dir, "PLAN.md"), 2)); got != "test -f built" {
		t.Fatalf("wrapped check: got %q", got)
	}
	os.WriteFile(filepath.Join(dir, "verify.sh"), []byte("exit 0\n"), 0644)
	os.WriteFile(filepath.Join(dir, "DONE"), []byte("ok"), 0644)
	if goalMet(dir, log) {
		t.Fatal("DONE while a closed item's check fails must not count")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "PLAN.md")); !strings.Contains(string(b), "- [ ] regression [done-gate]: 1 check(s) fail at the DONE claim: `test -f built`") {
		t.Fatalf("failing check not queued:\n%s", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "PLAN.md")); strings.Contains(string(b), " gate`") || !strings.Contains(string(b), " gate '") {
		t.Fatalf("the regression must re-run only the failing checks, never the whole gate:\n%s", b)
	}
	os.WriteFile(filepath.Join(dir, "built"), nil, 0644)
	os.WriteFile(filepath.Join(dir, "PLAN.md"), []byte(plan), 0644)
	os.WriteFile(filepath.Join(dir, "TRY-IT.md"), []byte("1. run it\n"), 0644)
	gitCommit(dir, "try it")
	os.WriteFile(filepath.Join(dir, "DONE"), []byte("ok"), 0644)
	if !goalMet(dir, log) {
		t.Fatal("DONE with every check green should count")
	}
}

func TestStallWhileRetryingIsAnOutage(t *testing.T) {
	ev := `{"type":"step_finish","part":{"tokens":{"input":10,"output":5}}}
{"type":"retry","error":{"type":"provider.transport","message":"Timed out waiting for response headers"}}
`
	st := readEvents(strings.NewReader(ev), logx.NewLogger(filepath.Join(t.TempDir(), "l")), nil)
	if e := stallErr(st.pendingRetry); !strings.HasPrefix(e, "provider.") || selfAbort(e) {
		t.Fatalf("stall during a retried call must be an outage, got %q", e)
	}
	st = readEvents(strings.NewReader(ev+`{"type":"step_finish","part":{"tokens":{"input":10,"output":5}}}
`), logx.NewLogger(filepath.Join(t.TempDir(), "l")), nil)
	if e := stallErr(st.pendingRetry); !selfAbort(e) {
		t.Fatalf("a stall after the model recovered is the session's own (hung tool), got %q", e)
	}
}

func TestAcceptanceChecksSkipJournals(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(d+"/PLAN.md", []byte("- [x] a (check: `grep -q '^## x' NOTES.md`)\n- [x] b (check: `./checks/m1.sh`)\n"), 0644)
	cs := acceptanceChecks(d)
	if len(cs) != 1 || cs[0].Cmd != "./checks/m1.sh" {
		t.Fatalf("%+v", cs)
	}
}

func TestExeStampChanged(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "openloop")
	os.WriteFile(p, []byte("v1"), 0755)
	fi, _ := os.Stat(p)
	s := exeStamp{p, fi}
	if s.changed() {
		t.Fatal("unchanged binary reported as changed")
	}
	os.WriteFile(p+".new", []byte("v2"), 0755)
	os.Rename(p+".new", p) // what a deploy does
	if !s.changed() {
		t.Fatal("deployed binary not noticed")
	}
}

func TestReproduceAgainKeepsTheReportDropsTheCheck(t *testing.T) {
	got := reproduceAgain("reproduce (T2): Backspace needed before typing (check: tmux send-keys 'DIR' Enter)", "tmux send-keys 'DIR' Enter")
	if !strings.HasPrefix(got, "- [ ] regression [reproduce]: reproduce (T2): Backspace needed before typing -- ") {
		t.Fatalf("item: %q", got)
	}
	if strings.Contains(got, "(check:") || !strings.Contains(got, "one key at a time") || !strings.Contains(got, "fix item") {
		t.Fatalf("item: %q", got)
	}
}

// qwen8080 2026-12-14: the stall watchdog killed sessions waiting on a long `openloop gate` tool call.
func TestToolRunning(t *testing.T) {
	since := time.Now().Unix()
	c := exec.Command("sh", "-c", "sleep 5")
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	defer c.Process.Kill()
	if !toolRunning(os.Getpid(), since, false) {
		t.Fatal("a child started after the last event is a running tool")
	}
	if toolRunning(os.Getpid(), since+60, false) {
		t.Fatal("a child started before the last event is a long-lived helper, not a tool")
	}
}

// qwen8080 2026-12-14: a closed item checked by `openloop gate` made the gate start itself, three levels deep.
func TestAcceptanceChecksSkipTheGate(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "PLAN.md"), []byte("- [x] fix: ED path (check: `/home/openloop/.local/bin/openloop gate`)\n- [x] M1 boots (check: `./boot.sh`)\n"), 0644)
	cs := acceptanceChecks(dir)
	if len(cs) != 1 || cs[0].Cmd != "./boot.sh" {
		t.Fatalf("got %+v", cs)
	}
}

func TestBoundSSHKeepsTheDeployKey(t *testing.T) {
	t.Setenv("GIT_SSH_COMMAND", "ssh -i /k -o IdentitiesOnly=yes")
	boundSSH()
	boundSSH()
	if got := os.Getenv("GIT_SSH_COMMAND"); !strings.HasPrefix(got, "ssh -i /k -o IdentitiesOnly=yes -o BatchMode=yes") || strings.Count(got, "ConnectTimeout") != 1 {
		t.Fatalf("got %q", got)
	}
}

// qwen8080 2026-12-14: the gate reran every check (~13 minutes) on a tree that differed only in journals.
func TestGateSkipsChecksPassedOnTheSameSource(t *testing.T) {
	dir, runs := t.TempDir(), filepath.Join(t.TempDir(), "runs")
	exec.Command("git", "-C", dir, "init", "-q", "-b", "main").Run()
	os.WriteFile(filepath.Join(dir, "CHECKS.md"), []byte("- **count**: `echo x >> "+runs+"`\n"), 0644)
	os.WriteFile(filepath.Join(dir, "main.rs"), []byte("v1"), 0644)
	gitCommit(dir, "base")
	count := func() int { b, _ := os.ReadFile(runs); return strings.Count(string(b), "x") }
	failingChecks(dir)
	failingChecks(dir)
	if count() != 1 {
		t.Fatalf("same tree: ran %d times", count())
	}
	os.WriteFile(filepath.Join(dir, "NOTES.md"), []byte("journal"), 0644)
	gitCommit(dir, "notes")
	if failingChecks(dir); count() != 1 {
		t.Fatal("a journal edit made the check run again")
	}
	os.WriteFile(filepath.Join(dir, "main.rs"), []byte("v2"), 0644)
	gitCommit(dir, "code")
	if failingChecks(dir); count() != 2 {
		t.Fatal("a code change did not run the check again")
	}
	os.WriteFile(filepath.Join(dir, "main.rs"), []byte("v3 uncommitted"), 0644)
	if failingChecks(dir); count() != 3 {
		t.Fatal("a dirty tree used the cache")
	}
}

// The try-it item's check must agree with the DONE gate: a guide written for the previous goal does not pass.
func TestTryItCheckNeedsGuideAfterGoal(t *testing.T) {
	dir, _ := gitRepo(t)
	run := func(args ...string) {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", args, out)
		}
	}
	if got := milestoneCheck("- [ ] regression [try-it]: write it. (check: `" + tryItCheck + "`)"); got != tryItCheck {
		t.Fatalf("the plan line parses to %q", got)
	}
	pass := func() bool { c := exec.Command("sh", "-c", tryItCheck); c.Dir = dir; return c.Run() == nil }
	os.WriteFile(filepath.Join(dir, "TRY-IT.md"), []byte("old\n"), 0644)
	run("add", "TRY-IT.md")
	run("commit", "-qm", "guide")
	os.WriteFile(filepath.Join(dir, "GOAL.md"), []byte("new goal\n"), 0644)
	run("add", "GOAL.md")
	run("commit", "-qm", "goal")
	if pass() || tryItCurrent(dir) {
		t.Fatal("a guide older than GOAL.md passed")
	}
	os.WriteFile(filepath.Join(dir, "TRY-IT.md"), []byte("new\n"), 0644)
	run("commit", "-qam", "guide again")
	if !pass() || !tryItCurrent(dir) {
		t.Fatal("a guide newer than GOAL.md failed")
	}
}

func TestFastPlanChecksParse(t *testing.T) {
	var lines []string
	if n := strings.Count(fastPlan(nil), "- [ ]"); n != 2 || strings.Contains(fastPlan(nil), "[checks]") {
		t.Fatalf("with the solo's checks the plan is the play and release prep, got %d items", n)
	}
	for _, l := range strings.Split(fastPlan([]string{"M2", "M4"}), "\n") {
		if strings.HasPrefix(l, "- [ ]") {
			lines = append(lines, l)
		}
	}
	if len(lines) != 3 {
		t.Fatalf("want 3 items, got %d", len(lines))
	}
	if got := milestoneCheck(lines[0]); got != "" || roleOf(strings.TrimPrefix(lines[0], "- [ ] ")) != "ux" {
		t.Fatalf("the first play has no check and is a tester's: %q %q", got, roleOf(strings.TrimPrefix(lines[0], "- [ ] ")))
	}
	if milestoneCheck(lines[1]) != "" || !strings.HasPrefix(lines[1], "- [ ] "+coverageItem+" for M2, M4.") {
		t.Fatalf("wrong coverage item: %q", lines[1])
	}
	if got := milestoneCheck(lines[2]); got != fastReleaseCheck {
		t.Fatalf("release prep parses to %q", got)
	}
}

func TestPremiseFalseSpotted(t *testing.T) {
	for _, s := range []string{"premise false: the 28-move string is not a solution", "## The filed fix item's premise is false — the engine does not corrupt state"} {
		if !premiseFalseRe.MatchString(s) {
			t.Fatalf("missed %q", s)
		}
	}
	if premiseFalseRe.MatchString("fixed the premise check; all tests pass") {
		t.Fatal("a normal reply counts as disputed")
	}
}

func TestInsertAbove(t *testing.T) {
	p := filepath.Join(t.TempDir(), "PLAN.md")
	os.WriteFile(p, []byte("# P\n- [x] a\n- [ ] [devops] b\n- [ ] c\n"), 0644)
	if !insertAbove(p, "[devops] b", "- [ ] fix: x") || insertAbove(p, "nope", "- [ ] fix: y") {
		t.Fatal("insertAbove result")
	}
	if b, _ := os.ReadFile(p); string(b) != "# P\n- [x] a\n- [ ] fix: x\n- [ ] [devops] b\n- [ ] c\n" {
		t.Fatalf("got %q", b)
	}
}

// qwen8080 2026-12-16: the full gate took 1h, so a done-gate regression that ran it spent its whole session waiting.
func TestGateRunsOnlyTheNamedChecks(t *testing.T) {
	dir := t.TempDir()
	exec.Command("git", "-C", dir, "init", "-q", "-b", "main").Run()
	os.WriteFile(filepath.Join(dir, "CHECKS.md"), []byte("- **ok**: `true`\n- **bad one**: `false`\n"), 0644)
	gitCommit(dir, "base")
	if f := failingChecks(dir, "ok"); len(f) != 0 {
		t.Fatalf("named ok: %v", f)
	}
	if f := failingChecks(dir, "bad one"); len(f) != 1 {
		t.Fatalf("named bad: %v", f)
	}
	if f := failingChecks(dir, "ok", "missing"); len(f) != 1 || f[0].Name != "missing" {
		t.Fatalf("a missing name must fail, not pass by running nothing: %v", f)
	}
	os.WriteFile(filepath.Join(dir, "CHECKS.md"), []byte("- **ok**: `true`\n- **old**: `false`\n- **old** retired (superseded by ok): GOAL.md says so\n"), 0644)
	gitCommit(dir, "retire")
	failingChecks(dir, "ok") // the retirement holds once its superseding check has passed
	if f := failingChecks(dir, "old"); len(f) != 0 {
		t.Fatalf("a retired name stays closable: %v", f)
	}
}

// qwenban run F 2026-12-16: on the fast plan no milestone is `- [x]`, so the first play filed none of the gaps it found.
func TestFastPlayFilesFixes(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "PLAN.md"), []byte(fastPlan(nil)), 0644)
	if p := rolePrompt("ux", dir, "[ux] re-check: the flicker fix", ""); !strings.Contains(p, recheckBudget) || strings.Contains(p, fullPlayBudget) {
		t.Fatal("a re-check keeps the first play's budget")
	}
	if p := rolePrompt("ux", dir, "[ux] First play", ""); !strings.Contains(p, fullPlayBudget) {
		t.Fatal("the first play lost its budget")
	}
	if p := rolePrompt("ux", dir, "[ux] First play", ""); !strings.Contains(p, fastFixRule) || strings.Contains(p, "Fix items are only for milestones already closed") {
		t.Fatal("fast plan: the tester must file fixes, with no closed-milestone rule left to contradict it")
	}
	os.WriteFile(filepath.Join(dir, "PLAN.md"), []byte("- [ ] M1 x\n"), 0644)
	if p := rolePrompt("ux", dir, "[ux] First play", ""); strings.Contains(p, "counts as closed") || !strings.Contains(p, closedOnlyRule) {
		t.Fatal("normal plan keeps the closed-milestone rule")
	}
}

func TestUnitOfCgroup(t *testing.T) {
	for cg, want := range map[string]string{
		"0::/user.slice/user-1001.slice/user@1001.service/app.slice/openloop@qwenban.service\n":     "openloop@qwenban.service",
		"0::/user.slice/user-1001.slice/user@1001.service/app.slice/openloop-bench-qwenban.service": "openloop-bench-qwenban.service",
		"0::/user.slice/user-1000.slice/session-3.scope\n":                                          "",
		"0::/user.slice/user-1001.slice/user@1001.service\n":                                        "",
	} {
		if got, user := unitOfCgroup(cg); got != want || (got != "" && !user) {
			t.Errorf("%q: got %q user=%v", cg, got, user)
		}
	}
	if unitStillActive("deactivating") || !unitStillActive("active") {
		t.Fatal("stop must end us, a stray signal must not")
	}
}

func TestRestoreProtectedKeepsTheRest(t *testing.T) {
	dir := t.TempDir()
	exec.Command("git", "-C", dir, "init", "-q", "-b", "main").Run()
	os.WriteFile(filepath.Join(dir, "GOAL.md"), []byte("BYE returns to the shell\n"), 0644)
	gitCommit(dir, "goal")
	base := gitHead(dir)
	os.WriteFile(filepath.Join(dir, "GOAL.md"), []byte("BYE returns to CP/M\n"), 0644)
	os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0644)
	gitCommit(dir, "solo")
	if put := restoreProtected(dir, base); len(put) != 1 || put[0] != "GOAL.md" {
		t.Fatalf("put back %v", put)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "GOAL.md")); string(b) != "BYE returns to the shell\n" || gitDirty(dir) {
		t.Fatalf("GOAL.md %q, dirty %v", b, gitDirty(dir))
	}
	if _, err := os.Stat(filepath.Join(dir, "main.go")); err != nil {
		t.Fatal("the solo's other work was lost")
	}
	base = gitHead(dir)
	os.WriteFile(filepath.Join(dir, "goal.md"), []byte("a second goal\n"), 0644) // created under another case
	gitCommit(dir, "solo 2")
	if put := restoreProtected(dir, base); len(put) != 1 || put[0] != "goal.md" {
		t.Fatalf("put back %v", put)
	}
	if _, err := os.Stat(filepath.Join(dir, "goal.md")); err == nil || gitDirty(dir) {
		t.Fatal("a goal file the session created must be removed")
	}
}

func TestSessionCommandScope(t *testing.T) {
	if n, a := sessionCommand(nil, "opencode", "run", "-x"); n != "opencode" || strings.Join(a, " ") != "run -x" {
		t.Fatalf("no scope: got %s %v", n, a)
	}
	n, a := sessionCommand([]string{"-p", "MemoryMax=75%"}, "opencode", "run", "-x")
	if n != "systemd-run" || strings.Join(a, " ") != "--user --scope --quiet --collect -p MemoryMax=75% -- env DBUS_SESSION_BUS_ADDRESS=disabled: opencode run -x" {
		t.Fatalf("scope: got %s %v", n, a)
	}
}

func TestSplitsInLogCountsSinceLastGreen(t *testing.T) {
	log := "[t] split [m] 1s\n[t] green: M1 x\n[t] split [m] 2s\n[t] increment: y\n[t] split [m] 3s\n"
	if n := splitsInLog(log); n != 2 {
		t.Fatalf("got %d, want 2", n)
	}
	if splitsInLog("[t] split [m]\n") != 1 || splitsInLog("") != 0 {
		t.Fatal("no green yet: every split counts")
	}
}

func TestReleaseSessionDeletesItsSlot(t *testing.T) {
	got := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got <- r.Method + " " + r.URL.Path }))
	defer srv.Close()
	t.Setenv("OPENLOOP_MODEL_URL", srv.URL+"/v1")
	releaseSession("desk/glimmer", "ses_abc")
	if g := <-got; g != "DELETE /v1/sessions/ses_abc" {
		t.Fatalf("got %q", g)
	}
}

func TestVisionlessSparesUXModel(t *testing.T) {
	old := noVision
	noVision = true
	defer func() { noVision = old }()
	t.Setenv("OPENLOOP_MODEL_UX", "qwen4/qwen4-35b-a3b")
	if !visionless("glimmer-desk/glimmer15") || visionless("qwen4/qwen4-35b-a3b") {
		t.Fatal("only the ux model may read images")
	}
}

// A text-only reviewer (Glimmer) beside a builder that reads images (Qwen4): the note goes to the reviewer only, also
// when the model itself says so mid-session.
func TestBlindIsPerModel(t *testing.T) {
	oldBlind, oldModel := blind, sessionModel
	defer func() { blind, sessionModel = oldBlind, oldModel }()
	blind = parseBlind("desk/glimmer, x/y#high")
	if !visionless("desk/glimmer#low") || !visionless("x/y") || visionless("qwen4/q") || visionless("") {
		t.Fatalf("listed models only: %v", blind)
	}
	blind, sessionModel = parseBlind(""), "desk/glimmer"
	ev := `{"type":"retry","error":{"type":"provider.internal","message":"image input is not supported - hint: provide the mmproj"}}` + "\n"
	st := readEvents(strings.NewReader(ev), logx.NewLogger(filepath.Join(t.TempDir(), "l")), func() {})
	if st.endReason != "no_vision" || noVision || !visionless("desk/glimmer") || visionless("qwen4/q") {
		t.Fatalf("end=%q noVision=%v blind=%v", st.endReason, noVision, blind)
	}
}

func TestReviewModel(t *testing.T) {
	old := ladder
	defer func() { ladder = old }()
	ladder = parseLadder("qwen4/q")
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer up.Close()
	cfg := filepath.Join(t.TempDir(), "opencode.json")
	write := func(url string) {
		os.WriteFile(cfg, []byte(`{"provider":{"qwen4":{"models":{"q":{}}},"desk":{"options":{"baseURL":"`+url+`"},"models":{"glimmer":{}}}}}`), 0644)
	}
	write(up.URL)
	t.Setenv("OPENCODE_CONFIG", cfg)
	t.Setenv("OPENLOOP_MODEL_URL", "")
	t.Setenv("OPENLOOP_MODEL_PLAN", "")
	log := logx.NewLogger(filepath.Join(t.TempDir(), "l"))
	t.Setenv("OPENLOOP_MODEL_REVIEW", "")
	if m := judgeModel("qa", log); m != "qwen4/q" {
		t.Fatalf("unset: %s", m)
	}
	t.Setenv("OPENLOOP_MODEL_REVIEW", "desk/glimmer")
	for _, role := range []string{"review", "qa"} {
		if m := judgeModel(role, log); m != "desk/glimmer" || modelFor(role, 0) != m {
			t.Fatalf("%s: %s", role, m)
		}
	}
	for _, role := range []string{"lead", "split", "bootstrap", "analyze", "curate", "bug-hunt", "increment"} {
		if m := modelFor(role, 0); m != "qwen4/q" {
			t.Fatalf("%s moved to the review model: %s", role, m)
		}
	}
	t.Setenv("OPENLOOP_MODEL_REVIEW", "desk/typo")
	if m := judgeModel("review", log); m != "qwen4/q" {
		t.Fatalf("unknown model must not judge: %s", m)
	}
	t.Setenv("OPENLOOP_MODEL_REVIEW", "desk/glimmer")
	up.Close()
	if m := judgeModel("qa", log); m != "qwen4/q" {
		t.Fatalf("reviewer's box is down: %s", m)
	}
	t.Setenv("OPENLOOP_MODEL_PLAN", "p/plan")
	if m := judgeModel("qa", log); m != "p/plan" {
		t.Fatalf("falls back to the plan model: %s", m)
	}
}

// OL-03: one owner per checkout; a second loop must not get past the lock to recovery, and a dead owner's lock is gone.
func TestCheckoutLock(t *testing.T) {
	dir := t.TempDir()
	exec.Command("git", "-C", dir, "init", "-q").Run()
	f, ok := lockCheckout(dir)
	if !ok || !checkoutBusy(dir) {
		t.Fatal("first owner must get the lock, and the checkout then reads busy")
	}
	if _, ok := lockCheckout(dir); ok {
		t.Fatal("a second owner got the lock")
	}
	f.Close() // the owner died
	if checkoutBusy(dir) {
		t.Fatal("a dead owner's lock stayed")
	}
	if checkoutBusy(t.TempDir()) {
		t.Fatal("no repo is not busy")
	}
	os.Remove(gitSub(dir, "openloop.lock"))
	os.Symlink(filepath.Join(t.TempDir(), "elsewhere"), gitSub(dir, "openloop.lock"))
	if _, ok := lockCheckout(dir); ok {
		t.Fatal("a symlinked lock file must not be followed")
	}
}

func TestOutgoingSecretsSeesMergesAndOddNames(t *testing.T) {
	dir, remote := t.TempDir(), t.TempDir()
	git := func(d string, args ...string) {
		if out, err := exec.Command("git", append([]string{"-C", d, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	git(remote, "init", "-q", "--bare")
	git(dir, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "a"), []byte("1"), 0644)
	git(dir, "add", "-A")
	git(dir, "commit", "-qm", "base")
	git(dir, "remote", "add", "origin", remote)
	git(dir, "push", "-q", "origin", "main")
	git(dir, "checkout", "-q", "-b", "side")
	os.MkdirAll(filepath.Join(dir, "ünï"), 0755)
	os.WriteFile(filepath.Join(dir, "ünï", "id_rsa"), []byte("k"), 0644)
	git(dir, "add", "-f", "-A")
	git(dir, "commit", "-qm", "side")
	git(dir, "checkout", "-q", "main")
	git(dir, "merge", "-q", "--no-ff", "-m", "merge", "side")
	bad, err := outgoingSecrets(dir, "origin")
	if err != nil || len(bad) != 1 || !strings.HasSuffix(bad[0], "id_rsa") {
		t.Fatalf("bad %q err %v", bad, err)
	}
	if _, err := outgoingSecrets(t.TempDir(), "origin"); err == nil {
		t.Fatal("a failed scan must be an error")
	}
}

// OL-26: a session that cannot start reports its own failure, never the previous session's reason, reply or timeout.
func TestSessionThatNeverStartsLeavesNoStaleResult(t *testing.T) {
	dir := t.TempDir()
	exec.Command("git", "-C", dir, "init", "-q").Run()
	t.Setenv("PATH", t.TempDir()) // no opencode, no git: the launch itself fails
	t.Setenv("OPENLOOP_MODEL_URL", "")
	lastSessionErr, lastSessionText, lastSessionID, lastSessionTimedOut = "old reason", "old reply", "ses_old", true
	if runSession(dir, "increment", "m", "p", logx.NewLogger(filepath.Join(t.TempDir(), "log"))) {
		t.Fatal("no opencode, yet the session ran")
	}
	if !strings.HasPrefix(lastSessionErr, "launch:") || lastSessionText != "" || lastSessionID != "" || lastSessionTimedOut {
		t.Fatalf("stale result: err %q text %q id %q timedOut %v", lastSessionErr, lastSessionText, lastSessionID, lastSessionTimedOut)
	}
}

func TestSourceKeyCoversToolchain(t *testing.T) {
	repo := t.TempDir()
	exec.Command("git", "-C", repo, "init", "-q").Run()
	os.WriteFile(repo+"/a.go", []byte("package a\n"), 0644)
	exec.Command("git", "-C", repo, "add", "-A").Run()
	exec.Command("git", "-C", repo, "commit", "-qm", "a").Run()
	bin := t.TempDir()
	t.Setenv("PATH", os.Getenv("PATH")+string(filepath.ListSeparator)+bin)
	k1 := sourceKey(repo)
	os.WriteFile(filepath.Join(bin, "go"), []byte("#!/bin/sh\n"), 0755) // a toolchain installed or upgraded on PATH
	os.Chtimes(bin, time.Now().Add(time.Hour), time.Now().Add(time.Hour))
	tools := filepath.Join(repo, ".git", "openloop-tools", "chip")
	os.MkdirAll(tools, 0755)
	k2 := sourceKey(repo)
	os.WriteFile(filepath.Join(tools, "VERSION"), []byte("v2\n"), 0644) // a downloaded release tool changed
	k3 := sourceKey(repo)
	if k1 == "" || k1 == k2 || k2 == k3 {
		t.Fatalf("gate key ignores the toolchain: %q %q %q", k1, k2, k3)
	}
}

// OpenGB 2026-12-23: 27 failed checks were one item telling its session to run them all first, 50 of its 60 minutes.
func TestGateFailuresAreFiledWithTheirOutputInParts(t *testing.T) {
	dir := t.TempDir()
	exec.Command("git", "-C", dir, "init", "-q").Run()
	os.WriteFile(filepath.Join(dir, "PLAN.md"), []byte("- [x] M1 a\n- [ ] M2 b\n"), 0644)
	failed := []check{{Name: "slow", Cmd: "./slow.sh"}, {Name: "it's quick", Cmd: "./quick.sh"}, {Name: "mid", Cmd: "./mid.sh"}}
	appendCheckRun(dir, checkRun{Check: "slow", Pass: true, Secs: 700}) // fails fast now, but takes this long when it passes
	appendCheckRun(dir, checkRun{Check: "slow", Secs: 1, Tail: "slow broke"})
	appendCheckRun(dir, checkRun{Check: "it's quick", Secs: 5, Tail: "no such package gb-cli"})
	appendCheckRun(dir, checkRun{Check: "mid", Secs: 400, Tail: "mid broke"})
	queueGateFailures(dir, failed)
	plan, _ := os.ReadFile(filepath.Join(dir, "PLAN.md"))
	lines := strings.Split(string(plan), "\n")
	if len(lines) != 5 || !strings.Contains(lines[1], "2 check(s) fail") || !strings.Contains(lines[2], "1 check(s) fail") || lines[3] != "- [ ] M2 b" {
		t.Fatalf("want two parts above the open item:\n%s", plan)
	}
	if c := milestoneCheck(lines[1]); !strings.HasSuffix(c, ` gate 'it'\''s quick' 'mid'`) || !gateCmdRe.MatchString("/x/openloop gate 'a'") {
		t.Fatalf("part 1 check: %q", c)
	}
	one, _ := os.ReadFile(filepath.Join(dir, gateFailuresFile(0)))
	two, _ := os.ReadFile(filepath.Join(dir, gateFailuresFile(1)))
	if !strings.Contains(string(one), "no such package gb-cli") || strings.Contains(string(one), "slow broke") || !strings.Contains(string(two), "slow broke") {
		t.Fatalf("outputs:\n%s\n---\n%s", one, two)
	}
	queueGateFailures(dir, failed[:1])
	if again, _ := os.ReadFile(filepath.Join(dir, gateFailuresFile(0))); string(again) != string(one) {
		t.Fatal("an open item lost the output it points to")
	}
	many := make([]check, 27)
	if p := gateParts(many, nil); len(p) != 3 || len(p[2]) != 7 {
		t.Fatalf("27 instant checks: %d parts", len(p))
	}
}
