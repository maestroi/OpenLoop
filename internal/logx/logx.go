// Package logx is the run log: one timestamped line per event, echoed to stdout and appended to openloop.log.
package logx

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"openloop/internal/redact"
)

type Logger struct {
	f       *os.File
	Project string // set by the driver; enables push notifications for notable lines
}

func NewLogger(path string) *Logger {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600) // only its owner (the loop and the web service share it)
	if err != nil {
		return &Logger{f: nil}
	}
	f.Chmod(0600) // an existing log too
	return &Logger{f: f}
}

func (l *Logger) Log(format string, args ...interface{}) {
	msg := redact.RedactBare(fmt.Sprintf(format, args...)) // every caller: provider output reached the log unredacted (OL-15)
	line := fmt.Sprintf("[%s] %s", time.Now().Format("2006-01-02T15:04:05"), msg)
	fmt.Println(line)
	if l.f != nil {
		fmt.Fprintln(l.f, line)
		l.f.Sync()
	}
	l.notifyIfNotable(msg)
}

func (l *Logger) Close() {
	if l.f != nil {
		l.f.Close()
	}
}

// Banner writes an unstamped separator so each run is easy to spot in a long log.
func (l *Logger) Banner(text string) {
	s := "\n════════════════════════════════════════════════════════════\n  ◯ OPENLOOP  " + text + "\n════════════════════════════════════════════════════════════"
	fmt.Println(s)
	if l.f != nil {
		fmt.Fprintln(l.f, s)
		l.f.Sync()
	}
}

// notable log lines worth a push: the run needs a human, or ended.
var notableRe = regexp.MustCompile(`^(blocked:|stuck:|stalled:|goal met|light loop stopped:|lead:|\d+ dead sessions in a row; giving up|attempt [3-9] failed|DONE claimed but)`)

func (l *Logger) notifyIfNotable(msg string) {
	if l.Project != "" && notableRe.MatchString(msg) {
		notify(l.Project, msg)
	}
}

// notify posts msg to OPENLOOP_NOTIFY_URL (a Discord webhook gets {"content":...}; anything else, e.g. ntfy, gets the text as body).
// Best effort: short timeout, errors ignored, never blocks the loop for long. The URL is a secret: it is only read from the environment.
func notify(project, msg string) {
	u := os.Getenv("OPENLOOP_NOTIFY_URL")
	if u == "" {
		return
	}
	text := "[" + project + "] " + redact.Redact(msg)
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
