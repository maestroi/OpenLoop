package app

// A project's older checks on GitHub instead of here: the project's workflow splits checks/ci-list.json over several
// machines and prints one line per check that passed. The gate then skips exactly those on exactly that commit, and runs
// the rest itself. OpenEmergence's 237 checks ran one after another for some 45 minutes at the end of every goal, because
// many start a server on a fixed port and cannot share a machine (2026-12-27).

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"openloop/internal/logx"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const (
	ciListName = "checks/ci-list.json"
	ciRunner   = "checks/ci-part.py" // runs one part and prints the passes; keeps them out of what a check itself prints
	ciWorkflow = ".github/workflows/older-checks.yml"
)

type ciListed struct {
	Name string `json:"name"`
	Cmd  string `json:"cmd"`
	Secs int64  `json:"secs"`           // for a fair split
	Here string `json:"here,omitempty"` // why no runner can do it: this machine does
}

// writeCIList brings the project's list up to date with its checks. Only for a project that has one: making the file is
// how a project says that its workflow runs it.
func writeCIList(repo string) {
	path := filepath.Join(repo, ciListName)
	old, ok := readRegular(path)
	if !ok {
		return
	}
	var was []ciListed
	json.Unmarshal(old, &was)
	kept := map[string]ciListed{}
	for _, c := range was {
		kept[c.Cmd] = c
	}
	latest := latestRuns(readCheckRuns(repo, 5000))
	var lines []string
	for _, c := range acceptanceChecks(repo) {
		l, known := kept[c.Cmd] // times that move with every run would change the file with every goal
		if r := latest[c.Name]; !known && r.Pass {
			l.Secs = r.Secs
		}
		l.Name, l.Cmd = c.Name, c.Cmd
		var b strings.Builder
		e := json.NewEncoder(&b)
		e.SetEscapeHTML(false)
		e.Encode(l)
		lines = append(lines, strings.TrimSpace(b.String()))
	}
	if text := "[\n" + strings.Join(lines, ",\n") + "\n]\n"; text != string(old) {
		replaceFile(repo, path, []byte(text))
	}
}

var ciPassRe = regexp.MustCompile(`(?m)^[^\t\n]*\tPart \d+ of \d+\t\S+Z OPENLOOP-CHECK ok ([0-9a-f]{64})\s*$`)

// ciPassed are the commands (as sha256) that passed on GitHub for this commit, by the logs of its finished runs. Any
// doubt gives fewer of them, never more: what is missing here runs on this machine.
func ciPassed(repo, sha string, log *logx.Logger) map[string]bool {
	slug := ghSlug(repo)
	if _, ok := readRegular(filepath.Join(repo, ciListName)); !ok || slug == "" {
		return nil
	}
	if !ciAsOnDefault(repo, slug, sha, ghGet) {
		log.Log("GitHub does not run this commit's checks the way the default branch does (or nobody can tell), so its word for them does not count")
		return nil
	}
	var r struct {
		Runs []ghRun `json:"workflow_runs"`
	}
	if ghGet(fmt.Sprintf("https://api.github.com/repos/%s/actions/runs?head_sha=%s&per_page=100", slug, sha), &r) != nil {
		return nil
	}
	passed := map[string]bool{}
	for _, run := range ownPushes(r.Runs, slug) {
		m := runIDRe.FindStringSubmatch(run.HTMLURL)
		if m == nil || run.Path != ciWorkflow || run.HeadSHA != sha || run.Status != "completed" {
			continue
		}
		out, err := ghOut("", "run", "view", m[1], "-R", slug, "--log")
		if err != nil {
			log.Log("WARN the log of GitHub's run %s could not be read: %v; its checks run here", m[1], err)
			continue
		}
		readPasses(out, passed)
	}
	return passed
}

func readPasses(log string, passed map[string]bool) {
	for _, p := range ciPassRe.FindAllStringSubmatch(log, -1) {
		passed[p[1]] = true
	}
}

// onlyHere are the names of the checks the list leaves to this machine.
func onlyHere(repo string) (names []string) {
	b, _ := readRegular(filepath.Join(repo, ciListName))
	var l []ciListed
	json.Unmarshal(b, &l)
	for _, c := range l {
		if c.Here != "" {
			names = append(names, c.Name)
		}
	}
	return names
}

