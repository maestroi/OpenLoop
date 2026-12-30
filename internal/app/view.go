package app

// Pure parsers behind the dashboard's JSON API: plan, tickets, milestones, timeline, and the overview assembled from them.

import (
	"io"
	"net/url"
	"openloop/internal/dur"
	"openloop/internal/redact"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// ---- plan ----

type planItem struct {
	ID       string `json:"id"`
	Text     string `json:"text"`
	State    string `json:"state"` // open | done | blocked | planned
	Depth    int    `json:"depth"`
	Section  string `json:"section,omitempty"`  // the "## " heading the item sits under
	Archived bool   `json:"archived,omitempty"` // moved to PLAN-archive.md
}

// planWithArchive: archived (finished) items first, then PLAN.md, so counts and the plan page cover the whole history.
func planWithArchive(repo string) []planItem {
	arch, _ := os.ReadFile(repo + "/PLAN-archive.md")
	plan, _ := os.ReadFile(repo + "/PLAN.md")
	items := parsePlan(string(arch))
	for i := range items {
		items[i].Archived = true
	}
	return append(items, parsePlan(string(plan))...)
}

var (
	planLineRe = regexp.MustCompile(`^(\s*)[-*]\s+\[([ xX!~])\]\s*(.*)$`)
	planIDRe   = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9.\-]{0,29}?)[:.]?\s+(.*)$`)
)

func parsePlan(plan string) []planItem {
	var out []planItem
	section := ""
	for _, l := range strings.Split(plan, "\n") {
		if strings.HasPrefix(l, "## ") {
			section = redact.RedactBare(strings.TrimSpace(l[3:]))
			continue
		}
		m := planLineRe.FindStringSubmatch(l)
		if m == nil {
			// a wrapped item continues on indented lines: join them (capped) so the text does not stop mid-sentence
			if t := strings.TrimSpace(l); len(out) > 0 && t != "" && l != t && !strings.HasPrefix(t, "#") && len(out[len(out)-1].Text) < 300 {
				out[len(out)-1].Text = strings.TrimSpace(out[len(out)-1].Text + " " + redact.RedactBare(t))
			}
			continue
		}
		it := planItem{Text: redact.RedactBare(strings.TrimSpace(m[3])), Depth: len(strings.ReplaceAll(m[1], "\t", "  ")) / 2, Section: section}
		switch m[2] {
		case "x", "X":
			it.State = "done"
		case "!":
			it.State = "blocked"
		case "~":
			it.State = "planned"
		default:
			it.State = "open"
		}
		if g := planIDRe.FindStringSubmatch(it.Text); g != nil && strings.ContainsAny(g[1], "0123456789") {
			it.ID, it.Text = g[1], strings.TrimSpace(g[2])
		}
		out = append(out, it)
	}
	return out
}

// ---- tickets (the format applyInbox writes) ----

type ticket struct {
	ID      string   `json:"id"`
	Kind    string   `json:"kind"`
	Urgency string   `json:"urgency"`
	When    string   `json:"when"`
	State   string   `json:"state"` // open | planned | done | wontfix
	Text    string   `json:"text"`
	PlanIDs []string `json:"planIds,omitempty"` // from `- [~] Tn ... -> 3a, 3b`
}

var ticketRe = regexp.MustCompile(`^- \[([ ~xX])\] (T\d+)(.*)$`)

func parseTickets(s string) []ticket {
	var out []ticket
	for _, l := range strings.Split(s, "\n") {
		if m := ticketRe.FindStringSubmatch(l); m != nil {
			t := ticket{ID: m[2], State: map[string]string{" ": "open", "~": "planned", "x": "done", "X": "done"}[m[1]], PlanIDs: []string{}}
			head, arrow, hasArrow := strings.Cut(m[3], "->")
			f := strings.Split(head, "·")
			if strings.Contains(strings.ToLower(head), "wontfix") {
				t.State = "wontfix"
			}
			if len(f) >= 4 {
				t.Kind, t.Urgency, t.When = strings.TrimSpace(f[1]), strings.TrimSpace(f[2]), strings.TrimSpace(f[3])
			}
			if hasArrow {
				for _, id := range strings.Split(arrow, ",") {
					if id = strings.TrimSpace(id); id != "" {
						t.PlanIDs = append(t.PlanIDs, id)
					}
				}
			}
			out = append(out, t)
		} else if len(out) > 0 && strings.HasPrefix(l, "  ") && strings.TrimSpace(l) != "" { // body line of the last ticket
			t := &out[len(out)-1]
			body := redact.RedactBare(strings.TrimSpace(l))
			if t.Text == "" {
				t.Text = body
			} else {
				t.Text += "\n" + body
			}
		}
	}
	return out
}

// ---- milestones ----

type milestone struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	State string `json:"state"`        // done | active | todo
	At    string `json:"at,omitempty"` // run time from the first start to its first close, e.g. "2h30m"
}

// the label must be followed by ":", ".", ")" or a spaced dash, so prose that merely starts with "M6 strengthened…" or
// "M7/M8 pending" is not a milestone
var milestoneRe = regexp.MustCompile(`(?m)^[\s#>*\-0-9.)]*\**(M\d+)\**(?:\s*[:.)]|\s+[-—])\s*(.*)$`)

// parseMilestones reads `M<n>` labelled lines from ACCEPTANCE.md. A milestone is done when it has at least one tagged
// check and all of them pass; the first one not done (or any with a passing check) is active; the rest are todo.
// Without M-lines there are no milestones (nil).
func parseMilestones(acceptance string, checks []check, latest map[string]checkRun) []milestone {
	var out []milestone
	seen := map[string]bool{}
	for _, m := range milestoneRe.FindAllStringSubmatch(acceptance, -1) {
		if seen[m[1]] {
			continue
		}
		seen[m[1]] = true
		out = append(out, milestone{ID: m[1], Title: strings.Trim(strings.TrimSpace(m[2]), "*"), State: "todo"})
	}
	sort.SliceStable(out, func(i, j int) bool { return milestoneNum(out[i].ID) < milestoneNum(out[j].ID) })
	firstOpen := true
	for i := range out {
		n, pass := 0, 0
		for _, c := range checks {
			if c.Milestone == out[i].ID {
				n++
				if latest[c.Name].Pass {
					pass++
				}
			}
		}
		switch {
		case n > 0 && pass == n:
			out[i].State = "done"
		case firstOpen || pass > 0:
			out[i].State = "active"
			firstOpen = false
		}
	}
	return out
}

var greenMilestoneRe = regexp.MustCompile(`^\[([0-9T:-]{19})\] (?:green: \[?(M\d+)[\]\s:.)]|(goal met))`)

// addMilestoneTimes stamps each milestone with the run time to its first close (`green: M<n>` or `green: [M<n>]` in the
// log, timed from the log's first start banner), and appends a DONE milestone once the goal was met. A milestone the
// loop closed is done unless one of its checks failed in a run after its last close: CHECKS.md only runs every few
// greens, so its latest run can predate the close by hours.
func addMilestoneTimes(ms []milestone, log string, checks []check, latest map[string]checkRun, ticked map[string]bool) []milestone {
	lastClose := map[string]time.Time{}
	for _, l := range strings.Split(log, "\n") {
		if m := greenMilestoneRe.FindStringSubmatch(l); m != nil && m[2] != "" {
			if t, err := time.ParseInLocation("2006-01-02T15:04:05", m[1], time.Local); err == nil {
				lastClose[m[2]] = t
			}
		}
	}
	active := false
	for i := range ms {
		if t, ok := lastClose[ms[i].ID]; ok && ms[i].State != "done" && !failedSince(ms[i].ID, t, checks, latest) {
			ms[i].State = "done"
		}
		if ticked[ms[i].ID] { // the lead ticked it in PLAN.md, its check already passing (qwenban bench: M4, M5 showed open)
			ms[i].State = "done"
		}
		if ms[i].State != "done" && (ms[i].State == "active" || !active) {
			ms[i].State, active = "active", true
		}
	}
	var start time.Time
	if m := startedRe.FindStringSubmatch(log); m != nil {
		start, _ = time.ParseInLocation("2006-01-02 15:04", m[1], time.Local)
	}
	if start.IsZero() {
		return ms
	}
	closed := map[string]string{}
	for _, l := range strings.Split(log, "\n") {
		m := greenMilestoneRe.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		t, err := time.ParseInLocation("2006-01-02T15:04:05", m[1], time.Local)
		id := m[2]
		if m[3] != "" {
			id = "DONE"
		}
		if err == nil && closed[id] == "" {
			closed[id] = dur.Format(t.Sub(start))
		}
	}
	for i := range ms {
		ms[i].At = closed[ms[i].ID]
	}
	if at := closed["DONE"]; at != "" {
		ms = append(ms, milestone{ID: "DONE", Title: "goal met", State: "done", At: at})
	}
	return ms
}

func failedSince(id string, t time.Time, checks []check, latest map[string]checkRun) bool {
	for _, c := range checks {
		if r, ok := latest[c.Name]; ok && c.Milestone == id && !r.Pass && r.Time > t.Unix() {
			return true
		}
	}
	return false
}

func milestoneNum(id string) int { n, _ := strconv.Atoi(strings.TrimPrefix(id, "M")); return n }

// ---- timeline ----

type timelineEvent struct {
	Time    string `json:"time"`
	Kind    string `json:"kind"` // green fail abort handoff lead split curate blocked ticket regression start
	Text    string `json:"text"`
	Session string `json:"session,omitempty"`
}

var sessLineRe = regexp.MustCompile(`^\[([^\]]+)\] ([a-z][a-z-]*) \[[^\]]+\] (\S+) \| `)

// lightEventRe: what the light loop did, so a night of it is not an empty timeline (OpenEmergence 2026-12-29).
var lightEventRe = regexp.MustCompile(`^light loop(: (one session (builds|fixes)|fault \d+:|this goal goes on with a full plan)| got stuck)`)

// parseTimeline turns log lines into events, newest first (at most n). A green or failed attempt links to the increment
// session that produced it; handoff, lead and curate link to their own session.
func parseTimeline(logTail string, n int) []timelineEvent {
	var ev []timelineEvent
	var lastInc string
	var pendingAbort []int // abort events waiting for the increment session summary that follows them
	for _, l := range strings.Split(logTail, "\n") {
		if len(l) < 22 || l[0] != '[' {
			continue
		}
		ts, msg := l[1:20], l[22:]
		if t, err := time.ParseInLocation("2006-01-02T15:04:05", ts, time.Local); err == nil {
			ts = t.Format(time.RFC3339) // the log has the VM's wall clock without a zone; a browser elsewhere read it as its own (CET: every "ago" 1h off)
		}
		add := func(kind, text, sess string) {
			ev = append(ev, timelineEvent{Time: ts, Kind: kind, Text: redact.RedactBare(tail(text, 200)), Session: sess})
		}
		if m := sessLineRe.FindStringSubmatch(l); m != nil {
			sess := ""
			if g := sessionIDRe.FindStringSubmatch(l); g != nil {
				sess = g[1]
			}
			switch m[2] {
			case "increment":
				lastInc = sess
				for _, i := range pendingAbort {
					ev[i].Session = sess
				}
				pendingAbort = nil
			case "handoff", "lead", "curate":
				add(m[2], m[2]+" "+m[3], sess)
			case "solo": // the light loop's sessions
				add("build", "built or repaired for "+m[3], sess)
			case "play", "retest":
				add("play", "tried it out for "+m[3], sess)
			}
			continue
		}
		switch {
		case strings.HasPrefix(msg, "branch: "):
			add("start", msg, "")
		case strings.HasPrefix(msg, "green: "):
			add("green", msg[7:], lastInc)
		case strings.HasPrefix(msg, "attempt ") && strings.Contains(msg, " failed"):
			add("fail", msg, lastInc)
		case strings.HasPrefix(msg, "ABORT:"):
			add("abort", msg[6:], "")
			pendingAbort = append(pendingAbort, len(ev)-1)
		case strings.HasPrefix(msg, "split ["):
			add("split", msg, "")
		case strings.HasPrefix(msg, "blocked"):
			add("blocked", msg, "")
		case strings.HasPrefix(msg, "REGRESSION:"):
			add("regression", msg, "")
		case strings.HasPrefix(msg, "inbox: applied"):
			add("ticket", msg, "")
		case strings.HasPrefix(msg, "set aside for later: "):
			add("blocked", msg, "")
		case strings.HasPrefix(msg, "lead: "):
			add("lead", msg[6:], "")
		case lightEventRe.MatchString(msg):
			add("light", head(strings.TrimPrefix(msg, "light loop: "), 200), "")
		case strings.HasPrefix(msg, "playbook updated"):
			add("curate", msg, "")
		}
	}
	for i, j := 0, len(ev)-1; i < j; i, j = i+1, j-1 {
		ev[i], ev[j] = ev[j], ev[i]
	}
	if len(ev) > n {
		ev = ev[:n]
	}
	return ev
}

// ---- tail reading ----

// openIn opens name inside dir, itself inside root, through os.Root, as the one path check every dashboard, evidence and
// MCP read shares (OL-17): no symlink or ".." leaves root or dir (a replaced dir included), the last component is never
// a link, a planted FIFO cannot block, and only a regular file opens.
func openIn(root, dir, name string) (*os.File, bool) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, false
	}
	defer r.Close()
	if dir != "" && dir != "." {
		sub, err := r.OpenRoot(dir)
		if err != nil {
			return nil, false
		}
		defer sub.Close()
		r = sub
	}
	// os.Root follows a last-component link that stays inside it even with O_NOFOLLOW (NOTES.md -> .git/config), so
	// Lstat first and require the opened file to be the one Lstat saw: no link, and no swap in between.
	li, err := r.Lstat(name)
	if err != nil || !li.Mode().IsRegular() {
		return nil, false
	}
	f, err := r.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, false
	}
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() || !os.SameFile(li, st) {
		f.Close()
		return nil, false
	}
	return f, true
}

