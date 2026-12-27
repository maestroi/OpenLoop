package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"openloop/internal/redact"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// project is one registered loop: ~/.config/openloop/projects/<name>.env holds REPO=<dir> plus per-project settings.
type project struct{ Name, Repo string }

// parseEnv reads systemd EnvironmentFile-style KEY=VALUE lines (surrounding quotes stripped, # comments ignored).
func parseEnv(data string) map[string]string {
	m := map[string]string{}
	for _, l := range strings.Split(data, "\n") {
		l = strings.TrimSpace(l)
		if k, v, ok := strings.Cut(l, "="); ok && l != "" && l[0] != '#' {
			m[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return m
}

func loadProjects(dir string) []project {
	ents, _ := os.ReadDir(dir)
	var ps []project
	for _, e := range ents {
		if name, ok := strings.CutSuffix(e.Name(), ".env"); ok && nameRe.MatchString(name) {
			data, _ := os.ReadFile(filepath.Join(dir, e.Name()))
			if repo := parseEnv(string(data))["REPO"]; repo != "" {
				ps = append(ps, project{name, repo})
			}
		}
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].Name < ps[j].Name })
	return ps
}

var (
	nameRe   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
	remoteRe = regexp.MustCompile(`^git@github\.com:[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$`)
	rungRe   = `[A-Za-z0-9._/@:+-]+(#[A-Za-z0-9._-]+)?`
	ladderRe = regexp.MustCompile(`^` + rungRe + `(,` + rungRe + `)*$`)
)

// apiErr is an error with an HTTP status.
type apiErr struct {
	Code int
	Msg  string
}

func (e apiErr) Error() string { return e.Msg }

// controller is the write side of the web UI. Everything it can do is fixed: create/connect/start/stop/set-ladder for
// projects under Root, with systemctl --user as the only process control. Nothing client-supplied is a path or a command.
type controller struct {
	Root, CfgDir, Audit string
	Slots               map[string]int                       // max concurrent loops per provider (default 1)
	Sys                 func(args ...string) (string, error) // systemctl --user ...
	mu                  sync.Mutex
	hits                []time.Time
}

func systemctlUser(args ...string) (string, error) {
	out, err := exec.Command("systemctl", append([]string{"--user"}, args...)...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func parseSlots(s string) map[string]int {
	m := map[string]int{}
	for _, kv := range strings.Split(s, ",") {
		if k, v, ok := strings.Cut(strings.TrimSpace(kv), "="); ok {
			var n int
			if fmt.Sscan(v, &n); n > 0 {
				m[k] = n
			}
		}
	}
	return m
}

func (c *controller) projDir() string         { return filepath.Join(c.CfgDir, "projects") }
func (c *controller) ideasPath() string       { return filepath.Join(c.CfgDir, "IDEAS.md") }
func (c *controller) envPath(n string) string { return filepath.Join(c.projDir(), n+".env") }
func (c *controller) keyPath(n string) string { return filepath.Join(c.CfgDir, "keys", n) }

func (c *controller) readEnv(name string) (map[string]string, error) {
	if !nameRe.MatchString(name) {
		return nil, apiErr{400, "invalid project name"}
	}
	data, err := os.ReadFile(c.envPath(name))
	if err != nil {
		return nil, apiErr{404, "no such project"}
	}
	return parseEnv(string(data)), nil
}

// setEnv rewrites or appends KEY=VALUE lines in the project's env file (mode 0600).
func (c *controller) setEnv(name string, kv map[string]string) error {
	data, _ := os.ReadFile(c.envPath(name))
	var out []string
	seen := map[string]bool{}
	for _, l := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		if k, _, ok := strings.Cut(l, "="); ok && kv[strings.TrimSpace(k)] != "" {
			k = strings.TrimSpace(k)
			out, seen[k] = append(out, k+"="+kv[k]), true
		} else if l != "" {
			out = append(out, l)
		}
	}
	keys := make([]string, 0, len(kv))
	for k := range kv {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !seen[k] && kv[k] != "" {
			out = append(out, k+"="+kv[k])
		}
	}
	os.MkdirAll(c.projDir(), 0755)
	return os.WriteFile(c.envPath(name), []byte(strings.Join(out, "\n")+"\n"), 0600)
}

func run(dir string, env []string, timeout time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	killGroup(cmd) // a killed git's ssh child must not hold the pipe past the timeout
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// ghTimeout bounds every gh call: one that hangs would stop the goal queue for every project (engineering review OL-14).
var ghTimeout = 2 * time.Minute

// ghOut runs gh in dir ("" = here) and returns its trimmed stdout; run gives stdout and stderr together.
func ghOut(dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), ghTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gh", args...)
	cmd.Dir = dir
	killGroup(cmd)
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// withProjectSSH gives the project's repo its deploy key while a goal start pushes and tags: without it QwenChip-8's
// merged SUPER-CHIP goal was never tagged (2026-12-15, "access rights"). Only remote git on that repo (netGit) uses it;
// it once set the whole web process's environment, which every child started meanwhile inherited, another project's
// loop or a pilot included (engineering review OL-15). The returned func removes it.
func withProjectSSH(env map[string]string) func() {
	repo := env["REPO"]
	repoSSH.Store(repo, boundedSSH(env["GIT_SSH_COMMAND"]))
	return func() { repoSSH.Delete(repo) }
}

// repoSSH maps a checkout to the GIT_SSH_COMMAND its remote git runs with in the web process (see withProjectSSH).
var repoSSH sync.Map

// netGit is git on repo that talks to its remote: with the project's key while withProjectSSH holds one, otherwise
// with this process's own environment (a loop worker gets its key from its unit).
func netGit(repo string, args ...string) *exec.Cmd {
	cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
	if v, ok := repoSSH.Load(repo); ok {
		cmd.Env = append(slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, "GIT_SSH_COMMAND=") }),
			"GIT_SSH_COMMAND="+v.(string))
	}
	return cmd
}

