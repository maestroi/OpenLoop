package app

import (
	"encoding/json"
	"net/http"
	"openloop/internal/logx"
	"openloop/internal/redact"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	modelWait  = 30 * time.Minute // how long one session waits for the model endpoint before counting as a dead session
	modelPoll  = 30 * time.Second
	modelProbe = 5 * time.Second // per-request timeout of modelUp (the web process lowers it)
)

// modelURL is the OpenAI-compatible base URL serving model ("provider/name#variant"):
// OPENLOOP_MODEL_URL, else the provider's baseURL from the opencode config. "" = unknown, don't wait.
func modelURL(model string) string {
	if u := os.Getenv("OPENLOOP_MODEL_URL"); u != "" {
		return u
	}
	cfg := os.Getenv("OPENCODE_CONFIG")
	if cfg == "" {
		home, _ := os.UserHomeDir()
		cfg = filepath.Join(home, ".config", "opencode", "opencode.json")
	}
	data, err := os.ReadFile(cfg)
	if err != nil {
		return ""
	}
	var c struct {
		Provider map[string]struct {
			Options struct {
				BaseURL string `json:"baseURL"`
			} `json:"options"`
		} `json:"provider"`
	}
	if json.Unmarshal(data, &c) != nil {
		return ""
	}
	prov, _, _ := strings.Cut(model, "/")
	return c.Provider[prov].Options.BaseURL
}

// modelUp: any HTTP answer below 500 counts (401 from --api-key means the server is alive). The API key is never read.
func modelUp(base string) bool {
	r, err := (&http.Client{Timeout: modelProbe}).Get(strings.TrimRight(base, "/") + "/models")
	if err != nil {
		return false
	}
	r.Body.Close()
	return r.StatusCode < 500
}

// waitForModel blocks until the model server answers (it may be restarting or the box asleep), up to modelWait.
func waitForModel(model string, log *logx.Logger) bool {
	u := modelURL(model)
	if u == "" || modelUp(u) {
		return true
	}
	log.Log("WARN model endpoint %s unreachable; waiting up to %s", redact.Redact(u), modelWait)
	start := time.Now()
	for time.Since(start) < modelWait {
		time.Sleep(modelPoll)
		if modelUp(u) {
			log.Log("model endpoint back after %s", time.Since(start).Round(time.Second))
			return true
		}
	}
	return false
}

// Two opencode generations exist: one takes "--model provider/model#variant", the other a separate "--variant <name>" flag
// (and rejects the '#' form with an "Unexpected server error"). OPENLOOP_VARIANT_STYLE=suffix|flag|none overrides detection.
var variantStyle string // detected once; ponytail: package var since the loop is single-threaded

func detectVariantStyle() string {
	switch v := os.Getenv("OPENLOOP_VARIANT_STYLE"); v {
	case "suffix", "flag", "none":
		return v
	}
	out, _ := exec.Command("opencode", "run", "--help").CombinedOutput()
	switch s := string(out); {
	case strings.Contains(s, "#variant"):
		return "suffix"
	case strings.Contains(s, "--variant"):
		return "flag"
	}
	return "none"
}

// modelArgsFor returns the opencode arguments that select model ("provider/name" or "provider/name#variant").
func modelArgsFor(style, model string) []string {
	base, variant, _ := strings.Cut(model, "#")
	switch {
	case variant == "" || style == "none":
		return []string{"--model", base}
	case style == "flag":
		return []string{"--model", base, "--variant", variant}
	}
	return []string{"--model", model}
}

func modelArgs(model string) []string {
	if variantStyle == "" {
		variantStyle = detectVariantStyle()
	}
	return modelArgsFor(variantStyle, model)
}

// thinkingFlag: this opencode can put the model's reasoning into its JSON events (run --thinking).
var thinkingFlag = sync.OnceValue(func() bool {
	out, _ := exec.Command("opencode", "run", "--help").CombinedOutput()
	return strings.Contains(string(out), "--thinking")
})

// releaseSession frees the finished session's slot on servers that keep one per session id (opencode sends its session
// id as x-session-affinity). Glimmer's muse server on the desk runs one slot and never evicted a finished session, so
// every next session got 429 "Session capacity exhausted" and the loop waited for a model that was up. Servers without
// the DELETE /v1/sessions/{id} extension answer 404; that is fine.
func releaseSession(model, id string) {
	u := modelURL(model)
	if u == "" || id == "" {
		return
	}
	req, err := http.NewRequest(http.MethodDelete, strings.TrimSuffix(u, "/")+"/sessions/"+id, nil)
	if err != nil {
		return
	}
	c := http.Client{Timeout: 5 * time.Second}
	if resp, err := c.Do(req); err == nil {
		resp.Body.Close()
	}
}
