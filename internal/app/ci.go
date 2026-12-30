package app

// GitHub Actions status for the loop's pushed branch. qwen8080 2026-12-12: CI failed on every push for ten hours (a pty
// test that passes on the VM fails on the runner) and the loop never knew: it only pushes. This reads the public REST API
// without a token (60 requests an hour per IP), and through a logged-in gh what that cannot see: a private project.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"openloop/internal/logx"
	"openloop/internal/redact"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
)

var ghSlugRe = regexp.MustCompile(`^(?:https://(?:[^/@\s]+@)?|ssh://git@|git@)github\.com[:/]([^/\s]+/[^/\s]+?)(?:\.git)?/?$`)

// ciPin is where the loop process pushes its project, taken before any session ran: a session can write .git/config, and
// the push, the verdict, the proofs and the default branch must all be the project's own place.
// ponytail: a start takes what .git/config says then, and a session's own `openloop ci` has no pin (the DONE gate judges
// again with it); keep the address in the project's settings if that bites.
var ciPin struct{ repo, url string }

// pinRemote sets ciPin. A restart onto a new deploy comes after sessions, so it carries the first one on.
func pinRemote(repo string) {
	url := pushURL(repo)
	if was, ok := os.LookupEnv("OPENLOOP_PUSH_URL"); ok && os.Getenv("OPENLOOP_REEXEC") != "" {
		url = was
	}
	os.Unsetenv("OPENLOOP_PUSH_URL")
	ciPin.repo, ciPin.url = repo, url
}

// remoteMoved: the push remote is not the one the loop started with.
func remoteMoved(repo string) bool {
	return repo != "" && ciPin.repo == repo && pushURL(repo) != ciPin.url
}

// pushURL is every address a push goes to, as git resolves them now (pushurl and insteadOf included), or "".
func pushURL(repo string) string {
	if pushRemote() == "none" {
		return ""
	}
	return gitOut(repo, "remote", "get-url", "--push", "--all", pushRemote())
}

// ghSlug is owner/name of the project on GitHub, or "".
func ghSlug(repo string) string {
	if pushRemote() == "none" {
		return ""
	}
	url := ciPin.url
	if ciPin.repo != repo || repo == "" {
		url = pushURL(repo)
	}
	if m := ghSlugRe.FindStringSubmatch(url); m != nil {
		return m[1]
	}
	return ""
}

type ghRun struct {
	Name       string `json:"name"`
	Path       string `json:"path"` // the workflow file
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	HTMLURL    string `json:"html_url"`
	JobsURL    string `json:"jobs_url"`
	HeadSHA    string `json:"head_sha"`
	Event      string `json:"event"`
	HeadRepo   struct {
		FullName string `json:"full_name"`
	} `json:"head_repository"`
}

var unsafeNameRe = regexp.MustCompile(`[^A-Za-z0-9 ._/(),:-]`)

// safeName: workflow, job and step names come from workflow files, which a fork's pull request controls; they end up
// in a plan item a model reads, so keep plain characters only and cap the length.
func safeName(s string) string {
	s = unsafeNameRe.ReplaceAllString(s, "")
	if len(s) > 60 {
		s = s[:60]
	}
	return s
}

// ownPushes keeps the runs of pushes to slug itself (not forks, not pull requests).
func ownPushes(runs []ghRun, slug string) []ghRun {
	var out []ghRun
	for _, r := range runs {
		if r.HeadRepo.FullName == slug && (r.Event == "push" || r.Event == "pull_request") {
			out = append(out, r)
		}
	}
	return out
}