func gitEnvOf(env map[string]string) []string {
	e := []string{"GIT_TERMINAL_PROMPT=0"}
	if s := env["GIT_SSH_COMMAND"]; s != "" {
		e = append(e, "GIT_SSH_COMMAND="+s)
	}
	return e
}

func providerOf(ladder string) string {
	first, _, _ := strings.Cut(ladder, ",")
	if p, _, ok := strings.Cut(first, "/"); ok && p != "" {
		return p
	}
	return "default"
}

func (c *controller) isActive(name string) bool {
	out, _ := c.Sys("is-active", "openloop@"+name)
	return out == "active"
}

func repoReady(repo string) bool {
	_, err := os.Stat(repo + "/.git")
	return err == nil
}

// create registers a project and, for a project with a remote, generates its own deploy key. It does not start anything.
func (c *controller) create(name, brief, remote, ladder string) (map[string]any, error) {
	name = strings.NewReplacer(" ", "-", "_", "-").Replace(strings.ToLower(strings.TrimSpace(name))) // QwenBoy -> qwenboy
	switch {
	case !nameRe.MatchString(name):
		return nil, apiErr{400, "name must be lowercase letters, digits and dashes (max 40)"}
	case len(strings.TrimSpace(brief)) < 20 || len(brief) > 16000:
		return nil, apiErr{400, "brief must be 20 to 16000 characters (goal, stack, what done looks like)"}
	case remote != "" && !remoteRe.MatchString(remote):
		return nil, apiErr{400, "remote must look like git@github.com:owner/repo.git"}
	case ladder != "" && !ladderRe.MatchString(ladder):
		return nil, apiErr{400, "ladder must be provider/model[#variant][,...]"}
	}
	if err := checkLadder(ladder); err != nil {
		return nil, err
	}
	if _, err := os.Stat(c.envPath(name)); err == nil {
		return nil, apiErr{409, "project already exists"}
	}
	repo := filepath.Join(c.Root, name)
	if _, err := os.Stat(repo); err == nil {
		return nil, apiErr{409, "directory already exists under the project root"}
	}
	kv := map[string]string{"REPO": repo, "OPENLOOP_LADDER": ladder}
	res := map[string]any{"name": name}
	if remote != "" {
		os.MkdirAll(filepath.Dir(c.keyPath(name)), 0700)
		if out, err := run("", nil, 30*time.Second, "ssh-keygen", "-t", "ed25519", "-N", "", "-C", "openloop-"+name, "-f", c.keyPath(name)); err != nil {
			return nil, apiErr{500, "ssh-keygen failed: " + firstLines(out, 2)}
		}
		kv["PROJECT_REMOTE_URL"] = remote
		kv["GIT_SSH_COMMAND"] = fmt.Sprintf(`"ssh -i %s -o IdentitiesOnly=yes -o StrictHostKeyChecking=accept-new"`, c.keyPath(name))
		pub, _ := os.ReadFile(c.keyPath(name) + ".pub")
		res["pubkey"], res["state"] = strings.TrimSpace(string(pub)), "awaiting-key"
		res["message"] = "Add this public key as a deploy key WITH write access to " + remote + " then press Connect."
	}
	os.MkdirAll(c.Root, 0755)
	if err := c.setEnv(name, kv); err != nil {
		return nil, apiErr{500, err.Error()}
	}
	if err := os.WriteFile(filepath.Join(c.projDir(), name+".brief"), []byte(brief), 0600); err != nil {
		return nil, apiErr{500, err.Error()}
	}
	if remote == "" {
		if _, err := c.connect(name); err != nil {
			return nil, err
		}
		res["state"], res["message"] = "stopped", "Project created (no remote: local only). Press Start."
	}
	return res, nil
}

