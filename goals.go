package main

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const goalsNote = " goals/ holds this project's finished goals (goals/NN-<name>/GOAL.md, PLAN.md, RESULT.md): grep it when history matters, never read it whole, and never treat its milestones as the current ones."

var goalDirRe = regexp.MustCompile(`^\d{2}-[a-z0-9-]+$`)

// goalSlug lowercases s, turns each run of non-[a-z0-9] into one "-", trims "-", cuts to 30 chars; empty → "goal".
func goalSlug(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	dash := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
			continue
		}
		if !dash {
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 30 {
		out = out[:30]
		out = strings.TrimRight(out, "-")
	}
	if out == "" {
		return "goal"
	}
	return out
}

// goalDirs returns absolute paths of repo/goals/NN-* directories matching ^\d{2}-[a-z0-9-]+$, sorted.
func goalDirs(repo string) []string {
	entries, err := os.ReadDir(filepath.Join(repo, "goals"))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() || !goalDirRe.MatchString(e.Name()) {
			continue
		}
		out = append(out, filepath.Join(repo, "goals", e.Name()))
	}
	sort.Strings(out)
	return out
}

// nextGoalNumber is 1 + the highest NN among goalDirs (1 when none).
func nextGoalNumber(repo string) int {
	max := 0
	for _, d := range goalDirs(repo) {
		n, err := strconv.Atoi(filepath.Base(d)[:2])
		if err == nil && n > max {
			max = n
		}
	}
	return max + 1
}
