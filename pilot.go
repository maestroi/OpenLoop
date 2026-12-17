package main

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
)

// The pilot is the dashboard's Agent: the owner's Claude Code session on the VM, what a terminal session on their
// workstation was. One continuing session (--session-id, then --resume) in an OpenLoop checkout, with tools. Safe
// commands run on their own; any other is denied by Claude Code and comes back as a permission denial the owner can
// allow in the dashboard. Under systemd each turn runs in its own scope, so a deploy that restarts the web service
// does not kill it; its stream-json goes to a log file, which the dashboard polls.

const pilotUnit = "openloop-pilot"

// pilotSafeTools run without asking: reads, tests, local git and status; never push, deploy, restart or delete.
// ponytail: prefix rules; Claude Code checks each part of a compound command (`go test … | tail`) on its own.
var pilotSafeTools = []string{
	"Read", "Glob", "Grep", "TodoWrite", "Skill", "mcp__openloop",
	"Bash(go test:*)", "Bash(go vet:*)", "Bash(go build:*)", "Bash(gofmt:*)",
	"Bash(git status:*)", "Bash(git diff:*)", "Bash(git log:*)", "Bash(git show:*)", "Bash(git add:*)", "Bash(git commit:*)",
	"Bash(git fetch:*)", "Bash(git pull --ff-only:*)", "Bash(git branch:*)", "Bash(git rev-parse:*)",
	"Bash(gh run list:*)", "Bash(gh run view:*)", "Bash(gh pr view:*)", "Bash(gh pr list:*)", "Bash(gh pr checks:*)",
	"Bash(systemctl --user status:*)", "Bash(systemctl --user is-active:*)", "Bash(systemctl --user list-units:*)",
	"Bash(journalctl --user:*)", "Bash(openloopctl ls:*)", "Bash(openloopctl bench compare:*)", "Bash(openloop version:*)",
	"Bash(tail:*)", "Bash(head:*)", "Bash(grep:*)", "Bash(wc:*)", "Bash(ls:*)", "Bash(df:*)", "Bash(du:*)", "Bash(date:*)",
	"Bash(pgrep:*)", "Bash(sort:*)", "Bash(cut:*)",
}

// pilotDenied: secrets the pilot must never read (the web tokens, the deploy keys, the model config).
// Deny beats allow and auto mode; the Bash patterns keep a prompt injected through project content (logs, NOTES.md,
// MCP evidence the loop's models wrote) from reading them with cat/tail. ponytail: patterns, so code the agent writes
// and runs can still read them; a separate user for the pilot is the real boundary.
var pilotDenied = []string{"Read(~/.config/openloop/web.env)", "Read(~/.config/openloop/keys/**)", "Read(~/.config/opencode/opencode.json)",
	"Bash(*web.env*)", "Bash(*openloop/keys*)"}

const pilotPrompt = "You are the OpenLoop operator, working with its owner through the OpenLoop dashboard instead of a terminal. " +
	"You run on the VM itself as the openloop service user, in a git checkout of OpenLoop (the working directory). " +
	"Loops are local systemd user units: use systemctl --user, journalctl --user, openloopctl and ~/openloop-projects directly; there is no ssh hop and no .deploy-host. " +
	"To deploy, commit, push, then run deploy/local.sh (it ships committed HEAD; a web/ change needs a workstation deploy with deploy/deploy.sh); the deploy-openloop skill's ssh steps are for a workstation, here they are local. " +
	"Use the skills (refine-goal for a GOAL.md, the plugins' process skills) and the openloop MCP tools (project snapshots, proof, evidence, benchmark compare) where they fit. " +
	"Read HANDOFF.md first if it exists. Commands outside the safe list are denied and the owner approves them in the dashboard: when one is denied, say in one line what you wanted to run and why, then stop. " +
	"Never print or log ~/.config/openloop/web.env, ~/.config/openloop/keys/ or ~/.config/opencode/opencode.json. Ask before restarting loops; only the owner merges pull requests. " +
	"Keep replies short: the owner reads them in a chat pane."