// readTail returns at most maxBytes from the end of the file, starting at a line boundary ("" if unreadable).
func readTail(path string, maxBytes int64) string {
	return readTailIn(filepath.Dir(path), "", filepath.Base(path), maxBytes)
}

// readTailIn is readTail for name inside dir inside root (see openIn).
func readTailIn(root, dir, name string, maxBytes int64) string {
	f, ok := openIn(root, dir, name)
	if !ok {
		return ""
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return ""
	}
	cut := false
	if fi.Size() > maxBytes {
		f.Seek(fi.Size()-maxBytes, io.SeekStart)
		cut = true
	}
	b, _ := io.ReadAll(io.LimitReader(f, maxBytes))
	s := string(b)
	if cut {
		if i := strings.IndexByte(s, '\n'); i >= 0 {
			s = s[i+1:]
		} else {
			s = ""
		}
	}
	return s
}

// ---- proof ----

type proofRow struct {
	Check      string    `json:"check"`
	Milestone  string    `json:"milestone,omitempty"`
	Pass       bool      `json:"pass"`
	Ran        bool      `json:"ran"` // false: the check has no recorded run yet
	Metric     *float64  `json:"metric,omitempty"`
	Trend      []float64 `json:"trend,omitempty"`
	When       int64     `json:"when,omitempty"` // when the result last changed (unix)
	Ours       string    `json:"ours,omitempty"` // evidence file names, served by /evidence
	Ref        string    `json:"ref,omitempty"`
	Report     string    `json:"report,omitempty"`
	Unlabelled bool      `json:"unlabelled,omitempty"`
	Retired    string    `json:"retired,omitempty"`  // "superseded by <new>: <why>" while that retirement holds
	Group      string    `json:"group,omitempty"`    // the folder an unlabelled file is in, e.g. ux/1213-1540-re-check-b-dir
	LastPass   string    `json:"lastPass,omitempty"` // no recorded run yet: the commit it last passed at (regression state)
	Earlier    bool      `json:"earlier,omitempty"`  // from an earlier goal: in CHECKS.md (or written) before GOAL.md last changed
	Cmd        string    `json:"cmd,omitempty"`      // the check's command, as CHECKS.md gives it
	Tail       string    `json:"tail,omitempty"`     // the end of its latest run's output
	Last       int64     `json:"last,omitempty"`     // when it last ran (unix)
}

