package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUniqueNames(t *testing.T) {
	got := uniqueNames([]project{{"x", "/a/x"}, {"x", "/b/x"}, {"y", "/c/y"}})
	if got[0].Name != "x" || got[1].Name != "x-2" || got[2].Name != "y" || got[1].Repo != "/b/x" {
		t.Fatalf("%+v", got)
	}
	if p, ok := projectByName(got, "x-2"); !ok || p.Repo != "/b/x" {
		t.Fatal(p, ok)
	}
	if _, ok := projectByName(got, "nope"); ok {
		t.Fatal("found nope")
	}
}

func TestOldIndexLinkRedirects(t *testing.T) {
	h := serveHandler([]string{"/a/x", "/b/x"}, "tok")
	req := httptest.NewRequest("GET", "/?r=1", nil)
	req.Header.Set("Authorization", "Bearer tok")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/p/x-2/overview" {
		t.Fatal(w.Code, w.Header().Get("Location"))
	}
}

func apiRepo(t *testing.T) string {
	t.Helper()
	d := filepath.Join(t.TempDir(), "x")
	os.MkdirAll(d+"/.git/openloop-evidence", 0755)
	os.WriteFile(d+"/PLAN.md", []byte("- [x] 1 done\n- [ ] 2 <script>alert(1)</script>\n"), 0644)
	os.WriteFile(d+"/GOAL.md", []byte("goal"), 0644)
	var log strings.Builder
	log.WriteString("[2026-12-10T10:00:00] branch: b (push remote: none)\n")
	log.WriteString("[2026-12-10T10:00:01] ERROR token=sk-abcdefghijklmnopqrstuvwxyz0123456789\n")
	for i := 0; i < 6000; i++ {
		fmt.Fprintf(&log, "[2026-12-10T10:00:02] line %d\n", i)
	}
	os.WriteFile(d+"/openloop.log", []byte(log.String()), 0644)
	return d
}

func TestReadAPI(t *testing.T) {
	d := apiRepo(t)
	h := serveHandler([]string{d}, "tok")
	get := func(path string, auth bool) (int, string, string) {
		req := httptest.NewRequest("GET", path, nil)
		if auth {
			req.Header.Set("Authorization", "Bearer tok")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w.Code, w.Body.String(), w.Header().Get("Content-Type")
	}
	for _, p := range []string{"/api/projects", "/api/projects/x", "/api/projects/x/plan", "/api/projects/x/proof", "/api/projects/x/log", "/api/projects/x/files/plan", "/api/projects/x/stats"} {
		if code, _, _ := get(p, false); code != 401 {
			t.Fatalf("%s without auth: %d", p, code)
		}
		if code, body, _ := get(p, true); code != 200 {
			t.Fatalf("%s: %d %s", p, code, body)
		}
	}
	for _, p := range []string{"/api/projects/nope", "/api/projects/nope/plan", "/api/projects/x/files/..%2fGOAL.md", "/api/projects/x/files/etc", "/api/projects/x/files/goal/extra"} {
		if code, _, _ := get(p, true); code != 404 {
			t.Fatalf("%s: want 404, got %d", p, code)
		}
	}
	if code, _, _ := get("/api/projects/x/files/../GOAL.md", true); code == 200 { // the mux cleans the path and redirects
		t.Fatal("dot-dot path served")
	}
	_, body, ct := get("/api/projects/x/log?lines=999999", true)
	if n := strings.Count(body, "\n"); n > 5000 || n < 4000 || !strings.HasPrefix(ct, "text/plain") {
		t.Fatalf("lines %d ct %s", n, ct)
	}
	if _, body, _ = get("/api/projects/x/log?lines=5000&errors=1", true); strings.Contains(body, "sk-abcdef") || !strings.Contains(body, "ERROR") || strings.Contains(body, "line 5") {
		t.Fatalf("errors/redaction: %.200s", body)
	}
	_, body, _ = get("/api/projects/x/plan", true)
	var plan struct {
		Items []planItem `json:"items"`
	}
	if json.Unmarshal([]byte(body), &plan) != nil || len(plan.Items) != 2 || plan.Items[1].Text != "<script>alert(1)</script>" || strings.Contains(body, "<script>") {
		t.Fatalf("plan body: %s", body)
	}
	if _, body, _ = get("/api/projects/x/files/plan", true); !strings.Contains(body, "- [x] 1 done") {
		t.Fatal(body)
	}
	if _, body, _ = get("/api/projects", true); !strings.Contains(body, `"name":"x"`) || !strings.Contains(body, `"open":1`) {
		t.Fatal(body)
	}
}

func TestStatsRowsUseLowercaseJSON(t *testing.T) {
	b, _ := json.Marshal(roleStat{Role: "increment", Model: "m", AvgTime: "1m", AvgCtx: "30k", N: 2, AvgTok: 40})
	if string(b) != `{"role":"increment","model":"m","avgTime":"1m","avgCtx":"30k","n":2,"avgTok":40,"avgSteps":0,"avgTools":0,"avgOut":"","toolErrs":0,"totalTime":""}` {
		t.Fatal(string(b))
	}
	l := "[2026-12-10T11:10:46] increment [q] 6m57s | 35 steps, 39 tools (2 err) | ctx peak 72.7k | compactions 0 | out 25.5k (think 0) @ 87 tok/s gen, 61 wall"
	got := sessionStats([]string{l, l})
	if len(got) != 1 || got[0].AvgSteps != 35 || got[0].AvgTools != 39 || got[0].ToolErrs != 4 || got[0].AvgOut != "25.5k" || got[0].TotalTime != "13m" {
		t.Fatalf("%+v", got)
	}
}

func TestWhoamiAndSettings(t *testing.T) {
	c, _ := newTestCtl(t)
	d := apiRepo(t)
	h := newHandler(webCfg{Projects: func() []project { return []project{{"x", d}} }, Token: "viewer-token", AdminToken: "admin-token-0123456789", Ctl: c})
	get := func(path, bearer string) (int, string) {
		req := httptest.NewRequest("GET", path, nil)
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	if code, _ := get("/api/whoami", ""); code != 401 {
		t.Fatal(code)
	}
	if _, body := get("/api/whoami", "viewer-token"); !strings.Contains(body, `"role":"viewer"`) {
		t.Fatal(body)
	}
	if _, body := get("/api/whoami", "admin-token-0123456789"); !strings.Contains(body, `"role":"admin"`) {
		t.Fatal(body)
	}
	code, body := get("/api/projects/x/settings", "viewer-token")
	if code != 200 || !strings.Contains(body, `"path":"`+d+`"`) || !strings.Contains(body, `"rev":`) || !strings.Contains(body, `"endpoints":[`) {
		t.Fatal(code, body)
	}
}
