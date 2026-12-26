package app

import (
	"context"
	"fmt"
	"openloop/internal/redact"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Operator is the admin Overview chat: on-demand Claude Code (-p) with the person's subscription,
// for stuck-loop diagnosis and harness suggestions. Complementary to the automatic cursor-agent consultant.

const (
	operatorTimeout    = 10 * time.Minute
	operatorPromptMax  = 4000
	defaultOperatorMax = 10
)

var (
	operatorBusy   = map[string]bool{}
	operatorBusyMu sync.Mutex
)

// operatorTokenPath: optional long-lived token from `claude setup-token` (mode 600). Prefer when the
// service user has no interactive Claude login; otherwise ~/.claude/.credentials.json is enough.
func operatorTokenPath() string { return filepath.Join(openloopDir(), "claude.token") }

func operatorToken() string {
	b, ok := readRegular(operatorTokenPath())
	if !ok {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func operatorCredsPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude", ".credentials.json")
}

func operatorMax() int {
	if n, err := strconv.Atoi(os.Getenv("OPENLOOP_OPERATOR_MAX")); err == nil && n >= 0 {
		return n
	}
	return defaultOperatorMax
}

func operatorCallsPath(repo string) string {
	if openloopDir() == "" {
		return ""
	}
	return filepath.Join(openloopDir(), "operator-"+filepath.Base(repo))
}

func operatorCallsToday(repo string) int { return callsToday(operatorCallsPath(repo)) }

// callsToday counts calls made today (one date per line in the state file); an unreadable file counts as spent.
func callsToday(p string) int {
	data, err := os.ReadFile(p)
	if p == "" || err != nil && !os.IsNotExist(err) {
		return 1 << 30
	}
	return strings.Count(string(data), time.Now().Format("2006-01-02"))
}

// operatorCmd resolves the Claude Code binary (PATH, then ~/.local/bin/claude).
func operatorCmd() string {
	if c := os.Getenv("OPENLOOP_OPERATOR_CMD"); c != "" {
		return c
	}
	if p, err := exec.LookPath("claude"); err == nil {
		return p
	}
	if home, err := os.UserHomeDir(); err == nil {
		p := filepath.Join(home, ".local", "bin", "claude")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return "claude"
}

// operatorReady: token file or an existing Claude Code login for this user.
func operatorReady() bool {
	if operatorToken() != "" {
		return true
	}
	_, err := os.Stat(operatorCredsPath())
	return err == nil
}

// tryLockOperator refuses a second concurrent call for the same project.
func tryLockOperator(name string) bool {
	operatorBusyMu.Lock()
	defer operatorBusyMu.Unlock()
	if operatorBusy[name] {
		return false
	}
	operatorBusy[name] = true
	return true
}

func unlockOperator(name string) {
	operatorBusyMu.Lock()
	delete(operatorBusy, name)
	operatorBusyMu.Unlock()
}

const stuckStarter = `Why is this OpenLoop project stuck? Diagnose from the context pack and the repo files (GOAL.md, PLAN.md, NOTES.md, HINTS.md, openloop.log, DIRECTION.md). Name the blocking increment or lineage, the likely root cause, and the smallest next move for the human operator (hint text, plan edit, or harness fix). Do not edit any file. Keep the reply under 80 lines.`

const harnessStarter = `From this project's run evidence (NOTES, log, plan stalls, tool failures, QA rejects), suggest concrete improvements to the OpenLoop harness itself (the loop driver / verify / roles / dashboard)—not product code in this repo. Prefer specific, small changes. Do not edit any file. Keep the reply under 80 lines.`

const setupStarter = `Help set up or refine this OpenLoop project. Read GOAL.md, ACCEPTANCE.md, ARCHITECTURE.md, TOOLS.md, REFERENCES.md and PLAN.md (if present). Propose a clearer brief (what to build, stack, what done looks like), missing acceptance checks, references to fetch, and the first walking-skeleton / MVP milestones. If the project is mid-run, say what to change in GOAL/DIRECTION/tickets without rewriting the whole plan. Do not edit any file. Keep the reply under 100 lines; prefer concrete copy the human can paste.`

const operatorSystem = `You are an on-demand operator assistant for OpenLoop, called by a human from the web UI. Read only; never edit, create or delete files; never run shell commands. Never print keys, tokens or environment values. Reply in plain markdown.`

// operatorContext packs a short snapshot the model can use without hunting.
func operatorContext(repo string) string {
	o := overviewOf(project{Name: filepath.Base(repo), Repo: repo})
	var b strings.Builder
	fmt.Fprintf(&b, "Project: %s\nState: %s\nProgress: %d done, %d open, %d blocked\n", o.Name, o.State, o.Done, o.Open, o.Blocked)
	if o.Now != nil {
		fmt.Fprintf(&b, "Now: role=%s model=%s increment=%s\n", o.Now.Role, o.Now.Model, o.Now.Increment)
	}
	if goal, ok := readRegular(repo + "/GOAL.md"); ok {
		b.WriteString("\n--- GOAL.md (head) ---\n")
		b.WriteString(head(string(goal), 3000))
		b.WriteByte('\n')
	}
	if len(o.Next) > 0 {
		b.WriteString("Next open plan items:\n")
		for _, it := range o.Next {
			fmt.Fprintf(&b, "- %s %s\n", it.ID, it.Text)
		}
	}
	if notes, ok := readRegular(repo + "/NOTES.md"); ok {
		b.WriteString("\n--- NOTES.md (tail) ---\n")
		b.WriteString(tail(string(notes), 6000))
		b.WriteByte('\n')
	}
	if len(o.LogTail) > 0 {
		b.WriteString("\n--- openloop.log (tail) ---\n")
		start := 0
		if len(o.LogTail) > 40 {
			start = len(o.LogTail) - 40
		}
		b.WriteString(strings.Join(o.LogTail[start:], "\n"))
		b.WriteByte('\n')
	}
	return b.String()
}

func buildOperatorPrompt(kind, text string) (string, error) {
	text = strings.TrimSpace(text)
	kind = strings.TrimSpace(strings.ToLower(kind))
	var starter string
	switch kind {
	case "", "ask":
		if text == "" {
			return "", apiErr{400, "prompt text required"}
		}
	case "stuck":
		starter = stuckStarter
	case "harness":
		starter = harnessStarter
	case "setup":
		starter = setupStarter
	default:
		return "", apiErr{400, "kind must be stuck, harness, setup, or empty"}
	}
	if len(text) > operatorPromptMax {
		return "", apiErr{400, "prompt too long"}
	}
	parts := []string{operatorSystem}
	if starter != "" {
		parts = append(parts, starter)
	}
	if text != "" {
		parts = append(parts, "Operator question:\n"+text)
	}
	return strings.Join(parts, "\n\n"), nil
}

func ensureInterventions(repo string) {
	p := repo + "/INTERVENTIONS.md"
	if _, err := os.Lstat(p); err != nil {
		appendRegular(p, []byte("# Interventions\n\nEverything done to this project from outside the loop, so the result can be judged honestly.\n\n| Date | Who | What | Why |\n|---|---|---|---|\n"))
	}
}

func repoClean(repo string) bool {
	out, err := exec.Command("git", "--no-optional-locks", "-C", repo, "status", "--porcelain").Output()
	return err == nil && strings.TrimSpace(string(out)) == ""
}

// claudeEnv is the environment for Claude Code: a session's, plus the token file when there is one.
func claudeEnv() []string {
	env := childEnv(os.Environ())
	if token := operatorToken(); token != "" {
		env = append(env, "CLAUDE_CODE_OAUTH_TOKEN="+token)
	}
	// systemd units often omit ~/.local/bin; put it first so `claude` resolves when OPENLOOP_OPERATOR_CMD is unset.
	if home, err := os.UserHomeDir(); err == nil {
		localBin := filepath.Join(home, ".local", "bin")
		pathSet := false
		for i, kv := range env {
			if name, val, ok := strings.Cut(kv, "="); ok && name == "PATH" {
				env[i] = "PATH=" + localBin + string(os.PathListSeparator) + val
				pathSet = true
				break
			}
		}
		if !pathSet {
			env = append(env, "PATH="+localBin)
		}
	}
	return env
}

// runOperator calls Claude Code in print mode. Read-only tools only; no git reset (loop may be mid-attempt).
func runOperator(repo, name, kind, text string) (answer string, err error) {
	token := operatorToken()
	if !operatorReady() {
		return "", apiErr{503, "Claude Code not signed in for this user: run `claude auth login`, or put `claude setup-token` output in ~/.config/openloop/claude.token (mode 600)"}
	}
	if n := operatorCallsToday(repo); n >= operatorMax() {
		return "", apiErr{429, fmt.Sprintf("daily operator budget used (%d of %d)", n, operatorMax())}
	}
	userPrompt, err := buildOperatorPrompt(kind, text)
	if err != nil {
		return "", err
	}
	full := "Context pack for this OpenLoop project (already gathered; prefer it over re-reading huge files):\n\n" +
		operatorContext(repo) + "\n\n---\n\n" + userPrompt

	os.MkdirAll(filepath.Dir(operatorCallsPath(repo)), 0700)
	if !appendRegular(operatorCallsPath(repo), []byte(time.Now().Format("2006-01-02")+" "+name+"\n")) {
		return "", apiErr{500, "cannot record the operator call"}
	}

	ctx, cancel := context.WithTimeout(context.Background(), operatorTimeout)
	defer cancel()
	// Prefer the service user's existing Claude login (~/.claude). Optional CLAUDE_CODE_OAUTH_TOKEN from claude.token.
	// Do not use --bare (that path needs an API key, not a subscription login).
	cmd := exec.CommandContext(ctx, operatorCmd(),
		"-p", full,
		"--output-format", "text",
		"--allowedTools", "Read,Glob,Grep",
		"--permission-mode", "dontAsk",
		"--permission-prompts", "none",
	)
	cmd.Dir = repo
	cmd.Env = claudeEnv()
	killGroup(cmd)
	out, runErr := cmd.Output()
	raw := tail(string(out), 20000)
	if token != "" {
		raw = strings.ReplaceAll(raw, token, "[redacted]")
	}
	answer = strings.TrimSpace(redact.Redact(raw))
	if runErr != nil && answer == "" {
		if ctx.Err() != nil {
			return "", apiErr{504, "operator timed out"}
		}
		return "", apiErr{502, "claude returned no answer: " + redact.Redact(runErr.Error())}
	}
	if answer == "" {
		return "", apiErr{502, "claude returned an empty answer"}
	}

	dir := gitSub(repo, "openloop-operator")
	os.MkdirAll(dir, 0700)
	stamp := time.Now().Format("20060102-150405")
	_ = os.WriteFile(filepath.Join(dir, stamp+".md"), []byte("# Operator "+stamp+"\n\nKind: "+kind+"\n\n"+answer+"\n"), 0600)

	if repoClean(repo) {
		ensureInterventions(repo)
		day := time.Now().Format("2006-01-02")
		why := "human asked from Overview"
		if kind != "" {
			why = "human asked (" + kind + ") from Overview"
		}
		appendRegular(repo+"/INTERVENTIONS.md", []byte(fmt.Sprintf("| %s | operator (claude, human) | diagnosis saved under .git/openloop-operator/%s.md; no code | %s |\n", day, stamp, why)))
		gitCommit(repo, "openloop: operator note "+stamp)
	}
	return answer, nil
}

func (c *controller) operator(name string, b apiBody) (map[string]any, error) {
	env, err := c.readEnv(name)
	if err != nil {
		return nil, err
	}
	repo := env["REPO"]
	if !repoReady(repo) {
		return nil, apiErr{409, "project has no repo yet"}
	}
	if !tryLockOperator(name) {
		return nil, apiErr{409, "operator already running for this project"}
	}
	defer unlockOperator(name)

	answer, err := runOperator(repo, name, b.Kind, b.Text)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"name":   name,
		"answer": answer,
		"today":  operatorCallsToday(repo),
		"max":    operatorMax(),
	}, nil
}