// connect checks the deploy key works, then clones the remote (or inits an empty one) and seeds GOAL.md from the brief.
func (c *controller) connect(name string) (map[string]any, error) {
	env, err := c.readEnv(name)
	if err != nil {
		return nil, err
	}
	repo := env["REPO"]
	if repo == "" || filepath.Dir(repo) != filepath.Clean(c.Root) {
		return nil, apiErr{400, "project is not under the project root"}
	}
	if repoReady(repo) {
		return map[string]any{"name": name, "state": "stopped", "message": "already connected"}, nil
	}
	remote, genv := env["PROJECT_REMOTE_URL"], gitEnvOf(env)
	if remote == "" {
		if err := os.MkdirAll(repo, 0755); err != nil {
			return nil, apiErr{500, err.Error()}
		}
		run(repo, nil, time.Minute, "git", "init", "-q", "-b", "main")
	} else {
		refs, err := run("", genv, 45*time.Second, "git", "ls-remote", remote)
		if err != nil { // one retry: a bench run (2026-12-15 14:55) died on a single silent failure that worked a minute later
			refs, err = run("", genv, 45*time.Second, "git", "ls-remote", remote)
		}
		if err != nil {
			return nil, apiErr{424, fmt.Sprintf("cannot reach the repo: is the deploy key added with write access, and does the repo exist? (%v) %s", err, firstLines(refs, 2))}
		}
		if strings.TrimSpace(refs) == "" { // brand-new empty repo
			os.MkdirAll(repo, 0755)
			run(repo, nil, time.Minute, "git", "init", "-q", "-b", "main")
			run(repo, nil, time.Minute, "git", "remote", "add", "origin", remote)
		} else if out, err := run("", genv, 5*time.Minute, "git", "clone", "-q", remote, repo); err != nil {
			return nil, apiErr{500, "clone failed: " + firstLines(out, 2)}
		}
	}
	if _, err := os.Stat(filepath.Join(repo, findGoal(repo))); err != nil {
		brief, _ := os.ReadFile(filepath.Join(c.projDir(), name+".brief"))
		goal := strings.TrimSpace(string(brief))
		if !strings.HasPrefix(goal, "# ") { // a pasted GOAL.md brings its own heading
			goal = "# Goal\n\n" + goal
		}
		os.WriteFile(filepath.Join(repo, "GOAL.md"), []byte(goal+"\n"), 0644)
	}
	run(repo, nil, time.Minute, "git", "add", "-A")
	run(repo, nil, time.Minute, "git", "-c", "user.name=openloop", "-c", "user.email=openloop@localhost", "commit", "-qm", "openloop: project brief")
	if heads, err := run(repo, genv, 45*time.Second, "git", "ls-remote", "--heads", "origin", "main"); remote != "" && err == nil && strings.TrimSpace(heads) == "" {
		// main goes up first, so it becomes the default branch and every goal's PR targets it (QwenBoy's first push was
		// an openloop/ branch, which GitHub made the default)
		if out, err := run(repo, genv, 2*time.Minute, "git", "push", "-q", "origin", "HEAD:refs/heads/main"); err != nil {
			return nil, apiErr{500, "could not push main: " + firstLines(out, 2)}
		}
	}
	return map[string]any{"name": name, "state": "stopped", "message": "Connected. Press Start."}, nil
}

func (c *controller) state(name string, env map[string]string) string {
	switch {
	case !repoReady(env["REPO"]):
		return "awaiting-key"
	case c.isActive(name):
		return "running"
	}
	if out, _ := c.Sys("is-failed", "openloop@"+name); out == "failed" {
		return "failed"
	}
	return "stopped"
}

// endpointFree reports an error when the project's model endpoint already serves as many running projects as it has
// slots (default 1): a project sharing an endpoint would slow both and skew any timing.
// Every endpoint the project uses counts, not only its builder's: a reviewer or [ux] model on another box takes its slot too.
func (c *controller) endpointFree(name string, env map[string]string) error {
	holders := map[string][]string{}
	for _, p := range loadProjects(c.projDir()) {
		if pe, err := c.readEnv(p.Name); err == nil && p.Name != name && c.isActive(p.Name) {
			for _, prov := range providersOf(pe) {
				holders[prov] = append(holders[prov], p.Name)
			}
		}
	}
	for _, prov := range providersOf(env) {
		if limit := max(1, c.Slots[prov]); len(holders[prov]) >= limit {
			return apiErr{409, fmt.Sprintf("endpoint %q is busy (limit %d): running %s", prov, limit, strings.Join(holders[prov], ", "))}
		}
	}
	return nil
}

// providersOf lists each endpoint a project's settings use, the builder's first.
func providersOf(env map[string]string) []string {
	out := []string{providerOf(env["OPENLOOP_LADDER"])}
	models := strings.Split(env["OPENLOOP_LADDER"], ",")
	if _, claude := claudeArchitect(env["OPENLOOP_MODEL_ARCHITECT"]); !claude {
		models = append(models, env["OPENLOOP_MODEL_ARCHITECT"])
	}
	for _, m := range append(models, env["OPENLOOP_MODEL_PLAN"], env["OPENLOOP_MODEL_REVIEW"], env["OPENLOOP_MODEL_UX"]) {
		if m = strings.TrimSpace(m); m != "" && !slices.Contains(out, providerOf(m)) {
			out = append(out, providerOf(m))
		}
	}
	return out
}

