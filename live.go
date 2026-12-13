package main

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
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

var curIncrement string // the plan line being worked on (set by the loop), shown in the live card

func writeLive(repo string, ls liveState) {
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

// ---- evidence: files a repo's verify/evidence script drops in .git/openloop-evidence/ (png, ppm, txt) ----

var evidenceNameRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,60}\.(png|ppm|txt)$`)

type evidenceFile struct {
	Name, Text, Age string
	Image           bool
	Mod             time.Time `json:"-"`
}

func listEvidence(repo string) []evidenceFile {
	ents, _ := os.ReadDir(gitSub(repo, "openloop-evidence"))
	var out []evidenceFile
	for _, e := range ents {
		if !evidenceNameRe.MatchString(e.Name()) {
			continue
		}
		fi, err := e.Info()
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		f := evidenceFile{Name: e.Name(), Image: !strings.HasSuffix(e.Name(), ".txt"), Age: time.Since(fi.ModTime()).Round(time.Minute).String(), Mod: fi.ModTime()}
		if !f.Image {
			b, _ := os.ReadFile(filepath.Join(gitSub(repo, "openloop-evidence"), e.Name()))
			f.Text = tail(string(b), 1500)
		}
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// ppmToPNG converts a binary P6 image (what nes-cli --screenshot writes) so browsers can show it.
func ppmToPNG(r io.Reader, w io.Writer) error {
	var wd, ht, maxv int
	if _, err := fmt.Fscanf(r, "P6\n%d %d\n%d\n", &wd, &ht, &maxv); err != nil || wd <= 0 || ht <= 0 || wd > 4096 || ht > 4096 || maxv != 255 {
		return fmt.Errorf("not a P6 ppm")
	}
	buf := make([]byte, wd*ht*3)
	if _, err := io.ReadFull(r, buf); err != nil {
		return err
	}
	img := image.NewRGBA(image.Rect(0, 0, wd, ht))
	for i := 0; i < wd*ht; i++ {
		img.Set(i%wd, i/wd, color.RGBA{buf[i*3], buf[i*3+1], buf[i*3+2], 255})
	}
	return png.Encode(w, img)
}

func serveEvidence(w http.ResponseWriter, repo, name string) {
	if !evidenceNameRe.MatchString(name) {
		http.NotFound(w, nil)
		return
	}
	p := filepath.Join(gitSub(repo, "openloop-evidence"), name)
	if fi, err := os.Lstat(p); err != nil || !fi.Mode().IsRegular() { // a symlink here could point anywhere the service user can read
		http.NotFound(w, nil)
		return
	}
	f, err := os.OpenFile(p, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		http.NotFound(w, nil)
		return
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		http.NotFound(w, nil)
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	switch {
	case strings.HasSuffix(name, ".ppm"):
		w.Header().Set("Content-Type", "image/png")
		if ppmToPNG(f, w) != nil {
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

var idRe = regexp.MustCompile(`^[A-Za-z0-9.]{1,30}$`)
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
	return os.WriteFile(filepath.Join(dir, fmt.Sprintf("%d.json", time.Now().UnixNano())), b, 0644)
}

func inboxCount(repo string) int {
	ents, _ := os.ReadDir(gitSub(repo, "openloop-inbox"))
	return len(ents)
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

// editTicket applies a human follow-up on an existing TICKETS.md row (note / urgency / wontfix).
// Missing or already-closed tickets are skipped (logged); open and planned tickets are updated in place.
func editTicket(repo, kind, id, text string, log *logger) bool {
	path := repo + "/TICKETS.md"
	b, err := os.ReadFile(path)
	if err != nil {
		log.log("inbox: %s %s: no TICKETS.md", kind, id)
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
		log.log("inbox: %s %s: ticket not found", kind, id)
		return false
	}
	m := ticketRe.FindStringSubmatch(lines[head])
	state := m[1]
	if state == "x" || state == "X" {
		log.log("inbox: %s %s: already closed", kind, id)
		return false
	}
	switch kind {
	case "note":
		body := "  " + strings.ReplaceAll(strings.TrimSpace(redact(text)), "\n", "\n  ")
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
			log.log("inbox: urgency %s: malformed header", id)
			return false
		}
		parts[2] = " " + text + " "
		lines[head] = strings.Join(parts, "·")
	case "wontfix":
		reason := strings.ReplaceAll(strings.TrimSpace(redact(text)), "\n", " ")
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
func applyInbox(repo string, log *logger) (changed, replan bool) {
	dir := gitSub(repo, "openloop-inbox")
	ents, _ := os.ReadDir(dir)
	if len(ents) == 0 {
		return false, false
	}
	planPath := repo + "/PLAN.md"
	for _, e := range ents { // ReadDir is sorted by name = arrival order
		p := filepath.Join(dir, e.Name())
		b, _ := os.ReadFile(p)
		os.Remove(p)
		var it inboxItem
		if json.Unmarshal(b, &it) != nil {
			continue
		}
		plan, _ := os.ReadFile(planPath)
		lines := strings.Split(string(plan), "\n")
		switch it.Kind {
		case "hint":
			f, err := os.OpenFile(repo+"/HINTS.md", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
			if err == nil {
				fmt.Fprintf(f, "\n## %s (from the web UI)\n%s\n", it.ID, redact(it.Text))
				f.Close()
				changed = true
			}
		case "add":
			lines = insertTop(lines, "- [ ] "+redact(it.Text))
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
			body := strings.ReplaceAll(strings.TrimSpace(redact(it.Text)), "\n", "\n  ")
			b = append(b, fmt.Sprintf("\n- [ ] T%d · %s · %s · %s\n  %s\n", n, request[it.Kind], urg, time.Now().Format("2006-01-02 15:04"), body)...)
			if os.WriteFile(repo+"/TICKETS.md", b, 0644) != nil {
				continue
			}
			os.Remove(repo + "/DONE") // new work: the goal is not met any more
			changed, replan = true, true
		case "note", "urgency", "wontfix":
			if editTicket(repo, it.Kind, it.ID, it.Text, log) {
				changed = true
			}
		case "skip":
			for i, l := range lines {
				if t := strings.TrimSpace(l); strings.HasPrefix(t, "- [ ] "+it.ID+".") || strings.HasPrefix(t, "- [ ] "+it.ID+" ") {
					lines[i] = strings.Replace(l, "- [ ]", "- [!]", 1)
					changed = os.WriteFile(planPath, []byte(strings.Join(lines, "\n")), 0644) == nil || changed
					break
				}
			}
		}
		log.log("inbox: applied %s %s", it.Kind, it.ID)
	}
	if changed {
		gitCommit(repo, "openloop: apply web UI inbox")
	}
	return changed, replan
}
