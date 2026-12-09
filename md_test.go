package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRenderMD(t *testing.T) {
	out := string(renderMD("# Title\n- [x] done `code` **bold**\n- [ ] todo [known]\n\n1. one\n[ok](https://a.b/c) [bad](javascript:alert(1))\n```\n<script>x</script>\n```\n<img src=x onerror=alert(1)>"))
	for _, want := range []string{"<h2>Title</h2>", "<code>code</code>", "<b>bold</b>", `class="tag t-known"`, "<ol><li>one</li></ol>", `href="https://a.b/c"`, "&lt;script&gt;x&lt;/script&gt;"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
	for _, bad := range []string{"<script", "<img", `href="javascript`} {
		if strings.Contains(out, bad) {
			t.Errorf("unsafe %q in %s", bad, out)
		}
	}
}

func TestAcceptanceTabRendered(t *testing.T) {
	dir := t.TempDir()
	exec.Command("git", "-C", dir, "init", "-q").Run()
	os.WriteFile(filepath.Join(dir, "ACCEPTANCE.md"), []byte("# Accept\n- title screen <i>x</i>\n"), 0644)
	srv := httptest.NewServer(serveHandler([]string{dir}, ""))
	defer srv.Close()
	req, _ := http.NewRequest("GET", srv.URL+"/?tab=files&f=accept", nil)
	req.Host = "127.0.0.1"
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r.Body)
	body := string(b)
	if !strings.Contains(body, "ACCEPTANCE.md") || !strings.Contains(body, "<h2>Accept</h2>") || strings.Contains(body, "<i>x</i>") {
		t.Fatalf("acceptance file not listed/rendered safely: %.600s", body)
	}
}

func TestTiming(t *testing.T) {
	now := time.Date(2026, 12, 8, 17, 0, 0, 0, time.Local)
	got := timing([]string{
		"  ◯ OPENLOOP  started 2026-12-08 15:16  rev x",
		"[2026-12-08T15:16:05] branch: openloop/x",
		"[2026-12-08T16:30:00] green: A",
		"  ◯ OPENLOOP  started 2026-12-08 16:48  rev y",
		"[2026-12-08T16:56:00] increment: B",
	}, now)
	for _, w := range []string{"up 1h43m (since 15:16)", "this run 12m (restarted 16:48)", "last green 30m ago", "last log line 4m ago"} {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in %q", w, got)
		}
	}
}

func TestOpenPlanMD(t *testing.T) {
	got := string(openPlanMD("# Plan\n## Done phase\n- [x] a\n## Open phase\n- [ ] b\n- [!] c\n"))
	if strings.Contains(got, "Done phase") || strings.Contains(got, ">a<") || !strings.Contains(got, "Open phase") || !strings.Contains(got, "b") {
		t.Fatal(got)
	}
}
