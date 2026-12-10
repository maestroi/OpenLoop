package main

// Session transcripts for the dashboard, read through opencode's own CLI (`session list` / `session export`),
// so Go needs no SQLite driver. Everything is redacted before it leaves the server.

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

var opencodeRun = func(dir string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	// --standalone: never start opencode's shared background service; it lacks the loops' agent config and, once up,
	// every `opencode run` attaches to it ("Agent not found"); the loop passes --standalone too.
	c := exec.CommandContext(ctx, "opencode", append(args, "--standalone")...)
	c.Dir = dir
	c.Env = childEnv(os.Environ())
	return c.Output()
}

type sessionMeta struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Date  string `json:"date"`
}

type part struct {
	Kind   string `json:"kind"` // user | text | tool
	Tool   string `json:"tool,omitempty"`
	Input  string `json:"input,omitempty"`
	Output string `json:"output,omitempty"`
	Text   string `json:"text,omitempty"`
}

type transcript struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Parts []part `json:"parts"`
}

var sessionIDArgRe = regexp.MustCompile(`^ses_[A-Za-z0-9]{8,40}$`)

const (
	maxPartOutput = 4 << 10
	maxPartText   = 8 << 10
)

// listSessions parses `opencode session list` (run in repo, so only that directory's sessions): id, title, date separated by tabs.
func listSessions(repo string) ([]sessionMeta, error) {
	out, err := opencodeRun(repo, "session", "list")
	if err != nil {
		return nil, err
	}
	ss := []sessionMeta{}
	for _, l := range strings.Split(string(out), "\n") {
		f := strings.Split(strings.TrimRight(l, "\r"), "\t")
		if len(f) >= 2 && sessionIDArgRe.MatchString(f[0]) {
			m := sessionMeta{ID: f[0], Title: redact(strings.TrimSpace(f[1]))}
			if len(f) >= 3 {
				m.Date = strings.TrimSpace(f[2])
			}
			ss = append(ss, m)
		}
	}
	return ss, nil
}

// bareSecretRe: credentials that appear on their own (a cat of a key file, a printed token), which redact() only
// catches after a key= or Bearer. Transcripts show raw tool output, so they get this extra pass.
var bareSecretRe = regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?(?:-----END [A-Z ]*PRIVATE KEY-----|$)|\b(?:gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|sk-[A-Za-z0-9_-]{16,}|AKIA[0-9A-Z]{16}|xox[abprs]-[A-Za-z0-9-]{10,}|eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,})`)

func capText(s string, n int) string {
	if len(s) > n {
		s = strings.ToValidUTF8(s[:n], "") + "\n[…cut]"
	}
	return redactBare(s)
}

// redactBare is redact() plus bareSecretRe: for text shown to a browser.
func redactBare(s string) string { return bareSecretRe.ReplaceAllString(redact(s), "[redacted]") }

// exportSession returns one session's transcript. The id must be well formed and belong to repo's session list.
// Not run with --sanitize: that blanks every text, input and output field; redact() does the scrubbing here.
func exportSession(repo, id string) (transcript, error) {
	if !sessionIDArgRe.MatchString(id) {
		return transcript{}, apiErr{http.StatusBadRequest, "bad session id"}
	}
	ss, err := listSessions(repo)
	if err != nil {
		return transcript{}, apiErr{http.StatusBadGateway, "could not list sessions"}
	}
	found := false
	for _, s := range ss {
		found = found || s.ID == id
	}
	if !found {
		return transcript{}, apiErr{http.StatusNotFound, "no such session"}
	}
	out, err := opencodeRun(repo, "session", "export", id)
	if err != nil {
		return transcript{}, apiErr{http.StatusBadGateway, "could not export the session"}
	}
	var raw struct {
		Info struct {
			Title string `json:"title"`
		} `json:"info"`
		Messages []struct {
			Type    string `json:"type"`
			Text    string `json:"text"`
			Content []struct {
				Type  string `json:"type"`
				Text  string `json:"text"`
				Name  string `json:"name"`
				State struct {
					Input   json.RawMessage `json:"input"`
					Content []struct {
						Text string `json:"text"`
					} `json:"content"`
				} `json:"state"`
			} `json:"content"`
		} `json:"messages"`
	}
	if json.Unmarshal(out, &raw) != nil {
		return transcript{}, apiErr{http.StatusBadGateway, "unreadable export"}
	}
	t := transcript{ID: id, Title: capText(raw.Info.Title, 200), Parts: []part{}}
	for _, m := range raw.Messages {
		switch m.Type {
		case "user", "synthetic":
			if m.Text != "" {
				t.Parts = append(t.Parts, part{Kind: "user", Text: capText(m.Text, maxPartText)})
			}
		case "assistant":
			for _, c := range m.Content {
				switch c.Type {
				case "text":
					t.Parts = append(t.Parts, part{Kind: "text", Text: capText(c.Text, maxPartText)})
				case "tool":
					var o strings.Builder
					for _, x := range c.State.Content {
						o.WriteString(x.Text)
					}
					t.Parts = append(t.Parts, part{Kind: "tool", Tool: c.Name, Input: capText(string(c.State.Input), maxPartOutput/2), Output: capText(o.String(), maxPartOutput)})
				}
			}
		}
	}
	return t, nil
}
