package app

import (
	"context"
	"errors"
	"io/fs"
	"openloop/internal/logx"
	"openloop/internal/redact"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Red/green gate (OPENLOOP_TDD=on): an increment that changes source must also add or change a test file, and that test
// must FAIL against the source as it was before the increment. A test that already passes on the old code proves nothing.
// Tests must live in their own files (Rust tests/*.rs, *_test.go, test_*.py, *.test.ts) so the old source can be checked out
// with the new tests dropped on top; inline #[cfg(test)] modules cannot be separated and do not count.

var (
	// DevOps's "no source" rule uses srcRe too: a Vue or TSX change slipped past it (engineering review OL-09)
	srcRe = regexp.MustCompile(`\.(rs|go|py|js|jsx|mjs|cjs|ts|tsx|vue|svelte|c|h|cc|cpp|hpp)$`)
	// checks/ too, but for its tests: OpenGB's restored check script was rejected as untested source and the finished
	// repair thrown away (2026-12-23)
	toolingRe = regexp.MustCompile(`^(scripts|tools)/`)
	testRe    = regexp.MustCompile(`(^|/)(tests?/|test_[^/]*\.py$)|_test\.(go|py)$|\.(test|spec)\.(js|jsx|mjs|ts|tsx)$`)
)

// tddCmd reads the project kind from base, the commit before the session: the session must not pick its own judge
// (adding a second manifest made the command ambiguous, and the gate then accepted unproven).
func tddCmd(repo, base string) string {
	if c := os.Getenv("OPENLOOP_TDD_CMD"); c != "" {
		return c
	}
	// one project kind, or none: a map once picked among several at random (engineering review OL-31)
	var found []string
	for _, k := range [][2]string{{"Cargo.toml", "cargo test --workspace"}, {"go.mod", "go test ./..."}, {"package.json", "npm test --silent"}} {
		if exec.Command("git", "-C", repo, "cat-file", "-e", base+":"+k[0]).Run() == nil {
			found = append(found, k[1])
		}
	}
	if len(found) != 1 {
		return ""
	}
	return found[0]
}

// tddSplit separates changed files into source and test files.
func tddSplit(files []string) (src, tests []string) {
	for _, f := range files {
		switch {
		case f == "" || !srcRe.MatchString(f) && !testRe.MatchString(f) || toolingRe.MatchString(f) || strings.HasPrefix(f, "checks/") && !testRe.MatchString(f): // helper scripts, probes and check harnesses are tooling, not the product (builders are told to keep them in tools/)
		case testRe.MatchString(f):
			tests = append(tests, f)
		default:
			src = append(src, f)
		}
	}
	return
}

// tdd returns a rejection reason, or "" to accept. It fails open when the project has no known test command.
func tdd(repo, head, line string, log *logx.Logger) string {
	if os.Getenv("OPENLOOP_TDD") != "on" {
		return ""
	}
	src, tests := tddSplit(changedFiles(repo, head))
	if len(src) == 0 {
		return "" // docs, notes, scripts: nothing to test first
	}
	if len(tests) == 0 {
		return "TDD: source changed (" + strings.Join(src, ", ") + ") but no test file was added or changed. Write the failing test first, in its own file (Rust: tests/<name>.rs), see it fail, then make the change."
	}
	cmd := tddCmd(repo, head)
	if cmd == "" {
		log.Log("tdd: UNAVAILABLE: no single test command for this project (none or several kinds); set OPENLOOP_TDD_CMD (accepting unproven)")
		return ""
	}
	git := func(args ...string) error { return exec.Command("git", append([]string{"-C", repo}, args...)...).Run() }
	worktree := func(at string) string {
		wt, err := os.MkdirTemp("", "openloop-red-")
		if err != nil {
			return ""
		}
		if git("worktree", "add", "--detach", "-f", wt, at) != nil {
			os.RemoveAll(wt)
			return ""
		}
		return wt
	}
	drop := func(wt string) { git("worktree", "remove", "--force", wt); os.RemoveAll(wt) }
	// run: the command's output, whether it passed, and whether it ran out of time (a kill is no verdict)
	run := func(wt string) (string, bool, bool) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		c := exec.CommandContext(ctx, "sh", "-c", cmd)
		c.Dir = wt
		target := gitSub(repo, "openloop-red-target")
		c.Env = append(childEnv(os.Environ()), "CARGO_TARGET_DIR="+target)
		if _, err := os.Stat(filepath.Join(wt, "Cargo.toml")); err == nil {
			os.Symlink(target, filepath.Join(wt, "target")) // tests also open target/debug/<program>; a tracked target stays as it is
		}
		killGroup(c)
		out, err := c.CombinedOutput()
		endGroup(c)
		return string(out), err == nil, ctx.Err() != nil
	}
	// green first: the same command on the new code must pass, or a failure on the old code tells nothing (a missing
	// compiler, a broken command or an unrelated failure fails both)
	// (in a worktree holding the checkout's current files, committed or not: tests run here must not change the tree
	// that is then committed)
	green := worktree(gitHead(repo))
	if green == "" {
		log.Log("tdd: UNAVAILABLE: cannot make a worktree (accepting unproven)")
		return ""
	}
	if err := overlay(repo, green, changedFiles(repo, gitHead(repo))); err != nil {
		drop(green)
		return "TDD: cannot copy the change into a clean tree: " + err.Error()
	}
	out, ok, timedOut := run(green)
	drop(green)
	if timedOut { // the session's own tests can hang: that is no pass
		return "TDD: `" + cmd + "` ran out of time (10 min) on the new code; keep the tests fast and bounded"
	}
	if !ok {
		return "TDD: `" + cmd + "` fails on the new code itself, so its failure on the old code proves nothing:\n" + tail(redact.RedactBare(out), 400)
	}
	wt := worktree(head)
	if wt == "" {
		log.Log("tdd: UNAVAILABLE: cannot make a worktree (accepting unproven)")
		return ""
	}
	defer drop(wt)
	if err := overlay(repo, wt, tests); err != nil { // the new tests, on top of the OLD source
		return "TDD: cannot copy the new tests onto the old code: " + err.Error()
	}
	out, ok, timedOut = run(wt)
	if timedOut { // a hang is no assertion: the new test must fail on the old code, not wait forever
		return "TDD: the new tests (" + strings.Join(tests, ", ") + ") hang on the code from before this change instead of failing; give them a timeout and an assertion"
	}
	if ok {
		return "TDD: the new tests (" + strings.Join(tests, ", ") + ") PASS on the code from before this change, so they do not prove it. A test must fail first. Make it assert the behaviour you are adding."
	}
	log.Log("tdd: red on old source, green on new, as required (%s)", firstLines(tail(out, 200), 1))
	return ""
}