// goalChange is the commit that last changed GOAL.md and its time; the checks in CHECKS.md at that commit belong to
// earlier goals (their milestone tags name that goal's milestones).
func goalChange(repo string) (earlier map[string]bool, at time.Time) {
	earlier = map[string]bool{}
	c := goalCommit(repo)
	if c == "" {
		return earlier, at
	}
	out, err := exec.Command("git", "-C", repo, "log", "-1", "--format=%H %cI", c).Output()
	f := strings.Fields(string(out))
	if err != nil || len(f) != 2 {
		return earlier, at
	}
	at, _ = time.Parse(time.RFC3339, f[1])
	old, _ := exec.Command("git", "-C", repo, "show", f[0]+":CHECKS.md").Output()
	for _, c := range parseChecks(string(old), true) {
		earlier[c.Name] = true
	}
	return earlier, at
}

var milestoneTagRe = regexp.MustCompile(`\bM\d+\b`)

var slugRe = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

func checkSlug(name string) string { return strings.Trim(slugRe.ReplaceAllString(name, "-"), "-") }

// proofRows joins CHECKS.md, the run log and the evidence files by check slug; evidence that matches no check comes
// last as unlabelled rows (one per file).
func proofRows(repo string) []proofRow {
	checks := allChecks(repo) // retired ones too, marked: a person sees what was retired and why
	runs := readCheckRuns(repo, 2000)
	ev := listEvidence(repo)
	byName := map[string]bool{}
	for _, e := range ev {
		byName[e.Name] = true
	}
	used := map[string]bool{}
	pick := func(names ...string) string {
		for _, n := range names {
			if byName[n] {
				used[n] = true
				return n
			}
		}
		return ""
	}
	var rows []proofRow
	passedAt := readCheckState(repo)
	earlier, changed := goalChange(repo)
	gone := retired(repo)
	for _, c := range checks {
		r := proofRow{Check: c.Name, Milestone: c.Milestone, Earlier: earlier[c.Name], Retired: gone[c.Name], Cmd: c.Cmd}
		s := checkSlug(c.Name)
		r.Ours, r.Ref, r.Report = pick(s+".png", s+".ppm"), pick(s+".ref.png"), pick(s+".txt")
		for _, run := range runs {
			if run.Check != c.Name {
				continue
			}
			if !r.Ran || run.Pass != r.Pass {
				r.When = run.Time
			}
			r.Ran, r.Pass, r.Metric, r.Tail, r.Last = true, run.Pass, run.Metric, run.Tail, run.Time
			if run.Metric != nil {
				r.Trend = append(r.Trend, *run.Metric)
			}
		}
		if sha := passedAt[c.Name]; !r.Ran && sha != "" {
			r.LastPass = sha[:min(7, len(sha))]
		}
		if len(r.Trend) > 10 {
			r.Trend = r.Trend[len(r.Trend)-10:]
		}
		rows = append(rows, r)
	}
	for _, e := range ev {
		if !used[e.Name] {
			r := proofRow{Check: e.Name, Unlabelled: true, Report: pick2(e.Name, ".txt"), Ours: pick2(e.Name, ".png", ".ppm"), Earlier: e.Mod.Before(changed)}
			if i := strings.LastIndex(e.Name, "/"); i >= 0 { // a [ux] session's numbered screenshots: one group per folder
				r.Group, r.Check = e.Name[:i], e.Name[i+1:]
				r.Milestone = milestoneTagRe.FindString(r.Group)
			}
			rows = append(rows, r)
		}
	}
	return rows
}

