package app

import (
	"fmt"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func TestSPAFallback(t *testing.T) {
	h := serveHandler([]string{apiRepo(t)}, "tok")
	get := func(path, accept string, auth bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path, nil)
		if accept != "" {
			req.Header.Set("Accept", accept)
		}
		if auth {
			req.Header.Set("Authorization", "Bearer tok")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	for _, p := range []string{"/p/x/overview", "/p/x/logs", "/p/anything/deeper/still"} {
		w := get(p, "", true)
		if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") || !strings.Contains(w.Body.String(), "<html") {
			t.Fatalf("%s: %d %s %.80s", p, w.Code, w.Header().Get("Content-Type"), w.Body.String())
		}
	}
	if w := get("/api/projects", "", true); !strings.HasPrefix(w.Body.String(), "[") {
		t.Fatalf("api shadowed by the SPA: %.80s", w.Body.String())
	}
	if w := get("/api/nope", "", true); w.Code != 404 {
		t.Fatalf("unknown api path must 404, got %d", w.Code)
	}
	if w := get("/assets/missing.js", "", true); w.Code != 404 {
		t.Fatalf("missing asset must 404, got %d", w.Code)
	}
	if w := get("/p/x/overview", "text/html", false); w.Code != 303 || w.Header().Get("Location") != "/login" {
		t.Fatalf("no auth: %d %s", w.Code, w.Header().Get("Location"))
	}
}

func TestOldDashboardGone(t *testing.T) {
	h := serveHandler([]string{apiRepo(t)}, "")
	for _, p := range []string{"/", "/projects", "/p/x/overview"} {
		req := httptest.NewRequest("GET", p, nil)
		req.Host = "localhost:8080"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		body := w.Body.String()
		if w.Code != 200 || !strings.Contains(body, "<html") || strings.Contains(body, "repoView") || strings.Contains(body, "<header>") || strings.Contains(body, "setInterval") {
			t.Fatalf("%s: %d %.200s", p, w.Code, body)
		}
	}
}

func TestProjectListCarriesControlFieldsForAdminsOnly(t *testing.T) {
	c, _ := newTestCtl(t)
	if _, err := c.create("alpha", brief, "git@github.com:o/r.git", "p1/m#medium"); err != nil {
		t.Fatal(err)
	}
	h := newHandler(webCfg{Projects: func() []project { return loadProjects(c.projDir()) }, Token: "viewer-token", AdminToken: "admin-token-0123456789", Ctl: c})
	get := func(bearer string) string {
		req := httptest.NewRequest("GET", "/api/projects", nil)
		req.Header.Set("Authorization", "Bearer "+bearer)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w.Body.String()
	}
	if b := get("admin-token-0123456789"); !strings.Contains(b, `"ladder":"p1/m#medium"`) || !strings.Contains(b, `"pubKey":"`) || !strings.Contains(b, `"provider":"p1"`) {
		t.Fatal(b)
	}
	if b := get("viewer-token"); strings.Contains(b, "pubKey") || strings.Contains(b, "ladder") || !strings.Contains(b, `"name":"alpha"`) {
		t.Fatal(b)
	}
}

// OL-27: a stale committed index.html named assets no clean build had, so a source build served a blank page. Every
// script and stylesheet the embedded index names must be served.
func TestEmbeddedIndexAssetsResolve(t *testing.T) {
	h := spaHandler()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	for _, m := range regexp.MustCompile(`(?:src|href)="(/[^"]+)"`).FindAllStringSubmatch(w.Body.String(), -1) {
		a := httptest.NewRecorder()
		h.ServeHTTP(a, httptest.NewRequest("GET", m[1], nil))
		if a.Code != 200 {
			t.Errorf("index.html names %s, served %d", m[1], a.Code)
		}
	}
}

// OL-23: each row looked itself up in a fresh controller list, so N projects cost N² systemctl probes per response.
func TestProjectListProbesEachUnitOnce(t *testing.T) {
	c, f := newTestCtl(t)
	const n = 5
	for i := range n {
		if _, err := c.create(fmt.Sprintf("p%d", i), brief, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	calls := 0
	c.Sys = func(args ...string) (string, error) { calls++; return f.run(args...) }
	h := newHandler(webCfg{Projects: func() []project { return loadProjects(c.projDir()) }, Token: "viewer-token", AdminToken: "admin-token-0123456789", Ctl: c})
	req := httptest.NewRequest("GET", "/api/projects", nil)
	req.Header.Set("Authorization", "Bearer admin-token-0123456789")
	h.ServeHTTP(httptest.NewRecorder(), req)
	if calls > 2*n { // is-active, and is-failed for a stopped unit
		t.Fatalf("%d systemctl calls for %d projects", calls, n)
	}
}
