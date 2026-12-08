package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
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

type logLine struct{ Class, Text string }
type fileEntry struct {
	Key, Name string
	Size      int64
}

// viewable lists the only files the Files tab can show (a fixed set; nothing the client sends picks a path).
func viewable(repo string) []struct{ Key, Name string } {
	return []struct{ Key, Name string }{{"goal", findGoal(repo)}, {"plan", "PLAN.md"}, {"notes", "NOTES.md"}, {"lessons", "LESSONS.md"},
		{"hints", "HINTS.md"}, {"tools", "TOOLS.md"}, {"log", "openloop.log"}}
}

// loadFile returns the files that exist and the lines of the selected one (default: plan, else the first that exists),
// capped to the last 400 KB; plan and log lines are colour-coded.
func loadFile(repo, key string) (files []fileEntry, sel fileEntry, lines []logLine) {
	for _, f := range viewable(repo) {
		if fi, err := os.Stat(repo + "/" + f.Name); err == nil && fi.Mode().IsRegular() {
			e := fileEntry{f.Key, f.Name, fi.Size()}
			files = append(files, e)
			if f.Key == key || (sel.Key == "" && f.Key == "plan" && !hasKey(viewable(repo), key)) {
				sel = e
			}
		}
	}
	if sel.Key == "" && len(files) > 0 {
		sel = files[0]
	}
	if sel.Key == "" {
		return
	}
	data, _ := os.ReadFile(repo + "/" + sel.Name)
	if len(data) > 400<<10 {
		data = data[len(data)-400<<10:]
	}
	for _, l := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		c := ""
		switch {
		case sel.Key == "plan" && strings.Contains(l, "- [x]"):
			c = "dim"
		case sel.Key == "plan" && strings.Contains(l, "- [!]"):
			c = "r"
		case sel.Key == "log" || sel.Key == "notes":
			c = lineClass(l)
		}
		lines = append(lines, logLine{c, l})
	}
	return
}

func hasKey(v []struct{ Key, Name string }, key string) bool {
	for _, x := range v {
		if x.Key == key {
			return true
		}
	}
	return false
}

type commit struct{ Hash, When, Subject string }

type repoView struct {
	Name, Path, Branch, Goal, Ladder, LastSession, PerHour, Lessons string
	PID, Pct                                                        int
	Log                                                             []logLine
	Commits                                                         []commit
	Next, Stuck, Recent                                             []string
	summary
}

func lineClass(l string) string {
	switch {
	case strings.Contains(l, "] green:"):
		return "g"
	case strings.Contains(l, "ERROR") || strings.Contains(l, "ABORT") || strings.Contains(l, "] blocked:") || strings.Contains(l, "failed"):
		return "r"
	case strings.Contains(l, "WARN"):
		return "y"
	case strings.Contains(l, "] increment: "):
		return "b"
	case strings.Contains(l, "] split ["):
		return "c"
	}
	return ""
}

func viewOf(repo string) repoView {
	logB, _ := os.ReadFile(repo + "/openloop.log")
	planB, _ := os.ReadFile(repo + "/PLAN.md")
	goalB, _ := os.ReadFile(repo + "/" + findGoal(repo))
	lessons, _ := os.ReadFile(repo + "/LESSONS.md")
	br, _ := exec.Command("git", "-C", repo, "symbolic-ref", "--short", "HEAD").Output()
	cm, _ := exec.Command("git", "-C", repo, "log", "-10", "--format=%h%x09%ar%x09%s").Output()
	v := repoView{Name: filepath.Base(repo), Path: repo, Branch: strings.TrimSpace(string(br)), Lessons: string(lessons), PID: loopPID(repo), summary: summarize(string(logB), string(planB))}
	if g := strings.Split(strings.TrimSpace(string(goalB)), "\n"); len(g) > 0 {
		v.Goal = strings.Join(g[:min(len(g), 30)], "\n")
	}
	lines := strings.Split(strings.TrimSpace(string(logB)), "\n")
	for _, l := range lines[max(0, len(lines)-200):] {
		v.Log = append(v.Log, logLine{lineClass(l), l})
	}
	for _, l := range lines {
		if i := strings.Index(l, "ladder: "); i >= 0 && strings.Contains(l, "OPENLOOP") {
			v.Ladder = l[i+8:]
		}
		if strings.Contains(l, "tok/s gen") {
			v.LastSession = l
		}
	}
	for _, c := range strings.Split(strings.TrimSpace(string(cm)), "\n") {
		if p := strings.SplitN(c, "\t", 3); len(p) == 3 {
			v.Commits = append(v.Commits, commit{p[0], p[1], p[2]})
		}
	}
	var done []string
	for _, l := range strings.Split(string(planB), "\n") {
		switch {
		case strings.Contains(l, "- [x]"):
			done = append(done, strings.TrimSpace(l[strings.Index(l, "- [x]")+5:]))
		case strings.Contains(l, "- [ ]"):
			v.Next = append(v.Next, strings.TrimSpace(l[strings.Index(l, "- [ ]")+5:]))
		case strings.Contains(l, "- [!]"):
			v.Stuck = append(v.Stuck, strings.TrimSpace(l[strings.Index(l, "- [!]")+5:]))
		}
	}
	v.Recent = done[max(0, len(done)-6):]
	v.Next = v.Next[:min(len(v.Next), 8)]
	if t := v.Done + v.Open + v.Skipped; t > 0 {
		v.Pct = 100 * v.Done / t
	}
	if from, err := time.Parse("2006-01-02T15:04:05", v.Since); err == nil && len(lines) > 0 && len(lines[len(lines)-1]) > 20 {
		if to, err := time.Parse("2006-01-02T15:04:05", lines[len(lines)-1][1:20]); err == nil && to.Sub(from).Hours() > 0.05 {
			v.PerHour = fmt.Sprintf("%.1f", float64(v.Green)/to.Sub(from).Hours())
		}
	}
	return v
}

