package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"openloop/internal/dur"
	"openloop/internal/logx"
	"openloop/internal/redact"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// The architect writes the plan of a goal, once: OPENLOOP_MODEL_ARCHITECT=claude (or claude/<model>) is Claude Code with
// the person's subscription, any other value an opencode model. Planning is under 1% of a goal's tokens and steers the
// rest. Unset, or when the architect cannot run, the bootstrap sessions plan as before: the loop never waits for it.

const defaultArchitectMax = 4 // calls a day per project; a goal takes two

var architectTimeout = 30 * time.Minute // a var so tests can shorten it

func architectModel() string { return strings.TrimSpace(os.Getenv("OPENLOOP_MODEL_ARCHITECT")) }

// claudeArchitect: is it Claude Code, and the model asked for ("" = the login's default)?
func claudeArchitect(m string) (string, bool) {
	name, model, _ := strings.Cut(m, "/")
	return model, name == "claude"
}

func architectMax() int {
	if n, err := strconv.Atoi(os.Getenv("OPENLOOP_ARCHITECT_MAX")); err == nil && n >= 0 {
		return n
	}
	if v := os.Getenv("OPENLOOP_LIGHT"); v == "on" || v == "auto" { // two short calls per round: the pictures and the list of faults
		return 6 * defaultArchitectMax
	}
	return defaultArchitectMax
}

// architectCallsPath is outside the repo, so nothing a session can write resets the budget.
func architectCallsPath(repo string) string {
	if openloopDir() == "" {
		return ""
	}
	return filepath.Join(openloopDir(), "architect-"+filepath.Base(repo))
}

// architectMark is there from the architect's plan until its one look at what the lead made of that plan.
func architectMark(repo string) string { return gitSub(repo, "openloop-architect") }

const architectPrompt = `You are the ARCHITECT of this project, a strong model that is called once per goal. You write the plan; a small local model then builds it alone, over many hours. It follows exact instructions well and is weak at design: each item is built in a fresh session that reads the item and the project files, not your reasoning. Nobody can ask you anything later.

Read GOAL.md first, then (where present) HINTS.md, TICKETS.md, TOOLS.md, ARCHITECTURE.md, LESSONS.md, wiki/INDEX.md, CHECKS.md, REFERENCES.md, and then the code this goal touches, until you can name the files, functions and existing patterns each item needs. You cannot run commands. Never copy a key, token or password into a file.

Write exactly these files and no others: %s. Never change GOAL.md: where it is rough or leaves something open, decide it yourself, the simplest way that serves the goal, and write the decision down as a ruling in DIRECTION.md.

ACCEPTANCE.md, at most 40 lines: how anyone can tell that the goal is really met. One line per milestone, in the order it can be built, starting with its label: ` + "`M1: Two to five plain words — what a person sees, and the check`" + `. Numbering starts at M1 for this goal. Put (MVP) after the name of the first milestone at which a person can really use the result. Everything in GOAL.md that a person could observe belongs to a milestone. Tag a fact you did not verify in the repo [from memory] or [unsure].

ARCHITECTURE.md (only if it is in the list above), at most 30 lines: the modules and the one job of each, the interfaces between them, which may depend on which, where tests and checks live.

PLAN.md: first a short part "Where things go" (new files, the existing code to copy the pattern of, names, first values of numbers), then the items, top to bottom in build order, one ` + "`- [ ] M<n> ...`" + ` per milestone of ACCEPTANCE.md with the same number. Write each item on ONE line. It says where the work goes (file, function), what to build with every design choice made, the edges (off or switched halfway, saved and loaded halfway, nothing left, bad input, whichever apply) and a test that covers those edges. The builder writes the test or check script as part of the item, so the check may name one that does not exist yet. A product that does not run end to end yet starts with a walking skeleton, then the MVP, then depth. After the first milestone that a person can use, and again near the end, comes a ` + "`- [ ] [ux] ...`" + ` item: a tester uses the real product like a person, blind to the author's notes (no check, the play is the check). If the project has no CI or release workflow and the goal needs one, add one ` + "`- [ ] [devops] ...`" + ` item early. A version bump that touches source or tests is a [code] item, not [devops]. The item before the last is ` + "`- [ ] [devops] Release prep: README, CHANGELOG and the other docs match the code`" + ` with a check, unless GOAL.md asks for no release; the last is ` + "`- [ ] M<n> [ux] Release play: a fresh tester installs and uses the product the way the README says`" + `. %s

DIRECTION.md, at most 20 lines: ` + "`**Focus:**`, `**Parked:**`, `**Watch:**`" + ` (one line each: what comes first, what must wait, the mistakes to expect), then ` + "`**Rulings:**`" + ` with at most 10 bullets: the design choices that stand, and that the plan's items are to be built and not reopened, split or reordered without a failing check.

Before you stop, read PLAN.md once more as the builder: is any item missing a file name, a decision or an edge? Does every item but the [ux] ones end in one ` + "`(check: command)`" + `? Fix that, then stop.`