var pilotMu sync.Mutex
var pilotLocal *exec.Cmd // the running turn, while this process started it

func pilotHome() string { return filepath.Join(openloopDir(), "pilot") }

func pilotDir() string {
	if d := os.Getenv("OPENLOOP_PILOT_DIR"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "OpenLoop-dev")
}

// pilotSession is the current session id; fresh starts a new one.
func pilotSession(fresh bool) string {
	p := filepath.Join(pilotHome(), "session")
	if b, err := os.ReadFile(p); err == nil && !fresh && len(bytes.TrimSpace(b)) == 36 {
		return string(bytes.TrimSpace(b))
	}
	var u [16]byte
	rand.Read(u[:])
	u[6], u[8] = u[6]&0x0f|0x40, u[8]&0x3f|0x80
	id := fmt.Sprintf("%x-%x-%x-%x-%x", u[0:4], u[4:6], u[6:8], u[8:10], u[10:])
	os.MkdirAll(pilotHome(), 0700)
	os.WriteFile(p, []byte(id), 0600)
	return id
}

func pilotLog(id string) string { return filepath.Join(pilotHome(), id+".jsonl") }

func pilotUnderSystemd() bool { unit, user := ownUnit(); return unit != "" && user }

func pilotBusy() bool {
	pilotMu.Lock()
	local := pilotLocal != nil
	pilotMu.Unlock()
	return local || pilotUnderSystemd() && exec.Command("systemctl", "--user", "is-active", "--quiet", pilotUnit+".scope").Run() == nil
}

// pilotArgs builds one turn's claude arguments. A session that already started (its log has Claude's init) resumes.
func pilotArgs(id string, started bool, allow []string) []string {
	// auto: Claude Code's classifier runs what is clearly fine and denies what is risky, as in the owner's terminal;
	// a denial still comes back for the dashboard's Allow. The safe list below skips the classifier for routine calls.
	args := []string{"-p", "--output-format", "stream-json", "--verbose", "--permission-mode", "auto",
		"--append-system-prompt", pilotPrompt}
	if exe, err := os.Executable(); err == nil { // OpenLoop's own read-only workspace tools: snapshots, proof, evidence, benchmarks
		config, _ := json.Marshal(mcpObject{"mcpServers": mcpObject{"openloop": mcpObject{"command": exe, "args": []string{"mcp", "--workspace"}}}})
		args = append(args, "--mcp-config", string(config))
	}
	if started {
		args = append(args, "--resume", id)
	} else {
		args = append(args, "--session-id", id)
	}
	args = append(append(args, "--disallowedTools"), pilotDenied...)
	return append(append(append(args, "--allowedTools"), pilotSafeTools...), allow...)
}