// notOnCI are the names of the checks GitHub did not prove.
func notOnCI(repo string, passed map[string]bool) (names []string) {
	for _, c := range acceptanceChecks(repo) {
		if !passed[fmt.Sprintf("%x", sha256.Sum256([]byte(c.Cmd)))] {
			names = append(names, c.Name)
		}
	}
	return names
}

// besideCI is the DONE gate's round for a project whose workflow runs its checks: this machine runs those only it can run
// while GitHub works, and afterwards what GitHub did not prove. It returns what fails and CI's verdict. With stopAtRed a
// red verdict ends the round with nothing more run: the caller must not count that as a pass. The normal loop first ran all 301 checks of OpenEmergence's
// school itself, for an hour, and only then had GitHub run the same ones for half an hour more (2026-12-30).
func besideCI(repo string, stopAtRed bool, log *logx.Logger, wait func(string) string, proven func() map[string]bool) (failed []check, ci string) {
	log.Log("waiting for GitHub, which runs the project's checks on several machines")
	pushNow(repo)
	here := onlyHere(repo)
	if len(here) > 0 { // GitHub works meanwhile
		failed = failingChecks(repo, slices.Clone(here)...)
	}
	ci = wait(repo)
	if stopAtRed && len(failed) == 0 && ciRed(ci) {
		return nil, ci
	}
	only := notOnCI(repo, proven())
	log.Log("%d of %d checks passed on GitHub; the other %d run here", len(acceptanceChecks(repo))-len(only), len(acceptanceChecks(repo)), len(only))
	only = slices.DeleteFunc(only, func(n string) bool { return slices.Contains(here, n) })
	if len(only) > 0 { // no names at all would mean every check
		failed = append(failed, failingChecks(repo, only...)...)
	}
	return failed, ci
}

// ciRed: some run failed. None yet, unreadable or still going is not red.
func ciRed(verdict string) bool {
	return !slices.Contains([]string{"", "green", "none", "pending"}, verdict)
}

// ciAsOnDefault: GitHub runs this commit's checks the way the default branch does. That is asked from GitHub itself, by
// each file's blob: what the repository here says about the default branch, a session could have written.
func ciAsOnDefault(repo, slug, sha string, get func(url string, v any) error) bool {
	for _, f := range []string{ciRunner, ciWorkflow} {
		var there struct {
			SHA string `json:"sha"`
		}
		out, err := guardGit(repo, "rev-parse", "--verify", "-q", sha+":"+f).Output()
		if err != nil || get("https://api.github.com/repos/"+slug+"/contents/"+f, &there) != nil || there.SHA == "" || there.SHA != strings.TrimSpace(string(out)) {
			return false
		}
	}
	return true
}

func hasCIList(repo string) bool {
	_, err := os.Lstat(filepath.Join(repo, ciListName))
	return err == nil
}

// provenStart is the commit on which GitHub passed the code a new goal starts from, or "": HEAD only starts the goal, and
// a workflow runs verify.sh. The 4090 waited eleven minutes for tests GitHub had just passed (2026-12-31).
// Right after a merge the default branch's own run is still going; the merged branch's run counts when its files are the same.
func provenStart(repo string, ci func(repo, sha string) string) string {
	changed := gitOut(repo, "diff", "--name-only", "--no-renames", "HEAD^", "HEAD")
	if changed == "" || gitDirty(repo) {
		return ""
	}
	for _, f := range strings.Split(changed, "\n") {
		if !strings.HasPrefix(f, "goals/") && !slices.Contains(goalFiles, f) && !slices.Contains([]string{"DONE", "MILESTONE-MET", "RESULT.md", "LICENSES.md"}, f) {
			return ""
		}
	}
	if gitOut(repo, "grep", "-l", "-F", "verify.sh", "HEAD^", "--", ".github/workflows") == "" {
		return ""
	}
	tree := gitOut(repo, "rev-parse", "HEAD^^{tree}")
	for _, sha := range strings.Fields(gitOut(repo, "rev-list", "--parents", "-n1", "HEAD^")) { // itself, then its parents
		if gitOut(repo, "rev-parse", sha+"^{tree}") == tree && ci(repo, sha) == "green" {
			return sha
		}
	}
	return ""
}
