package app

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
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

// The pilot is the dashboard's Agent: the owner's Claude Code session on the VM, what a terminal session on their
// workstation was. One continuing session (--session-id, then --resume) in an OpenLoop checkout, with tools. Safe
// commands run on their own; any other is denied by Claude Code and comes back as a permission denial the owner can
// allow in the dashboard. Under systemd each turn runs in its own scope, so a deploy that restarts the web service
// does not kill it; its stream-json goes to a log file, which the dashboard polls.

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
	"To deploy, commit, push, then run deploy/local.sh (it ships committed HEAD; an internal/app/web/ change needs a workstation deploy with deploy/deploy.sh); the deploy-openloop skill's ssh steps are for a workstation, here they are local. " +
	"Use the skills (refine-goal for a GOAL.md, the plugins' process skills) and the openloop MCP tools (project snapshots, proof, evidence, benchmark compare) where they fit. " +
	"Read HANDOFF.md first if it exists. Commands outside the safe list are denied and the owner approves them in the dashboard: when one is denied, say in one line what you wanted to run and why, then stop. " +
	"Never print or log ~/.config/openloop/web.env, ~/.config/openloop/keys/ or ~/.config/opencode/opencode.json. Ask before restarting loops; only the owner merges pull requests. " +
	"Keep replies short: the owner reads them in a chat pane."

var pilotMu sync.Mutex
var pilotRunning = map[string]*exec.Cmd{} // session -> the turn this process started

// A session is one conversation: the workspace's (scope ".workspace") or a project's, on Claude Code or a local model.
type pilotSess struct {
	ID       string `json:"id"`
	Scope    string `json:"scope"`
	Provider string `json:"provider"` // Claude | Local
	Model    string `json:"model,omitempty"`
	Title    string `json:"title"`
	Created  int64  `json:"created"`
	Busy     bool   `json:"busy"`
}

func pilotHome() string { return filepath.Join(openloopDir(), "pilot") }

func pilotDir() string {
	if d := os.Getenv("OPENLOOP_PILOT_DIR"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "OpenLoop-dev")
}

