package app

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAgentArgs(t *testing.T) {
	t.Setenv("OPENLOOP_AGENT", "")
	args, env := agentArgs(true)
	if strings.Join(args, " ") != "--agent openloop" || len(env) != 1 {
		t.Fatalf("args %v env %v", args, env)
	}
	var cfg struct {
		Agent map[string]struct {
			Prompt     string
			Tools      map[string]bool
			Permission map[string]any
		}
	}
	if err := json.Unmarshal([]byte(strings.TrimPrefix(env[0], "OPENCODE_CONFIG_CONTENT=")), &cfg); err != nil {
		t.Fatal(err)
	}
	a := cfg.Agent["openloop"]
	bash, _ := a.Permission["bash"].(map[string]any)
	if a.Prompt == "" || a.Tools["question"] || a.Permission["subagent"] != "deny" || bash["gh pr merge*"] != "deny" || bash["*"] != "allow" {
		t.Fatalf("agent %+v", a)
	}
	if got := strings.Join(childEnv(env), ""); got != env[0] {
		t.Fatalf("childEnv drops the agent config: %q", got) // must survive the secret scrub
	}
	_, env = agentArgs(false) // the light loop: opencode's own system prompt, the same things denied
	if strings.Contains(env[0], `"prompt"`) || !strings.Contains(env[0], `"gh pr merge*":"deny"`) || !strings.Contains(env[0], `"git push*":"deny"`) || !strings.Contains(env[0], `"question":"deny"`) {
		t.Fatalf("without its own prompt: %s", env[0])
	}
	t.Setenv("OPENLOOP_AGENT", "off")
	if args, env := agentArgs(true); args != nil || env != nil {
		t.Fatal("OPENLOOP_AGENT=off must select opencode's default agent")
	}
}
