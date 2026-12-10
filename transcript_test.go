package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const fakeList = "ses_aaaaaaaa1\tFirst task\t12/10/2026, 11:42:37 AM\nses_bbbbbbbb2\tSecond\t12/10/2026, 11:40:36 AM\n"

func fakeExport(out string) string {
	return `{"info":{"id":"ses_aaaaaaaa1","title":"First task"},"messages":[
{"type":"user","text":"do the thing"},
{"type":"assistant","content":[
 {"type":"reasoning","text":"secret thoughts"},
 {"type":"tool","name":"shell","state":{"status":"completed","input":{"command":"echo hi"},"content":[{"type":"text","text":` + out + `}]}},
 {"type":"text","text":"all done <b>x</b>"}]},
{"type":"idle"}]}`
}

func stubOpencode(t *testing.T, export string) {
	old := opencodeRun
	t.Cleanup(func() { opencodeRun = old })
	opencodeRun = func(dir string, args ...string) ([]byte, error) {
		switch args[1] {
		case "list":
			return []byte(fakeList), nil
		case "export":
			for _, a := range args {
				if a == "--sanitize" {
					return nil, errors.New("--sanitize blanks every content field; the server redacts instead")
				}
			}
			return []byte(export), nil
		}
		return nil, errors.New("unexpected")
	}
}

func TestSessionsListAndExport(t *testing.T) {
	stubOpencode(t, fakeExport(`"AWS token=sk-abcdefghijklmnopqrstuvwxyz0123456789 ok"`))
	ss, err := listSessions("/repo")
	if err != nil || len(ss) != 2 || ss[0].ID != "ses_aaaaaaaa1" || ss[0].Title != "First task" {
		t.Fatalf("%+v %v", ss, err)
	}
	tr, err := exportSession("/repo", "ses_aaaaaaaa1")
	if err != nil || tr.Title != "First task" || len(tr.Parts) != 3 {
		t.Fatalf("%+v %v", tr, err)
	}
	if tr.Parts[0].Kind != "user" || tr.Parts[1].Kind != "tool" || tr.Parts[1].Tool != "shell" || !strings.Contains(tr.Parts[1].Input, "echo hi") || tr.Parts[2].Kind != "text" {
		t.Fatalf("%+v", tr.Parts)
	}
	if strings.Contains(tr.Parts[1].Output, "sk-abcdef") || !strings.Contains(tr.Parts[1].Output, "ok") {
		t.Fatalf("not redacted: %q", tr.Parts[1].Output)
	}
}

func TestExportOutputCapped(t *testing.T) {
	stubOpencode(t, fakeExport(`"`+strings.Repeat("x", 10000)+`"`))
	tr, err := exportSession("/repo", "ses_aaaaaaaa1")
	if err != nil || len(tr.Parts[1].Output) > 4<<10+20 {
		t.Fatalf("len %d %v", len(tr.Parts[1].Output), err)
	}
}

func TestSessionRoutes(t *testing.T) {
	stubOpencode(t, fakeExport(`"fine"`))
	h := serveHandler([]string{apiRepo(t)}, "tok")
	get := func(path string) int {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Authorization", "Bearer tok")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w.Code
	}
	if c := get("/api/projects/x/sessions"); c != 200 {
		t.Fatal(c)
	}
	if c := get("/api/projects/x/sessions/ses_aaaaaaaa1"); c != 200 {
		t.Fatal(c)
	}
	if c := get("/api/projects/x/sessions/ses_zzzzzzzz9"); c != http.StatusNotFound {
		t.Fatalf("not in list: %d", c)
	}
	if c := get("/api/projects/x/sessions/..%2fx"); c != http.StatusBadRequest {
		t.Fatalf("bad id: %d", c)
	}
}

func TestTranscriptRedactsBareSecrets(t *testing.T) {
	secrets := []string{
		"ghp_abcdefghijklmnopqrstuvwxyz0123456789",
		"github_pat_11ABCDEFG0abcdefghijklmnop_qrstuvwxyz",
		"sk-ant-api03-abcdefghijklmnopqrstuvwxyz",
		"AKIAABCDEFGHIJKLMNOP",
		"xoxb-123456789012-abcdefghijkl",
		"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.abcdefghijklmnop",
		"-----BEGIN OPENSSH PRIVATE KEY-----\nb3BlbnNzaC1rZXktdjEAAAAA\n-----END OPENSSH PRIVATE KEY-----",
	}
	for _, s := range secrets {
		got := capText("cat file\n"+s+"\nafter", 4096)
		if strings.Contains(got, strings.Split(s, "\n")[len(strings.Split(s, "\n"))/2]) || !strings.Contains(got, "after") {
			t.Fatalf("leaked %q -> %q", s, got)
		}
	}
	if got := capText("plain text 12345 and sky-high", 100); got != "plain text 12345 and sky-high" {
		t.Fatalf("over-redacted: %q", got)
	}
}