func (c *controller) pilotSend(_ string, b apiBody) (map[string]any, error) {
	dir := pilotDir()
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		return nil, apiErr{409, "no OpenLoop checkout at " + dir + ": git clone https://github.com/maestroi/OpenLoop " + dir}
	}
	if !operatorReady() {
		return nil, apiErr{503, "Check Claude Code login for the service user"}
	}
	if pilotBusy() {
		return nil, apiErr{409, "the agent is still working: wait or stop it"}
	}
	id := pilotSession(b.Kind == "new")
	allowPath := filepath.Join(pilotHome(), id+".allow")
	for _, r := range b.Allow {
		if r = strings.TrimSpace(r); r != "" && !strings.ContainsAny(r, "\r\n") {
			appendRegular(allowPath, []byte(r+"\n"))
		}
	}
	text := strings.TrimSpace(b.Text)
	if text == "" {
		if len(b.Allow) == 0 {
			return nil, apiErr{400, "empty message"}
		}
		text = "The owner allowed what you asked for. Continue."
	}
	logPath := pilotLog(id)
	prior, _ := os.ReadFile(logPath)
	started := bytes.Contains(prior, []byte(`"type":"system"`))
	line, _ := json.Marshal(map[string]string{"type": "user_input", "text": text})
	if !appendRegular(logPath, append(line, '\n')) {
		return nil, apiErr{500, "cannot write the agent log"}
	}
	in := filepath.Join(pilotHome(), "input.txt")
	os.WriteFile(in, []byte(text), 0600)
	stdin, err1 := os.Open(in)
	out, err2 := os.OpenFile(logPath, os.O_WRONLY|os.O_APPEND, 0600)
	if err1 != nil || err2 != nil {
		return nil, apiErr{500, "cannot start the agent"}
	}
	defer stdin.Close()
	defer out.Close()
	var props []string
	if pilotUnderSystemd() {
		props = []string{"--unit=" + pilotUnit} // its own scope: a deploy restarting the web service leaves it running
	}
	allowed, _ := os.ReadFile(allowPath)
	var rules []string
	for _, r := range strings.Split(string(allowed), "\n") {
		if r != "" {
			rules = append(rules, r)
		}
	}
	bin, args := sessionCommand(props, operatorCmd(), pilotArgs(id, started, rules)...)
	cmd := exec.Command(bin, args...)
	cmd.Dir, cmd.Stdin, cmd.Stdout, cmd.Stderr = dir, stdin, out, out
	cmd.Env = childEnv(os.Environ())
	if home, err := os.UserHomeDir(); err == nil { // the web unit's PATH has no toolchains; the loop units' has (go test, gopls)
		cmd.Env = append(cmd.Env, "PATH="+strings.Join([]string{home + "/.local/bin", home + "/go/bin", "/usr/local/go/bin", home + "/.cargo/bin", home + "/.opencode/bin", os.Getenv("PATH")}, ":"))
	}
	if t := operatorToken(); t != "" {
		cmd.Env = append(cmd.Env, "CLAUDE_CODE_OAUTH_TOKEN="+t)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	pilotMu.Lock()
	defer pilotMu.Unlock()
	if err := cmd.Start(); err != nil {
		return nil, apiErr{500, "cannot start claude: " + err.Error()}
	}
	pilotLocal = cmd
	go func() {
		cmd.Wait()
		pilotMu.Lock()
		pilotLocal = nil
		pilotMu.Unlock()
	}()
	return map[string]any{"session": id}, nil
}

func (c *controller) pilotStop(_ string, _ apiBody) (map[string]any, error) {
	if pilotUnderSystemd() {
		exec.Command("systemctl", "--user", "stop", pilotUnit+".scope").Run()
	}
	pilotMu.Lock()
	if pilotLocal != nil && pilotLocal.Process != nil {
		syscall.Kill(-pilotLocal.Process.Pid, syscall.SIGKILL)
	}
	pilotMu.Unlock()
	return map[string]any{"stopped": true}, nil
}

// pilotState answers the dashboard's poll: the session, whether a turn runs, and the events after byte offset since.
func pilotState(since int64) map[string]any {
	id := pilotSession(false)
	evs, next := pilotEvents(pilotLog(id), since)
	return map[string]any{"session": id, "busy": pilotBusy(), "events": evs, "offset": next, "dir": pilotDir()}
}

type pilotEvent struct {
	Kind  string   `json:"kind"` // you | text | tool | output | result | denied | error
	Text  string   `json:"text"`
	Allow []string `json:"allow,omitempty"` // for denied: rules the owner may allow
}