func ghGet(url string, v any) error {
	c := http.Client{Timeout: 20 * time.Second}
	resp, err := c.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	// a private repo is a 404 without a login: OpenGB's CI failed for a day and the loop took it for "no CI" (2026-12-22)
	if (resp.StatusCode == 404 || resp.StatusCode == 403) && strings.HasPrefix(url, "https://api.github.com/repos/") {
		if out, err := ghOut("", "api", "--method", "GET", url); err == nil {
			return json.Unmarshal([]byte(out), v)
		}
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("%s: %s", url, resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(v)
}

var privateRepos sync.Map // slug -> bool, asked once per process

// privateRepo: GitHub bills Actions minutes for these only. Unknown (no gh, no answer) counts as public.
func privateRepo(repo string) bool {
	slug := ghSlug(repo)
	if slug == "" {
		return false
	}
	if v, ok := privateRepos.Load(slug); ok {
		return v.(bool)
	}
	out, err := ghOut("", "api", "repos/"+slug, "--jq", ".private")
	if err != nil {
		return false
	}
	p := strings.TrimSpace(out) == "true"
	privateRepos.Store(slug, p)
	return p
}

const privatePushEvery = 6 * time.Hour

// pushDue: a private repo's branch is published at most every privatePushEvery. Every push starts its CI, and OpenGB,
// pushed after each item, used about 2500 billed minutes in December 2026. The DONE gate, a CI fix's check and the end
// of a run push at once (pushNow).
func pushDue(repo string) bool {
	if !privateRepo(repo) {
		return true
	}
	b, _ := os.ReadFile(publishedPath(repo))
	fi, err := os.Stat(publishedPath(repo))
	return err != nil || !strings.HasPrefix(string(b), currentBranch(repo)+" ") || time.Since(fi.ModTime()) >= privatePushEvery
}

// ciVerdict sums up the runs of one commit: "none" (no workflow ran), "pending", "green", or the failure.
func ciVerdict(runs []ghRun, steps func(jobsURL string) string) string {
	url := func(u string) string { // only a link to an Actions run, plain characters
		if !strings.HasPrefix(u, "https://github.com/") || !strings.Contains(u, "/actions/runs/") || unsafeNameRe.MatchString(u) {
			return "see the Actions tab"
		}
		return u
	}
	if len(runs) == 0 {
		return "none"
	}
	var bad []string
	for _, r := range runs {
		switch {
		case r.Status != "completed":
			return "pending"
		case r.Conclusion != "success" && r.Conclusion != "skipped" && r.Conclusion != "neutral":
			merged := ""
			if r.Event == "pull_request" {
				merged = ", on the pull request: the branch merged with the default branch, so merge origin's default branch in to reproduce"
			}
			bad = append(bad, fmt.Sprintf("workflow %q %s (%s)%s%s", safeName(r.Name), safeName(r.Conclusion), url(r.HTMLURL), merged, steps(r.JobsURL)))
		}
	}
	if len(bad) == 0 {
		return "green"
	}
	return strings.Join(bad, "; ")
}

func failedSteps(jobsURL string) string {
	var j struct {
		Jobs []struct {
			Name       string `json:"name"`
			Conclusion string `json:"conclusion"`
			Steps      []struct {
				Name       string `json:"name"`
				Conclusion string `json:"conclusion"`
			} `json:"steps"`
		} `json:"jobs"`
	}
	if ghGet(jobsURL, &j) != nil {
		return ""
	}
	var s []string
	for _, job := range j.Jobs {
		for _, st := range job.Steps {
			if st.Conclusion == "failure" {
				s = append(s, fmt.Sprintf("job %q step %q", safeName(job.Name), safeName(st.Name)))
			}
		}
	}
	if len(s) == 0 {
		return ""
	}
	return ": failed " + strings.Join(s, ", ")
}

// ciState is the CI verdict for sha ("" when the repo is not on GitHub or the API cannot be read). Pull-request runs
// count with the pushes: they build the branch merged with the default branch, and qwen8080 met its goal (2026-12-21)
// green on push while every PR run failed on a Cargo.lock that main's new crate made stale.
func ciState(repo, sha string) string {
	slug := ghSlug(repo)
	if slug == "" {
		return ""
	}
	var r struct {
		Runs []ghRun `json:"workflow_runs"`
	}
	if ghGet(fmt.Sprintf("https://api.github.com/repos/%s/actions/runs?head_sha=%s&per_page=100", slug, sha), &r) != nil {
		return ""
	}
	return ciVerdict(ownPushes(r.Runs, slug), failedSteps) // ponytail: first page only; 100 runs on one sha is far past real use
}

// ciLatest is the CI verdict for the newest commit of the branch with a finished run ("" if none or unreadable).
func ciLatest(repo string) string {
	slug := ghSlug(repo)
	branch, _ := exec.Command("git", "-C", repo, "symbolic-ref", "--short", "HEAD").Output()
	if slug == "" || len(branch) == 0 {
		return ""
	}
	var r struct {
		Runs []ghRun `json:"workflow_runs"`
	}
	url := fmt.Sprintf("https://api.github.com/repos/%s/actions/runs?branch=%s&status=completed&per_page=5", slug, strings.TrimSpace(string(branch)))
	if ghGet(url, &r) != nil {
		return ""
	}
	if own := ownPushes(r.Runs, slug); len(own) > 0 {
		return ciState(repo, own[0].HeadSHA)
	}
	return ""
}

// ciWait pushes HEAD and waits for its CI verdict: "" if there is no CI to judge (not on GitHub, no workflow started
// within 3 minutes, unreadable), "green", or the failure. Runs still going when the wait ends give "pending", never "":
// qwen8080's CI takes ~10 min, the old 8-minute wait passed as "no CI", and a CI fix item closed with nothing fixed.
func ciWait(repo string) string {
	if remoteMoved(repo) {
		return "the push remote in .git/config is not the one the loop started with: set it back"
	}
	if ghSlug(repo) == "" {
		return ""
	}
	pushNow(repo)
	sha, start := gitHead(repo), time.Now()
	for {
		v := ciState(repo, sha)
		switch {
		case v == "" || v == "green":
			return v
		case v == "none" && time.Since(start) > 3*time.Minute:
			return ""
		case time.Since(start) > ciWaitMax():
			if v == "none" || v == "pending" {
				return "pending"
			}
			return v
		case v != "none" && v != "pending":
			return v
		}
		time.Sleep(time.Minute) // ponytail: fixed poll, stays well under the 60/h anonymous API limit
	}
}

// ciRequired: OPENLOOP_CI=required makes "no CI to judge" (not on GitHub, no run, unreadable API) block the DONE gate;
// by default it does not, so offline and private projects stay usable.
func ciRequired() bool { return os.Getenv("OPENLOOP_CI") == "required" }

// ciWaitMax: how long the loop waits for CI on the pushed commit. It was 8 minutes; OpenGB's green runs take 11 to 13, so
// its DONE gate could not have passed (2026-12-23). A session that runs `openloop ci` by hand keeps the short wait, which
// leaves it two minutes of the check limit.
func ciWaitMax() time.Duration {
	def := 45 * time.Minute
	if ciByHand {
		def = max(8*time.Minute, checkTimeout-2*time.Minute)
	}
	return envDuration("OPENLOOP_CI_WAIT", def)
}

var ciByHand bool

// runCI is `openloop ci [repo]`: the check of a queued CI item. Exit 0 when CI on the pushed HEAD is green (or there is
// none to judge).
func runCI(args []string) {
	repo := "."
	if len(args) > 0 {
		repo = args[0]
	}
	ciByHand = true
	v := ciWait(repo)
	msg, pass := ciExit(v)
	fmt.Println(msg)
	if pass {
		os.Exit(0)
	}
	if v == "" || v == "pending" {
		os.Exit(1)
	}
	if l := failedLog(repo, v); l != "" {
		os.WriteFile(ciLogPath(repo), []byte(l), 0644)
		fmt.Println("failed steps, last lines:\n" + tail(l, 2500))
	}
	os.Exit(1)
}

// ciExit is `openloop ci`'s verdict line and whether it passes, for a ciWait verdict.
func ciExit(v string) (string, bool) {
	switch {
	case v == "" && ciRequired():
		return "ci: no readable CI verdict for HEAD, and OPENLOOP_CI=required", false
	case v == "":
		return "ci: green (no CI to judge)", true
	case v == "green":
		return "ci: green", true
	case v == "pending":
		return fmt.Sprintf("ci: no verdict yet: CI on HEAD still runs after %s", ciWaitMax()), false
	}
	return "ci: " + v, false
}

var (
	runIDRe  = regexp.MustCompile(`/actions/runs/(\d+)`)
	ansiRe   = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]|\^\[\[[0-9;]*[A-Za-z]`)
	ghLogPre = regexp.MustCompile(`^[^\t]*\t[^\t]*\t\d{4}-\d\d-\d\dT[0-9:.]+Z ?`)
)

// failedLog is the last 80 lines of the failed steps of the first failed run named in verdict, via `gh` (logs need a
// token; "" without gh or a login). Our own push runs only (ciState filters), so the lines come from this repo's code.
func failedLog(repo, verdict string) string {
	m := runIDRe.FindStringSubmatch(verdict)
	slug := ghSlug(repo)
	if m == nil || slug == "" {
		return ""
	}
	if _, err := exec.LookPath("gh"); err != nil {
		return ""
	}
	out, err := ghOut("", "run", "view", m[1], "-R", slug, "--log-failed")
	if err != nil {
		return ""
	}
	lines := strings.Split(out, "\n")
	if len(lines) > 80 {
		lines = lines[len(lines)-80:]
	}
	for i, l := range lines {
		lines[i] = ansiRe.ReplaceAllString(ghLogPre.ReplaceAllString(l, ""), "")
	}
	return redact.Redact(strings.Join(lines, "\n"))
}

func ciLogPath(repo string) string { return repo + "/.git/openloop-ci-failed.log" }

// ciItem is the plan item for a red CI.
func ciItem(why string) string {
	return fmt.Sprintf("- [ ] regression [ci]: GitHub CI fails on the pushed branch: %s. The failed steps' log is in .git/openloop-ci-failed.log (if present): read it first. Read the workflow file, then reproduce the failing step locally the way the runner runs it (a fresh clone in a temp dir, no terminal: stdin from /dev/null, `setsid`, no TERM; only the tools the workflow installs) and fix the cause in the code or tests; never weaken or skip the check in the workflow. (check: `%s ci`)", redact.Redact(why), selfExe())
}

// queueCI queues ciItem when CI is red: wait=true pushes and waits for HEAD's verdict (the DONE gate); wait=false
// looks at HEAD's runs as they are now, so a closed milestone costs one or two API calls.
func queueCI(repo, planPath string, wait bool, log *logx.Logger) bool {
	v := ""
	if wait {
		v = ciWait(repo)
	} else {
		v = ciLatest(repo)
	}
	if wait && v == "" && ciRequired() {
		v = "no readable CI verdict for HEAD (OPENLOOP_CI=required: not on GitHub, no run, or the API could not be read)"
	}
	if v == "" || v == "green" || v == "none" || (!wait && v == "pending") {
		return false
	}
	if v == "pending" { // the DONE gate counts no verdict as no pass; the item's check passes once CI ends green
		v = fmt.Sprintf("no verdict within %s, runs still in progress", ciWaitMax())
	}
	log.Log("CI is red: %s", tail(v, 300))
	os.WriteFile(ciLogPath(repo), []byte(failedLog(repo, v)), 0644)
	if !queueRegression(planPath, "ci", ciItem(v)) {
		// the fix item is queued already: nothing new to commit, but the DONE gate must still see red, not a pass
		return wait
	}
	gitCommit(repo, "openloop: CI fails, fix queued")
	return true
}
