package app

import (
	"encoding/json"
	"os"
)

// The sessions run as opencode agent "openloop": a short system prompt instead of opencode's generic one (written for a
// human at the keyboard), and no tools an unattended loop must not use. Measured on opencode 2.4.6: ~6.5k tokens of
// system prompt + tool schemas down to ~2.2k. OPENLOOP_AGENT=off runs opencode's default agent (A/B baseline).
// Plugins in the opencode config still inject their prompts; keep the loop's config free of them.
const agentPrompt = `You run unattended inside OpenLoop, an autonomous build loop. No human reads your replies or can answer a question.
The task message and the repository's files (GOAL.md, PLAN.md, LESSONS.md, NOTES.md and the others it names) are your instructions; where they differ from your habits, they win.
Work with the tools: read before you edit, run the real commands, and report their real output. Claim nothing you did not run.
Stay inside the working directory.
Stop only processes you started, by the PID you got for them ($!); never kill by name or pattern (pkill, killall, ps | grep | xargs kill): OpenLoop itself runs as your user, and a pattern kill ends the loop that runs you.
Never merge a pull request, mark one ready, push a tag or publish a release, and never plan an item that does: a person merges, and OpenLoop tags the merge.`

// agentOff: tools for a human or for opencode itself. Code Mode's tools surface as plain tools once execute is off, hence the patterns.
var agentOff = []string{"question", "subagent", "skill", "execute", "automation_*", "classify", "generate_*", "opencode_*"}

// agentRelease: commands that release on a person's behalf. qwen8080's lead planned "cut the release" and its session ran
// `gh pr ready` + `gh pr merge` and pushed v0.3.0 through the API (2026-12-14). The prompt says no; this enforces it.
// ponytail: patterns, so a determined workaround (curl to the API, env-prefixed commands) still gets through; the real
// boundary is a GitHub token without merge or tag rights, which is the operator's to issue.
// Sessions never push at all: the loop pushes its branch itself after a green (no glob classes: opencode may not support them).
var agentRelease = []string{"pkill*", "killall*", "git push*", "gh pr merge*", "gh pr ready*", "gh * pr merge*", "gh * pr ready*", "gh release create*", "gh release edit*", "gh release delete*", "gh api *refs*", "gh api *merge*", "gh api *releases*", "gh api graphql*"}

// agentArgs returns the extra opencode arguments and environment that select the openloop agent ("off" = none). ownPrompt
// false leaves opencode's own system prompt in place, with the same tools and commands denied.
func agentArgs(ownPrompt bool) (args, env []string) {
	if os.Getenv("OPENLOOP_AGENT") == "off" {
		return nil, nil
	}
	tools, perm := map[string]bool{}, map[string]any{}
	for _, t := range agentOff {
		tools[t], perm[t] = false, "deny"
	}
	bash := map[string]string{"*": "allow"} // opencode: the last matching pattern wins; keys marshal sorted, "*" first
	for _, p := range agentRelease {
		bash[p] = "deny"
	}
	perm["bash"] = bash
	agent := map[string]any{"mode": "primary", "tools": tools, "permission": perm}
	if ownPrompt {
		agent["prompt"] = agentPrompt
	}
	cfg, _ := json.Marshal(map[string]any{"agent": map[string]any{"openloop": agent}})
	return []string{"--agent", "openloop"}, []string{"OPENCODE_CONFIG_CONTENT=" + string(cfg)}
}