func newUUID() string {
	var u [16]byte
	rand.Read(u[:])
	u[6], u[8] = u[6]&0x0f|0x40, u[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", u[0:4], u[4:6], u[6:8], u[8:10], u[10:])
}

func pilotSessions() []pilotSess {
	var ss []pilotSess
	b, _ := os.ReadFile(filepath.Join(pilotHome(), "sessions.json"))
	json.Unmarshal(b, &ss)
	return ss
}

func savePilotSessions(ss []pilotSess) error {
	os.MkdirAll(pilotHome(), 0700)
	b, _ := json.MarshalIndent(ss, "", " ")
	tmp := filepath.Join(pilotHome(), "sessions.json.tmp")
	if err := os.WriteFile(tmp, b, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(pilotHome(), "sessions.json"))
}

func pilotLog(id string) string { return filepath.Join(pilotHome(), id+".jsonl") }

func pilotUnderSystemd() bool { unit, user := ownUnit(); return unit != "" && user }

func pilotUnit(id string) string { return "openloop-pilot-" + id[:8] }

func pilotBusy(id string) bool {
	pilotMu.Lock()
	local := pilotRunning[id] != nil
	pilotMu.Unlock()
	return local || pilotUnderSystemd() && exec.Command("systemctl", "--user", "is-active", "--quiet", pilotUnit(id)+".scope").Run() == nil
}

// pilotScopeNote tells a project session which project it is about.
func (c *controller) pilotScopeNote(scope string) (string, error) {
	if scope == workspaceKey {
		return "", nil
	}
	env, err := c.readEnv(scope)
	if err != nil {
		return "", apiErr{404, "no such project"}
	}
	return fmt.Sprintf(" This session is about the project %s: its repo is %s (the loop works there: never edit it while openloop@%s runs), its log %s/openloop.log, its settings ~/.config/openloop/projects/%s.env, its unit openloop@%s.",
		scope, env["REPO"], scope, env["REPO"], scope, scope), nil
}

// pilotArgs builds one Claude turn's arguments. A session that already started (its log has Claude's init) resumes.
func pilotArgs(id string, started bool, allow []string, note string) []string {
	// auto: Claude Code's classifier runs what is clearly fine and denies what is risky, as in the owner's terminal;
	// a denial still comes back for the dashboard's Allow. The safe list below skips the classifier for routine calls.
	args := []string{"-p", "--output-format", "stream-json", "--verbose", "--permission-mode", "auto",
		"--append-system-prompt", pilotPrompt + note}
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

var pilotIDRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

var opencodeSessionRe = regexp.MustCompile(`"sessionID":"(ses_[A-Za-z0-9]+)"`)

// pilotSend runs one turn: b.ID names the session (empty: a new one in scope b.Name with provider b.Provider).
func (c *controller) pilotSend(_ string, b apiBody) (map[string]any, error) {
	dir := pilotDir()
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		return nil, apiErr{409, "no OpenLoop checkout at " + dir + ": git clone https://github.com/maestroi/OpenLoop " + dir}
	}
	text := strings.TrimSpace(b.Text)
	pilotMu.Lock()
	ss := pilotSessions()
	i := slices.IndexFunc(ss, func(s pilotSess) bool { return s.ID == b.ID })
	if i < 0 {
		if b.ID != "" {
			pilotMu.Unlock()
			return nil, apiErr{404, "no such session"}
		}
		scope, provider := b.Name, b.Provider
		if scope == "" {
			scope = workspaceKey
		}
		if provider == "" {
			provider = "Claude"
		}
		if provider != "Claude" && (provider != "Local" || scope == workspaceKey) {
			pilotMu.Unlock()
			return nil, apiErr{400, "unknown provider"}
		}
		ns := pilotSess{ID: newUUID(), Scope: scope, Provider: provider, Title: capText(strings.SplitN(text, "\n", 2)[0], 80), Created: time.Now().Unix()}
		if provider == "Local" {
			env, err := c.readEnv(scope)
			if err != nil || len(parseLadder(env["OPENLOOP_LADDER"])) == 0 {
				pilotMu.Unlock()
				return nil, apiErr{409, "the project has no model ladder for a local session"}
			}
			ns.Model = parseLadder(env["OPENLOOP_LADDER"])[0]
		}
		ss = append([]pilotSess{ns}, ss...)
		i = 0
		if err := savePilotSessions(ss); err != nil {
			pilotMu.Unlock()
			return nil, apiErr{500, "cannot save the session"}
		}
	}
	sess := ss[i]
	pilotMu.Unlock()
	note, err := c.pilotScopeNote(sess.Scope)
	if err != nil {
		return nil, err
	}
	if sess.Provider == "Claude" && !operatorReady() {
		return nil, apiErr{503, "Check Claude Code login for the service user"}
	}
	if pilotBusy(sess.ID) {
		return nil, apiErr{409, "this session is still working: wait or stop it"}
	}
	// reserve the turn before any file changes: two sends could both pass the check above, append their input and
	// rewrite the same input file (engineering review OL-16); a reservation is released only by the send that made it
	pilotMu.Lock()
	if pilotRunning[sess.ID] != nil {
		pilotMu.Unlock()
		return nil, apiErr{409, "this session is still working: wait or stop it"}
	}
	reserved, started := &exec.Cmd{}, false
	pilotRunning[sess.ID] = reserved
	pilotMu.Unlock()
	defer func() {
		if !started {
			pilotMu.Lock()
			if pilotRunning[sess.ID] == reserved {
				delete(pilotRunning, sess.ID)
			}
			pilotMu.Unlock()
		}
	}()
	allowPath := filepath.Join(pilotHome(), sess.ID+".allow")
	for _, r := range b.Allow {
		if r = strings.TrimSpace(r); r != "" && !strings.ContainsAny(r, "\r\n") {
			appendRegular(allowPath, []byte(r+"\n"))
		}
	}
	if text == "" {
		if len(b.Allow) == 0 {
			return nil, apiErr{400, "empty message"}
		}
		text = "The owner allowed what you asked for. Continue."
	}
	logPath := pilotLog(sess.ID)
	prior, _ := os.ReadFile(logPath)
	line, _ := json.Marshal(map[string]string{"type": "user_input", "text": text})
	if !appendRegular(logPath, append(line, '\n')) {
		return nil, apiErr{500, "cannot write the session log"}
	}
	var name string
	var args []string
	switch sess.Provider {
	case "Claude":
		allowed, _ := os.ReadFile(allowPath)
		var rules []string
		for _, r := range strings.Split(string(allowed), "\n") {
			if r != "" {
				rules = append(rules, r)
			}
		}
		name, args = operatorCmd(), pilotArgs(sess.ID, bytes.Contains(prior, []byte(`"type":"system"`)), rules, note)
	case "Local": // opencode on the project's own model, with its tools and no approvals (--auto)
		name, args = "opencode", append(append([]string{"run", "--standalone"}, modelArgs(sess.Model)...), "--format", "json", "--auto")
		if m := opencodeSessionRe.FindAllSubmatch(prior, -1); len(m) > 0 {
			args = append(args, "--session", string(m[len(m)-1][1]))
		} else {
			text = pilotPrompt + note + "\n\n" + text // opencode has no system-prompt flag: the first message carries it
		}
	}
	in := filepath.Join(pilotHome(), sess.ID+".input")
	os.WriteFile(in, []byte(text), 0600)
	stdin, err1 := os.Open(in)
	out, err2 := os.OpenFile(logPath, os.O_WRONLY|os.O_APPEND, 0600)
	if err1 != nil || err2 != nil {
		return nil, apiErr{500, "cannot start the session"}
	}
	defer stdin.Close()
	defer out.Close()
	var props []string
	if pilotUnderSystemd() {
		props = []string{"--unit=" + pilotUnit(sess.ID)} // its own scope: a deploy restarting the web service leaves it running
	}
	bin, binArgs := sessionCommand(props, name, args...)
	cmd := exec.Command(bin, binArgs...)
	cmd.Dir, cmd.Stdin, cmd.Stdout, cmd.Stderr = dir, stdin, out, out
	cmd.Env = slices.DeleteFunc(childEnv(os.Environ()), func(kv string) bool { // a goal start may hold another project's deploy key in this env
		return strings.HasPrefix(kv, "GIT_SSH_COMMAND=")
	})
	if home, err := os.UserHomeDir(); err == nil { // the web unit's PATH has no toolchains; the loop units' has (go test, gopls)
		cmd.Env = append(cmd.Env, "PATH="+strings.Join([]string{home + "/.local/bin", home + "/go/bin", "/usr/local/go/bin", home + "/.cargo/bin", home + "/.opencode/bin", os.Getenv("PATH")}, ":"))
	}
	if t := operatorToken(); t != "" && sess.Provider == "Claude" { // only the client it authenticates: never local opencode
		cmd.Env = append(cmd.Env, "CLAUDE_CODE_OAUTH_TOKEN="+t)
	}
	// Every tool step re-reads the whole context: one 39-step turn at 365k was 12.8M tokens. Compact at ~200k of a 1M
	// window instead of near 1M. ponytail: a percent of the window, so a 200k-window model compacts at 40k; set per model if that bites.
	cmd.Env = append(cmd.Env, "CLAUDE_AUTOCOMPACT_PCT_OVERRIDE=20")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	pilotMu.Lock()
	defer pilotMu.Unlock()
	if err := cmd.Start(); err != nil {
		return nil, apiErr{500, "cannot start " + name + ": " + err.Error()}
	}
	pilotRunning[sess.ID], started = cmd, true
	go func() {
		cmd.Wait()
		if sess.Provider == "Local" { // opencode ends a turn without a result line
			appendRegular(logPath, []byte(`{"type":"result","num_turns":0}`+"\n"))
		}
		pilotMu.Lock()
		if pilotRunning[sess.ID] == cmd { // only this turn's own entry
			delete(pilotRunning, sess.ID)
		}
		pilotMu.Unlock()
	}()
	return map[string]any{"session": sess.ID}, nil
}

func (c *controller) pilotStop(_ string, b apiBody) (map[string]any, error) {
	if !pilotIDRe.MatchString(b.ID) {
		return nil, apiErr{400, "no session"}
	}
	if pilotUnderSystemd() {
		exec.Command("systemctl", "--user", "stop", pilotUnit(b.ID)+".scope").Run()
	}
	pilotMu.Lock()
	if cmd := pilotRunning[b.ID]; cmd != nil && cmd.Process != nil {
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	pilotMu.Unlock()
	return map[string]any{"stopped": true}, nil
}

// pilotDelete drops a session from the list; its log stays on disk.
func (c *controller) pilotDelete(_ string, b apiBody) (map[string]any, error) {
	pilotMu.Lock()
	defer pilotMu.Unlock()
	ss := pilotSessions()
	n := len(ss)
	ss = slices.DeleteFunc(ss, func(s pilotSess) bool { return s.ID == b.ID })
	if len(ss) == n {
		return nil, apiErr{404, "no such session"}
	}
	return map[string]any{"deleted": true}, savePilotSessions(ss)
}

// pilotList is a scope's sessions, newest first, with what the dashboard can offer for a new one.
func (c *controller) pilotList(scope string) map[string]any {
	list := []pilotSess{}
	for _, s := range pilotSessions() {
		if s.Scope == scope {
			s.Busy = pilotBusy(s.ID)
			list = append(list, s)
		}
	}
	local := ""
	if env, err := c.readEnv(scope); scope != workspaceKey && err == nil {
		if l := parseLadder(env["OPENLOOP_LADDER"]); len(l) > 0 {
			local = l[0]
		}
	}
	return map[string]any{"sessions": list, "claude": operatorReady(), "codex": codexAvailable(), "local": local}
}

// pilotState answers the dashboard's poll: whether a turn runs, and the session's events after byte offset since.
func pilotState(id string, since int64) map[string]any {
	evs, next := pilotEvents(pilotLog(id), since)
	return map[string]any{"session": id, "busy": pilotBusy(id), "events": evs, "offset": next}
}

type pilotEvent struct {
	Kind   string   `json:"kind"` // you | model | usage | text | tool | output | result | denied | error
	Text   string   `json:"text"`
	Allow  []string `json:"allow,omitempty"`  // for denied: rules the owner may allow
	Ctx    int      `json:"ctx,omitempty"`    // prompt tokens in context at this event
	Out    int      `json:"out,omitempty"`    // output tokens of the message or turn
	Window int      `json:"window,omitempty"` // the model's context window, as the CLI reports it at a turn's end
}

type pilotUsage struct {
	Input  int `json:"input_tokens"`
	Read   int `json:"cache_read_input_tokens"`
	Write  int `json:"cache_creation_input_tokens"`
	Output int `json:"output_tokens"`
}

func (u pilotUsage) ctx() int { return u.Input + u.Read + u.Write }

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
		Type, Subtype, Text, Result, Model string
		IsError                            bool `json:"is_error"`
		NumTurns                           int  `json:"num_turns"`
		Usage                              pilotUsage
		Compact                            struct {
			Pre  int `json:"pre_tokens"`
			Post int `json:"post_tokens"`
		} `json:"compact_metadata"`
		Message json.RawMessage // an object for assistant/user lines, a string on some system lines
		Part    struct {
			Tool, Text string
			State      struct {
				Input  json.RawMessage
				Output string
			}
			Tokens struct {
				Input int
				Cache struct{ Read, Write int }
			}
		}
		ModelUsage map[string]struct {
			ContextWindow int `json:"contextWindow"`
		} `json:"modelUsage"`
		Error   struct{ Message string }
		Denials []struct {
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
	var msg struct {
		Content json.RawMessage
		Usage   pilotUsage
	}
	json.Unmarshal(m.Message, &msg)
	json.Unmarshal(msg.Content, &blocks)
	var evs []pilotEvent
	switch m.Type {
	case "text": // opencode
		evs = append(evs, pilotEvent{Kind: "text", Text: m.Part.Text})
	case "tool_use":
		evs = append(evs, pilotEvent{Kind: "tool", Text: toolSummary(m.Part.Tool, m.Part.State.Input)},
			pilotEvent{Kind: "output", Text: capText(m.Part.State.Output, 3000)})
	case "error":
		evs = append(evs, pilotEvent{Kind: "error", Text: m.Error.Message})
	case "user_input":
		evs = append(evs, pilotEvent{Kind: "you", Text: m.Text})
	case "step_finish": // opencode: the step's prompt is the context now
		if t := m.Part.Tokens; t.Input+t.Cache.Read+t.Cache.Write > 0 {
			evs = append(evs, pilotEvent{Kind: "usage", Ctx: t.Input + t.Cache.Read + t.Cache.Write})
		}
	case "rate_limit_event": // Claude's 5-hour and weekly windows, for the chat's usage line
		// shortcut: a poll from offset 0 replays old events too; their resetsAt keeps expired windows out of the line
		_, _, limits := decodeChat(line, &chatModel{})
		rememberLimits(limits)
	case "system":
		if m.Subtype == "compact_boundary" { // /compact, or Claude's own auto-compact
			evs = append(evs, pilotEvent{Kind: "result", Text: fmt.Sprintf("compacted %dk → %dk tokens", m.Compact.Pre/1000, m.Compact.Post/1000), Ctx: m.Compact.Post})
		}
		if chatSetting.MatchString(m.Model) {
			evs = append(evs, pilotEvent{Kind: "model", Text: m.Model})
		}
	case "assistant":
		for _, b := range blocks {
			switch b.Type {
			case "text":
				evs = append(evs, pilotEvent{Kind: "text", Text: b.Text})
			case "tool_use":
				evs = append(evs, pilotEvent{Kind: "tool", Text: toolSummary(b.Name, b.Input)})
			}
		}
		if len(evs) > 0 { // the last block of the message carries the turn's token counts
			evs[len(evs)-1].Ctx, evs[len(evs)-1].Out = msg.Usage.ctx(), msg.Usage.Output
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
		// no Ctx: a result's usage sums every step of the turn (2.9M cached for a 336k context), not the context now
		r := pilotEvent{Kind: "result", Text: summary, Out: m.Usage.Output}
		for _, mu := range m.ModelUsage {
			r.Window = max(r.Window, mu.ContextWindow)
		}
		evs = append(evs, r)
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
	for _, k := range []string{"command", "file_path", "filePath", "pattern", "url", "path"} {
		if v, ok := m[k].(string); ok && v != "" {
			if name == "Bash" || name == "shell" || name == "bash" {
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
