package app

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"openloop/internal/logx"
	"openloop/internal/ppm"
	"openloop/internal/redact"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// All three channels below live in .git/, so they never dirty the working tree or get committed.
func gitSub(repo, name string) string { return filepath.Join(repo, ".git", name) }

// ---- live state: the driver writes what the current session is doing; the dashboard reads it ----

type liveState struct {
	Role, Model, Increment string
	Started, Updated       int64 // unix seconds
	Steps, Tools, Ctx      int
	CtxCap                 int // the session's context cap (0 = none): the web service has no project env to know it
	Calls                  []string
}

// besideSession: a session runs at the same time, and the live card shows that one, not the checks.
var besideSession atomic.Bool

var curIncrement string // the plan line being worked on (set by the loop), shown in the live card

var liveMu sync.Mutex // the session's events and its watcher write the same file

func writeLive(repo string, ls liveState) {
	liveMu.Lock()
	defer liveMu.Unlock()
	putLive(repo, ls)
}

// touchLive keeps a session on the card while one long command gives no events: OpenEmergence's page said "between
// sessions" during each test run of more than three minutes (2026-12-29).
func touchLive(repo string) {
	liveMu.Lock()
	defer liveMu.Unlock()
	if ls, _ := readLive(repo); ls.Started > 0 {
		ls.Updated = time.Now().Unix()
		putLive(repo, ls)
	}
}

func putLive(repo string, ls liveState) {
	b, _ := json.Marshal(ls)
	tmp := gitSub(repo, "openloop-live.tmp")
	if os.WriteFile(tmp, b, 0644) == nil {
		os.Rename(tmp, gitSub(repo, "openloop-live.json"))
	}
}

func readLive(repo string) (liveState, bool) {
	var ls liveState
	b, err := os.ReadFile(gitSub(repo, "openloop-live.json"))
	if err != nil || json.Unmarshal(b, &ls) != nil {
		return ls, false
	}
	return ls, time.Since(time.Unix(ls.Updated, 0)) < 3*time.Minute // stale = no session running
}

func serveEvidence(w http.ResponseWriter, repo, name string) {
	f, ok := openEvidence(repo, name)
	if !ok {
		http.NotFound(w, nil)
		return
	}
	defer f.Close()
	w.Header().Set("X-Content-Type-Options", "nosniff")
	switch {
	case strings.HasSuffix(name, ".ppm"):
		w.Header().Set("Content-Type", "image/png")
		if ppm.ToPNG(f, w) != nil {
			http.Error(w, "bad image", http.StatusUnprocessableEntity)
		}
	case strings.HasSuffix(name, ".png"):
		w.Header().Set("Content-Type", "image/png")
		io.Copy(w, f)
	default:
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		io.Copy(w, f)
	}
}

// ---- inbox: the UI queues hints/plan edits; the driver applies them between increments (never mid-attempt) ----

type inboxItem struct {
	Kind string `json:"kind"` // hint | add | skip | bug | feature | goal | note | urgency | wontfix
	ID   string `json:"id"`   // increment id (hint, skip); urgency for new tickets; ticket id Tn for note/urgency/wontfix
	Text string `json:"text"` // hint/ticket body, new increment, note, urgency value, or wontfix reason
}

var idRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]{0,29}$`) // split items have hyphens: M3a-2c
var ticketIDRe = regexp.MustCompile(`^T\d+$`)

func queueInbox(repo string, it inboxItem) error {
	it.Text = strings.TrimSpace(it.Text)
	switch {
	case it.Kind == "hint" && idRe.MatchString(it.ID) && it.Text != "" && len(it.Text) <= 4000:
	case it.Kind == "add" && it.Text != "" && len(it.Text) <= 600 && !strings.Contains(it.Text, "\n"):
	case it.Kind == "skip" && idRe.MatchString(it.ID):
	case request[it.Kind] != "" && it.Text != "" && len(it.Text) <= 4000 && (it.ID == "" || it.ID == "low" || it.ID == "normal" || it.ID == "urgent"):
	case it.Kind == "note" && ticketIDRe.MatchString(it.ID) && it.Text != "" && len(it.Text) <= 4000:
	case it.Kind == "urgency" && ticketIDRe.MatchString(it.ID) && (it.Text == "low" || it.Text == "normal" || it.Text == "urgent"):
	case it.Kind == "wontfix" && ticketIDRe.MatchString(it.ID) && it.Text != "" && len(it.Text) <= 4000:
	default:
		return apiErr{400, "need kind hint/add/skip, bug/feature/goal, or note/urgency/wontfix (ticket id Tn)"}
	}
	dir := gitSub(repo, "openloop-inbox")
	os.MkdirAll(dir, 0755)
	b, _ := json.Marshal(it)
	// written under a temporary name and renamed: the loop reads only finished *.json files, never a half-written one
	name := filepath.Join(dir, fmt.Sprintf("%d.json", time.Now().UnixNano()))
	if err := os.WriteFile(name+".tmp", b, 0644); err != nil {
		return err
	}
	return os.Rename(name+".tmp", name)
}

func inboxCount(repo string) int { return len(inboxItems(repo)) }

// inboxItems: the finished items, in arrival order (names are nanosecond times).
func inboxItems(repo string) []string {
	ents, _ := os.ReadDir(gitSub(repo, "openloop-inbox"))
	var out []string
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), ".json") {
			out = append(out, e.Name())
		}
	}
	return out
}

// request kinds become tickets in TICKETS.md; the lead files each into the plan where it fits (see ticketRules).
var request = map[string]string{"bug": "bug", "feature": "feature", "goal": "goal change"}

// openTickets counts tickets the lead has not closed: open `- [ ]` or planned `- [~]`.
func openTickets(repo string) int {
	b, _ := os.ReadFile(repo + "/TICKETS.md")
	n := 0
	for _, l := range strings.Split(string(b), "\n") {
		if t := strings.TrimSpace(l); strings.HasPrefix(t, "- [ ] T") || strings.HasPrefix(t, "- [~] T") {
			n++
		}
	}
	return n
}

// closeTickets ticks each filed `- [~] T<n>` whose plan items, all tagged (T<n>), are done: each closed on its own check
// and QA, so no model has to. Left to the lead, OpenEmergence's T2 stayed open 45 min after its last item, because the
// sessions that ticked it were discarded for another edit (2026-12-22). Still the lead's: a ticket with a word from the
// reporter since it was filed, one whose line names more items than are done, and a bug without its [ux] re-check.
func closeTickets(repo string) (closed []string) {
	b, ok := readRegular(repo + "/TICKETS.md")
	if !ok {
		return nil
	}
	plan, _ := os.ReadFile(repo + "/PLAN.md")
	arch, _ := os.ReadFile(repo + "/PLAN-archive.md")
	items := strings.Split(string(plan)+"\n"+string(arch), "\n")
	lines := strings.Split(string(b), "\n")
	for i, l := range lines {
		m := ticketRe.FindStringSubmatch(l)
		if m == nil || m[1] != "~" {
			continue
		}
		tag := "(" + m[2] + ")"
		_, filed, _ := strings.Cut(l, "->")
		want, done, open, played := strings.Count(filed, tag), 0, 0, !strings.Contains(l, "· bug ·")
		for _, it := range items {
			p := planLineRe.FindStringSubmatch(it)
			if p == nil || !strings.Contains(p[3], tag) {
				continue
			}
			if p[2] != "x" && p[2] != "X" {
				open++
				continue
			}
			done++
			played = played || strings.Contains(p[3], "[ux]")
		}
		for _, t := range lines[i+1:] {
			if ticketRe.MatchString(t) {
				break
			}
			if strings.Contains(t, " by the reporter: ") {
				open++
			}
		}
		if want > 0 && done >= want && open == 0 && played {
			lines[i] = strings.Replace(l, "- [~]", "- [x]", 1)
			closed = append(closed, m[2])
		}
	}
	if len(closed) == 0 || os.WriteFile(repo+"/TICKETS.md", []byte(strings.Join(lines, "\n")), 0644) != nil {
		return nil
	}
	gitCommit(repo, "openloop: "+strings.Join(closed, ", ")+" done")
	return closed
}

// editTicket applies a human follow-up on an existing TICKETS.md row (note / urgency / wontfix).
// Missing tickets are skipped (logged); a note reopens a closed ticket; urgency/wontfix on a closed one are skipped.
func editTicket(repo, kind, id, text string, log *logx.Logger) bool {
	path := repo + "/TICKETS.md"
	b, err := os.ReadFile(path)
	if err != nil {
		log.Log("inbox: %s %s: no TICKETS.md", kind, id)
		return false
	}
	lines := strings.Split(string(b), "\n")
	head := -1
	for i, l := range lines {
		if m := ticketRe.FindStringSubmatch(l); m != nil && m[2] == id {
			head = i
			break
		}
	}
	if head < 0 {
		log.Log("inbox: %s %s: ticket not found", kind, id)
		return false
	}
	m := ticketRe.FindStringSubmatch(lines[head])
	state := m[1]
	if state == "x" || state == "X" {
		if kind != "note" {
			log.Log("inbox: %s %s: already closed", kind, id)
			return false
		}
		// a person's note on a closed ticket means the fix did not work for them: reopen it so the lead files it again.
		// qwengb's T1/T2 notes ("still pretty bad in my terminal") were dropped as "already closed" (2026-12-18).
		lines[head] = strings.Replace(lines[head], "- ["+state+"]", "- [ ]", 1)
		text = "reopened by the reporter: " + text
		log.Log("inbox: note %s reopens the closed ticket", id)
	} else if kind == "note" {
		text = "follow-up by the reporter: " + text // closeTickets leaves such a ticket to the lead
	}
	switch kind {
	case "note":
		body := "  " + strings.ReplaceAll(strings.TrimSpace(redact.Redact(text)), "\n", "\n  ")
		next := len(lines)
		for i := head + 1; i < len(lines); i++ {
			if ticketRe.MatchString(lines[i]) {
				next = i
				break
			}
		}
		ins := next
		for ins > head+1 && strings.TrimSpace(lines[ins-1]) == "" {
			ins--
		}
		lines = append(lines[:ins], append([]string{body}, lines[ins:]...)...)
	case "urgency":
		parts := strings.Split(lines[head], "·")
		if len(parts) < 4 {
			log.Log("inbox: urgency %s: malformed header", id)
			return false
		}
		parts[2] = " " + text + " "
		lines[head] = strings.Join(parts, "·")
	case "wontfix":
		reason := strings.ReplaceAll(strings.TrimSpace(redact.Redact(text)), "\n", " ")
		line := lines[head]
		line = strings.Replace(line, "- [ ]", "- [x]", 1)
		line = strings.Replace(line, "- [~]", "- [x]", 1)
		if i := strings.Index(line, "->"); i >= 0 {
			line = strings.TrimRight(line[:i], " ")
		}
		if !strings.Contains(strings.ToLower(line), "wontfix") {
			line += " wontfix: " + reason
		}
		lines[head] = line
	default:
		return false
	}
	if os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0644) != nil {
		return false
	}
	return true
}

// insertTop puts an increment above the first unchecked one (or at the end).
func insertTop(lines []string, inc string) []string {
	at := len(lines)
	for i, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "- [ ]") {
			at = i
			break
		}
	}
	return append(lines[:at], append([]string{inc}, lines[at:]...)...)
}

// applyInbox runs at the top of the loop. changed: it committed something; replan: the goal changed, so the lead should re-plan now.
func applyInbox(repo string, log *logx.Logger) (changed, replan bool) {
	dir := gitSub(repo, "openloop-inbox")
	names := inboxItems(repo)
	if len(names) == 0 {
		return false, false
	}
	// An item is removed only after its effect is committed (engineering review OL-08: it was removed before it was read,
	// so a crash lost an accepted instruction). The commit names each item, so one that survived a crash right after its
	// commit is recognized and not applied twice.
	recent := gitOut(repo, "log", "-50", "--format=%B")
	var done []string
	planPath := repo + "/PLAN.md"
	var ids []string
	for _, name := range names {
		p := filepath.Join(dir, name)
		if strings.Contains(recent, "inbox-id: "+name+"\n") {
			done = append(done, name)
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil {
			continue // left for the next round
		}
		var it inboxItem
		if json.Unmarshal(b, &it) != nil {
			os.Rename(p, p+".bad") // kept for a person to read, never retried
			log.Log("inbox: %s is not a valid item; kept as %s.bad", name, name)
			continue
		}
		done, ids = append(done, name), append(ids, "inbox-id: "+name)
		plan, _ := os.ReadFile(planPath)
		lines := strings.Split(string(plan), "\n")
		switch it.Kind {
		case "hint":
			f, err := os.OpenFile(repo+"/HINTS.md", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
			if err == nil {
				fmt.Fprintf(f, "\n## %s (from the web UI)\n%s\n", it.ID, redact.Redact(it.Text))
				f.Close()
				changed = true
			}
		case "add":
			lines = insertTop(lines, "- [ ] "+redact.Redact(it.Text))
			changed = os.WriteFile(planPath, []byte(strings.Join(lines, "\n")), 0644) == nil || changed
		case "bug", "feature", "goal":
			urg := it.ID
			if urg == "" {
				urg = "normal"
			}
			b, _ := os.ReadFile(repo + "/TICKETS.md")
			if len(b) == 0 {
				b = []byte("# Tickets\n\nUser reports from the web UI. The lead files each open `- [ ]` ticket into PLAN.md, marks it `- [~]` with the increment ids, and `- [x]` once they are done and its check passes (or `- [x] wontfix: why`).\n")
			}
			n := strings.Count(string(b), "\n- [") + 1
			body := strings.ReplaceAll(strings.TrimSpace(redact.Redact(it.Text)), "\n", "\n  ")
			b = append(b, fmt.Sprintf("\n- [ ] T%d · %s · %s · %s\n  %s\n", n, request[it.Kind], urg, time.Now().Format("2006-01-02 15:04"), body)...)
			if os.WriteFile(repo+"/TICKETS.md", b, 0644) != nil {
				continue
			}
			os.Remove(repo + "/DONE") // new work: the goal is not met any more
			changed, replan = true, true
		case "note", "urgency", "wontfix":
			before := openTickets(repo)
			if editTicket(repo, it.Kind, it.ID, it.Text, log) {
				changed = true
			}
			if openTickets(repo) > before { // a note reopened a closed ticket: new work, as for a new ticket
				os.Remove(repo + "/DONE")
				replan = true
			}
		case "skip":
			for i, l := range lines {
				if t := strings.TrimSpace(l); strings.HasPrefix(t, "- [ ] "+it.ID+".") || strings.HasPrefix(t, "- [ ] "+it.ID+" ") || strings.HasPrefix(t, "- [ ] "+it.ID+":") {
					lines[i] = strings.Replace(l, "- [ ]", "- [!]", 1)
					changed = os.WriteFile(planPath, []byte(strings.Join(lines, "\n")), 0644) == nil || changed
					break
				}
			}
		}
		log.Log("inbox: applied %s %s", it.Kind, it.ID)
	}
	if changed {
		gitCommit(repo, "openloop: apply web UI inbox\n\n"+strings.Join(ids, "\n")+"\n")
		if len(ids) > 0 && !strings.Contains(gitOut(repo, "log", "-1", "--format=%B"), ids[0]) {
			log.Log("inbox: the commit did not land; items kept for the next round")
			return changed, replan
		}
	}
	for _, n := range done {
		os.Remove(filepath.Join(dir, n))
	}
	return changed, replan
}

// liveWork shows loop work that runs no model (the DONE gate's checks) on the live card, refreshed every minute so
// readLive does not call it stale; the returned func clears it.
func liveWork(repo, role, what string) func() {
	if besideSession.Load() {
		return func() {}
	}
	start := time.Now().Unix()
	write := func() {
		writeLive(repo, liveState{Role: role, Increment: what, Started: start, Updated: time.Now().Unix()})
	}
	write()
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				write()
			case <-done:
				return
			}
		}
	}()
	return func() { close(done); os.Remove(gitSub(repo, "openloop-live.json")) }
}