const css = `*{box-sizing:border-box}body{margin:0;font:14px/1.45 system-ui,sans-serif;background:#0e1014;color:#d6d9e0}
header{display:flex;align-items:center;gap:1rem;padding:.8rem 1.5rem;background:#151820;border-bottom:1px solid #232734}
header h1{font-size:1.1rem;margin:0}header nav{display:flex;gap:.5rem;flex:1}header a{color:#9aa3b5;text-decoration:none;padding:.25rem .7rem;border-radius:6px}
header a.on{background:#232a3b;color:#fff}.pill{padding:.15rem .6rem;border-radius:99px;font-size:12px;font-weight:600}.ok{background:#17391f;color:#7fe08f}.off{background:#3d1b1b;color:#f08a8a}
main{padding:1.2rem 1.5rem}.cards{display:grid;grid-template-columns:repeat(auto-fit,minmax(120px,1fr));gap:.8rem;margin-bottom:1.2rem}
.card{background:#151820;border:1px solid #232734;border-radius:10px;padding:.7rem 1rem}.card b{display:block;font-size:1.6rem}.card span{color:#8b93a7;font-size:12px;text-transform:uppercase;letter-spacing:.05em}
.now{background:#13203a;border:1px solid #25427a;border-radius:10px;padding:.8rem 1rem;margin-bottom:1.2rem}.now small{color:#8fb0ee;text-transform:uppercase;letter-spacing:.05em}
.grid{display:grid;grid-template-columns:minmax(320px,1fr) 2.2fr;gap:1.2rem}@media(max-width:1000px){.grid{grid-template-columns:1fr}}
section{background:#151820;border:1px solid #232734;border-radius:10px;padding:.8rem 1rem;margin-bottom:1.2rem}section h2{font-size:.8rem;margin:.1rem 0 .6rem;color:#8b93a7;text-transform:uppercase;letter-spacing:.06em}
.bar{height:8px;background:#232734;border-radius:4px;overflow:hidden;margin:.3rem 0 .6rem}.bar i{display:block;height:100%;background:#4caf6a}
ul{margin:0;padding-left:1.1rem}li{margin:.15rem 0}li.bl{color:#f08a8a}.dim{color:#8b93a7}.hash{font:12px monospace;color:#8fb0ee}
pre{margin:0;white-space:pre-wrap;font:12px/1.5 ui-monospace,monospace}.goal{max-height:16rem;overflow:auto;color:#c4c9d6}
.log{height:calc(100vh - 17rem);min-height:24rem;overflow:auto;background:#07080b;border-radius:8px;padding:.7rem}.log div{white-space:pre-wrap;font:12px/1.5 ui-monospace,monospace}
.g{color:#7fe08f}.r{color:#f08a8a}.y{color:#e6c35c}.b{color:#8fb0ee}.c{color:#6ccfd4}
form{max-width:320px;margin:20vh auto;background:#151820;border:1px solid #232734;border-radius:12px;padding:1.5rem}form h1{margin-top:0}
input{width:100%;padding:.6rem;margin:.5rem 0 1rem;border-radius:8px;border:1px solid #2b3148;background:#0e1014;color:#fff}
button{width:100%;padding:.6rem;border:0;border-radius:8px;background:#3b66d4;color:#fff;font-weight:600;cursor:pointer}.err{color:#f08a8a}
.tabs{display:flex;gap:.4rem;margin-bottom:1rem;border-bottom:1px solid #232734}.tabs a{color:#9aa3b5;text-decoration:none;padding:.4rem .9rem;border-bottom:2px solid transparent}.tabs a.on{color:#fff;border-color:#3b66d4}
.fgrid{display:grid;grid-template-columns:220px 1fr;gap:1.2rem}.flist{display:flex;flex-direction:column;gap:.2rem}.flist a{display:flex;justify-content:space-between;color:#9aa3b5;text-decoration:none;padding:.4rem .7rem;border-radius:6px}.flist a.on{background:#232a3b;color:#fff}.flist small{color:#6b7388}.log.files{height:calc(100vh - 14rem)}`

