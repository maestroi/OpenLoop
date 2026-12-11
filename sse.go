package main

// GET /api/projects/{name}/events: a server-sent event stream for one project. The loop process is not involved:
// the server polls the files the loop already writes (live state, log, plan, tickets, evidence, check runs) and pushes what changed.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

var (
	ssePoll      = time.Second
	sseHeartbeat = 15 * time.Second
)

const (
	sseMaxLines  = 1000
	sseTimeBytes = 256 << 10 // log tail parsed for the timeline when the log changes
)

type planEvent struct {
	Done    int        `json:"done"`
	Open    int        `json:"open"`
	Blocked int        `json:"blocked"`
	Next    []planItem `json:"next"`
	Tickets []ticket   `json:"tickets"`
}

func mtimeOf(p string) int64 {
	if fi, err := os.Stat(p); err == nil {
		return fi.ModTime().UnixNano()
	}
	return 0
}

// proofStamp changes when any evidence file or the check-run log changes.
func proofStamp(repo string) int64 {
	n := mtimeOf(checkRunsPath(repo))
	ents, _ := os.ReadDir(gitSub(repo, "openloop-evidence"))
	for _, e := range ents {
		if fi, err := e.Info(); err == nil {
			n += fi.ModTime().UnixNano() + fi.Size()
		}
	}
	return n
}

func planOf(repo string) planEvent {
	tk, _ := os.ReadFile(repo + "/TICKETS.md")
	pe := planEvent{Next: []planItem{}, Tickets: append([]ticket{}, parseTickets(string(tk))...)}
	for _, it := range planWithArchive(repo) {
		switch it.State {
		case "done":
			pe.Done++
		case "open":
			pe.Open++
			if len(pe.Next) < 3 {
				pe.Next = append(pe.Next, it)
			}
		case "blocked":
			pe.Blocked++
		}
	}
	return pe
}

func serveEvents(w http.ResponseWriter, r *http.Request, repo string) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no") // a reverse proxy must not buffer the stream
	send := func(event string, v any) {
		b, _ := json.Marshal(v)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b)
	}
	fl.Flush()

	logPath := repo + "/openloop.log"
	var off int64
	if fi, err := os.Stat(logPath); err == nil {
		off = fi.Size()
	}
	var partial string
	lastNow, lastState := "", ""
	var lastPlan, lastProof int64 = -1, -1
	lastPlanJSON := ""
	seen := map[string]bool{}
	var timeline []timelineEvent
	loadTimeline := func() {
		timeline = parseTimeline(readTail(logPath, sseTimeBytes), 20)
	}
	loadTimeline()
	for _, e := range timeline {
		seen[e.Time+e.Kind+e.Text] = true
	}
	lastState = loopState(repo, lastLogLine(logPath))
	lastNow = jsonOf(nowOf(repo, timeline))
	lastPlan = mtimeOf(repo+"/PLAN.md") + mtimeOf(repo+"/TICKETS.md")
	lastProof = proofStamp(repo)
	lastPlanJSON = jsonOf(planOf(repo))

	tick, hb := time.NewTicker(ssePoll), time.NewTicker(sseHeartbeat)
	defer tick.Stop()
	defer hb.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-hb.C:
			fmt.Fprint(w, ": hb\n\n")
		case <-tick.C:
			var lines []string
			if fi, err := os.Stat(logPath); err == nil {
				switch {
				case fi.Size() < off: // truncated or rotated: start again from the tail
					partial, off = "", 0
					fallthrough
				case fi.Size() > off:
					start, skipped := off, false
					if fi.Size()-start > logReadMax {
						start, partial, skipped = fi.Size()-logReadMax, "", true
					}
					chunk := readFrom(logPath, start, fi.Size())
					if skipped { // we landed mid-line: a cut-off key= prefix would hide the secret from redact(), so drop that fragment
						if i := strings.IndexByte(chunk, '\n'); i >= 0 {
							chunk = chunk[i+1:]
						} else {
							chunk = ""
						}
					}
					off = fi.Size()
					text := partial + chunk
					parts := strings.Split(text, "\n")
					partial = parts[len(parts)-1] // an unfinished line waits for its newline
					for _, l := range parts[:len(parts)-1] {
						if l != "" {
							lines = append(lines, redactBare(l))
						}
					}
				}
			}
			if len(lines) > 0 {
				send("log", lines[max(0, len(lines)-sseMaxLines):])
				loadTimeline()
				var fresh []timelineEvent
				for _, e := range timeline {
					if k := e.Time + e.Kind + e.Text; !seen[k] {
						seen[k] = true
						fresh = append(fresh, e)
					}
				}
				if len(fresh) > 0 {
					send("timeline", fresh)
				}
				if st := loopState(repo, lines[len(lines)-1]); st != lastState {
					lastState = st
					send("state", st)
				}
			} else if st := loopState(repo, lastLogLine(logPath)); st != lastState { // the loop process came or went without a log line
				lastState = st
				send("state", st)
			}
			if n := jsonOf(nowOf(repo, timeline)); n != lastNow {
				lastNow = n
				send("now", json.RawMessage(n))
			}
			if m := mtimeOf(repo+"/PLAN.md") + mtimeOf(repo+"/TICKETS.md"); m != lastPlan {
				lastPlan = m
				if pj := jsonOf(planOf(repo)); pj != lastPlanJSON {
					lastPlanJSON = pj
					send("plan", json.RawMessage(pj))
				}
			}
			if m := proofStamp(repo); m != lastProof {
				lastProof = m
				rows := proofRows(repo)
				send("proof", pickProof(rows, currentMilestones(repo), nil))
			}
			fl.Flush()
		}
	}
}

func jsonOf(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func readFrom(path string, from, to int64) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	b := make([]byte, to-from)
	n, _ := f.ReadAt(b, from)
	return string(b[:n])
}

func lastLogLine(path string) string {
	ls := strings.Split(strings.TrimRight(readTail(path, 8<<10), "\n"), "\n")
	return ls[len(ls)-1]
}

func currentMilestones(repo string) []milestone {
	acc, _ := os.ReadFile(repo + "/ACCEPTANCE.md")
	log, _ := os.ReadFile(repo + "/openloop.log")
	checks, latest := readChecks(repo), latestRuns(readCheckRuns(repo, 2000))
	return addMilestoneTimes(parseMilestones(string(acc), checks, latest), string(log), checks, latest)
}