// overlay copies files from repo into the worktree wt (a file gone from repo is removed there). Both trees hold commits a
// session made, so neither side is followed through a symlink: os.Root refuses any path that leaves wt, a link at the
// final name is unlinked before the write, and a source that is not a regular file is not read.
func overlay(repo, wt string, files []string) error {
	root, err := os.OpenRoot(wt)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, f := range files {
		if f == "" {
			continue
		}
		if err := root.Remove(f); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		b, ok := readRegular(filepath.Join(repo, f))
		if !ok {
			continue // gone (or not a regular file): stays removed
		}
		if err := root.MkdirAll(filepath.Dir(f), 0755); err != nil {
			return err
		}
		if err := root.WriteFile(f, b, 0644); err != nil {
			return err
		}
	}
	return nil
}

// tddNote is added to every increment prompt when the gate is on.
func tddNote() string {
	if os.Getenv("OPENLOOP_TDD") != "on" {
		return ""
	}
	return "\n\nTDD is enforced: when the increment changes source code, FIRST add a test in its own file (Rust: tests/<name>.rs using the crate's public API; Go: *_test.go; Python: test_*.py) that asserts the new behaviour, run it and see it FAIL, then make the change and see it pass. The loop re-runs your new tests against the old code and rejects the increment if they pass there. Inline #[cfg(test)] modules do not count. Prefer expected values taken from a real reference (a test ROM's output, a documented value), not from your own reasoning."
}

// tddUnlessProven skips the red-test gate when the item's own check failed before the session and passes now.
func tddUnlessProven(proven func() bool, repo, head, line string, log *logx.Logger) string {
	if os.Getenv("OPENLOOP_TDD") == "on" && proven() {
		log.Log("tdd: skipped, the item's check failed before and passes now")
		return ""
	}
	return tdd(repo, head, line, log)
}