var loginPage = template.Must(template.New("l").Parse(`<!doctype html><meta charset=utf-8><meta name=viewport content="width=device-width,initial-scale=1"><title>openloop</title><style>` + css + `</style>
<form method=post action=/login><h1>◯ openloop</h1>{{if .}}<div class=err>Wrong token.</div>{{end}}<input type=password name=token placeholder="Access token" autofocus><button>Sign in</button></form>`))

var page = template.Must(template.New("p").Parse(`<!doctype html><meta charset=utf-8><meta name=viewport content="width=device-width,initial-scale=1">{{if ne .Tab "files"}}<meta http-equiv=refresh content=15>{{end}}<title>{{.V.Name}} · openloop</title><style>` + css + `</style>
<header><h1>◯ openloop</h1><nav>{{range $i, $n := .Names}}<a href="/?r={{$i}}&tab={{$.Tab}}" class="{{if eq $i $.Sel}}on{{end}}">{{$n}}</a>{{end}}</nav>{{if .Auth}}<a href=/logout>Sign out</a>{{end}}</header>
<main>{{with .V}}
<div style="display:flex;align-items:center;gap:.8rem;margin-bottom:1rem"><h1 style="margin:0">{{.Name}}</h1><span class="pill {{if .PID}}ok{{else}}off{{end}}">{{if .PID}}running · pid {{.PID}}{{else}}not running{{end}}</span><span class=dim>{{.Branch}} · run since {{.Since}}</span></div>
<div class=tabs><a href="/?r={{$.Sel}}" class="{{if ne $.Tab "files"}}on{{end}}">Overview</a><a href="/?r={{$.Sel}}&tab=files" class="{{if eq $.Tab "files"}}on{{end}}">Files</a></div>
{{if eq $.Tab "files"}}<div class=fgrid><nav class=flist>{{range $.Files}}<a href="/?r={{$.Sel}}&tab=files&f={{.Key}}" class="{{if eq .Key $.FileKey}}on{{end}}">{{.Name}}<small>{{.Size}}</small></a>{{end}}</nav>
<section><h2>{{$.FileName}}</h2><div class="log files" {{if or (eq $.FileKey "log") (eq $.FileKey "notes")}}data-bottom{{end}}>{{range $.Content}}<div class="{{.Class}}">{{.Text}}</div>{{end}}</div></section></div>
{{else}}<div class=cards><div class=card><b>{{.Green}}</b><span>green</span></div><div class=card><b>{{if .PerHour}}{{.PerHour}}{{else}}–{{end}}</b><span>green / hour</span></div><div class=card><b>{{.Failed}}</b><span>failed attempts</span></div><div class=card><b>{{.Splits}}</b><span>splits</span></div><div class=card><b>{{.Blocked}}</b><span>blocked (run)</span></div><div class=card><b>{{.Aborts}}</b><span>aborts</span></div><div class=card><b>{{.Compactions}}</b><span>compactions</span></div><div class=card><b>{{.Pct}}%</b><span>plan done</span></div></div>
{{if .Current}}<div class=now><small>Working on</small><div>{{.Current}}</div>{{if .LastSession}}<div class=dim style="margin-top:.4rem;font-size:12px">last session: {{.LastSession}}</div>{{end}}</div>{{end}}
<div class=grid><div>
<section><h2>Project</h2><div class=dim>{{.Path}}</div>{{if .Ladder}}<div class=dim>models: {{.Ladder}}</div>{{end}}<h2 style="margin-top:1rem">Goal</h2><pre class=goal>{{.Goal}}</pre></section>
<section><h2>Plan · {{.Done}} done · {{.Open}} open · {{.Skipped}} blocked</h2><div class=bar><i style="width:{{.Pct}}%"></i></div>
{{if .Stuck}}<ul>{{range .Stuck}}<li class=bl>✕ {{.}}</li>{{end}}</ul><br>{{end}}
<div class=dim>Next</div><ul>{{range .Next}}<li>{{.}}</li>{{end}}</ul><br><div class=dim>Recently done</div><ul>{{range .Recent}}<li class=dim>✓ {{.}}</li>{{end}}</ul></section>
{{if .Lessons}}<section><h2>Playbook (LESSONS.md)</h2><pre class=goal>{{.Lessons}}</pre></section>{{end}}
<section><h2>Recent commits</h2>{{range .Commits}}<div><span class=hash>{{.Hash}}</span> {{.Subject}} <span class=dim>· {{.When}}</span></div>{{end}}</section>
</div><section><h2>Log</h2><div class=log>{{range .Log}}<div class="{{.Class}}">{{.Text}}</div>{{end}}</div></section></div>{{end}}{{end}}</main>
<script>document.querySelectorAll('.log:not(.files),.log[data-bottom]').forEach(function(e){e.scrollTop=e.scrollHeight})</script>`))

