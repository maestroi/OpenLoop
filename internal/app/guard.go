package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"openloop/internal/logx"
)

// The regression guard: before an item goes green, the loop re-runs what passed before the item and must still pass.
// qwen8080 2026-12-19: the (suite ed b0) fix went green while breaking ZEXALL (an earlier goal's check, run only at the
// DONE gate), and the CI fix that followed went green by reverting it, breaking the suite again: each session traded
// one outside truth for the other because neither gate looked at the other one.

// guardBudget caps the CHECKS.md part of the guard by the checks' recorded durations; a var so tests can change it.
// ponytail: fastest-first within a minute; all of qwen8080's 147 passing checks take ~27 min, so the long end-to-end ones
// (ZEXALL) are left to CI, whose red run queues a regression item that the suite guard then keeps from reverting a fix.
var guardBudget = time.Minute

// codeChanged reports whether the work since base (commits and the working tree) touches anything but documentation.
func codeChanged(repo, base string) bool {
	out, _ := exec.Command("git", "-C", repo, "diff", "--name-only", base).Output()
	for _, f := range strings.Fields(string(out)) {
		if !docPath(f) {
			return true
		}
	}
	return false
}

func docPath(f string) bool {
	switch strings.ToLower(filepath.Ext(f)) {
	case ".md", ".txt":
		return true
	}
	return strings.HasPrefix(f, "wiki/") || strings.HasPrefix(f, "docs/")
}

// runSuite runs the project's reference suite at the working tree and returns the tool's report lines (nil when it gave
// no result), the way suiteDigest runs it.
func runSuite(repo, cmd string) []string {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	bin, args := sessionCommand(scopeProps(), "sh", "-c", cmd)
	c := exec.CommandContext(ctx, bin, args...)
	c.Dir, c.Env = repo, childEnv(os.Environ())
	killGroup(c)
	out, _ := c.CombinedOutput()
	return suiteLines(string(out))
}

// guardChecks picks the CHECKS.md checks (every goal's) whose last run passed and whose command is unchanged since base,
// fastest first, until their recorded durations fill guardBudget.
func guardChecks(repo, base string) []check {
	latest := latestRuns(readCheckRuns(repo, 2000))
	baseText := gitOut(repo, "show", base+":CHECKS.md")
	var cand []check
	for _, c := range readChecks(repo) {
		if r, ok := latest[c.Name]; ok && r.Pass && strings.Contains(baseText, c.Cmd) {
			cand = append(cand, c)
		}
	}
	sort.SliceStable(cand, func(i, j int) bool { return latest[cand[i].Name].Secs < latest[cand[j].Name].Secs })
	var out []check
	spent := time.Duration(0)
	for _, c := range cand {
		d := time.Duration(latest[c.Name].Secs) * time.Second
		if spent+d > guardBudget && len(out) > 0 {
			break
		}
		spent += d
		out = append(out, c)
	}
	return out
}

// guardRegressions returns why the item may not close ("" when nothing that passed before fails now). It runs only when
// the work touches code: the reference suite (every file that passed in the loop's last run must still pass) and
// guardChecks (a failing one gets a second run, so a flaky check does not hold an item).
func guardRegressions(repo, base string, log *logx.Logger) string {
	if os.Getenv("OPENLOOP_GUARD") == "off" || base == "" || !codeChanged(repo, base) {
		return ""
	}
	var broke []string
	if cmd := suiteCommand(repo); cmd != "" {
		oldHead, oldLines := bestSuite(repo)
		if len(oldLines) == 0 {
			oldHead, oldLines = cachedSuite(repo)
		}
		if len(oldLines) > 0 {
			defer liveWork(repo, "guard", "re-running the reference suite before the item closes (no model)")()
			now := runSuite(repo, cmd)
			if len(now) == 0 {
				broke = append(broke, "the reference suite (`"+cmd+"`) gives no result now (the build or the adapter fails)")
			} else {
				was := map[string]bool{}
				for _, f := range parseSuiteFails(oldLines) {
					was[f.name] = true
				}
				for _, f := range parseSuiteFails(now) {
					if !was[f.name] {
						broke = append(broke, fmt.Sprintf("reference suite file `%s`: passed at %s, now %d/%d pass, first failing: %s (see it with `%s`)",
							f.name, oldHead[:min(7, len(oldHead))], f.ok, f.total, f.first, suiteOpCommand(repo, f.name)))
					}
				}
			}
		}
	}
	head := gitHead(repo)
	for _, c := range guardChecks(repo, base) {
		ok, out := recordCheck(repo, c.Name, c.Cmd, head)
		if !ok {
			ok, out = recordCheck(repo, c.Name, c.Cmd, head)
		}
		if !ok && passesOnceTagged(repo, c.Cmd) {
			ok = true // only the release tag OpenLoop places after the merge is missing, as the DONE gate allows (qwen8080's 0.5.0 bump failed m13's tag clause)
		}
		if !ok {
			broke = append(broke, fmt.Sprintf("check %q (`%s`) passed before this item and fails now:\n%s", c.Name, c.Cmd, tail(out, 400)))
		}
	}
	if len(broke) == 0 {
		return ""
	}
	log.Log("guard: the item broke %d thing(s) that passed before it; it stays open", len(broke))
	return "Before this item could close, the loop re-ran what passed before it, and your change breaks it:\n- " + strings.Join(broke, "\n- ") +
		"\nBoth this item's check and these are true at once: find the change that satisfies all of them. Do not edit, skip or loosen any of these, and do not undo another item's fix to pass this one; a reference-suite file is outside ground truth, never a wrong golden."
}
