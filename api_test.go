package main

import (
	"net/http"
	"net/http/httptest"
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
