package main

import (
	"crypto/subtle"
	"fmt"
	"html/template"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// summary is what the status page shows about one repo's current run (log lines since the last "branch:" startup line).
type summary struct {
	Green, Blocked, Failed, Splits, Aborts, Compactions int
	Since, Current                                      string
	Done, Open, Skipped                                 int // PLAN.md checkboxes: [x], [ ], [!]
}

func summarize(logText, plan string) summary {
	var s summary
	for _, l := range strings.Split(logText, "\n") {
		switch {
		case strings.Contains(l, "] branch:"):
			s = summary{Since: strings.Trim(l[:strings.Index(l, "]")+1], "[]")}
		case strings.Contains(l, "] green:"):
			s.Green++
		case strings.Contains(l, "] blocked:"):
			s.Blocked++
		case strings.Contains(l, "] attempt ") && strings.Contains(l, " failed"):
			s.Failed++
		case strings.Contains(l, "] split ["):
			s.Splits++
		case strings.Contains(l, "] ABORT:"):
			s.Aborts++
		case strings.Contains(l, "WARN compaction"):
			s.Compactions++
		case strings.Contains(l, "] increment: "):
			s.Current = l[strings.Index(l, "] increment: ")+len("] increment: "):]
		}
	}
	for _, l := range strings.Split(plan, "\n") {
		switch {
		case strings.Contains(l, "- [x]"):
			s.Done++
		case strings.Contains(l, "- [ ]"):
			s.Open++
		case strings.Contains(l, "- [!]"):
			s.Skipped++
		}
	}
	return s
}

// loopPID finds a running `openloop <repo>` by command line (Linux /proc); 0 if none.
func loopPID(repo string) int {
	ents, _ := os.ReadDir("/proc")
	for _, e := range ents {
		data, err := os.ReadFile("/proc/" + e.Name() + "/cmdline")
		if err != nil {
			continue
		}
		a := strings.Split(strings.TrimRight(string(data), "\x00"), "\x00")
		if len(a) == 2 && filepath.Base(a[0]) == "openloop" && a[1] == repo {
			var pid int
			fmt.Sscan(e.Name(), &pid)
			return pid
		}
	}
	return 0
}

type repoView struct {
	Name, Branch, Tail string
	PID                int
	summary
}

func viewOf(repo string) repoView {
	logB, _ := os.ReadFile(repo + "/openloop.log")
	planB, _ := os.ReadFile(repo + "/PLAN.md")
	br, _ := exec.Command("git", "-C", repo, "symbolic-ref", "--short", "HEAD").Output()
	lines := strings.Split(strings.TrimSpace(string(logB)), "\n")
	return repoView{Name: filepath.Base(repo), Branch: strings.TrimSpace(string(br)), PID: loopPID(repo),
		Tail: strings.Join(lines[max(0, len(lines)-60):], "\n"), summary: summarize(string(logB), string(planB))}
}

var page = template.Must(template.New("p").Parse(`<!doctype html><meta charset=utf-8><meta http-equiv=refresh content=15>
<title>openloop</title><style>body{font:14px system-ui;margin:2rem;background:#111;color:#ddd}h2{margin:1.5rem 0 .3rem}
.ok{color:#6c6}.off{color:#c66}pre{background:#000;padding:.8rem;overflow:auto;max-height:28rem;font-size:12px}td{padding:.1rem 1rem .1rem 0}</style>
{{range .}}<h2>{{.Name}} <span class="{{if .PID}}ok{{else}}off{{end}}">{{if .PID}}running (pid {{.PID}}){{else}}not running{{end}}</span></h2>
<div>branch {{.Branch}} · run since {{.Since}}</div>
<table><tr><td>green {{.Green}}</td><td>failed attempts {{.Failed}}</td><td>splits {{.Splits}}</td><td>blocked {{.Blocked}}</td><td>aborts {{.Aborts}}</td><td>compactions {{.Compactions}}</td></tr></table>
<div>plan: {{.Done}} done · {{.Open}} open · {{.Skipped}} blocked</div><div>current: {{.Current}}</div>
<pre>{{.Tail}}</pre>{{end}}`))

// serveHandler is read-only: it shows only the repos given on the command line (nothing client-controlled picks a path).
// If token is set, requests need ?token=... or Authorization: Bearer ....
func serveHandler(repos []string, token string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if token == "" && !isLoopbackHost(r.Host) { // no token: only loopback names, so DNS rebinding can't read the logs from a web page
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		if token != "" {
			got := r.URL.Query().Get("token")
			if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
				got = h[7:]
			}
			if subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
		}
		var v []repoView
		for _, repo := range repos {
			v = append(v, viewOf(repo))
		}
		page.Execute(w, v)
	})
}

// isLoopbackHost: "localhost", 127.0.0.0/8 or ::1, with or without a port.
func isLoopbackHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// runServe: openloop serve <addr> <repo>... ; OPENLOOP_WEB_TOKEN protects it. Binds localhost-only unless addr says otherwise.
func runServe(args []string) {
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: openloop serve <addr, e.g. 127.0.0.1:8080> <repo-dir>...")
		os.Exit(2)
	}
	var repos []string
	for _, a := range args[1:] {
		abs, err := filepath.Abs(a)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		repos = append(repos, abs)
	}
	token := os.Getenv("OPENLOOP_WEB_TOKEN")
	if token == "" && !isLoopbackHost(args[0]) {
		fmt.Fprintln(os.Stderr, "refusing to listen on a non-local address without OPENLOOP_WEB_TOKEN (the page shows your logs)")
		os.Exit(1)
	}
	srv := &http.Server{Addr: args[0], Handler: serveHandler(repos, token), ReadHeaderTimeout: 10 * time.Second}
	fmt.Fprintln(os.Stderr, "serving", repos, "on", args[0])
	fmt.Fprintln(os.Stderr, srv.ListenAndServe())
	os.Exit(1)
}