// architectPlan has the architect write what is missing of the goal's plan. False: nothing usable, the tree is as it was.
func architectPlan(repo string, log *logx.Logger) bool {
	var files []string
	for _, f := range []string{"ACCEPTANCE.md", "ARCHITECTURE.md", "PLAN.md", "DIRECTION.md"} {
		if _, err := os.Lstat(filepath.Join(repo, f)); err != nil {
			files = append(files, f)
		}
	}
	h := gitHead(repo)
	log.Log("the architect (%s) writes %s", architectModel(), strings.Join(files, ", "))
	_, err := askArchitect(repo, fmt.Sprintf(architectPrompt, strings.Join(files, ", "), milestoneRule)+lightLeft(repo), files, log)
	if err == nil {
		if d := keepOnlyAllowed(repo, h, func(f string) bool { return contains(files, f) }, "openloop: architect"); len(d) > 0 {
			log.Log("architect: dropped its edits to %s", strings.Join(d, ", "))
		}
		if b, ok := readRegular(repo + "/PLAN.md"); !ok || !strings.Contains(string(b), "(check:") {
			err = errors.New("it left no PLAN.md with checks")
		} else if l, _, _ := nextIncrement(repo + "/PLAN.md"); l == "" {
			err = errors.New("its PLAN.md has no open items")
		}
	}
	if err != nil {
		gitReset(repo, h)
		log.Log("WARN architect: %v; the local model plans this goal", err)
		return false
	}
	gitCommit(repo, "openloop: architect plan")
	os.Remove(architectMark(repo)) // never write through a link a session planted there
	appendRegular(architectMark(repo), nil)
	return true
}

const architectJudgePrompt = `You are the ARCHITECT of this project. You wrote the plan of the current goal; a small local model builds it. The project lead, a small local model too, has now changed the plan for the first time. Its changes are the diff at the end (some of it is only bookkeeping by the loop: ticked or archived items). Read GOAL.md, PLAN.md, ACCEPTANCE.md and DIRECTION.md, and NOTES.md or code where you need it to judge. Do not change any file.

Put the changes back only if they do real harm: an item that is wrong or already covered, a good item removed or made vague, a check that proves less, an order that cannot be built. Differences of taste stay. Work for a user's ticket or for a check that really fails stays.

Reply with one line, nothing before it: ` + "`KEEP: <why>` or `PUT BACK: <what is wrong with it, so the lead does not do it again>`" + `.

`

// architectJudge has the architect look, once per plan, at the first change the lead made since base. In the town goal the
// lead put a wrong item on top within six minutes and the builder spent two sessions on it (2026-12-25).
func architectJudge(repo, base string, log *logx.Logger) {
	if architectModel() == "" || !fileExists(architectMark(repo)) || waitBlocker != "" {
		return
	}
	if leadPlanEmpty { // the plan is used up: what the lead adds now is a new one
		os.Remove(architectMark(repo))
		return
	}
	diff := gitOut(repo, "diff", base, "HEAD", "--", "PLAN.md", "ACCEPTANCE.md", "DIRECTION.md")
	if strings.TrimSpace(gitOut(repo, "diff", "--name-only", base, "HEAD", "--", "PLAN.md", "ACCEPTANCE.md")) == "" {
		return // it left the plan alone; its first change is still to come
	}
	os.Remove(architectMark(repo))
	now := gitHead(repo)
	reply, err := askArchitect(repo, architectJudgePrompt+strings.ToValidUTF8(head(diff, 30_000), ""), nil, log)
	gitReset(repo, now) // read-only by contract; enforced here
	if err != nil {
		log.Log("WARN architect: %v; the lead's changes stay", err)
		return
	}
	verdict := strings.TrimSpace(headLines(strings.Trim(strings.TrimSpace(reply), "`*"), 1))
	why, back := strings.CutPrefix(verdict, "PUT BACK")
	log.Log("architect on the lead's changes: %s", head300(verdict))
	if !back {
		return
	}
	gitReset(repo, base)
	leadIdle = false
	if !appendRegular(repo+"/DIRECTION.md", []byte("\n- [architect] The lead's first change to the plan was put back"+head300(why)+"\n")) {
		log.Log("architect: could not add its reason to DIRECTION.md")
	}
	gitCommit(repo, "openloop: architect put the plan back")
}

func head300(s string) string { return strings.ToValidUTF8(head(s, 300), "") }