// pilotEvents reads the session log from byte offset since; it returns whole lines only and the offset after them.
func pilotEvents(path string, since int64) ([]pilotEvent, int64) {
	evs := []pilotEvent{}
	f, err := os.Open(path)
	if err != nil {
		return evs, since
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil && since > st.Size() {
		since = 0 // a new session's log: start over
	}
	f.Seek(since, io.SeekStart)
	r := bufio.NewReaderSize(io.LimitReader(f, 4<<20), 64<<10)
	for {
		line, err := r.ReadBytes('\n')
		if err != nil { // a partial last line waits for the next poll
			return evs, since
		}
		since += int64(len(line))
		evs = append(evs, parsePilotLine(bytes.TrimSpace(line))...)
	}
}

func parsePilotLine(line []byte) []pilotEvent {
	if len(line) == 0 {
		return nil
	}
	var m struct {
		Type, Subtype, Text, Result string
		IsError                     bool            `json:"is_error"`
		NumTurns                    int             `json:"num_turns"`
		Message                     json.RawMessage // an object for assistant/user lines, a string on some system lines
		Denials                     []struct {
			Tool  string          `json:"tool_name"`
			Input json.RawMessage `json:"tool_input"`
		} `json:"permission_denials"`
	}
	if json.Unmarshal(line, &m) != nil {
		return []pilotEvent{{Kind: "error", Text: capText(string(line), 2000)}}
	}
	var blocks []struct {
		Type, Text, Name string
		Input, Content   json.RawMessage
	}
	var msg struct{ Content json.RawMessage }
	json.Unmarshal(m.Message, &msg)
	json.Unmarshal(msg.Content, &blocks)
	var evs []pilotEvent
	switch m.Type {
	case "user_input":
		evs = append(evs, pilotEvent{Kind: "you", Text: m.Text})
	case "assistant":
		for _, b := range blocks {
			switch b.Type {
			case "text":
				evs = append(evs, pilotEvent{Kind: "text", Text: b.Text})
			case "tool_use":
				evs = append(evs, pilotEvent{Kind: "tool", Text: toolSummary(b.Name, b.Input)})
			}
		}
	case "user":
		for _, b := range blocks {
			if b.Type == "tool_result" {
				evs = append(evs, pilotEvent{Kind: "output", Text: capText(resultText(b.Content), 3000)})
			}
		}
	case "result":
		summary := fmt.Sprintf("done · %d turns", m.NumTurns)
		if m.IsError {
			summary = "stopped: " + m.Subtype + " " + m.Result
		}
		evs = append(evs, pilotEvent{Kind: "result", Text: summary})
		for _, d := range m.Denials {
			evs = append(evs, pilotEvent{Kind: "denied", Text: toolSummary(d.Tool, d.Input), Allow: allowRules(d.Tool, d.Input)})
		}
	}
	return evs
}

func toolInput(in json.RawMessage) map[string]any {
	var m map[string]any
	json.Unmarshal(in, &m)
	return m
}

func toolSummary(name string, in json.RawMessage) string {
	m := toolInput(in)
	for _, k := range []string{"command", "file_path", "pattern", "url", "path"} {
		if v, ok := m[k].(string); ok && v != "" {
			if name == "Bash" {
				return "$ " + v
			}
			return name + " " + v
		}
	}
	return name
}

// allowRules: what the owner can allow for a denied call: for Bash each part of the command (Claude Code checks the
// parts of a compound command on their own), else the tool. ponytail: a naive split on && || ; |, quoting ignored;
// the owner sees every rule before allowing it.
func allowRules(name string, in json.RawMessage) []string {
	cmd, _ := toolInput(in)["command"].(string)
	if name != "Bash" || cmd == "" {
		return []string{name}
	}
	rules, seen := []string{}, map[string]bool{}
	for _, part := range strings.Split(strings.NewReplacer("&&", "\n", "||", "\n", ";", "\n", "|", "\n").Replace(cmd), "\n") {
		if p := strings.TrimSpace(part); p != "" && !seen[p] {
			seen[p] = true
			rules = append(rules, "Bash("+p+")")
		}
	}
	return rules
}

func resultText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct{ Type, Text string }
	json.Unmarshal(raw, &parts)
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p.Text)
	}
	return b.String()
}
