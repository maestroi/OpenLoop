package main

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestFirstDiff(t *testing.T) {
	d := t.TempDir()
	a, b := filepath.Join(d, "a"), filepath.Join(d, "b")
	os.WriteFile(a, []byte("1\n2\n3\n4\n"), 0644)
	os.WriteFile(b, []byte("1\n2\nX\n4\n"), 0644)
	got, _ := firstDiff(a, b, 2)
	if !strings.Contains(got, "line 3") || !strings.Contains(got, "A: 3") || !strings.Contains(got, "B: X") || !strings.Contains(got, "  1\n  2") {
		t.Fatal(got)
	}
	os.WriteFile(b, []byte("1\n2\n3\n"), 0644)
	if got, _ = firstDiff(a, b, 1); !strings.Contains(got, "line 4") || !strings.Contains(got, "<end of file>") {
		t.Fatal(got)
	}
	os.WriteFile(b, []byte("1\n2\n3\n4\n"), 0644)
	if got, _ = firstDiff(a, b, 1); got != "identical (4 lines)" {
		t.Fatal(got)
	}
}

func TestFirstBad(t *testing.T) {
	c := []string{"a", "b", "c", "d", "e", "f"}
	if got := firstBad(c, func(s string) bool { return s < "d" }); got != "d" {
		t.Fatal(got)
	}
	if got := firstBad(c[:1], func(string) bool { return false }); got != "a" {
		t.Fatal(got)
	}
}

func TestReadChecksAndQueue(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(d+"/CHECKS.txt", []byte("# c\nfoo | echo hi\nbad line\n | x\nbar|exit 1\n"), 0644)
	cs := readChecks(d)
	if len(cs) != 2 || cs[0].Name != "foo" || cs[0].Cmd != "echo hi" || cs[1].Cmd != "exit 1" {
		t.Fatalf("%+v", cs)
	}
	p := d + "/PLAN.md"
	os.WriteFile(p, []byte("- [x] done\n- [ ] first\n- [ ] second\n"), 0644)
	if !queueRegression(p, "foo", "- [ ] regression [foo]: x") || queueRegression(p, "foo", "- [ ] regression [foo]: x") {
		t.Fatal("queue must insert once")
	}
	got, _ := os.ReadFile(p)
	if string(got) != "- [x] done\n- [ ] regression [foo]: x\n- [ ] first\n- [ ] second\n" {
		t.Fatal(string(got))
	}
}

func TestRefHostOK(t *testing.T) {
	if !refHostOK("raw.githubusercontent.com") || refHostOK("evil.example") || refHostOK("169.254.169.254") {
		t.Fatal("allow-list")
	}
}

func TestMaybeRegressFindsCulprit(t *testing.T) {
	d := t.TempDir()
	sh := func(args ...string) {
		c := exec.Command("git", append([]string{"-C", d}, args...)...)
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
	}
	sh("init", "-q")
	os.WriteFile(d+"/CHECKS.txt", []byte("works | grep -qx ok state.txt\n"), 0644)
	os.WriteFile(d+"/PLAN.md", []byte("- [ ] next\n"), 0644)
	os.WriteFile(d+"/state.txt", []byte("ok\n"), 0644)
	sh("add", "-A")
	sh("commit", "-qm", "good")
	l := newLogger(d + "/log")
	n := triageEvery
	maybeRegress(d, d+"/PLAN.md", &n, l) // records the pass
	for _, step := range []struct{ file, content, msg string }{{"x.txt", "1", "unrelated"}, {"state.txt", "broken\n", "breaks it"}, {"y.txt", "2", "later"}} {
		os.WriteFile(d+"/"+step.file, []byte(step.content), 0644)
		sh("add", "-A")
		sh("commit", "-qm", step.msg)
	}
	n = triageEvery
	maybeRegress(d, d+"/PLAN.md", &n, l)
	plan, _ := os.ReadFile(d + "/PLAN.md")
	if !strings.HasPrefix(string(plan), "- [ ] regression [works]") || !strings.Contains(string(plan), `"breaks it"`) {
		t.Fatal(string(plan))
	}
}

func TestDownloadRefusesRedirectToDisallowedHost(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://169.254.169.254/x", http.StatusFound)
	}))
	defer srv.Close()
	http.DefaultTransport.(*http.Transport).TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	if err := download(srv.URL, filepath.Join(t.TempDir(), "f")); err == nil || !strings.Contains(err.Error(), "disallowed host") {
		t.Fatalf("got %v", err)
	}
}
