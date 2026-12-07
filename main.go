package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

const maxFailures = 3

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: openloop <repo-dir>")
		os.Exit(2)
	}
	repo := os.Args[1]
	planPath := repo + "/PLAN.md"
	failures := 0
	for {
		line, idx, err := nextIncrement(planPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if line == "" {
			fmt.Println("plan done")
			return
		}
		fmt.Printf("increment: %s\n", line)
		headBefore := gitHead(repo)
		prompt := fmt.Sprintf("Read PLAN.md in %s. Do the first unchecked increment: %s. Run cargo check --workspace && cargo test --workspace. Commit if green, mark it done in PLAN.md, then stop. If tests fail, stop and report.", repo, line)
		cmd := exec.Command("opencode", "run", "--model", "qwen3.8-27b/caveling-2-mini", "--auto", prompt)
		cmd.Dir = repo
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		cmd.Stdin = os.Stdin
		if err := cmd.Run(); err != nil {
			fmt.Fprintln(os.Stderr, "session failed:", err)
			failures++
			if failures >= maxFailures {
				fmt.Fprintln(os.Stderr, "too many failures, stopping")
				os.Exit(1)
			}
			continue
		}
		// verify
		test := exec.Command("cargo", "test", "--workspace")
		test.Dir = repo
		test.Stdout = os.Stdout
		test.Stderr = os.Stderr
		if err := test.Run(); err != nil {
			fmt.Fprintln(os.Stderr, "tests failed, stopping")
			os.Exit(1)
		}
		markDone(planPath, idx)
		if gitHead(repo) == headBefore {
			gitCommit(repo, "openloop: "+line)
		}
		failures = 0
	}
}

func gitHead(repo string) string {
	out, err := exec.Command("git", "-C", repo, "rev-parse", "HEAD").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func gitCommit(repo, msg string) {
	add := exec.Command("git", "-C", repo, "add", "-A")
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