func (c *controller) start(name string) (map[string]any, error) {
	env, err := c.readEnv(name)
	if err != nil {
		return nil, err
	}
	switch st := c.state(name, env); st {
	case "awaiting-key":
		return nil, apiErr{409, "not connected yet: this project is waiting for its deploy key. Add the key on GitHub (repo Settings, Deploy keys, tick Allow write access), then press Connect on the Projects page, then Start"}
	case "running":
		return nil, apiErr{409, "already running"}
	}
	if err := c.endpointFree(name, env); err != nil {
		return nil, err
	}
	if err := c.recordFirstBranch(name, env); err != nil {
		return nil, err
	}
	if out, err := c.Sys("start", "openloop@"+name); err != nil {
		return nil, apiErr{500, "systemctl start failed: " + firstLines(out, 2)}
	}
	if p := env["OPENLOOP_GOAL_PENDING"]; p != "" && p != "-" {
		// any loop start ends a pending goal start (an operator may start it by hand after a failed one): a record
		// left behind would later let the queue "resume" over the work this loop does
		if !strings.ContainsAny(p, "/\\") && p != "." && p != ".." {
			os.RemoveAll(filepath.Join(c.projDir(), name+".goals", p))
		}
		c.clearGoalPending(name)
	}
	return map[string]any{"name": name, "state": "running", "message": "Started."}, nil
}

// recordFirstBranch: a project's first goal never had its branch recorded (the loop names it itself), so the queue,
// which fails closed without one, could never advance it (engineering review OL-07). At an operator's start the
// controller puts the repo on its openloop/ branch and records it; later goals record theirs in finishGoalStart.
func (c *controller) recordFirstBranch(name string, env map[string]string) error {
	repo := env["REPO"]
	if env["OPENLOOP_GOAL_BRANCH"] != "" || !repoReady(repo) {
		return nil
	}
	br := currentBranch(repo)
	if !strings.HasPrefix(br, "openloop/") {
		if br = ensureBranch(repo); br == "" {
			return apiErr{500, "cannot switch " + repo + " to an openloop/ branch"}
		}
	}
	return c.setEnv(name, map[string]string{"OPENLOOP_GOAL_BRANCH": br, "OPENLOOP_GOAL": goalSlug(firstGoalLine(filepath.Join(repo, findGoal(repo))))})
}

func (c *controller) stop(name string) (map[string]any, error) {
	if _, err := c.readEnv(name); err != nil {
		return nil, err
	}
	if out, err := c.Sys("stop", "openloop@"+name); err != nil {
		return nil, apiErr{500, "systemctl stop failed: " + firstLines(out, 2)}
	}
	return map[string]any{"name": name, "state": "stopped", "message": "Stopped. An unfinished attempt is discarded at the next start."}, nil
}

// archive unregisters a stopped project: its env file moves to projects/archived/, the repo and deploy key stay, so moving
// the file back restores it. A name in the archive cannot be reused by create (the repo directory still exists).
func (c *controller) archive(name string) (map[string]any, error) {
	if _, err := c.readEnv(name); err != nil {
		return nil, err
	}
	if c.isActive(name) {
		return nil, apiErr{409, "stop the loop first"}
	}
	dir := filepath.Join(c.projDir(), "archived")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, err
	}
	if err := os.Rename(c.envPath(name), filepath.Join(dir, name+".env")); err != nil {
		return nil, err
	}
	return map[string]any{"name": name, "state": "archived", "message": "Archived. The repo and its files are kept; move projects/archived/" + name + ".env back to restore it."}, nil
}

// restart bounces a running loop (an unfinished attempt is discarded); a stopped one is just started.
func (c *controller) restart(name string) (map[string]any, error) {
	env, err := c.readEnv(name)
	if err != nil {
		return nil, err
	}
	if c.state(name, env) != "running" {
		return c.start(name)
	}
	if out, err := c.Sys("restart", "openloop@"+name); err != nil {
		return nil, apiErr{500, "systemctl restart failed: " + firstLines(out, 2)}
	}
	return map[string]any{"name": name, "state": "running", "message": "Restarted. The unfinished attempt was discarded."}, nil
}

// nextGoal archives the current goal and starts the loop on a new brief. The project must be stopped and the repo clean.
func (c *controller) nextGoal(name, brief string) (map[string]any, error) {
	env, err := c.readEnv(name)
	if err != nil {
		return nil, err
	}
	if c.isActive(name) {
		return nil, apiErr{409, "stop the loop first"}
	}
	if len(strings.TrimSpace(brief)) < 20 || len(brief) > 16000 {
		return nil, apiErr{400, "brief must be 20 to 16000 characters (goal, stack, what done looks like)"}
	}
	repo := env["REPO"]
	if !repoReady(repo) {
		return nil, apiErr{409, "project has no repo yet"}
	}
	goal := strings.TrimSpace(brief)
	if !strings.HasPrefix(goal, "# ") {
		goal = "# Goal\n\n" + goal
	}
	tmp, err := os.MkdirTemp("", "openloop-next-goal-*")
	if err != nil {
		return nil, apiErr{500, err.Error()}
	}
	defer os.RemoveAll(tmp)
	if err := os.WriteFile(filepath.Join(tmp, "GOAL.md"), []byte(goal+"\n"), 0644); err != nil {
		return nil, apiErr{500, err.Error()}
	}
	return c.startGoalDir(name, tmp)
}