func tokenCookie(token string) string {
	h := sha256.Sum256([]byte("openloop-session:" + token))
	return hex.EncodeToString(h[:])
}

// serveHandler is read-only: it shows only the repos given on the command line (nothing client-controlled picks a path).
// With a token, a browser signs in once at /login (cookie); ?token= and Authorization: Bearer also work for scripts.
// Without a token only loopback Host headers are answered (DNS rebinding).
func serveHandler(repos []string, token string) http.Handler {
	eq := func(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
	authed := func(r *http.Request) bool {
		if c, err := r.Cookie("openloop"); err == nil && eq(c.Value, tokenCookie(token)) {
			return true
		}
		if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") && eq(h[7:], token) {
			return true
		}
		return r.URL.Query().Get("token") != "" && eq(r.URL.Query().Get("token"), token)
	}
	setCookie := func(w http.ResponseWriter, r *http.Request, val string, maxAge int) {
		http.SetCookie(w, &http.Cookie{Name: "openloop", Value: val, Path: "/", MaxAge: maxAge, HttpOnly: true, SameSite: http.SameSiteStrictMode,
			Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"})
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
		if token == "" {
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		bad := false
		if r.Method == http.MethodPost {
			if eq(r.FormValue("token"), token) {
				setCookie(w, r, tokenCookie(token), 30*24*3600)
				http.Redirect(w, r, "/", http.StatusSeeOther)
				return
			}
			bad = true
			time.Sleep(time.Second) // slows guessing
			w.WriteHeader(http.StatusUnauthorized)
		}
		loginPage.Execute(w, bad)
	})
	mux.HandleFunc("/logout", func(w http.ResponseWriter, r *http.Request) {
		setCookie(w, r, "", -1)
		http.Redirect(w, r, "/login", http.StatusSeeOther)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		if token == "" && !isLoopbackHost(r.Host) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		if token != "" && !authed(r) {
			if strings.Contains(r.Header.Get("Accept"), "text/html") {
				http.Redirect(w, r, "/login", http.StatusSeeOther)
			} else {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
			}
			return
		}
		sel := 0
		fmt.Sscan(r.URL.Query().Get("r"), &sel)
		if sel < 0 || sel >= len(repos) {
			sel = 0
		}
		names := make([]string, len(repos))
		for i, p := range repos {
			names[i] = filepath.Base(p)
		}
		data := struct {
			V        repoView
			Names    []string
			Sel      int
			Auth     bool
			Tab      string
			Files    []fileEntry
			FileKey  string
			FileName string
			Content  []logLine
		}{V: viewOf(repos[sel]), Names: names, Sel: sel, Auth: token != ""}
		if r.URL.Query().Get("tab") == "files" {
			var f fileEntry
			data.Tab = "files"
			data.Files, f, data.Content = loadFile(repos[sel], r.URL.Query().Get("f"))
			data.FileKey, data.FileName = f.Key, f.Name
		}
		page.Execute(w, data)
	})
	return mux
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