func pick2(name string, exts ...string) string {
	for _, e := range exts {
		if strings.HasSuffix(name, e) {
			return name
		}
	}
	return ""
}

// ---- overview ----

type nowView struct {
	Role      string   `json:"role"`
	Model     string   `json:"model"`
	Increment string   `json:"increment"`
	Started   int64    `json:"started"`
	Steps     int      `json:"steps"`
	Tools     int      `json:"tools"`
	Ctx       int      `json:"ctx"`
	CtxCap    int      `json:"ctxCap"`
	Calls     []string `json:"calls"`
	BuildsOn  bool     `json:"buildsOn"` // the last thing before this attempt was a handoff
}

type overviewStats struct {
	Greens    int    `json:"greens"`
	CapAborts int    `json:"capAborts"`
	MedianCtx string `json:"medianCtx"`
}

type goalView struct {
	NN       string `json:"nn"`
	Slug     string `json:"slug"`
	Finished string `json:"finished"`
	PR       string `json:"pr"`
}

type overview struct {
	Name       string          `json:"name"`
	State      string          `json:"state"` // running | stopped | done | waiting
	Ladder     string          `json:"ladder"`
	Rev        string          `json:"rev"`
	Uptime     string          `json:"uptime"`
	Age        string          `json:"age,omitempty"`        // since the project's first start (the first banner in the log)
	EndpointUp *bool           `json:"endpointUp,omitempty"` // the first ladder model's endpoint answers; nil = unknown
	Done       int             `json:"done"`
	Open       int             `json:"open"`
	Blocked    int             `json:"blocked"`
	Milestones []milestone     `json:"milestones"`
	Stats      overviewStats   `json:"stats"`
	Now        *nowView        `json:"now"`
	Next       []planItem      `json:"next"`
	Tickets    []ticket        `json:"tickets"`
	Proof      *proofRow       `json:"proof"`
	Timeline   []timelineEvent `json:"timeline"`
	LogTail    []string        `json:"logTail"`
	Goals      []goalView      `json:"goals"`
	Uses       []string        `json:"uses"`
	UsedBy     []string        `json:"usedBy"`
	Queued     []string        `json:"queued"`          // queued goal folders, next first
	Repo       string          `json:"repo,omitempty"`  // https://github.com/owner/name from PROJECT_REMOTE_URL
	PR         string          `json:"pr,omitempty"`    // the pull requests of the current goal branch
	Light      *lightView      `json:"light,omitempty"` // the goal runs, or ran, in the light loop
	Mode       *modeChoice     `json:"mode,omitempty"`  // how the goal gets built, when somebody chose
}