// startGoalDir archives the current goal and starts the loop on the goal in dir (GOAL.md, REFERENCES.md, LICENSES.md).
func (c *controller) startGoalDir(name, dir string) (map[string]any, error) {
	env, err := c.readEnv(name)
	if err != nil {
		return nil, err
	}
	if c.isActive(name) {
		return nil, apiErr{409, "stop the loop first"}
	}
	repo := env["REPO"]
	goalStart.Lock() // a shutdown waits for this: a restart mid-way left qwen8080 archived but never started (2026-12-14)
	defer goalStart.Unlock()
	defer withProjectSSH(env)()
	// held through the archive and the new branch, released before the loop starts (it takes the lock itself)
	lock, ok := lockCheckout(repo)
	if !ok {
		return nil, apiErr{409, "a loop process still owns this checkout (outside its unit?); stop it first"}
	}
	defer lock.Close() // idempotent with the release below
	// the unit is stopped and no process holds the checkout, so a run marker is a killed loop's (its defer never ran):
	// qwengb's from 2026-12-19 refused the next goal with "loop is running"
	os.Remove(runMarker(repo))
	if gitDirty(repo) { // before the record below: a resume resets to the recorded commit, so the tree must be ours
		return nil, apiErr{409, "repo has uncommitted changes; commit or stash first"}
	}
	// the intent goes outside the repo before the repo changes: the queue resumes a cut-off start only from this
	// record (engineering review OL-07), never from repo content alone, which a session could forge
	from := currentBranch(repo) + "@" + gitHead(repo)
	if err := c.setEnv(name, map[string]string{"OPENLOOP_GOAL_PENDING": filepath.Base(dir), "OPENLOOP_GOAL_FROM": from}); err != nil {
		return nil, apiErr{500, err.Error()}
	}
	br, err := startNextGoal(repo, dir)
	if err != nil {
		if gitHead(repo) == from[strings.LastIndex(from, "@")+1:] { // failed before the archive commit: undo, nothing pending
			if gitRun(repo, "reset", "-q", "--hard") == nil && gitRun(repo, "clean", "-qfd", "-e", "openloop.log") == nil {
				c.clearGoalPending(name)
			}
		}
		return nil, apiErr{409, err.Error()}
	}
	lock.Close()
	return c.finishGoalStart(name, dir, br)
}

// resumeGoal finishes a queued goal start that the controller recorded and that was cut off.
func (c *controller) resumeGoal(name string, env map[string]string, dir string) (map[string]any, error) {
	goalStart.Lock()
	if c.isActive(name) {
		goalStart.Unlock()
		return nil, apiErr{409, "the loop is running"}
	}
	lock, ok := lockCheckout(env["REPO"])
	if !ok {
		goalStart.Unlock()
		return nil, apiErr{409, "a loop process owns the checkout"}
	}
	restore := withProjectSSH(env)
	br, err := resumeGoalStart(env["REPO"], dir, env["OPENLOOP_GOAL_FROM"])
	restore()
	lock.Close()
	goalStart.Unlock()
	if err != nil {
		return nil, err
	}
	return c.finishGoalStart(name, dir, br)
}

func (c *controller) clearGoalPending(name string) {
	c.setEnv(name, map[string]string{"OPENLOOP_GOAL_PENDING": "-", "OPENLOOP_GOAL_FROM": "-"})
}

// goalStart is held while a next goal is being started; the web service takes it before it exits.
var goalStart sync.Mutex

// finishGoalStart records the new goal's branch in the project's .env and starts its loop: the part of a goal start
// after the repo is on the new branch.
func (c *controller) finishGoalStart(name, dir, br string) (map[string]any, error) {
	slug := goalSlug(firstGoalLine(filepath.Join(dir, "GOAL.md")))
	if err := c.setEnv(name, map[string]string{"OPENLOOP_GOAL": slug, "OPENLOOP_GOAL_BRANCH": br}); err != nil {
		return nil, apiErr{500, err.Error()}
	}
	// a start that fails keeps the pending record, so the queue finishes it at a later poll
	_, err := c.start(name) // a successful start clears the pending record
	if err != nil {
		return map[string]any{
			"name": name, "branch": br, "started": false,
			"message": "Goal archived on " + br + ", but start failed: " + err.Error(),
		}, nil
	}
	return map[string]any{"name": name, "branch": br, "started": true, "message": "Next goal started on " + br + "."}, nil
}

