package main

// The Vue dashboard (web/), built to web/dist and embedded in the binary. A committed placeholder index.html keeps plain
// `go build` (and CI's test job) working without Node; the real build overwrites web/dist (see Dockerfile, deploy/deploy.sh).

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed all:web/dist
var webFS embed.FS

// spaHandler serves built files from web/dist; any other path that is not an API or server-rendered route gets index.html
// so the client-side router can take over.
func spaHandler() http.Handler {
	dist, _ := fs.Sub(webFS, "web/dist")
	files := http.FileServerFS(dist)
	index, _ := fs.ReadFile(dist, "index.html")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := path.Clean(r.URL.Path)
		for _, reserved := range []string{"/api/", "/evidence", "/login", "/logout"} {
			if strings.HasPrefix(p, reserved) {
				http.NotFound(w, r)
				return
			}
		}
		if p != "/" && p != "/index.html" {
			if f, err := dist.Open(strings.TrimPrefix(p, "/")); err == nil {
				st, _ := f.Stat()
				f.Close()
				if st != nil && !st.IsDir() {
					files.ServeHTTP(w, r)
					return
				}
			}
			if strings.HasPrefix(p, "/assets/") { // a missing asset is a 404, never the HTML shell
				http.NotFound(w, r)
				return
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(index)
	})
}
