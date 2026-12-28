package app

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"

	"openloop/internal/logx"
	"openloop/internal/redact"
)

// How a goal is built. With OPENLOOP_LIGHT=auto the architect reads the goal and the code once and picks: the light loop,
// the light loop in two to four parts, or a full plan. The size of the work decides which loop is fast: a page took the
// light loop an hour and a half, the fire goal took the normal one 21 hours (2026-12-27). A person's choice on the web page wins.

type modeChoice struct {
	Goal  string   `json:"goal"`
	Mode  string   `json:"mode"` // light | plan
	Why   string   `json:"why,omitempty"`
	By    string   `json:"by"`              // architect | person
	Parts []string `json:"parts,omitempty"` // a light goal too big for one session, in build order
}

const maxParts = 4

func modePath(repo string) string { return gitSub(repo, "openloop-mode.json") }

// goalMode is the choice made for the current goal; another goal's is none.
func goalMode(repo string) (c modeChoice) {
	b, ok := readRegular(modePath(repo))
	if !ok || json.Unmarshal(b, &c) != nil || c.Goal != lightGoal(repo) || c.Mode != "light" && c.Mode != "plan" {
		return modeChoice{}
	}
	return c
}

func setMode(repo string, c modeChoice) error {
	c.Goal = lightGoal(repo)
	b, _ := json.Marshal(c)
	tmp := modePath(repo) + ".tmp"
	os.Remove(tmp) // never write through a link a session left there
	if err := os.WriteFile(tmp, b, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, modePath(repo))
}

const modePrompt = `Decide how this goal gets built. Read GOAL.md, then enough of the code it touches to judge the size of the work; ARCHITECTURE.md and LESSONS.md, where present, help. Change nothing. A small local model does the building; it codes well and is weak at design. The ways:

- light: one session of at most 90 minutes builds everything. Then come rounds: checks, a fresh session that uses the product, and one session that fixes what was found. For a goal one good programmer would do in one sitting: a page, a feature along patterns the code already has. Measured: a new page with its data, a save format and tests, about 1000 changed lines, took 25 minutes to build.
- split: the same, in 2 to 4 parts, each its own build; after each part only the checks run, and the rounds come once, after the last part. For a goal too big for one session that cuts into parts which each leave a working product a person can try. Later parts may build on earlier ones.
- plan: a full plan of many small items, each reviewed. Ten times slower. Only for work where one wrong choice spoils much of what follows, or that needs hours of tuning against measurements, and that does not cut into parts.

When in doubt between two, take the faster one: a run that gets stuck comes back to you.

Reply with only these lines:
MODE: light, split or plan
WHY: one plain sentence for the person who wrote the goal
PART: <only for split, one line for each part, in build order: what this part delivers and which outcomes of GOAL.md hold after it>`

var modeLineRe = regexp.MustCompile(`(?m)^[\s*-]*(MODE|WHY|PART)(?:\s*\d+)?\**\s*:\**\s*(.+?)\s*$`)

// parseMode reads the architect's answer. False: it gave none that can be used.
func parseMode(reply string) (c modeChoice, ok bool) {
	mode := ""
	for _, m := range modeLineRe.FindAllStringSubmatch(reply, -1) {
		switch v := redact.RedactBare(m[2]); m[1] {
		case "MODE":
			mode = strings.ToLower(strings.Trim(v, "`*. "))
		case "WHY":
			c.Why = head300(v)
		case "PART":
			c.Parts = append(c.Parts, strings.ToValidUTF8(head(v, 1000), ""))
		}
	}
	c.By = "architect"
	switch {
	case mode == "plan" || mode == "light":
		c.Mode, c.Parts = mode, nil
	case mode == "split" && len(c.Parts) >= 2 && len(c.Parts) <= maxParts:
		c.Mode = "light"
	default:
		return modeChoice{}, false
	}
	return c, true
}