// inbox queues a hint / plan edit; the loop applies it between increments.
func (c *controller) inbox(name string, b apiBody) (map[string]any, error) {
	env, err := c.readEnv(name)
	if err != nil {
		return nil, err
	}
	if !repoReady(env["REPO"]) {
		return nil, apiErr{409, "project has no repo yet"}
	}
	if err := queueInbox(env["REPO"], inboxItem{b.Kind, b.ID, b.Text}); err != nil {
		return nil, err
	}
	if request[b.Kind] != "" && c.state(name, env) != "running" { // a finished or stopped project wakes up for new work
		if _, err := c.start(name); err != nil {
			return map[string]any{"name": name, "message": "Queued, but the loop could not start: " + err.Error()}, nil
		}
		return map[string]any{"name": name, "message": "Ticket filed and the loop started: the lead files it into the plan first."}, nil
	}
	return map[string]any{"name": name, "message": "Queued. The loop applies it before its next increment."}, nil
}

func (c *controller) setLadder(name, ladder string) (map[string]any, error) {
	if _, err := c.readEnv(name); err != nil {
		return nil, err
	}
	if !ladderRe.MatchString(ladder) {
		return nil, apiErr{400, "ladder must be provider/model[#variant][,...]"}
	}
	if err := checkLadder(ladder); err != nil {
		return nil, err
	}
	if err := c.setEnv(name, map[string]string{"OPENLOOP_LADDER": ladder}); err != nil {
		return nil, apiErr{500, err.Error()}
	}
	return map[string]any{"name": name, "message": "Ladder saved; it applies at the next start."}, nil
}

type projView struct {
	Name, State, Provider, Ladder, PubKey, Remote, KeysURL string
	Assets                                                 []string
}

func (c *controller) list() []projView {
	var v []projView
	for _, p := range loadProjects(c.projDir()) {
		env, _ := c.readEnv(p.Name)
		pv := projView{Name: p.Name, State: c.state(p.Name, env), Provider: providerOf(env["OPENLOOP_LADDER"]), Ladder: env["OPENLOOP_LADDER"], Remote: env["PROJECT_REMOTE_URL"]}
		pv.Assets = listAssets(p.Repo)
		if o, r, ok := strings.Cut(strings.TrimSuffix(strings.TrimPrefix(pv.Remote, "git@github.com:"), ".git"), "/"); ok && pv.Remote != "" {
			pv.KeysURL = "https://github.com/" + o + "/" + r + "/settings/keys/new"
		}
		if pv.State == "awaiting-key" {
			pub, _ := os.ReadFile(c.keyPath(p.Name) + ".pub")
			pv.PubKey = strings.TrimSpace(string(pub))
		}
		v = append(v, pv)
	}
	return v
}

// allow rate-limits writes (60 a minute, all clients together).
func (c *controller) allow() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	cut := time.Now().Add(-time.Minute)
	for len(c.hits) > 0 && c.hits[0].Before(cut) {
		c.hits = c.hits[1:]
	}
	if len(c.hits) >= 60 {
		return false
	}
	c.hits = append(c.hits, time.Now())
	return true
}

func (c *controller) audit(r *http.Request, action, name string, err error) {
	if c.Audit == "" {
		return
	}
	res, from := "ok", "loop"
	if err != nil {
		res = "error: " + err.Error()
	}
	if r != nil {
		from = r.RemoteAddr
	}
	if f, e := os.OpenFile(c.Audit, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600); e == nil {
		fmt.Fprintf(f, "%s %s %s %s %s\n", time.Now().Format(time.RFC3339), from, action, name, redact.Redact(res))
		f.Close()
	}
}

// sameOrigin: state-changing requests need the custom header (a cross-site page cannot add it without a CORS preflight,
// which we never answer) and, if the browser sent an Origin, that origin must be this host or a configured one.
func sameOrigin(r *http.Request) bool {
	if r.Header.Get("X-OpenLoop") != "1" {
		return false
	}
	o := r.Header.Get("Origin")
	if o == "" {
		return true
	}
	u, err := url.Parse(o)
	if err != nil {
		return false
	}
	for _, h := range []string{r.Host, r.Header.Get("X-Forwarded-Host")} {
		if h != "" && u.Host == h {
			return true
		}
	}
	for _, a := range strings.Split(os.Getenv("OPENLOOP_WEB_ORIGINS"), ",") {
		if a = strings.TrimSpace(a); a != "" && o == a {
			return true
		}
	}
	return false
}

type apiBody struct {
	Provider, Scope                             string
	History                                     [][2]string
	Name, Brief, Remote, Ladder, Kind, ID, Text string
	Mode                                        string   // how the goal is built: light | plan
	Evidence                                    bool     // append the standard evidence rule to the brief
	TDD                                         bool     // OPENLOOP_TDD=on: new tests must fail on the old source
	On                                          bool     // consult toggle
	Allow                                       []string // pilot: permission rules the owner allowed
}

