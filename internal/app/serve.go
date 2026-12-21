package app

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"html/template"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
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
	for _, it := range parsePlan(plan) { // real checkbox lines only: PLAN.md prose quotes "`- [ ]` item" too
		switch it.State {
		case "done":
			s.Done++
		case "open":
			s.Open++
		case "blocked":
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

// viewable lists the only files the Files tab can show (a fixed set; nothing the client sends picks a path).
func viewable(repo string) []struct{ Key, Name string } {
	return []struct{ Key, Name string }{{"goal", findGoal(repo)}, {"accept", "ACCEPTANCE.md"}, {"arch", "ARCHITECTURE.md"}, {"plan", "PLAN.md"}, {"plan-archive", "PLAN-archive.md"}, {"notes", "NOTES.md"}, {"lessons", "LESSONS.md"},
		{"direction", "DIRECTION.md"}, {"hints", "HINTS.md"}, {"tools", "TOOLS.md"}, {"checks", "CHECKS.md"}, {"tryit", "TRY-IT.md"}, {"refs", "REFERENCES.md"}, {"tickets", "TICKETS.md"}, {"log", "openloop.log"}}
}

// viewableWiki: the wiki articles, keyed "wiki:<name>"; names come from the server's own directory listing.
func viewableWiki(repo string) []struct{ Key, Name string } {
	var out []struct{ Key, Name string }
	for _, n := range wikiArticles(repo) {
		out = append(out, struct{ Key, Name string }{"wiki:" + n, "wiki/" + n + ".md"})
	}
	return out
}

func lineClass(l string) string {
	switch {
	case strings.Contains(l, "] green:"), strings.Contains(l, "] tdd: red on old source as required"): // the gate passing quotes cargo's "failed"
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

const loginCSS = `*{box-sizing:border-box}html{color-scheme:dark}
body{margin:0;min-height:100dvh;font:16px/1.45 system-ui,sans-serif;background:#0f1218;color:#d6d9e0;
padding:max(1rem,env(safe-area-inset-top)) max(1rem,env(safe-area-inset-right)) max(1rem,env(safe-area-inset-bottom)) max(1rem,env(safe-area-inset-left));
display:flex;align-items:center;justify-content:center}
form{width:100%;max-width:360px;margin:0;background:#171b25;border:1px solid #232734;border-radius:12px;padding:1.25rem 1.35rem;box-shadow:0 12px 40px rgba(0,0,0,.35)}
form h1{margin:0 0 .85rem;font-size:1.35rem;color:#5fd4b0}
label{display:block;font-size:.8rem;color:#8b93a7;margin-bottom:.35rem}
input{width:100%;padding:.75rem .8rem;margin:0 0 1rem;border-radius:8px;border:1px solid #2b3148;background:#0f1218;color:#fff;font-size:16px}
input:focus{outline:2px solid #8fb0ee;outline-offset:1px}
button{width:100%;min-height:2.75rem;padding:.75rem;border:0;border-radius:8px;background:#3b66d4;color:#fff;font:inherit;font-weight:600;cursor:pointer}
button:active{filter:brightness(1.08)}.err{color:#f08a8a;margin:0 0 .75rem}`

var loginPage = template.Must(template.New("l").Parse(`<!doctype html><html lang=en><meta charset=utf-8><meta name=viewport content="width=device-width,initial-scale=1,viewport-fit=cover"><title>openloop</title><style>` + loginCSS + `</style>
<form method=post action=/login><h1>◯ openloop</h1>{{if .}}<div class=err>Wrong token.</div>{{end}}<label for=token>Access token</label><input id=token type=password name=token placeholder="paste token" autocomplete=current-password autocapitalize=off autocorrect=off spellcheck=false autofocus><button type=submit>Sign in</button></form></html>`))

func tokenCookie(token string) string {
	h := sha256.Sum256([]byte("openloop-session:" + token))
	return hex.EncodeToString(h[:])
}

// webCfg: Token grants read-only access; AdminToken (and Ctl) enable the write API. Neither set = loopback Host only.
type webCfg struct {
	Projects          func() []project
	Token, AdminToken string
	Ctl               *controller
}

const (
	roleNone = iota
	roleViewer
	roleAdmin
)

// newHandler serves the dashboard (the embedded Vue app plus its JSON API, read-only) and, when cfg.Ctl is set, the project controls (admin only).
func newHandler(cfg webCfg) http.Handler {
	eq := func(a, b string) bool { return a != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
	role := func(r *http.Request) int {
		if cfg.Token == "" && cfg.AdminToken == "" {
			return roleViewer // loopback-only mode, enforced below
		}
		if c, err := r.Cookie("openloop"); err == nil {
			if cfg.AdminToken != "" && eq(c.Value, tokenCookie("admin:"+cfg.AdminToken)) {
				return roleAdmin
			}
			if cfg.Token != "" && eq(c.Value, tokenCookie(cfg.Token)) {
				return roleViewer
			}
		}
		if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
			if cfg.AdminToken != "" && eq(h[7:], cfg.AdminToken) {
				return roleAdmin
			}
			if cfg.Token != "" && eq(h[7:], cfg.Token) {
				return roleViewer
			}
		}
		if q := r.URL.Query().Get("token"); cfg.Token != "" && eq(q, cfg.Token) { // admin is never accepted in a URL
			return roleViewer
		}
		return roleNone
	}
	setCookie := func(w http.ResponseWriter, r *http.Request, val string, maxAge int) {
		http.SetCookie(w, &http.Cookie{Name: "openloop", Value: val, Path: "/", MaxAge: maxAge, HttpOnly: true, SameSite: http.SameSiteStrictMode,
			Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"})
	}
	// need gates a page: loopback Host when no token is configured, else a login (browser) or 401.
	need := func(w http.ResponseWriter, r *http.Request) bool {
		if cfg.Token == "" && cfg.AdminToken == "" && !isLoopbackHost(r.Host) { // DNS rebinding
			http.Error(w, "forbidden host", http.StatusForbidden)
			return false
		}
		if role(r) == roleNone {
			if strings.Contains(r.Header.Get("Accept"), "text/html") {
				http.Redirect(w, r, "/login", http.StatusSeeOther)
			} else {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
			}
			return false
		}
		return true
	}
	projects := func() []project { return uniqueNames(cfg.Projects()) }
	mux := http.NewServeMux()
	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
		if cfg.Token == "" && cfg.AdminToken == "" {
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		bad := false
		if r.Method == http.MethodPost {
			t := r.FormValue("token")
			switch {
			case eq(cfg.AdminToken, t):
				setCookie(w, r, tokenCookie("admin:"+cfg.AdminToken), 30*24*3600)
			case eq(cfg.Token, t):
				setCookie(w, r, tokenCookie(cfg.Token), 30*24*3600)
			default:
				bad = true
			}
			if !bad {
				http.Redirect(w, r, "/", http.StatusSeeOther)
				return
			}
			time.Sleep(time.Second) // slows guessing
			w.WriteHeader(http.StatusUnauthorized)
		}
		loginPage.Execute(w, bad)
	})
	mux.HandleFunc("/logout", func(w http.ResponseWriter, r *http.Request) {
		setCookie(w, r, "", -1)
		http.Redirect(w, r, "/login", http.StatusSeeOther)
	})
	if cfg.Ctl != nil {
		cfg.Ctl.register(mux, func(r *http.Request) bool { return cfg.AdminToken != "" && role(r) == roleAdmin })
	}
	registerAPI(mux, cfg, need, role)
	mux.HandleFunc("/api/models", func(w http.ResponseWriter, r *http.Request) {
		if need(w, r) {
			modelsHandler(w, r)
		}
	})
	mux.HandleFunc("/evidence", func(w http.ResponseWriter, r *http.Request) {
		if !need(w, r) {
			return
		}
		ps := projects()
		if p, ok := projectByName(ps, r.URL.Query().Get("p")); ok {
			serveEvidence(w, p.Repo, r.URL.Query().Get("f"))
			return
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) { // MCP over streamable HTTP: one JSON-RPC message per POST, auth as the REST API (admin token gets the write tools)
		if cfg.Ctl == nil {
			http.Error(w, "mcp needs the project controls", http.StatusNotFound)
			return
		}
		if !need(w, r) {
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		var out bytes.Buffer
		// write tools only with a header a cross-site page cannot send (Bearer, or the REST API's same-origin gate):
		// an admin's cookie alone would let any page POST a tools/call here
		manage := role(r) == roleAdmin && (r.Header.Get("Authorization") != "" || sameOrigin(r))
		if err := (mcpServer{controller: cfg.Ctl, manage: manage}).serve(bytes.NewReader(append(body, '\n')), &out); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(out.Bytes())
	})
	spa := spaHandler()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { // the Vue app; its router handles /, /projects and /p/...
		if !need(w, r) {
			return
		}
		if redirectOldIndex(w, r, projects()) {
			return
		}
		spa.ServeHTTP(w, r)
	})
	return mux
}

// serveHandler: read-only dashboards for a fixed list of repos (used by tests and `openloop serve <addr> <repo>...`).
func serveHandler(repos []string, token string) http.Handler {
	ps := make([]project, len(repos))
	for i, r := range repos {
		ps[i] = project{filepath.Base(r), r}
	}
	return newHandler(webCfg{Projects: func() []project { return ps }, Token: token})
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

// runServe: openloop serve <addr> [--projects <dir>] [repo-dir...]
// Env: OPENLOOP_WEB_TOKEN (read-only access), OPENLOOP_ADMIN_TOKEN (enables project controls; needs --projects),
// OPENLOOP_PROJECTS_ROOT (where new projects are created), OPENLOOP_SLOTS ("provider=N,..." concurrent loops per endpoint).
func runServe(args []string) {
	// the queue's git fetch/push run here with no timeout of their own: one unreachable GitHub address (port 22 timing
	// out) hung the queue's start of qwen8080's next goal (2026-12-14). Bound the connect; BatchMode never prompts.
	boundSSH()
	modelProbe = 1500 * time.Millisecond // a dead endpoint must not stall the dashboard
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: openloop serve <addr, e.g. 127.0.0.1:8080> [--projects <dir>] [repo-dir...]")
		os.Exit(2)
	}
	var repos []string
	projDir := ""
	for i := 1; i < len(args); i++ {
		if args[i] == "--projects" && i+1 < len(args) {
			projDir = args[i+1]
			i++
			continue
		}
		abs, err := filepath.Abs(args[i])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		repos = append(repos, abs)
	}
	token, admin := os.Getenv("OPENLOOP_WEB_TOKEN"), os.Getenv("OPENLOOP_ADMIN_TOKEN")
	if token == "" && admin == "" && !isLoopbackHost(args[0]) {
		fmt.Fprintln(os.Stderr, "refusing to listen on a non-local address without OPENLOOP_WEB_TOKEN (the page shows your logs)")
		os.Exit(1)
	}
	cfg := webCfg{Token: token, AdminToken: admin}
	static := make([]project, len(repos))
	for i, r := range repos {
		static[i] = project{filepath.Base(r), r}
	}
	cfg.Projects = func() []project { return static }
	if projDir != "" {
		projDir, _ = filepath.Abs(projDir)
		os.Setenv("OPENLOOP_PROJECTS_DIR", projDir) // overview uses/usedBy and projectEnv share this dir
		cfg.Projects = func() []project { return append(loadProjects(projDir), static...) }
		if admin != "" {
			if len(admin) < 16 {
				fmt.Fprintln(os.Stderr, "OPENLOOP_ADMIN_TOKEN must be at least 16 characters")
				os.Exit(1)
			}
			root := os.Getenv("OPENLOOP_PROJECTS_ROOT")
			if root == "" {
				home, _ := os.UserHomeDir()
				root = filepath.Join(home, "openloop-projects")
			}
			cfg.Ctl = &controller{Root: filepath.Clean(root), CfgDir: filepath.Dir(projDir), Audit: filepath.Join(filepath.Dir(projDir), "audit.log"),
				Slots: parseSlots(os.Getenv("OPENLOOP_SLOTS")), Sys: systemctlUser}
			go cfg.Ctl.runQueue()
			go func() { // a deploy restarts this service: let a next-goal start in progress finish first
				sig := make(chan os.Signal, 1)
				signal.Notify(sig, syscall.SIGTERM, os.Interrupt)
				<-sig
				goalStart.Lock()
				os.Exit(0)
			}()
		}
	} else if admin != "" {
		fmt.Fprintln(os.Stderr, "OPENLOOP_ADMIN_TOKEN needs --projects <dir>; project controls are disabled")
	}
	srv := &http.Server{Addr: args[0], Handler: newHandler(cfg), ReadHeaderTimeout: 10 * time.Second}
	fmt.Fprintf(os.Stderr, "serving %d project(s) on %s (controls: %v)\n", len(cfg.Projects()), args[0], cfg.Ctl != nil)
	fmt.Fprintln(os.Stderr, srv.ListenAndServe())
	os.Exit(1)
}
