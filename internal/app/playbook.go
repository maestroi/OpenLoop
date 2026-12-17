package app

import (
	_ "embed"
	"openloop/internal/logx"
	"os"
	"regexp"
	"strings"
)

//go:embed playbooks/generic.md
var genericPlaybook string

// seedPlaybook gives a new project the cross-project starter lessons, so the first increments don't relearn them.
// An existing LESSONS.md is never touched; the curator later keeps what applies and drops the rest.
func seedPlaybook(repo string, log *logx.Logger) {
	if os.Getenv("OPENLOOP_SEED") == "off" {
		return
	}
	if _, err := os.Stat(repo + "/LESSONS.md"); err == nil {
		return
	}
	if os.WriteFile(repo+"/LESSONS.md", []byte(genericPlaybook), 0644) != nil {
		return
	}
	gitCommit(repo, "openloop: seed playbook")
	log.Log("seeded LESSONS.md with the generic starter playbook (%d bytes)", len(genericPlaybook))
}

// childEnv is the environment for model sessions: no tokens, keys, passwords or the notify webhook. Sessions run unattended
// with --auto, so they get only what a build needs. OPENLOOP_PASS_ENV=NAME,NAME lets named variables through.
func childEnv(environ []string) []string {
	pass := map[string]bool{}
	for _, n := range strings.Split(os.Getenv("OPENLOOP_PASS_ENV"), ",") {
		pass[strings.TrimSpace(n)] = true
	}
	var out []string
	for _, kv := range environ {
		name, _, _ := strings.Cut(kv, "=")
		if !pass[name] && secretEnvRe.MatchString(name) {
			continue
		}
		out = append(out, kv)
	}
	return out
}

var secretEnvRe = regexp.MustCompile(`(?i)token|secret|passw|api_?keys?|(^|_)keys?(_|$)|key$|key_id|_pat$|^pat$|auth|cookie|credential|private|webhook|OPENLOOP_NOTIFY|^SSH_`)