const overviewLogBytes = 1 << 20 // the tail is enough for the header; the whole log can be many MB

var (
	startedRe      = regexp.MustCompile(`OPENLOOP  started (\d{4}-\d\d-\d\d \d\d:\d\d)`)
	bannerLadderRe = regexp.MustCompile(`OPENLOOP  started .* ladder: (.*)$`)
)

func overviewOf(p project) overview {
	repo := p.Repo
	logTail := readTail(repo+"/openloop.log", overviewLogBytes)
	planB, _ := os.ReadFile(repo + "/PLAN.md")
	archB, _ := os.ReadFile(repo + "/PLAN-archive.md")
	ticketsB, _ := os.ReadFile(repo + "/TICKETS.md")
	accB, _ := os.ReadFile(repo + "/ACCEPTANCE.md")
	lines := strings.Split(strings.TrimRight(logTail, "\n"), "\n")
	sum := summarize(logTail, string(archB)+"\n"+string(planB))
	o := overview{Name: p.Name, Rev: version, Done: sum.Done, Open: sum.Open, Blocked: sum.Skipped,
		Stats:   overviewStats{Greens: sum.Green, CapAborts: sum.Aborts, MedianCtx: medianGreenCtx(lines)},
		Tickets: parseTickets(string(ticketsB)), Timeline: parseTimeline(logTail, 20)}
	for _, it := range parsePlan(string(planB)) {
		if it.State == "open" && len(o.Next) < 6 {
			o.Next = append(o.Next, it)
		}
	}
	runs := readCheckRuns(repo, 2000)
	checks := readChecks(repo)
	// ponytail: reads the whole log on each overview; cache by size if logs grow past tens of MB
	o.Milestones = goalMilestones(repo, string(accB), checks, latestRuns(runs))
	o.Proof = pickProof(proofRows(repo), o.Milestones, runs)
	for i := len(lines) - 1; i >= 0 && len(o.LogTail) < 50; i-- {
		if lines[i] != "" {
			o.LogTail = append([]string{redact.RedactBare(lines[i])}, o.LogTail...)
		}
	}
	var started time.Time
	for _, l := range lines {
		if m := startedRe.FindStringSubmatch(l); m != nil {
			started, _ = time.ParseInLocation("2006-01-02 15:04", m[1], time.Local)
			if g := bannerLadderRe.FindStringSubmatch(l); g != nil {
				o.Ladder = strings.TrimSpace(g[1])
			}
		}
	}
	last := ""
	if len(lines) > 0 {
		last = lines[len(lines)-1]
	}
	o.State = loopState(repo, last)
	if head := readHead(repo+"/openloop.log", 64<<10); head != "" {
		if m := startedRe.FindStringSubmatch(head); m != nil {
			if t, err := time.ParseInLocation("2006-01-02 15:04", m[1], time.Local); err == nil {
				o.Age = dur.Format(time.Since(t))
			}
		}
	}
	if first, _, _ := strings.Cut(o.Ladder, ","); first != "" {
		if u := modelURL(strings.TrimSpace(first)); u != "" {
			up := endpointUp(strings.TrimSpace(first))
			o.EndpointUp = &up
		}
	}
	if o.Tickets == nil { // the UI iterates these; null would need a check at every use
		o.Tickets = []ticket{}
	}
	if o.Timeline == nil {
		o.Timeline = []timelineEvent{}
	}
	if o.LogTail == nil {
		o.LogTail = []string{}
	}
	if o.Next == nil {
		o.Next = []planItem{}
	}
	o.Goals = goalViewsOf(repo)
	o.Uses = usesOf(p.Name)
	o.UsedBy = usedByOf(p.Name)
	if env := projectEnv(p.Name); ghRepoOf(env["PROJECT_REMOTE_URL"]) != "" {
		o.Repo = "https://github.com/" + ghRepoOf(env["PROJECT_REMOTE_URL"])
		if br := env["OPENLOOP_GOAL_BRANCH"]; br != "" {
			o.PR = o.Repo + "/pulls?q=" + url.QueryEscape("is:pr head:"+br)
		}
	}
	o.Queued = []string{}
	for _, d := range queuedGoals(projectsDir(), p.Name) {
		o.Queued = append(o.Queued, filepath.Base(d))
	}
	if o.Goals == nil {
		o.Goals = []goalView{}
	}
	if o.Uses == nil {
		o.Uses = []string{}
	}
	if o.UsedBy == nil {
		o.UsedBy = []string{}
	}
	if c := goalMode(repo); c.Mode != "" {
		o.Mode = &c
	}
	o.Light = lightViewOf(repo, o.State == "running" || o.State == "waiting")
	if o.State == "running" || o.State == "waiting" {
		if !started.IsZero() {
			o.Uptime = dur.Format(time.Since(started))
		}
		o.Now = nowOf(repo, o.Timeline)
	}
	return o
}