// chooseMode asks the architect, once per goal. Without an answer the goal is planned as before.
func chooseMode(repo string, log *logx.Logger) {
	if os.Getenv("OPENLOOP_LIGHT") != "auto" || architectModel() == "" || goalMode(repo).Mode != "" ||
		fileExists(repo+"/PLAN.md") || !fileExists(repo+"/"+goalFile) || goalAccepted(repo) {
		return
	}
	h := gitHead(repo)
	reply, err := askArchitect(repo, modePrompt, nil, log)
	gitReset(repo, h) // read-only by contract; enforced here
	c, ok := parseMode(reply)
	if err == nil && !ok {
		err = fmt.Errorf("no usable answer: %s", head300(reply))
	}
	if err == nil {
		err = setMode(repo, c)
	}
	if err != nil {
		log.Log("WARN how to build this goal: %v; it gets a full plan", err)
		return
	}
	how := map[string]string{"light": "light loop", "plan": "full plan"}[c.Mode]
	if len(c.Parts) > 0 {
		how += fmt.Sprintf(" in %d parts", len(c.Parts))
	}
	log.Log("how to build this goal: %s. %s", how, c.Why)
}

// partNote tells a session which part of the goal is due. build: it is the one that builds it.
func partNote(parts []string, at int, build bool) string {
	if len(parts) < 2 || at >= len(parts) {
		return ""
	}
	s := "\n\nThis goal is built in parts, one after the other:\n"
	for i, p := range parts {
		s += fmt.Sprintf("%d. %s%s\n", i+1, p, map[bool]string{true: " (not built yet)", false: ""}[i > at])
	}
	if build {
		return s + fmt.Sprintf("Build part %d now, and only that: in this session it takes the place of \"all of it\". Leave a working product that a person can try, and add checks for the outcomes that hold after this part.", at+1)
	}
	if at+1 < len(parts) {
		s += fmt.Sprintf("Only parts 1 to %d count now. That something of a later part is missing is not a fault.", at+1)
	}
	return s
}

const stuckPrompt = `The light loop builds the goal in GOAL.md with a small local model: one build session, then rounds of checks and of using the product, each followed by one session that fixes what was found. It got stuck: %s.

What is still wrong:
%s
How the rounds went:
- %s

Read GOAL.md and the code these faults are about. Change nothing. Then decide:
- MORE: what is left is small or a matter of trying again; it gets up to 4 new rounds. This can be chosen once per goal.
- PLAN: the approach is wrong or the work was too big; you will write a full plan for what is left, and the small model builds that item by item.
- STOP: only a person can settle it, such as a goal that contradicts itself.

Reply with one line, nothing before it: the word, a colon, and one plain sentence why.`

// lightStuck asks the architect how a run that got stuck goes on: "more", "plan", or "" to stop.
func lightStuck(repo string, st *lightState, why string, log *logx.Logger) string {
	if os.Getenv("OPENLOOP_LIGHT") != "auto" || architectModel() == "" || st.Asked {
		return ""
	}
	st.Asked = true
	st.save(repo)
	st.Before, st.Branch, st.Judging = gitHead(repo), currentBranch(repo), true
	st.save(repo)
	reply, err := askArchitect(repo, fmt.Sprintf(stuckPrompt, redact.Redact(why), redact.Redact(st.list(st.Open)), strings.Join(st.Rounds, "\n- ")), nil, log)
	st.settle(repo, log) // read-only by contract; enforced here
	if err != nil {
		log.Log("WARN light loop got stuck and the architect could not say how to go on: %v", err)
		return ""
	}
	word, because, _ := strings.Cut(strings.Trim(firstLine(reply), "`* -"), ":")
	because = head300(redact.RedactBare(strings.Trim(because, "`* ")))
	log.Log("light loop got stuck (%s); the architect: %s", why, head300(redact.RedactBare(firstLine(reply))))
	switch strings.ToUpper(strings.Trim(word, "* ")) {
	case "MORE":
		return "more"
	case "PLAN":
		if setMode(repo, modeChoice{Mode: "plan", Why: because, By: "architect"}) == nil {
			return "plan"
		}
	}
	return ""
}

// lightLeft tells the architect what the light loop left behind, when a goal goes on with a plan.
func lightLeft(repo string) string {
	st := loadLight(repo)
	if st.Base == "" || gitHead(repo) == st.Base {
		return ""
	}
	s := fmt.Sprintf("\n\nPart of this goal is built already, by quick sessions without a plan, in these files:\n%s\nPlan only what is left, and what has to be redone.", head(gitOut(repo, "diff", "--stat=120", st.Base, "HEAD"), 4000))
	if open := st.Open; len(open) > 0 {
		s += " What was still wrong at the end:\n" + redact.Redact(st.list(open))
	}
	return s
}
