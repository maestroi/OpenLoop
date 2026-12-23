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
var variantStyle = sync.OnceValue(detectVariantStyle) // once per process: the web service calls it from parallel pilot turns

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
	return modelArgsFor(variantStyle(), model)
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

// modelDown: when a model server was last seen down, by base URL; kept since the last re-exec.
var modelDown = map[string]time.Time{}

// backAfter: how long a server stays out of use after it was seen down, when another model can do the work. A box that
// crashes under load is back in minutes and drops the next session too (the XTX, six times in the night of 2026-12-22).
const backAfter = 15 * time.Minute

func restingModel(url string) bool {
	t, ok := modelDown[url]
	return ok && time.Since(t) < backAfter
}

// standIn is the model a session runs on: model itself, or, while its server is down, another one this project already
// names (its ladder, OPENLOOP_MODEL_REVIEW, _PLAN, _UX) on a server that answers. So one box going down slows a project
// instead of stopping it, and no model is used that the project was not given. Without such a model it is model: the
// caller waits for it. A [ux] play that needs eyes never moves to a model that reads no images.
func standIn(name, model string, log *logx.Logger) string {
	u := modelURL(model)
	if u == "" {
		return model
	}
	eyes := name == "increment" && roleOf(curIncrement) == "ux" && !visionless(model)
	var others []string
	for _, m := range append(append([]string{}, ladder...), os.Getenv("OPENLOOP_MODEL_REVIEW"), os.Getenv("OPENLOOP_MODEL_PLAN"), os.Getenv("OPENLOOP_MODEL_UX")) {
		if m == "" || eyes && visionless(m) || checkLadder(m) != nil {
			continue
		}
		if mu := modelURL(m); mu != "" && mu != u {
			others = append(others, m)
		}
	}
	if len(others) == 0 {
		return model
	}
	if !restingModel(u) {
		up := modelUp(u)
		if !up { // a restarting server is back in seconds
			time.Sleep(modelPoll)
			up = modelUp(u)
		}
		if up {
			if _, was := modelDown[u]; was {
				delete(modelDown, u)
				log.Log("model %s is back in use", model)
			}
			return model
		}
		modelDown[u] = time.Now()
	}
	for _, m := range others {
		if mu := modelURL(m); !restingModel(mu) && modelUp(mu) {
			log.Log("WARN model %s is down or was just now; %s runs on %s", model, name, m)
			return m
		}
	}
	return model
}

// noteOutage remembers a server that went away during the session that just ended.
func noteOutage(model string) {
	for _, p := range []string{"provider.transport", "provider.stalled", "provider.unreachable"} {
		if strings.HasPrefix(lastSessionErr, p) {
			modelDown[modelURL(model)] = time.Now()
		}
	}
}
