package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// notable log lines worth a push: the run needs a human, or ended.
var notableRe = regexp.MustCompile(`^(blocked:|stuck:|stalled:|goal met|lead:|\d+ dead sessions in a row; giving up|attempt [3-9] failed|DONE claimed but)`)

// notify posts msg to OPENLOOP_NOTIFY_URL (a Discord webhook gets {"content":...}; anything else, e.g. ntfy, gets the text as body).
// Best effort: short timeout, errors ignored, never blocks the loop for long. The URL is a secret: it is only read from the environment.
func notify(project, msg string) {
	u := os.Getenv("OPENLOOP_NOTIFY_URL")
	if u == "" {
		return
	}
	text := "[" + project + "] " + redact(msg)
	if len(text) > 1500 {
		text = text[:1500] + "…"
	}
	body, ctype := []byte(text), "text/plain"
	if strings.Contains(u, "/api/webhooks/") {
		body, _ = json.Marshal(map[string]string{"content": text})
		ctype = "application/json"
	}
	if r, err := (&http.Client{Timeout: 5 * time.Second}).Post(u, ctype, bytes.NewReader(body)); err == nil {
		r.Body.Close()
	}
}

func (l *logger) notifyIfNotable(msg string) {
	if l.project != "" && notableRe.MatchString(msg) {
		notify(l.project, msg)
	}
}

func projectName(repo string) string { return filepath.Base(repo) }