// goalViewsOf reads goals/*/RESULT.md into overview rows (NN/slug from the folder name).
func goalViewsOf(repo string) []goalView {
	var out []goalView
	for _, d := range goalDirs(repo) {
		base := filepath.Base(d)
		nn, slug, _ := strings.Cut(base, "-")
		gv := goalView{NN: nn, Slug: slug}
		b, err := os.ReadFile(filepath.Join(d, "RESULT.md"))
		if err == nil {
			for _, l := range strings.Split(string(b), "\n") {
				if v, ok := strings.CutPrefix(l, "Finished: "); ok {
					gv.Finished = strings.TrimSpace(v)
				} else if v, ok := strings.CutPrefix(l, "PR: "); ok {
					gv.PR = strings.TrimSpace(v)
				}
			}
		}
		out = append(out, gv)
	}
	return out
}

// usesOf lists OPENLOOP_USES from the project's env file.
func usesOf(name string) []string {
	raw := projectEnv(name)["OPENLOOP_USES"]
	if raw == "" {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, p := range strings.Split(raw, ",") {
		p = strings.TrimSpace(p)
		if p == "" || !usedNameRe.MatchString(p) || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

// usedByOf lists other projects whose OPENLOOP_USES includes name.
func usedByOf(name string) []string {
	var out []string
	for _, p := range loadProjects(projectsDir()) {
		if p.Name == name {
			continue
		}
		for _, u := range usesOf(p.Name) {
			if u == name {
				out = append(out, p.Name)
				break
			}
		}
	}
	return out
}

// loopPIDOf is loopPID, replaceable in tests (there is no real loop process to find).
var loopPIDOf = loopPID

// loopState: running | waiting (the model endpoint is down) | done | stopped. lastLine is the newest log line.
// waitingRe: the loop's own "model unavailable" line, not any line that quotes "waiting for" (cargo prints
// "waiting for other jobs to finish" and the TDD gate logs it)
var waitingRe = regexp.MustCompile(`^\[[0-9T:-]{19}\] model unavailable; waiting for`)

// goalLog is openloop.log from the first run started after GOAL.md last changed: a project's next goal reuses milestone
// names (M1, M2 ...), and the last goal's `green: M1` and `goal met` lines made the new goal show as done.
// cut: an earlier goal's runs were dropped, so CHECKS.md's milestone tags may be that goal's (M3 then is not M3 now).
func goalLog(repo string) (log string, cut bool) {
	b, _ := os.ReadFile(repo + "/openloop.log")
	log = string(b)
	changed, ok := goalChanged(repo)
	if !ok {
		return log, false
	}
	changed = changed.Truncate(time.Minute)
	for i, loc := range startedLineRe.FindAllStringSubmatchIndex(log, -1) {
		t, err := time.ParseInLocation("2006-01-02 15:04", log[loc[2]:loc[3]], time.Local)
		if err == nil && !t.Before(changed) {
			return log[loc[0]:], i > 0
		}
	}
	return log, false
}

// goalChanged: when GOAL.md last changed (the current goal's start).
func goalChanged(repo string) (time.Time, bool) {
	c := goalCommit(repo)
	if c == "" {
		return time.Time{}, false
	}
	out, err := exec.Command("git", "-C", repo, "log", "-1", "--format=%cI", c).Output()
	if err != nil {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(string(out)))
	return t, err == nil
}

// goalMilestones: after a goal change a milestone is done only when the loop closed it in this goal's runs.
func goalMilestones(repo, acceptance string, checks []check, latest map[string]checkRun) []milestone {
	log, cut := goalLog(repo)
	tagged := checks
	if cut {
		// a new goal's checks reuse the earlier goal's names (m1, m2, …): only runs since this goal began count
		// (qwenban bench goal 2: the fast path labels no item M<n>, so its milestones stayed open after the goal was met)
		// and the earlier goal's own checks never count: their (M1)…(M13) tags name its milestones, and they keep passing,
		// so every new milestone sharing a number showed active at once (qwen8080 ZX goal, 2026-12-17)
		tagged = nil
		if earlier, since := goalChange(repo); !since.IsZero() {
			fresh := map[string]checkRun{}
			for k, r := range latest {
				if r.Time >= since.Unix() {
					fresh[k] = r
				}
			}
			for _, c := range checks {
				if !earlier[c.Name] {
					tagged = append(tagged, c)
				}
			}
			latest = fresh
		}
	}
	// a milestone whose items all carry a letter (OpenEmergence closed M4 with "M4c rework — … as a whole") counts as
	// ticked once PLAN.md keeps none of its items open
	plan, _ := os.ReadFile(filepath.Join(repo, "PLAN.md"))
	open := map[string]bool{}
	for _, m := range openAnyMilestoneRe.FindAllStringSubmatch(string(plan), -1) {
		open[m[1]] = true
	}
	ticked := map[string]bool{}
	for _, f := range []string{"PLAN-archive.md", "PLAN.md"} { // the archive holds this goal's items only: goals/ keeps earlier ones
		b, _ := os.ReadFile(filepath.Join(repo, f))
		for _, m := range tickedMilestoneRe.FindAllStringSubmatch(string(b), -1) {
			ticked[m[1]] = true
		}
		for _, m := range tickedLetteredRe.FindAllStringSubmatch(string(b), -1) {
			ticked[m[1]] = ticked[m[1]] || !open[m[1]]
		}
	}
	ms := parseMilestones(acceptance, tagged, latest)
	// passing checks alone never close a milestone the plan still has open: helper checks tagged with it (test ROMs
	// fetched, a compare script's own tests) pass before its real check exists (qwengb M3/M4, 2026-12-17)
	for _, l := range strings.Split(string(plan), "\n") {
		m := openMilestoneRe.FindStringSubmatch(l)
		for i := range ms {
			if m != nil && ms[i].ID == m[1] && ms[i].State == "done" && !ticked[m[1]] {
				ms[i].State = "todo"
			}
		}
	}
	return addMilestoneTimes(ms, log, checks, latest, ticked)
}

var tickedMilestoneRe = regexp.MustCompile(`(?m)^- \[x\] \[?(M\d+)\b`)

var (
	tickedLetteredRe   = regexp.MustCompile(`(?m)^- \[x\] \[?(M\d+)[a-z]`)
	openAnyMilestoneRe = regexp.MustCompile(`(?m)^\s*- \[[ !]\]\s+\**\[?(M\d+)(?:[^\d]|$)`)
)

var startedLineRe = regexp.MustCompile(`(?m)^.*OPENLOOP  started (\d{4}-\d\d-\d\d \d\d:\d\d)`)

func loopState(repo, lastLine string) string {
	switch {
	case loopPIDOf(repo) > 0 && waitingRe.MatchString(lastLine):
		return "waiting"
	case loopPIDOf(repo) > 0:
		return "running"
	case goalAccepted(repo): // a DONE file alone is only a claim
		return "done"
	}
	return "stopped"
}

// nowOf is the live session card; nil unless a loop process exists (a stale openloop-live.json must not show as running).
func nowOf(repo string, timeline []timelineEvent) *nowView {
	if loopPIDOf(repo) <= 0 {
		return nil
	}
	ls, ok := readLive(repo)
	if !ok {
		return nil
	}
	return &nowView{Role: ls.Role, Model: ls.Model, Increment: redact.RedactBare(ls.Increment), Started: ls.Started, Steps: ls.Steps, Tools: ls.Tools, Ctx: ls.Ctx, CtxCap: ls.CtxCap, Calls: redactAll(ls.Calls), BuildsOn: buildsOn(timeline)}
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

func redactAll(ss []string) []string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = redact.RedactBare(s)
	}
	return out
}

// buildsOn: the newest of handoff / green / fail in the timeline is a handoff, so the running attempt resumed its findings.
func buildsOn(tl []timelineEvent) bool {
	for _, e := range tl {
		switch e.Kind {
		case "handoff":
			return true
		case "green", "fail":
			return false
		}
	}
	return false
}

// pickProof: the first check of the active milestone, else the most recently changed check.
func pickProof(rows []proofRow, ms []milestone, runs []checkRun) *proofRow {
	for _, m := range ms {
		if m.State != "active" {
			continue
		}
		for i := range rows {
			if rows[i].Milestone == m.ID && !rows[i].Unlabelled && !rows[i].Earlier {
				return &rows[i]
			}
		}
	}
	var best *proofRow
	for i := range rows {
		if !rows[i].Unlabelled && !rows[i].Earlier && rows[i].Ran && (best == nil || rows[i].When > best.When) {
			best = &rows[i]
		}
	}
	return best
}

// medianGreenCtx: median "ctx peak" of the increment sessions that ended in a green line.
func medianGreenCtx(lines []string) string {
	var ctx []int
	last := -1
	for _, l := range lines {
		if g := sessRe.FindStringSubmatch(l); g != nil && g[1] == "increment" {
			if c := ctxRe.FindStringSubmatch(l); c != nil {
				f, _ := strconv.ParseFloat(c[1], 64)
				if c[2] == "k" {
					f *= 1000
				}
				last = int(f)
			}
		} else if strings.Contains(l, "] green:") && last >= 0 {
			ctx, last = append(ctx, last), -1
		}
	}
	if len(ctx) == 0 {
		return ""
	}
	sort.Ints(ctx)
	return k(ctx[len(ctx)/2])
}

func readHead(path string, n int) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	b := make([]byte, n)
	k, _ := io.ReadFull(f, b)
	return string(b[:k])
}

// endpointUp is modelUp cached for 30s: the overview is rebuilt every few seconds per viewer, and a dead endpoint
// costs a full probe timeout.
var (
	epMu    sync.Mutex
	epCache = map[string]struct {
		up bool
		at time.Time
	}{}
)

func endpointUp(model string) bool {
	epMu.Lock()
	c, ok := epCache[model]
	epMu.Unlock()
	if ok && time.Since(c.at) < 30*time.Second {
		return c.up
	}
	up := modelUp(model)
	epMu.Lock()
	epCache[model] = struct {
		up bool
		at time.Time
	}{up, time.Now()}
	epMu.Unlock()
	return up
}
