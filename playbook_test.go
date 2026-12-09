package main

import (
	"strings"
	"testing"
)

func TestChildEnvDropsSecrets(t *testing.T) {
	t.Setenv("OPENLOOP_PASS_ENV", "MY_API_KEY")
	got := strings.Join(childEnv([]string{"PATH=/bin", "HOME=/h", "GH_TOKEN=x", "OPENLOOP_NOTIFY_URL=http://u", "AWS_SECRET_ACCESS_KEY=y", "MY_API_KEY=ok", "DB_PASSWORD=z", "GH_PAT=p", "SSH_AUTH_SOCK=/s", "AWS_ACCESS_KEY_ID=a", "AUTHORIZATION=b", "OPENAI_API_KEYS=k", "STRIPE_API_KEY_LIVE=l", "SIGNING_KEY_PATH=/k", "CARGO_HOME=/c", "XDG_CONFIG_HOME=/x"}), " ")
	if got != "PATH=/bin HOME=/h MY_API_KEY=ok CARGO_HOME=/c XDG_CONFIG_HOME=/x" {
		t.Fatalf("got %q", got)
	}
}

func TestSeedPlaybook(t *testing.T) {
	if len(genericPlaybook) < 500 || len(genericPlaybook) > maxLessonBytes {
		t.Fatalf("generic playbook size %d", len(genericPlaybook))
	}
}
