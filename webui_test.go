package main

import (
	"net/http/httptest"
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
