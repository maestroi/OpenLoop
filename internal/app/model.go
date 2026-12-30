package app

import (
	"encoding/json"
	"io"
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

// endpoint is where a model is served: the OpenAI-compatible base URL, the key and the model's name there.
type endpoint struct{ url, key, id string }

// endpointOf looks model ("provider/name#variant") up in the opencode config. OPENLOOP_MODEL_URL replaces the address;
// the key then stays home, since it belongs to the provider's own address.
func endpointOf(model string) endpoint {
	prov, id, _ := strings.Cut(model, "/")
	id, _, _ = strings.Cut(id, "#")
	e := endpoint{url: os.Getenv("OPENLOOP_MODEL_URL"), id: id}
	cfg := os.Getenv("OPENCODE_CONFIG")
	if cfg == "" {
		home, _ := os.UserHomeDir()
		cfg = filepath.Join(home, ".config", "opencode", "opencode.json")
	}
	data, err := os.ReadFile(cfg)
	if err != nil {
		return e
	}
	var c struct {
		Provider map[string]struct {
			Options struct {
				BaseURL string `json:"baseURL"`
				APIKey  string `json:"apiKey"`
			} `json:"options"`
			Models map[string]struct {
				ID string `json:"id"`
			} `json:"models"`
		} `json:"provider"`
	}
	if json.Unmarshal(data, &c) != nil {
		return e
	}
	p := c.Provider[prov]
	if m := p.Models[id].ID; m != "" { // the config may send another name than it shows
		e.id = m
	}
	if e.url == "" || e.url == p.Options.BaseURL {
		e.url, e.key = p.Options.BaseURL, p.Options.APIKey
		if v, ok := strings.CutPrefix(e.key, "{env:"); ok {
			e.key = os.Getenv(strings.TrimSuffix(v, "}"))
		}
	}
	return e
}

// modelURL is the base URL serving model: OPENLOOP_MODEL_URL, else the provider's baseURL. "" = unknown, don't wait.
func modelURL(model string) string { return endpointOf(model).url }

// modelUp: the server answers and does not say that this model cannot take requests now. A gateway in front of several
// servers always answers and lists every model it knows; "ready": false on ours means its server is off or has another
// model loaded. While a gateway is rolled out the proxy before it answers 404, which counts as down like any 5xx.
// Everything else is up: 401 from --api-key, and lists without "ready" or without our model.
func modelUp(model string) bool {
	e := endpointOf(model)
	req, err := http.NewRequest(http.MethodGet, strings.TrimRight(e.url, "/")+"/models", nil)
	if err != nil {
		return false
	}
	if e.key != "" {
		req.Header.Set("Authorization", "Bearer "+e.key)
	}
	r, err := (&http.Client{Timeout: modelProbe}).Do(req)
	if err != nil {
		return false
	}
	defer r.Body.Close()
	if r.StatusCode >= 500 || r.StatusCode == http.StatusNotFound {
		return false
	}
	var list struct {
		Data []struct {
			ID    string `json:"id"`
			Ready *bool  `json:"ready"`
		} `json:"data"`
	}
	json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&list) // not a list: nothing is said about the model
	for _, m := range list.Data {
		if m.ID == e.id && m.Ready != nil {
			return *m.Ready
		}
	}
	return true
}

// waitForModel blocks until the model server answers (it may be restarting or the box asleep), up to modelWait.
func waitForModel(model string, log *logx.Logger) bool {
	u := modelURL(model)
	if u == "" || modelUp(model) {
		return true
	}
	log.Log("WARN model %s at %s is not there; waiting up to %s", model, redact.Redact(u), modelWait)
	start := time.Now()
	for time.Since(start) < modelWait {
		time.Sleep(modelPoll)
		if modelUp(model) {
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
	e := endpointOf(model)
	if e.url == "" || id == "" {
		return
	}
	req, err := http.NewRequest(http.MethodDelete, strings.TrimSuffix(e.url, "/")+"/sessions/"+id, nil)
	if err != nil {
		return
	}
	if e.key != "" {
		req.Header.Set("Authorization", "Bearer "+e.key)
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
		up := modelUp(model)
		if !up { // a restarting server is back in seconds
			time.Sleep(modelPoll)
			up = modelUp(model)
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
		if mu := modelURL(m); !restingModel(mu) && modelUp(m) {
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
