package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

const maxFailures = 3
const maxRounds = 10

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: openloop <repo-dir>")
		os.Exit(2)
	}
	repo := os.Args[1]
	planPath := repo + "/PLAN.md"
	log := newLogger(repo + "/openloop.log")
	defer log.close()
	failures := 0
	rounds := 0
	for {
		line, idx, err := nextIncrement(planPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if line == "" {
			if rounds >= maxRounds {
				log.log("stopping after %d rounds", rounds)
				return
			}
			rounds++
			log.log("round %d: plan exhausted, refining", rounds)
			prompt := fmt.Sprintf("Read PLAN.md in %s. PLAN is done. Goal: all hardware test ROMs pass AND desktop renders a real game. Rewrite PLAN.md with the remaining increments needed to reach that goal, then stop.", repo)
			start := time.Now()
			if !runSession(repo, prompt) {
				log.log("refinement session failed after %s", time.Since(start).Round(time.Second))
				failures++
				if failures >= maxFailures {
					log.log("too many failures, stopping")
					os.Exit(1)
				}
				continue
			}
			log.log("refinement session done in %s", time.Since(start).Round(time.Second))
			failures = 0
			line, _, _ = nextIncrement(planPath)
			if line == "" {
				// refinement produced nothing; try bug-hunt
				prompt = fmt.Sprintf("Read PLAN.md in %s. Run cargo test --workspace and the hardware test ROMs. Fix failures, commit, mark done.", repo)
				start := time.Now()
				if !runSession(repo, prompt) {
					log.log("bug-hunt session failed after %s", time.Since(start).Round(time.Second))
					failures++
					if failures >= maxFailures {
						log.log("too many failures, stopping")
						os.Exit(1)
					}
					continue
				}
				log.log("bug-hunt session done in %s", time.Since(start).Round(time.Second))
				failures = 0
				continue
			}
			continue
		}
		log.log("increment: %s", line)
		headBefore := gitHead(repo)
		prompt := fmt.Sprintf("Read PLAN.md in %s. Do the first unchecked increment: %s. Run cargo check --workspace && cargo test --workspace. Commit if green, mark it done in PLAN.md, then stop. If tests fail, stop and report.", repo, line)
		start := time.Now()
		if !runSession(repo, prompt) {
			log.log("session failed after %s", time.Since(start).Round(time.Second))
			failures++
			if failures >= maxFailures {
				log.log("too many failures, stopping")
				os.Exit(1)
			}
			continue
		}
		log.log("session done in %s", time.Since(start).Round(time.Second))
		// verify
		test := exec.Command("cargo", "test", "--workspace")
		test.Dir = repo
		test.Stdout = os.Stdout
		test.Stderr = os.Stderr
		if err := test.Run(); err != nil {
			log.log("tests failed, stopping")
			os.Exit(1)
		}
		log.log("tests green")
		markDone(planPath, idx)
		if gitHead(repo) == headBefore {
			gitCommit(repo, "openloop: "+line)
			log.log("committed increment")
		} else {
			log.log("increment committed by session")
		}
		failures = 0
	}
}

func runSession(repo, prompt string) bool {
	cmd := exec.Command("opencode", "run", "--model", "qwen3.8-27b/caveling-2-mini", "--auto", prompt)
	cmd.Dir = repo
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	if err := cmd.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "session failed:", err)
		return false
	}
	return true
}

func gitHead(repo string) string {
	out, err := exec.Command("git", "-C", repo, "rev-parse", "HEAD").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func gitCommit(repo, msg string) {
	add := exec.Command("git", "-C", repo, "add", "-A", "--", ".", ":(exclude)openloop.log")
	add.Stdout = os.Stdout
	add.Stderr = os.Stderr
	add.Run()
	commit := exec.Command("git", "-C", repo, "commit", "-m", msg)
	commit.Stdout = os.Stdout
	commit.Stderr = os.Stderr
	commit.Run()
}

func nextIncrement(path string) (string, int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", -1, err
	}
	lines := strings.Split(string(data), "\n")
	for i, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "- [ ]") {
			return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "- [ ]")), i, nil
		}
	}
	return "", -1, nil
}

func markDone(path string, idx int) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	lines := strings.Split(string(data), "\n")
	if idx < 0 || idx >= len(lines) {
		return
	}
	lines[idx] = strings.Replace(lines[idx], "- [ ]", "- [x]", 1)
	os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0644)
}