// askArchitect runs one architect session that may write only files, and returns its reply.
func askArchitect(repo, prompt string, files []string, log *logx.Logger) (string, error) {
	m := architectModel()
	model, claude := claudeArchitect(m)
	if !claude {
		if err := checkLadder(m); err != nil {
			return "", err
		}
		if u := modelURL(m); u != "" && !modelUp(m) {
			return "", fmt.Errorf("%s is unreachable", m)
		}
		if !runSession(repo, "architect", m, prompt, log) {
			return "", fmt.Errorf("its session failed: %s", lastSessionErr)
		}
		return lastSessionText, nil
	}
	if !operatorReady() {
		return "", errors.New("Claude Code is not signed in for this user (`claude auth login`)")
	}
	p := architectCallsPath(repo)
	if n := callsToday(p); n >= architectMax() {
		return "", fmt.Errorf("daily budget used (%d, OPENLOOP_ARCHITECT_MAX)", architectMax())
	}
	os.MkdirAll(filepath.Dir(p), 0700)
	if !appendRegular(p, []byte(time.Now().Format("2006-01-02")+"\n")) { // counted even if the call fails
		return "", fmt.Errorf("cannot record the call in %s", p)
	}
	return runClaude(repo, model, strings.ReplaceAll(prompt, "GOAL.md", goalFile), files, log)
}

// claudeResult is what `claude -p --output-format json` prints.
type claudeResult struct {
	Result    string  `json:"result"`
	IsError   bool    `json:"is_error"`
	SessionID string  `json:"session_id"`
	Turns     int     `json:"num_turns"`
	Cost      float64 `json:"total_cost_usd"`
	Usage     struct {
		Input      int `json:"input_tokens"`
		CacheRead  int `json:"cache_read_input_tokens"`
		CacheWrite int `json:"cache_creation_input_tokens"`
		Output     int `json:"output_tokens"`
	} `json:"usage"`
	Models map[string]struct {
		Output int `json:"outputTokens"`
	} `json:"modelUsage"`
}

// runClaude runs Claude Code without a shell: it reads this checkout and edits only files.
func runClaude(repo, model, prompt string, files []string, log *logx.Logger) (string, error) {
	defer keepBranch(repo)
	defer liveWork(repo, "architect", "the plan of this goal")()
	ctx, cancel := context.WithTimeout(context.Background(), architectTimeout)
	defer cancel()
	// no hooks, plugins, MCP servers or settings of this user or of the repo: a session could have written a
	// .claude/settings.json that allows more than the --allowedTools below
	args := []string{"-p", "--output-format", "json", "--safe-mode", "--setting-sources", "", "--strict-mcp-config", "--no-session-persistence",
		"--permission-mode", "dontAsk", "--permission-prompts", "none"}
	if model != "" {
		args = append(args, "--model", model)
	}
	tools, allow := "Read,Glob,Grep", []string{"--allowedTools", "Read(./**)"}
	if len(files) > 0 {
		tools += ",Write,Edit"
	}
	for _, f := range files {
		allow = append(allow, "Edit(./"+f+")") // an Edit rule covers Write too
	}
	cmd := exec.CommandContext(ctx, operatorCmd(), append(append(args, "--tools", tools), allow...)...)
	cmd.Dir, cmd.Env, cmd.Stdin = repo, claudeEnv(), strings.NewReader(prompt)
	killGroup(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	start := time.Now()
	out, err := cmd.Output()
	took := time.Since(start)
	var r claudeResult
	bad := json.Unmarshal(out, &r)
	used := "claude"
	for name, u := range r.Models { // a small helper model may have run beside it
		if used == "claude" || u.Output > r.Models[used].Output {
			used = name
		}
	}
	end := "finished"
	switch {
	case ctx.Err() != nil:
		end, err = "timeout", fmt.Errorf("Claude was stopped after %s", architectTimeout)
	case bad != nil || r.IsError || err != nil:
		end = "process_error"
		said := r.Result
		if said == "" {
			said = stderr.String()
		}
		if said == "" {
			said = string(out)
		}
		err = fmt.Errorf("Claude gave no answer (%v): %s", err, cleanClaude(firstLines(tail(said, 500), 3)))
	}
	u := r.Usage
	log.Log("architect [%s] %s | %d turns | in %s (%s cached) | out %s | $%.2f at API prices", used, dur.Format(took), r.Turns,
		k(u.Input+u.CacheRead+u.CacheWrite), k(u.CacheRead), k(u.Output), r.Cost)
	logMetric(repo, metricEvent{Kind: "session", Session: &sessionMetric{ID: r.SessionID, Role: "architect", Model: used, End: end,
		ElapsedMS: took.Milliseconds(), Steps: r.Turns,
		Tokens: tokens{Input: u.Input, CacheRead: u.CacheRead, CacheWrite: u.CacheWrite, Output: u.Output}}}, log)
	return cleanClaude(r.Result), err
}

func cleanClaude(s string) string {
	if t := operatorToken(); t != "" {
		s = strings.ReplaceAll(s, t, "[redacted]")
	}
	return redact.Redact(s)
}