// setMode is a person's choice how the current goal is built. A running light loop reads it before its next step.
func (c *controller) setMode(name, mode string) (map[string]any, error) {
	env, err := c.readEnv(name)
	if err != nil {
		return nil, err
	}
	repo := env["REPO"]
	switch {
	case mode != "light" && mode != "plan":
		return nil, apiErr{400, "mode is light or plan"}
	case fileExists(repo + "/PLAN.md"):
		return nil, apiErr{409, "This goal has a plan already, and its items may be under way."}
	case goalAccepted(repo):
		return nil, apiErr{409, "This goal is done."}
	}
	choice := goalMode(repo)
	if mode == "plan" {
		choice.Parts = nil
	}
	choice.Mode, choice.By, choice.Why = mode, "person", ""
	if err := setMode(repo, choice); err != nil {
		return nil, apiErr{500, err.Error()}
	}
	msg := "This goal goes on with a full plan, after the step that runs now."
	if mode == "light" {
		msg = "This goal is built in the light loop."
	}
	return map[string]any{"name": name, "message": msg}, nil
}

// setConsult switches the outside consultant on or off for one project. The loop reads the switch at each call: no restart.
func (c *controller) setConsult(name string, on bool) (map[string]any, error) {
	for _, p := range loadProjects(c.projDir()) {
		if p.Name != name {
			continue
		}
		os.MkdirAll(openloopDir(), 0700)
		if on {
			os.Remove(consultOffPath(p.Repo))
		} else if err := os.WriteFile(consultOffPath(p.Repo), nil, 0644); err != nil {
			return nil, apiErr{500, err.Error()}
		}
		return map[string]any{"name": name, "message": map[bool]string{true: "Consultant on.", false: "Consultant off."}[on]}, nil
	}
	return nil, apiErr{404, "no such project"}
}

// evidenceRule goes into GOAL.md so the agent builds the proof-of-work gate first and never claims what it did not run.
const evidenceRule = `

Evidence rule (most important): nothing counts as working because a test passes or a note says so. Before any feature work, create scripts/evidence.sh and run it from verify.sh. It must run the program on a known input, save its result into "$(git rev-parse --git-dir)/openloop-evidence/" (evidence.txt, plus an image such as frame.ppm when the program draws), and fail when the result is worse than the number in evidence.min (a ratchet: raise it, never lower it). Never mark an increment done without pasting real output of that script into NOTES.md. A colour count alone proves nothing (noise has many colours): wherever a reference exists, compare against it and ratchet the match (a reference image in roms/ gives a pixel-match percentage; a test ROM gives its own pass/fail text), and prove the program is alive (a frame after scripted input must differ from the frame before it). Never claim a feature works without those. Uploaded input files (ROMs, data sets) live in roms/ (git-ignored); never commit them.`

