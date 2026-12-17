package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type chatModel struct {
	Model  string `json:"model"`
	Effort string `json:"effort"`
}
type chatUsage struct {
	Input  int `json:"input"`
	Cached int `json:"cached"`
	Output int `json:"output"`
}
type chatWindow struct {
	Minutes int     `json:"windowDurationMins"`
	Used    float64 `json:"usedPercent"`
	Reset   int64   `json:"resetsAt"`
}
type chatLimits struct {
	At      int64        `json:"at"`
	Windows []chatWindow `json:"windows"`
}

var chatSetting = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,80}$`)
var codexSetting = regexp.MustCompile(`^(model|model_reasoning_effort)\s*=\s*["']([^"']+)["']\s*(#.*)?$`)

// Import only the standalone CLI's top-level model and effort, not hooks,
// plugins, permissions, profiles, or unrelated MCP servers.
func chatPreference(provider string) chatModel {
	home, _ := os.UserHomeDir()
	var m chatModel
	if provider == "Claude" {
		dir := os.Getenv("CLAUDE_CONFIG_DIR")
		if dir == "" {
			dir = filepath.Join(home, ".claude")
		}
		b, _ := readRegular(filepath.Join(dir, "settings.json"))
		var settings struct{ Model, EffortLevel string }
		if json.Unmarshal(b, &settings) == nil {
			m = chatModel{settings.Model, settings.EffortLevel}
		}
	} else {
		dir := os.Getenv("CODEX_HOME")
		if dir == "" {
			dir = filepath.Join(home, ".codex")
		}
		b, _ := readRegular(filepath.Join(dir, "config.toml"))
		for _, line := range strings.Split(string(b), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "[") {
				break
			}
			if match := codexSetting.FindStringSubmatch(line); match != nil {
				if match[1] == "model" {
					m.Model = match[2]
				} else {
					m.Effort = match[2]
				}
			}
		}
	}
	if !chatSetting.MatchString(m.Model) {
		m.Model = ""
	}
	if !chatSetting.MatchString(m.Effort) {
		m.Effort = ""
	}
	return m
}

type chatEvent struct {
	Type, Model, Result string
	IsError             bool `json:"is_error"`
	Item                struct{ Type, Text string }
	Usage               struct {
		Input  int `json:"input_tokens"`
		Output int `json:"output_tokens"`
		Cached int `json:"cached_input_tokens"`
		Read   int `json:"cache_read_input_tokens"`
		Write  int `json:"cache_creation_input_tokens"`
	}
	Rate struct {
		Windows map[string]struct {
			Utilization *float64
			ResetsAt    int64
		} `json:"unifiedWindows"`
	} `json:"rate_limit_info"`
}

// Normalize input to include cached tokens on both CLIs. Only the final
// assistant reply may leave the decoder, never tool events or diagnostics.
func decodeChat(out []byte, model *chatModel) (string, chatUsage, chatLimits) {
	var answer string
	var usage chatUsage
	var limits chatLimits
	for _, line := range bytes.Split(out, []byte("\n")) {
		var e chatEvent
		if json.Unmarshal(line, &e) != nil {
			continue
		}
		switch e.Type {
		case "system":
			if chatSetting.MatchString(e.Model) {
				model.Model = e.Model
			}
		case "rate_limit_event":
			var windows []chatWindow
			for _, key := range []string{"five_hour", "seven_day"} {
				v := e.Rate.Windows[key]
				if v.Utilization != nil {
					minutes := 300
					if key == "seven_day" {
						minutes = 10080
					}
					windows = append(windows, chatWindow{minutes, *v.Utilization * 100, v.ResetsAt})
				}
			}
			if len(windows) > 0 {
				limits = chatLimits{time.Now().Unix(), windows}
			}
		case "item.completed":
			if e.Item.Type == "agent_message" {
				answer = e.Item.Text
			}
		case "result", "turn.completed":
			if e.Type == "result" && !e.IsError {
				answer = e.Result
			}
			u := e.Usage
			usage = chatUsage{u.Input + u.Read + u.Write, u.Cached + u.Read, u.Output}
		}
	}
	return answer, usage, limits
}

