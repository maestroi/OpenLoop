package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"html"
	"html/template"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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

type logLine struct {
	Class, Text string
	HTML        template.HTML
}

var logRoleRe = regexp.MustCompile(`^(\[[^\]]+\] )(increment|review|qa|lead|triage|split|tighten|refine|analyze|curate|bug-hunt|bootstrap[^ :\[]*|ux|devops|research)( \[[^\]]*\])?`)

// newLogLine colours the role word of a log line (and dims the model bracket after it) so it is clear which role is doing what.
func newLogLine(class, text string) logLine {
	esc := html.EscapeString(text)
	if m := logRoleRe.FindStringSubmatch(esc); m != nil {
		cls := "ro-" + m[2]
		if strings.HasPrefix(m[2], "bootstrap") {
			cls = "ro-bootstrap"
		}
		esc = m[1] + `<b class="` + cls + `">` + m[2] + `</b>` + `<span class=mdl>` + m[3] + `</span>` + esc[len(m[0]):]
	}
	return logLine{class, text, template.HTML(esc)} // ponytail: esc is html-escaped; only fixed tags are added
}

type fileEntry struct {
	Key, Name string
	Size      int64
}

// viewable lists the only files the Files tab can show (a fixed set; nothing the client sends picks a path).
func viewable(repo string) []struct{ Key, Name string } {
	return []struct{ Key, Name string }{{"goal", findGoal(repo)}, {"accept", "ACCEPTANCE.md"}, {"plan", "PLAN.md"}, {"notes", "NOTES.md"}, {"lessons", "LESSONS.md"},
		{"direction", "DIRECTION.md"}, {"hints", "HINTS.md"}, {"tools", "TOOLS.md"}, {"checks", "CHECKS.md"}, {"refs", "REFERENCES.md"}, {"tickets", "TICKETS.md"}, {"log", "openloop.log"}}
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
		lines = append(lines, newLogLine(c, l))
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

type liveView struct {
	Role, Model, Increment, Elapsed string
	Steps, Tools                    int
	Ctx                             string
	Calls                           []string
}

type endpoint struct {
	Name string
	Up   bool
}

type repoView struct {
	Name, Path, Branch, Goal, Ladder, LastSession, PerHour, Lessons, Timing string
	Sessions                                                                []roleStat
	PlanMD, Direction                                                       template.HTML
	PID, Pct, Inbox                                                         int
	Live                                                                    *liveView
	Evidence                                                                []evidenceFile
	Endpoints                                                               []endpoint
	Rev                                                                     string
	Log                                                                     []logLine
	Commits                                                                 []commit
	Next, Stuck, Recent                                                     []string
	summary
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

func viewOf(repo string) repoView {
	logB, _ := os.ReadFile(repo + "/openloop.log")
	planB, _ := os.ReadFile(repo + "/PLAN.md")
	goalB, _ := os.ReadFile(repo + "/" + findGoal(repo))
	lessons, _ := os.ReadFile(repo + "/LESSONS.md")
	br, _ := exec.Command("git", "-C", repo, "symbolic-ref", "--short", "HEAD").Output()
	cm, _ := exec.Command("git", "-C", repo, "log", "-10", "--format=%h%x09%ar%x09%s").Output()
	v := repoView{Name: filepath.Base(repo), Path: repo, Branch: strings.TrimSpace(string(br)), Lessons: string(lessons), PID: loopPID(repo), summary: summarize(string(logB), string(planB))}
	v.Rev, v.Inbox, v.Evidence = version, inboxCount(repo), listEvidence(repo)
	if ls, ok := readLive(repo); ok && v.PID > 0 {
		v.Live = &liveView{ls.Role, ls.Model, ls.Increment, (time.Since(time.Unix(ls.Started, 0)) / time.Second * time.Second).String(), ls.Steps, ls.Tools, k(ls.Ctx), ls.Calls}
	}
	if g := strings.Split(strings.TrimSpace(string(goalB)), "\n"); len(g) > 0 {
		v.Goal = strings.Join(g[:min(len(g), 30)], "\n")
	}
	lines := strings.Split(strings.TrimSpace(string(logB)), "\n")
	v.Sessions = sessionStats(lines)
	for _, l := range lines[max(0, len(lines)-200):] {
		v.Log = append(v.Log, newLogLine(lineClass(l), l))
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
	seen := map[string]bool{}
	for _, m := range strings.Split(v.Ladder, ",") { // endpoints this project's ladder uses
		prov, _, _ := strings.Cut(strings.TrimSpace(m), "/")
		if u := modelURL(m); prov != "" && u != "" && !seen[prov] {
			seen[prov] = true
			v.Endpoints = append(v.Endpoints, endpoint{prov, modelUp(u)})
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
	v.PlanMD = openPlanMD(string(planB))
	if d, err := os.ReadFile(repo + "/DIRECTION.md"); err == nil {
		v.Direction = renderMD(string(d))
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
	v.Timing = timing(lines, time.Now())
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
.md{line-height:1.55;color:#c4c9d6;max-height:70vh;overflow:auto}.md h2,.md h3,.md h4,.md h5{margin:1rem 0 .3rem;color:#e6e9f2}.md p{margin:.3rem 0}.md ul,.md ol{margin:.3rem 0;padding-left:1.3rem}.md code{background:#0e1014;padding:.05rem .3rem;border-radius:4px;font:12px ui-monospace,monospace}.md .mdcode{background:#0e1014;padding:.5rem;border-radius:6px;margin:.4rem 0}.md a{color:#8ab4ff}.ck{color:#7fe08f}.tag{font-size:10px;padding:0 .3rem;border-radius:4px;border:1px solid #2b3148;color:#9aa3b8}.t-unsure{color:#ffcc66;border-color:#6a5a2f}.t-known{color:#7fe08f;border-color:#2f6a3a}
pre{margin:0;white-space:pre-wrap;font:12px/1.5 ui-monospace,monospace}.goal{max-height:16rem;overflow:auto;color:#c4c9d6}
.log{height:calc(100vh - 17rem);min-height:24rem;overflow:auto;background:#07080b;border-radius:8px;padding:.7rem}.log div{white-space:pre-wrap;font:12px/1.5 ui-monospace,monospace}
section table{width:100%;border-collapse:collapse}section td,section th{text-align:left;padding:.25rem .4rem;border-bottom:1px solid #232734}section th{color:#8b93a7;font-weight:500}
.strip{display:flex;gap:.8rem;align-items:stretch;flex-wrap:wrap;margin-bottom:.8rem}.strip>.now{flex:1 1 380px;margin:0}.strip>section{flex:0 1 auto;margin:0}
.side{min-width:0}.stabs{display:flex;gap:.2rem;flex-wrap:wrap;margin-bottom:.5rem}.stabs button{width:auto;padding:.3rem .7rem;background:#151820;color:#9aa3b5;border:1px solid #232734;font-weight:500}.stabs button.on{background:#232a3b;color:#fff;border-color:#3b66d4}
.panes{max-height:calc(100vh - 17rem);min-height:24rem;overflow:auto}.pane{display:none}.pane.on{display:block}.pane section{margin-top:0}
.cl{display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;overflow:hidden;cursor:pointer;margin:.15rem 0;font-size:13px}.cl.open,.pane .md li.open{display:block;-webkit-line-clamp:unset}.pane .md li{display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;overflow:hidden;cursor:pointer}.pane .md{overflow:visible}
.ro-increment{color:#8fb0ee}.ro-review{color:#f0a35e}.ro-qa{color:#c08cf0}.ro-triage,.ro-lead{color:#5fd4b0}.ro-split{color:#6ccfd4}.ro-tighten{color:#6ccfd4}.ro-refine{color:#f08cc0}.ro-analyze{color:#e6c35c}.ro-curate{color:#a6c48a}.ro-bootstrap,.ro-research{color:#d4b48a}.ro-ux,.ro-devops,.ro-bug-hunt{color:#e08a8a}.log b[class^=ro-]{font-weight:700}.mdl{color:#6b7285}
.hbtn{width:auto;padding:.35rem .8rem;font-size:13px}
.dot{display:inline-block;width:8px;height:8px;border-radius:50%;margin-right:.45rem;border:1.5px solid #5b6275;vertical-align:baseline}.dot.live{background:#4fd36b;border-color:#4fd36b;box-shadow:0 0 6px #4fd36b}
.g{color:#7fe08f}.r{color:#f08a8a}.y{color:#e6c35c}.b{color:#8fb0ee}.c{color:#6ccfd4}
form{max-width:320px;margin:20vh auto;background:#151820;border:1px solid #232734;border-radius:12px;padding:1.5rem}form h1{margin-top:0}
input{width:100%;padding:.6rem;margin:.5rem 0 1rem;border-radius:8px;border:1px solid #2b3148;background:#0e1014;color:#fff}
button{width:100%;padding:.6rem;border:0;border-radius:8px;background:#3b66d4;color:#fff;font-weight:600;cursor:pointer}.err{color:#f08a8a}
.tabs{display:flex;gap:.4rem;margin-bottom:1rem;border-bottom:1px solid #232734}.tabs a{color:#9aa3b5;text-decoration:none;padding:.4rem .9rem;border-bottom:2px solid transparent}.tabs a.on{color:#fff;border-color:#3b66d4}
.fgrid{display:grid;grid-template-columns:220px 1fr;gap:1.2rem}.flist{display:flex;flex-direction:column;gap:.2rem}.flist a{display:flex;justify-content:space-between;color:#9aa3b5;text-decoration:none;padding:.4rem .7rem;border-radius:6px}.flist a.on{background:#232a3b;color:#fff}.flist small{color:#6b7388}.log.files{height:calc(100vh - 14rem)}`

var loginPage = template.Must(template.New("l").Parse(`<!doctype html><meta charset=utf-8><meta name=viewport content="width=device-width,initial-scale=1"><title>openloop</title><style>` + css + `</style>
<form method=post action=/login><h1>◯ openloop</h1>{{if .}}<div class=err>Wrong token.</div>{{end}}<input type=password name=token placeholder="Access token" autofocus><button>Sign in</button></form>`))

var page = template.Must(template.New("p").Parse(`<!doctype html><meta charset=utf-8><meta name=viewport content="width=device-width,initial-scale=1"><title>{{.V.Name}} · openloop</title><style>` + css + `</style>
<header><h1>◯ openloop</h1><nav>{{range $i, $n := .Names}}<a href="/?r={{$i}}&tab={{$.Tab}}" class="{{if eq $i $.Sel}}on{{end}}"><i class="dot{{if index $.Run $i}} live{{end}}" title="{{if index $.Run $i}}running{{else}}stopped{{end}}"></i>{{$n}}</a>{{end}}</nav>{{if .HasCtl}}<a href=/projects>Projects</a>{{end}}{{if .Auth}}<a href=/logout>Sign out</a>{{end}}</header>
<main>{{with .V}}
<div style="display:flex;align-items:center;gap:.8rem;margin-bottom:1rem"><h1 style="margin:0">{{.Name}}</h1><span class="pill {{if .PID}}ok{{else}}off{{end}}">{{if .PID}}running · pid {{.PID}}{{else}}not running{{end}}</span><span class=dim>{{.Branch}} · run since {{.Since}}</span>{{if $.Admin}}<span style="margin-left:auto;display:flex;gap:.4rem">{{if .PID}}<button class=hbtn onclick="if(confirm('Stop {{.Name}}? An unfinished attempt is discarded.'))act('{{.Name}}','stop')" style="background:#8a3b3b">■ Stop</button><button class=hbtn onclick="if(confirm('Restart {{.Name}}? An unfinished attempt is discarded.'))act('{{.Name}}','restart')">↻ Restart</button>{{else}}<button class=hbtn onclick="act('{{.Name}}','start')" style="background:#2f6a3a">▶ Start</button>{{end}}</span>{{end}}</div>
<div class=tabs><a href="/?r={{$.Sel}}" class="{{if ne $.Tab "files"}}on{{end}}">Overview</a><a href="/?r={{$.Sel}}&tab=files" class="{{if eq $.Tab "files"}}on{{end}}">Files</a></div>
{{if eq $.Tab "files"}}<div class=fgrid><nav class=flist>{{range $.Files}}<a href="/?r={{$.Sel}}&tab=files&f={{.Key}}" class="{{if eq .Key $.FileKey}}on{{end}}">{{.Name}}<small>{{.Size}}</small></a>{{end}}</nav>
<section><h2>{{$.FileName}}</h2>{{if $.Markdown}}<div class=md {{if eq $.FileKey "notes"}}data-bottom{{end}}>{{$.Markdown}}</div>{{else}}<div class="log files" {{if or (eq $.FileKey "log") (eq $.FileKey "notes")}}data-bottom{{end}}>{{range $.Content}}<div class="{{.Class}}">{{.HTML}}</div>{{end}}</div>{{end}}</section></div>
{{else}}<div class=cards><div class=card><b>{{.Green}}</b><span>green</span></div><div class=card><b>{{if .PerHour}}{{.PerHour}}{{else}}–{{end}}</b><span>green / hour</span></div><div class=card><b>{{.Failed}}</b><span>failed attempts</span></div><div class=card><b>{{.Splits}}</b><span>splits</span></div><div class=card><b>{{.Blocked}}</b><span>blocked (run)</span></div><div class=card><b>{{.Aborts}}</b><span>aborts</span></div><div class=card><b>{{.Compactions}}</b><span>compactions</span></div><div class=card><b>{{.Pct}}%</b><span>plan done</span></div></div>{{if .Timing}}<div class=dim style="margin:-.6rem 0 1rem;font-size:12px">{{.Timing}}</div>{{end}}
<div class=strip>
{{if or .Current .Live}}<div class=now style="padding:.5rem .8rem;margin-bottom:.8rem{{if .Live}};background:#13203a{{end}}">{{if .Current}}<div style="font-size:13px"><small>Working on</small> {{.Current}}</div>{{end}}{{if .Live}}<div class=dim style="font-size:12px;margin-top:.2rem"><span style="color:#7fe08f">● {{.Live.Role}}</span> · {{.Live.Model}} · {{.Live.Elapsed}} · {{.Live.Steps}} steps · {{.Live.Tools}} tools · ctx {{.Live.Ctx}}</div><details style="margin-top:.2rem"><summary class=dim style="font-size:12px;cursor:pointer">recent calls</summary><pre class=dim>{{range .Live.Calls}}{{.}}
{{end}}</pre></details>{{else if .LastSession}}<div class=dim style="font-size:12px;margin-top:.2rem">last: {{.LastSession}}</div>{{end}}</div>{{end}}
{{if .Evidence}}<section style="padding:.5rem .8rem"><div style="display:flex;gap:.9rem;align-items:center;flex-wrap:wrap"><span class=dim style="font-size:12px;text-transform:uppercase;letter-spacing:.06em">Evidence</span>{{range .Evidence}}{{if .Image}}<a href="/evidence?r={{$.Sel}}&f={{.Name}}" target=_blank title="{{.Name}} · {{.Age}} ago · click for full size"><img src="/evidence?r={{$.Sel}}&f={{.Name}}" style="image-rendering:pixelated;height:72px;background:#000;border:1px solid #232734;display:block"></a>{{else}}<pre class=dim style="font-size:12px">{{.Text}}</pre>{{end}}{{end}}</div></section>{{end}}
</div>
<div class=grid><div class=side><div class=stabs><button data-t=plan>Plan</button>{{if $.Admin}}<button data-t=steer>Steer{{if .Inbox}} · {{.Inbox}}{{end}}</button>{{end}}<button data-t=sessions>Sessions</button>{{if .Lessons}}<button data-t=playbook>Playbook</button>{{end}}<button data-t=commits>Commits</button><button data-t=project>Project</button></div><div class=panes>
<div class=pane data-p=plan>
<section><h2>Plan · {{.Done}} done · {{.Open}} open · {{.Skipped}} blocked</h2><div class=bar><i style="width:{{.Pct}}%"></i></div>
{{if .Direction}}<div class=md style="max-height:none;border-left:3px solid #5fd4b0;padding-left:.6rem;margin-bottom:.6rem"><small class=dim>LEAD · DIRECTION.md</small>{{.Direction}}</div>{{end}}<div class=md style="max-height:none">{{.PlanMD}}</div><div class=dim style="font-size:12px;margin-top:.5rem">Finished items are hidden here; see Files › PLAN.md.</div></section>
</div>
<div class=pane data-p=steer>
{{if $.Admin}}<section><h2>Steer{{if .Inbox}} · {{.Inbox}} queued{{end}}</h2><div class=dim style="font-size:12px;margin-bottom:.4rem">Applied by the loop before its next increment, never mid-attempt.</div>
<select id=ik style="width:100%;padding:.5rem;background:#0e1014;color:#fff;border:1px solid #2b3148;border-radius:8px"><option value=hint>Hint for an increment (id + text)</option><option value=add>Add increment at the top (text)</option><option value=skip>Skip (block) an increment (id)</option><option value=bug>Ticket: bug</option><option value=feature>Ticket: feature</option><option value=goal>Ticket: goal change (wins where it differs)</option></select>
<select id=iurg style="width:100%;padding:.5rem;margin-top:.4rem;background:#0e1014;color:#fff;border:1px solid #2b3148;border-radius:8px"><option value=normal>urgency: normal (the lead fits it in by dependency)</option><option value=urgent>urgency: urgent (before all other open work)</option><option value=low>urgency: low (after the current milestone)</option></select>
<input id=iid placeholder="increment id, e.g. P14b.2 (hint and skip only)"><textarea id=itx rows=3 style="width:100%;padding:.6rem;border-radius:8px;border:1px solid #2b3148;background:#0e1014;color:#fff" placeholder="hint text, the new increment on one line, or the ticket: what is wrong or wanted, and how to tell it works"></textarea>
<button onclick="steer('{{.Name}}')">Queue</button><div id=smsg class=dim style="margin-top:.4rem"></div></section>{{end}}
</div>
<div class=pane data-p=sessions>{{if .Sessions}}<section><h2>Sessions · avg per role (ctx = avg peak)</h2><table style="font-size:12px"><tr><th>role</th><th>model</th><th>n</th><th>avg time</th><th>tok/s</th><th>ctx</th></tr>{{range .Sessions}}<tr><td>{{.Role}}</td><td class=dim>{{.Model}}</td><td>{{.N}}</td><td>{{.AvgTime}}</td><td>{{.AvgTok}}</td><td>{{.AvgCtx}}</td></tr>{{end}}</table></section>{{end}}</div>
<div class=pane data-p=playbook>{{if .Lessons}}<section><h2>Playbook (LESSONS.md)</h2><pre class=goal>{{.Lessons}}</pre></section>{{end}}</div>
<div class=pane data-p=commits><section><h2>Recent commits</h2>{{range .Commits}}<div><span class=hash>{{.Hash}}</span> {{.Subject}} <span class=dim>· {{.When}}</span></div>{{end}}</section></div>
<div class=pane data-p=project><section><h2>Project</h2><div class=dim>{{.Path}}</div>{{if .Endpoints}}<div style="margin:.3rem 0">{{range .Endpoints}}<span class="pill {{if .Up}}ok{{else}}off{{end}}">{{.Name}} {{if .Up}}up{{else}}down{{end}}</span> {{end}}</div>{{end}}<div class=dim>openloop {{.Rev}}</div>{{if $.Admin}}<div style="margin-top:.5rem"><button class="btn stop" style="width:auto" onclick="if(confirm('Restart discards the unfinished attempt. Continue?'))act('{{.Name}}','restart')">Restart loop</button></div>{{end}}{{if .Ladder}}<div class=dim>models: {{.Ladder}}</div>{{end}}<h2 style="margin-top:1rem">Goal</h2><pre class=goal>{{.Goal}}</pre></section></div>
</div>
</div><section><h2>Log</h2><div class=log>{{range .Log}}<div class="{{.Class}}">{{.HTML}}</div>{{end}}</div></section></div>{{end}}{{end}}</main>
<script>setInterval(function(){var a=document.activeElement,t=document.getElementById('itx'),k=document.getElementById('ik'),u=document.getElementById('iurg'),d=document.getElementById('iid');if(location.search.indexOf('tab=files')<0&&!(a&&(a.tagName=='TEXTAREA'||a.tagName=='INPUT'||a.tagName=='SELECT'))&&!(t&&t.value)&&!(d&&d.value)&&!(k&&k.selectedIndex>0)&&!(u&&u.selectedIndex>0))location.reload()},15000)
async function post(p,b){var r=await fetch(p,{method:'POST',headers:{'Content-Type':'application/json','X-OpenLoop':'1'},body:JSON.stringify(b||{})});try{return await r.json()}catch(e){return {}}}
async function act(n,a){var j=await post('/api/projects/'+n+'/'+a);alert(j.error||j.message||'ok');location.reload()}
async function steer(n){var k=document.getElementById('ik').value,t=(k=='bug'||k=='feature'||k=='goal');var j=await post('/api/projects/'+n+'/inbox',{kind:k,id:t?document.getElementById('iurg').value:document.getElementById('iid').value,text:document.getElementById('itx').value});document.getElementById('smsg').textContent=j.error||j.message;if(!j.error){document.getElementById('itx').value='';document.getElementById('iid').value='';document.getElementById('ik').selectedIndex=0;document.getElementById('iurg').selectedIndex=0}}
</script><script>document.addEventListener('click',function(e){var c=e.target.closest&&e.target.closest('.cl,.pane .md li');if(c)c.classList.toggle('open')});(function(){var bs=document.querySelectorAll('.stabs button');if(!bs.length)return;function show(t){var any=false;bs.forEach(function(b){if(b.dataset.t==t)any=true});if(!any)t=bs[0].dataset.t;bs.forEach(function(b){b.classList.toggle('on',b.dataset.t==t)});document.querySelectorAll('.pane').forEach(function(p){p.classList.toggle('on',p.dataset.p==t)});localStorage.setItem('ol-tab',t)}bs.forEach(function(b){b.onclick=function(){show(b.dataset.t)}});show(localStorage.getItem('ol-tab')||'plan')})()</script><script>document.querySelectorAll('.log:not(.files),.log[data-bottom],.md[data-bottom]').forEach(function(e){e.scrollTop=e.scrollHeight})</script>`))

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

var projectsPage = template.Must(template.New("pr").Parse(`<!doctype html><meta charset=utf-8><meta name=viewport content="width=device-width,initial-scale=1"><title>projects · openloop</title><style>` + css + `
table{width:100%;border-collapse:collapse}td,th{text-align:left;padding:.5rem .6rem;border-bottom:1px solid #232734}th{color:#8b93a7;font-size:12px;text-transform:uppercase}
.btn{display:inline-block;width:auto;padding:.3rem .8rem;margin-right:.3rem}.btn.stop{background:#8a3b3b}textarea{width:100%;min-height:7rem;padding:.6rem;margin:.5rem 0 1rem;border-radius:8px;border:1px solid #2b3148;background:#0e1014;color:#fff;font:13px ui-monospace,monospace}
#msg{margin:1rem 0;padding:.7rem 1rem;border-radius:8px;display:none;white-space:pre-wrap;word-break:break-all}#msg.ok{display:block;background:#17391f}#msg.bad{display:block;background:#3d1b1b}
form.new{max-width:none;margin:0;border:0;padding:0;background:none}.guide{background:#13203a;border:1px solid #25427a;border-radius:10px;padding:.8rem 1rem}.guide ol{margin:.5rem 0;padding-left:1.2rem}</style>
<header><h1>◯ openloop</h1><nav><a href="/">Dashboards</a><a href="/projects" class=on>Projects</a></nav>{{if .Auth}}<a href=/logout>Sign out</a>{{end}}</header>
<main><div id=msg></div>
<section><h2>Projects</h2><table><tr><th>Name</th><th>State</th><th>Endpoint</th><th>Models</th><th></th></tr>
{{range .Rows}}<tr><td><a href="/?r={{.Idx}}" style="color:#8fb0ee">{{.Name}}</a></td><td><span class="pill {{if eq .State "running"}}ok{{else if eq .State "stopped"}}dim{{else}}off{{end}}">{{.State}}</span></td><td>{{.Provider}}</td><td class=dim>{{.Ladder}}</td>
<td>{{if $.Admin}}{{if eq .State "awaiting-key"}}<button class=btn onclick="act('{{.Name}}','connect')">Connect</button>{{else if eq .State "running"}}<button class="btn stop" onclick="act('{{.Name}}','stop')">Stop</button>{{else}}<button class=btn onclick="act('{{.Name}}','start')">Start</button>{{end}}{{end}}</td></tr>
{{if .PubKey}}<tr><td colspan=5><div class=guide><b>Next: give this project write access to {{.Remote}}</b><ol>
<li>Create that repository on GitHub if it does not exist yet (empty: no README, no licence).</li>
<li>Open <a href="{{.KeysURL}}" target=_blank rel=noopener style="color:#8fb0ee">the deploy-keys page</a>, title it <i>openloop</i>, paste the key below, tick <b>Allow write access</b>, press Add key.</li>
<li>Come back and press <b>Connect</b>. The key works for this one repository only.</li></ol>
<pre id="key-{{.Name}}" style="word-break:break-all">{{.PubKey}}</pre><button class=btn onclick="copyKey('{{.Name}}')">Copy key</button></div></td></tr>{{end}}
{{if and $.Admin (ne .State "awaiting-key")}}<tr><td colspan=5 style="border-bottom:1px solid #232734"><details><summary class=dim style="cursor:pointer">Models, ROMs and other files</summary>
<div style="padding:.6rem 0"><div class=dim style="margin-bottom:.3rem">Models (1st try, then escalate; applies at the next start)</div><div class=rungs data-cur="{{.Ladder}}" id="rungs-{{.Name}}"></div><button class=btn onclick="saveLadder('{{.Name}}')">Save models</button>
<div class=dim style="margin:.8rem 0 .3rem">Files in roms/ (never committed): {{range .Assets}}<code>{{.}}</code> {{else}}none yet{{end}}</div>
<input type=file id="file-{{.Name}}" style="width:auto;display:inline;margin:0"> <button class=btn onclick="upload('{{.Name}}')">Upload</button></div></details></td></tr>{{end}}{{end}}</table></section>
{{if .Admin}}<section><h2>New project</h2><form class=new onsubmit="return create(this)">
<div class=dim>Name (letters, digits, dashes)</div><input name=name placeholder="qwenboy" required pattern="[a-z0-9][a-z0-9-]{0,39}">
<div class=dim>Brief: what to build, language/stack, and what "working" looks like. It becomes GOAL.md.</div><textarea name=brief required></textarea>
<label class=dim style="display:flex;gap:.5rem;align-items:center;margin-bottom:1rem"><input type=checkbox name=evidence checked style="width:auto;margin:0"> Add the evidence rule (the agent must build a proof-of-work check first and may not claim what it did not run). Recommended.</label>
<label class=dim style="display:flex;gap:.5rem;align-items:center;margin-bottom:1rem"><input type=checkbox name=tdd checked style="width:auto;margin:0"> Enforce test-first (every code change needs a new test in its own file that fails on the old code). Recommended.</label>
<div class=dim>GitHub repository over SSH, e.g. git@github.com:you/qwenboy.git (create it empty first; leave blank for a local-only project)</div><input name=remote placeholder="git@github.com:owner/repo.git">
<div class=dim>Models</div><div class=rungs id=rungs-new data-cur=""></div>
<button>Create</button></form></section>{{end}}</main>
<script>
var MODELS={{.Models}};
function msg(t,bad){var m=document.getElementById('msg');m.className=bad?'bad':'ok';m.textContent=t;window.scrollTo(0,0)}
async function post(path,body,raw){var h={'X-OpenLoop':'1'};if(!raw)h['Content-Type']='application/json';var r=await fetch(path,{method:'POST',headers:h,body:raw?body:JSON.stringify(body||{})});var j={};try{j=await r.json()}catch(e){}return j}
async function act(n,a){var j=await post('/api/projects/'+n+'/'+a);if(j.error){msg(j.error,true)}else{msg(j.message||'ok');setTimeout(function(){location.reload()},900)}}
function buildRungs(el){var cur=(el.dataset.cur||'').split(',').filter(Boolean),labels=['1st try','then','then'];
 for(var i=0;i<3;i++){var s;if(MODELS.length){s=document.createElement('select');if(i){var o=document.createElement('option');o.value='';o.textContent='(none)';s.appendChild(o)}MODELS.forEach(function(m){var p=document.createElement('option');p.value=m;p.textContent=m;s.appendChild(p)});s.value=cur[i]||(i?'':(MODELS.find(function(m){return /qwen4/.test(m)})||MODELS[0]))}else{s=document.createElement('input');s.placeholder='provider/model#variant';s.value=cur[i]||''}
  s.className='rung';s.style.cssText='width:auto;min-width:280px;margin:0 .5rem .4rem 0;padding:.4rem;background:#0e1014;color:#fff;border:1px solid #2b3148;border-radius:8px';s.title=labels[i];el.appendChild(s)}}
function ladderOf(el){return Array.prototype.map.call(el.querySelectorAll('.rung'),function(s){return s.value.trim()}).filter(Boolean).join(',')}
document.querySelectorAll('.rungs').forEach(buildRungs);
async function saveLadder(n){var j=await post('/api/projects/'+n+'/ladder',{ladder:ladderOf(document.getElementById('rungs-'+n))});if(j.error){msg(j.error,true)}else{msg(j.message);setTimeout(function(){location.reload()},900)}}
async function upload(n){var f=document.getElementById('file-'+n).files[0];if(!f){msg('Choose a file first',true);return}var j=await post('/api/projects/'+n+'/assets?file='+encodeURIComponent(f.name),f,true);if(j.error){msg(j.error,true)}else{msg(j.message);setTimeout(function(){location.reload()},1200)}}
function copyKey(n){var t=document.getElementById('key-'+n).textContent;if(navigator.clipboard){navigator.clipboard.writeText(t).then(function(){msg('Key copied')})}else{var r=document.createRange();r.selectNode(document.getElementById('key-'+n));getSelection().removeAllRanges();getSelection().addRange(r);msg('Key selected, press Ctrl+C')}}
async function create(f){var j=await post('/api/projects',{name:f.name.value,brief:f.brief.value,evidence:f.evidence.checked,tdd:f.tdd.checked,remote:f.remote.value,ladder:ladderOf(document.getElementById('rungs-new'))});
 if(j.error){msg(j.error,true)}else{msg(j.message||'created');setTimeout(function(){location.reload()},1500)}return false}
</script>`))

// newHandler serves the dashboards (read-only) and, when cfg.Ctl is set, the project controls (admin only).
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
	mux.HandleFunc("/projects", func(w http.ResponseWriter, r *http.Request) {
		if !need(w, r) {
			return
		}
		ps := projects()
		idx := map[string]int{}
		for i, p := range ps {
			idx[p.Name] = i
		}
		type row struct {
			projView
			Idx int
		}
		var rows []row
		if cfg.Ctl != nil {
			for _, pv := range cfg.Ctl.list() {
				rows = append(rows, row{pv, idx[pv.Name]})
			}
		} else {
			for i, p := range ps {
				rows = append(rows, row{projView{Name: p.Name, State: "n/a"}, i})
			}
		}
		projectsPage.Execute(w, struct {
			Rows        []row
			Admin, Auth bool
			Models      []string
		}{rows, cfg.Ctl != nil && role(r) == roleAdmin, cfg.Token != "" || cfg.AdminToken != "", modelCatalog()})
	})
	registerAPI(mux, cfg, need, role)
	spa := spaHandler() // the new dashboard; "/" and "/projects" move to it when the template pages are removed
	for _, prefix := range []string{"/p/", "/assets/"} {
		mux.HandleFunc(prefix, func(w http.ResponseWriter, r *http.Request) {
			if need(w, r) {
				spa.ServeHTTP(w, r)
			}
		})
	}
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
		i := -1 // ponytail: old index form, still used by the template dashboard until the cutover removes it
		fmt.Sscan(r.URL.Query().Get("r"), &i)
		if i < 0 || i >= len(ps) {
			http.NotFound(w, r)
			return
		}
		serveEvidence(w, ps[i].Repo, r.URL.Query().Get("f"))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		if !need(w, r) {
			return
		}
		ps := projects()
		if redirectOldIndex(w, r, ps) {
			return
		}
		if len(ps) == 0 {
			if cfg.Ctl != nil {
				http.Redirect(w, r, "/projects", http.StatusSeeOther)
			} else {
				http.Error(w, "no projects registered", http.StatusNotFound)
			}
			return
		}
		sel := 0
		fmt.Sscan(r.URL.Query().Get("r"), &sel)
		if sel < 0 || sel >= len(ps) {
			sel = 0
		}
		names := make([]string, len(ps))
		run := make([]bool, len(ps))
		for i, p := range ps {
			names[i], run[i] = p.Name, loopPID(p.Repo) > 0
		}
		data := struct {
			V        repoView
			Names    []string
			Run      []bool
			Sel      int
			Auth     bool
			HasCtl   bool
			Tab      string
			Files    []fileEntry
			FileKey  string
			FileName string
			Content  []logLine
			Markdown template.HTML
			Admin    bool
		}{V: viewOf(ps[sel].Repo), Names: names, Run: run, Sel: sel, Auth: cfg.Token != "" || cfg.AdminToken != "", HasCtl: cfg.Ctl != nil, Admin: cfg.Ctl != nil && role(r) == roleAdmin}
		data.V.Name = ps[sel].Name
		if r.URL.Query().Get("tab") == "files" {
			var f fileEntry
			data.Tab = "files"
			data.Files, f, data.Content = loadFile(ps[sel].Repo, r.URL.Query().Get("f"))
			data.FileKey, data.FileName = f.Key, f.Name
			if mdKeys[f.Key] {
				var sb strings.Builder
				for _, l := range data.Content {
					sb.WriteString(l.Text + "\n")
				}
				var cls func(string) string
				switch f.Key {
				case "plan":
					cls = func(l string) string {
						switch {
						case strings.Contains(l, "- [x]"):
							return "dim"
						case strings.Contains(l, "- [!]"):
							return "r"
						}
						return ""
					}
				case "notes":
					cls = lineClass
				}
				data.Markdown, data.Content = renderMDC(sb.String(), cls), nil
			}
		}
		page.Execute(w, data)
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
		}
	} else if admin != "" {
		fmt.Fprintln(os.Stderr, "OPENLOOP_ADMIN_TOKEN needs --projects <dir>; project controls are disabled")
	}
	srv := &http.Server{Addr: args[0], Handler: newHandler(cfg), ReadHeaderTimeout: 10 * time.Second}
	fmt.Fprintf(os.Stderr, "serving %d project(s) on %s (controls: %v)\n", len(cfg.Projects()), args[0], cfg.Ctl != nil)
	fmt.Fprintln(os.Stderr, srv.ListenAndServe())
	os.Exit(1)
}