// register adds the write API. wrap enforces: admin role, POST, same-origin, rate limit, JSON in/out, audit line.
func (c *controller) register(mux *http.ServeMux, isAdmin func(*http.Request) bool) {
	// gate enforces admin role, same origin and the rate limit; it writes the refusal itself.
	gate := func(w http.ResponseWriter, r *http.Request) bool {
		code, msg := 0, ""
		switch {
		case !isAdmin(r):
			code, msg = http.StatusForbidden, "admin token required"
		case !sameOrigin(r):
			code, msg = http.StatusForbidden, "cross-origin request refused"
		case !c.allow():
			code, msg = http.StatusTooManyRequests, "slow down"
		}
		if code != 0 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(code)
			json.NewEncoder(w).Encode(map[string]string{"error": msg})
		}
		return code == 0
	}
	wrap := func(action string, fn func(name string, b apiBody) (map[string]any, error)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			reply := func(code int, v any) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(code)
				json.NewEncoder(w).Encode(v)
			}
			if !gate(w, r) {
				return
			}
			var b apiBody
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&b); err != nil && err.Error() != "EOF" {
				reply(http.StatusBadRequest, map[string]string{"error": "bad JSON"})
				return
			}
			name := r.PathValue("name")
			if name == "" {
				name = b.Name
			}
			res, err := fn(name, b)
			c.audit(r, action, name, err)
			if err != nil {
				code := http.StatusInternalServerError
				if ae, ok := err.(apiErr); ok {
					code = ae.Code
				}
				reply(code, map[string]string{"error": err.Error()})
				return
			}
			reply(http.StatusOK, res)
		}
	}
	mux.HandleFunc("POST /api/projects", wrap("create", func(n string, b apiBody) (map[string]any, error) {
		if b.Evidence {
			b.Brief = strings.TrimSpace(b.Brief) + evidenceRule
		}
		res, err := c.create(n, b.Brief, b.Remote, b.Ladder)
		if err == nil && b.TDD {
			if nm, _ := res["name"].(string); nm != "" {
				err = c.setEnv(nm, map[string]string{"OPENLOOP_TDD": "on"})
			}
		}
		return res, err
	}))
	mux.HandleFunc("POST /api/projects/{name}/connect", wrap("connect", func(n string, _ apiBody) (map[string]any, error) { return c.connect(n) }))
	mux.HandleFunc("POST /api/projects/{name}/start", wrap("start", func(n string, _ apiBody) (map[string]any, error) { return c.start(n) }))
	mux.HandleFunc("POST /api/projects/{name}/stop", wrap("stop", func(n string, _ apiBody) (map[string]any, error) { return c.stop(n) }))
	mux.HandleFunc("POST /api/projects/{name}/playable", wrap("playable", func(n string, _ apiBody) (map[string]any, error) {
		env, err := c.readEnv(n)
		if err != nil {
			return nil, err
		}
		events, err := readMetrics(env["REPO"])
		if err == nil {
			err = recordPlayable(env["REPO"], events)
		}
		if err != nil {
			return nil, apiErr{409, err.Error()}
		}
		return map[string]any{"name": n, "message": "Recorded: a person played it at " + gitHead(env["REPO"])[:7] + "."}, nil
	}))
	mux.HandleFunc("POST /api/projects/{name}/archive", wrap("archive", func(n string, _ apiBody) (map[string]any, error) { return c.archive(n) }))
	mux.HandleFunc("POST /api/projects/{name}/restart", wrap("restart", func(n string, _ apiBody) (map[string]any, error) { return c.restart(n) }))
	mux.HandleFunc("POST /api/projects/{name}/inbox", wrap("inbox", func(n string, b apiBody) (map[string]any, error) { return c.inbox(n, b) }))
	mux.HandleFunc("POST /api/projects/{name}/mode", wrap("mode", func(n string, b apiBody) (map[string]any, error) { return c.setMode(n, b.Mode) }))
	mux.HandleFunc("POST /api/projects/{name}/next-goal", wrap("next-goal", func(n string, b apiBody) (map[string]any, error) {
		return c.nextGoal(n, b.Brief)
	}))
	mux.HandleFunc("POST /api/projects/{name}/assets", func(w http.ResponseWriter, r *http.Request) {
		if !gate(w, r) {
			return
		}
		res, err := c.saveAsset(r.PathValue("name"), r.URL.Query().Get("file"), http.MaxBytesReader(w, r.Body, maxAsset+1))
		c.audit(r, "asset", r.PathValue("name"), err)
		code := http.StatusOK
		if err != nil {
			code = http.StatusInternalServerError
			if ae, ok := err.(apiErr); ok {
				code = ae.Code
			}
			res = map[string]any{"error": err.Error()}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(res)
	})
	mux.HandleFunc("POST /api/projects/{name}/consult", wrap("consult", func(n string, b apiBody) (map[string]any, error) { return c.setConsult(n, b.On) }))
	mux.HandleFunc("GET /api/workspace/usage", func(w http.ResponseWriter, r *http.Request) {
		if !isAdmin(r) {
			http.Error(w, "admin token required", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, accountUsage(r.Context()))
	})
	mux.HandleFunc("GET /api/workspace/settings", func(w http.ResponseWriter, r *http.Request) {
		if !isAdmin(r) {
			http.Error(w, "admin token required", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"operator": map[string]any{"codex": codexAvailable(), "token": operatorReady(), "today": operatorCallsToday(workspaceKey), "max": operatorMax()}})
	})
	mux.HandleFunc("POST /api/workspace/pilot", wrap("pilot", c.pilotSend))
	mux.HandleFunc("POST /api/workspace/pilot/stop", wrap("pilot-stop", c.pilotStop))
	mux.HandleFunc("POST /api/workspace/pilot/delete", wrap("pilot-delete", c.pilotDelete))
	mux.HandleFunc("GET /api/workspace/pilot", func(w http.ResponseWriter, r *http.Request) {
		if !isAdmin(r) {
			http.Error(w, "admin token required", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		q := r.URL.Query()
		if id := q.Get("session"); id != "" {
			if !pilotIDRe.MatchString(id) {
				http.Error(w, "bad session", http.StatusBadRequest)
				return
			}
			var since int64
			fmt.Sscan(q.Get("since"), &since)
			writeJSON(w, pilotState(id, since))
			return
		}
		scope := q.Get("scope")
		if scope == "" {
			scope = workspaceKey
		}
		writeJSON(w, c.pilotList(scope))
	})
	// ponytail: the idea backlog is one markdown file the person edits whole; last save wins.
	mux.HandleFunc("GET /api/workspace/ideas", func(w http.ResponseWriter, r *http.Request) {
		if !isAdmin(r) {
			http.Error(w, "admin token required", http.StatusForbidden)
			return
		}
		b, _ := os.ReadFile(c.ideasPath())
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, map[string]string{"text": string(b)})
	})
	mux.HandleFunc("POST /api/workspace/ideas", wrap("ideas", func(_ string, b apiBody) (map[string]any, error) {
		if err := os.WriteFile(c.ideasPath(), []byte(b.Text), 0644); err != nil {
			return nil, apiErr{500, err.Error()}
		}
		return map[string]any{"message": "Saved."}, nil
	}))
	mux.HandleFunc("POST /api/workspace/chat", wrap("workspace-chat", c.workspaceChat))
	mux.HandleFunc("POST /api/projects/{name}/chat", wrap("chat", c.chat))
	mux.HandleFunc("POST /api/projects/{name}/operator", wrap("operator", func(n string, b apiBody) (map[string]any, error) { return c.operator(n, b) }))
	mux.HandleFunc("POST /api/projects/{name}/ladder", wrap("ladder", func(n string, b apiBody) (map[string]any, error) { return c.setLadder(n, b.Ladder) }))
}
