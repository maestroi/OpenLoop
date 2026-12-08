package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var (
	modelWait = 30 * time.Minute // how long one session waits for the model endpoint before counting as a dead session
	modelPoll = 30 * time.Second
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
	r, err := (&http.Client{Timeout: 5 * time.Second}).Get(strings.TrimRight(base, "/") + "/models")
	if err != nil {
		return false
	}
	r.Body.Close()
	return r.StatusCode < 500
}

// waitForModel blocks until the model server answers (it may be restarting or the box asleep), up to modelWait.
func waitForModel(model string, log *logger) bool {
	u := modelURL(model)
	if u == "" || modelUp(u) {
		return true
	}
	log.log("WARN model endpoint %s unreachable; waiting up to %s", redact(u), modelWait)
	start := time.Now()
	for time.Since(start) < modelWait {
		time.Sleep(modelPoll)
		if modelUp(u) {
			log.log("model endpoint back after %s", time.Since(start).Round(time.Second))
			return true
		}
	}
	return false
}