var chatQuota struct {
	sync.Mutex
	Claude, Codex chatLimits
}

func rememberLimits(l chatLimits) {
	if len(l.Windows) > 0 {
		chatQuota.Lock()
		chatQuota.Claude = l
		chatQuota.Unlock()
	}
}

// Query the installed client's documented account surface. Never forward
// account objects, identities or credits to the web UI.
func codexLimits(ctx context.Context) chatLimits {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "codex", "app-server")
	cmd.Dir = os.TempDir()
	cmd.Env = childEnv(os.Environ())
	killGroup(cmd)
	input, err := cmd.StdinPipe()
	if err != nil {
		return chatLimits{}
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		return chatLimits{}
	}
	if cmd.Start() != nil {
		return chatLimits{}
	}
	defer func() { input.Close(); cancel(); cmd.Wait() }()
	enc := json.NewEncoder(input)
	enc.Encode(map[string]any{"method": "initialize", "id": 1, "params": map[string]any{"clientInfo": map[string]string{"name": "openloop", "version": version}}})
	sc := bufio.NewScanner(output)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var response struct {
			ID     int
			Result struct {
				RateLimits struct{ Primary, Secondary *chatWindow }
			}
		}
		if json.Unmarshal(sc.Bytes(), &response) != nil {
			continue
		}
		switch response.ID {
		case 1:
			enc.Encode(map[string]any{"method": "initialized"})
			enc.Encode(map[string]any{"method": "account/rateLimits/read", "id": 2, "params": map[string]any{}})
		case 2:
			l := chatLimits{At: time.Now().Unix()}
			for _, w := range []*chatWindow{response.Result.RateLimits.Primary, response.Result.RateLimits.Secondary} {
				if w != nil && w.Minutes > 0 {
					l.Windows = append(l.Windows, *w)
				}
			}
			return l
		}
	}
	return chatLimits{}
}

func accountUsage(ctx context.Context) map[string]any {
	chatQuota.Lock()
	defer chatQuota.Unlock()
	if codexAvailable() && time.Now().Unix()-chatQuota.Codex.At >= 30 {
		chatQuota.Codex = codexLimits(ctx)
		chatQuota.Codex.At = time.Now().Unix()
	}
	return map[string]any{"Codex": chatQuota.Codex, "Claude": chatQuota.Claude, "models": map[string]chatModel{"Codex": chatPreference("Codex"), "Claude": chatPreference("Claude")}}
}

func configureChat(cmd *exec.Cmd, provider, project string, model chatModel) {
	if model.Model != "" {
		cmd.Args = append(cmd.Args, "--model", model.Model)
	}
	if provider == "Claude" {
		cmd.Args = append(cmd.Args, "--verbose", "--output-format", "stream-json")
		if model.Effort != "" {
			cmd.Args = append(cmd.Args, "--effort", model.Effort)
		}
	} else {
		cmd.Args = append(cmd.Args, "--json")
		if model.Effort != "" {
			cmd.Args = append(cmd.Args, "-c", "model_reasoning_effort="+strconv.Quote(model.Effort))
		}
	}
	if project != "" {
		if exe, err := os.Executable(); err == nil {
			if provider == "Claude" {
				config, _ := json.Marshal(mcpObject{"mcpServers": mcpObject{"openloop": mcpObject{"command": exe, "args": []string{"mcp", project}}}})
				cmd.Args = append(cmd.Args, "--mcp-config", string(config), "--allowedTools")
				for _, tool := range mcpCatalog {
					if !tool.workspace && !tool.write {
						cmd.Args = append(cmd.Args, "mcp__openloop__"+tool.name)
					}
				}
			} else {
				cfg := "mcp_servers.openloop={command=" + strconv.Quote(exe) + ",args=[\"mcp\"," + strconv.Quote(project) + "]"
				if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
					cfg += ",env={XDG_CONFIG_HOME=" + strconv.Quote(dir) + "}"
				}
				cmd.Args = append(cmd.Args, "-c", cfg+"}")
			}
		}
	}
	if provider == "Codex" {
		cmd.Args = append(cmd.Args, "-")
	}
}
