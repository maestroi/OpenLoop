package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"openloop/internal/redact"
	"os"
	"strconv"
	"strings"
)

// uniqueNames makes project names unique for addressing by name: a repeat of "foo" becomes "foo-2", then "foo-3".
func uniqueNames(ps []project) []project {
	seen := map[string]int{}
	out := make([]project, len(ps))
	for i, p := range ps {
		seen[p.Name]++
		if n := seen[p.Name]; n > 1 {
			p.Name = fmt.Sprintf("%s-%d", p.Name, n)
		}
		out[i] = p
	}
	return out
}

func projectByName(ps []project, name string) (project, bool) {
	for _, p := range ps {
		if p.Name == name {
			return p, true
		}
	}
	return project{}, false
}

// redirectOldIndex sends an old `/?r=<index>` link to the project's page; false if the request carries no valid index.
func redirectOldIndex(w http.ResponseWriter, r *http.Request, ps []project) bool {
	i := -1
	if _, err := fmt.Sscan(r.URL.Query().Get("r"), &i); err != nil || i < 0 || i >= len(ps) {
		return false
	}
	http.Redirect(w, r, "/p/"+url.PathEscape(ps[i].Name)+"/overview", http.StatusFound)
	return true
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

// logReadMax bounds how much of the log one request or stream tick reads (a var so tests can shrink it).
var logReadMax int64 = 4 << 20

const (
	maxLogLines = 5000

	maxFileRead = 400 << 10
)

// registerAPI mounts the JSON read API (GET, viewer role) used by the dashboard.
func registerAPI(mux *http.ServeMux, cfg webCfg, need func(http.ResponseWriter, *http.Request) bool, role func(*http.Request) int) {
	// proj gates the request and resolves {name}; it writes the refusal itself.
	proj := func(w http.ResponseWriter, r *http.Request) (project, bool) {
		if !need(w, r) {
			return project{}, false
		}
		p, ok := projectByName(uniqueNames(cfg.Projects()), r.PathValue("name"))
		if !ok {
			http.NotFound(w, r)
		}
		return p, ok
	}
	// ctlView is one controller snapshot per request: looking each row up in a fresh list() ran every project's
	// systemctl probes once per row, N² per response (engineering review OL-23)
	ctlView := func() map[string]projView {
		m := map[string]projView{}
		if cfg.Ctl != nil {
			for _, pv := range cfg.Ctl.list() {
				m[pv.Name] = pv
			}
		}
		return m
	}
	ctlState := func(views map[string]projView, name string) string {
		if pv, ok := views[name]; ok && (pv.State == "awaiting-key" || pv.State == "failed") {
			return pv.State
		}
		return ""
	}
	mux.HandleFunc("GET /api/projects", func(w http.ResponseWriter, r *http.Request) {
		if !need(w, r) {
			return
		}
		type row struct {
			Name       string      `json:"name"`
			State      string      `json:"state"`
			Done       int         `json:"done"`
			Open       int         `json:"open"`
			Blocked    int         `json:"blocked"`
			Now        string      `json:"now"`
			Milestones []milestone `json:"milestones,omitempty"`
			Light      string      `json:"light,omitempty"` // one line on a light run
			// what the project controls need; admins only (a public key and the model ladder are not for viewers)
			Provider string   `json:"provider,omitempty"`
			Ladder   string   `json:"ladder,omitempty"`
			Remote   string   `json:"remote,omitempty"`
			KeysURL  string   `json:"keysUrl,omitempty"`
			PubKey   string   `json:"pubKey,omitempty"`
			Assets   []string `json:"assets,omitempty"`
		}
		views := ctlView()
		var managed map[string]projView
		if role(r) == roleAdmin {
			managed = views
		}
		rows := []row{}
		for _, p := range uniqueNames(cfg.Projects()) {
			o := overviewOf(p)
			if s := ctlState(views, p.Name); s != "" {
				o.State = s
			}
			rw := row{Name: p.Name, State: o.State, Done: o.Done, Open: o.Open, Blocked: o.Blocked, Milestones: o.Milestones}
			if o.Light != nil {
				rw.Light = o.Light.Line
			}
			if o.Now != nil {
				rw.Now = o.Now.Role + ": " + o.Now.Increment
			}
			if pv, ok := managed[p.Name]; ok {
				rw.Provider, rw.Ladder, rw.Remote, rw.KeysURL, rw.PubKey, rw.Assets = pv.Provider, pv.Ladder, pv.Remote, pv.KeysURL, pv.PubKey, pv.Assets
			}
			rows = append(rows, rw)
		}
		writeJSON(w, rows)
	})
	mux.HandleFunc("GET /api/projects/{name}", func(w http.ResponseWriter, r *http.Request) {
		if p, ok := proj(w, r); ok {
			o := overviewOf(p)
			if s := ctlState(ctlView(), p.Name); s != "" {
				o.State = s
			}
			writeJSON(w, o)
		}
	})
	mux.HandleFunc("GET /api/projects/{name}/plan", func(w http.ResponseWriter, r *http.Request) {
		if p, ok := proj(w, r); ok {
			tk, _ := os.ReadFile(p.Repo + "/TICKETS.md")
			writeJSON(w, struct {
				Items   []planItem `json:"items"`
				Tickets []ticket   `json:"tickets"`
			}{append([]planItem{}, planWithArchive(p.Repo)...), append([]ticket{}, parseTickets(string(tk))...)})
		}
	})
	mux.HandleFunc("GET /api/projects/{name}/proof", func(w http.ResponseWriter, r *http.Request) {
		if p, ok := proj(w, r); ok {
			writeJSON(w, append([]proofRow{}, proofRows(p.Repo)...))
		}
	})
	mux.HandleFunc("GET /api/projects/{name}/log", func(w http.ResponseWriter, r *http.Request) {
		p, ok := proj(w, r)
		if !ok {
			return
		}
		n := 200
		if v, err := strconv.Atoi(r.URL.Query().Get("lines")); err == nil && v > 0 {
			n = min(v, maxLogLines)
		}
		var lines []string
		for _, l := range strings.Split(strings.TrimRight(readTail(p.Repo+"/openloop.log", logReadMax), "\n"), "\n") {
			if l != "" && (r.URL.Query().Get("errors") == "" || lineClass(l) == "r") {
				lines = append(lines, l)
			}
		}
		lines = lines[max(0, len(lines)-n):]
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprint(w, redact.RedactBare(strings.Join(lines, "\n")+"\n"))
	})
	mux.HandleFunc("GET /api/projects/{name}/files/{key}", func(w http.ResponseWriter, r *http.Request) {
		p, ok := proj(w, r)
		if !ok {
			return
		}
		for _, f := range append(viewable(p.Repo), viewableWiki(p.Repo)...) { // only the fixed allow-list and the wiki's own listing; the client never picks a path
			if f.Key == r.PathValue("key") {
				fh, ok := openIn(p.Repo, "", f.Name)
				if !ok {
					break
				}
				fh.Close()
				w.Header().Set("Content-Type", "text/plain; charset=utf-8")
				fmt.Fprint(w, redact.RedactBare(readTailIn(p.Repo, "", f.Name, maxFileRead)))
				return
			}
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("GET /api/projects/{name}/wiki", func(w http.ResponseWriter, r *http.Request) {
		if p, ok := proj(w, r); ok {
			writeJSON(w, append([]string{}, wikiArticles(p.Repo)...))
		}
	})
	mux.HandleFunc("GET /api/projects/{name}/stats", func(w http.ResponseWriter, r *http.Request) {
		if p, ok := proj(w, r); ok {
			writeJSON(w, append([]roleStat{}, sessionStats(strings.Split(readTail(p.Repo+"/openloop.log", logReadMax), "\n"))...))
		}
	})
	mux.HandleFunc("GET /api/projects/{name}/metrics", func(w http.ResponseWriter, r *http.Request) {
		if p, ok := proj(w, r); ok {
			events, err := readMetrics(p.Repo)
			if err != nil {
				http.Error(w, "could not read metrics", http.StatusInternalServerError)
				return
			}
			writeJSON(w, summarizeMetrics(events))
		}
	})
	mux.HandleFunc("GET /api/projects/{name}/sessions", func(w http.ResponseWriter, r *http.Request) {
		if p, ok := proj(w, r); ok {
			ss, err := listSessions(p.Repo)
			if err != nil {
				http.Error(w, "could not list sessions", http.StatusBadGateway)
				return
			}
			writeJSON(w, ss)
		}
	})
	mux.HandleFunc("GET /api/projects/{name}/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		if p, ok := proj(w, r); ok {
			t, err := exportSession(p.Repo, r.PathValue("id"))
			if err != nil {
				code := http.StatusInternalServerError
				if ae, ok := err.(apiErr); ok {
					code = ae.Code
				}
				http.Error(w, err.Error(), code)
				return
			}
			writeJSON(w, t)
		}
	})
	mux.HandleFunc("GET /api/projects/{name}/events", func(w http.ResponseWriter, r *http.Request) {
		if p, ok := proj(w, r); ok {
			serveEvents(w, r, p.Repo)
		}
	})
	mux.HandleFunc("GET /api/whoami", func(w http.ResponseWriter, r *http.Request) {
		if !need(w, r) {
			return
		}
		who := "viewer"
		if role(r) == roleAdmin && cfg.Ctl != nil {
			who = "admin" // the UI shows write controls only when the write API can actually answer
		}
		writeJSON(w, map[string]string{"role": who})
	})
	mux.HandleFunc("GET /api/projects/{name}/settings", func(w http.ResponseWriter, r *http.Request) {
		p, ok := proj(w, r)
		if !ok {
			return
		}
		type ep struct {
			Name string `json:"name"`
			Up   bool   `json:"up"`
		}
		v := struct {
			Path      string `json:"path"`
			Rev       string `json:"rev"`
			Ladder    string `json:"ladder"`
			Managed   bool   `json:"managed"`
			Endpoints []ep   `json:"endpoints"`
			Consult   struct {
				Key   bool   `json:"key"` // whether the shared key file exists; never its value
				On    bool   `json:"on"`
				Model string `json:"model"`
				Today int    `json:"today"`
				Max   int    `json:"max"`
			} `json:"consult"`
			Operator struct {
				Codex bool `json:"codex"`
				Token bool `json:"token"` // ready: claude.token or ~/.claude login; never a secret value
				Today int  `json:"today"`
				Max   int  `json:"max"`
			} `json:"operator"`
		}{Path: p.Repo, Rev: version, Ladder: overviewOf(p).Ladder, Endpoints: []ep{}}
		v.Consult.Key, v.Consult.On, v.Consult.Model, v.Consult.Max = consultKey() != "", consultOn(p.Repo), consultModel(), consultMax()
		if n := consultsToday(p.Repo); n < 1<<30 {
			v.Consult.Today = n
		}
		v.Operator.Codex = codexAvailable()
		v.Operator.Token, v.Operator.Max = operatorReady(), operatorMax()
		if n := operatorCallsToday(p.Repo); n < 1<<30 {
			v.Operator.Today = n
		}
		if cfg.Ctl != nil {
			for _, pv := range cfg.Ctl.list() {
				if pv.Name == p.Name {
					v.Managed, v.Ladder = true, pv.Ladder
				}
			}
		}
		seen := map[string]bool{}
		for _, m := range strings.Split(v.Ladder, ",") { // the endpoints this project's ladder uses
			prov, _, _ := strings.Cut(strings.TrimSpace(m), "/")
			if u := modelURL(strings.TrimSpace(m)); prov != "" && u != "" && !seen[prov] {
				seen[prov] = true
				v.Endpoints = append(v.Endpoints, ep{prov, modelUp(strings.TrimSpace(m))})
			}
		}
		writeJSON(w, v)
	})
}
