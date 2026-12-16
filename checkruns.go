package main

// Per-check run log: every CHECKS.md run is appended to .git/openloop-check-runs.jsonl (result, metric, output tail).
// It feeds the dashboard's Proof page. .git/openloop-checks (check -> last passing commit) is a separate file and is untouched.

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"syscall"
)

type checkRun struct {
	Check      string   `json:"check"`
	Commit     string   `json:"commit"`
	CommandKey string   `json:"commandKey,omitempty"`
	LocalTag   string   `json:"localTag,omitempty"`
	Time       int64    `json:"time"`
	Pass       bool     `json:"pass"`
	Metric     *float64 `json:"metric,omitempty"`
	Tail       string   `json:"tail,omitempty"`
	Secs       int64    `json:"secs,omitempty"` // how long the check took (the slow-check digest reads it)
}

const checkRunsReadMax = 1 << 20

func checkRunsPath(repo string) string {
	return filepath.Join(repo, ".git", "openloop-check-runs.jsonl")
}

func appendCheckRun(repo string, r checkRun) error {
	f, err := os.OpenFile(checkRunsPath(repo), os.O_APPEND|os.O_CREATE|os.O_WRONLY|syscall.O_NOFOLLOW, 0644)
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = f.Write(append(b, '\n'))
	return err
}

// readCheckRuns returns the newest `max` runs (oldest first), reading at most the last 1 MiB of the file.
func readCheckRuns(repo string, max int) []checkRun {
	f, err := os.Open(checkRunsPath(repo))
	if err != nil {
		return nil
	}
	defer f.Close()
	var skipFirst bool
	if fi, err := f.Stat(); err == nil && fi.Size() > checkRunsReadMax {
		f.Seek(fi.Size()-checkRunsReadMax, io.SeekStart)
		skipFirst = true // the first line is probably cut
	}
	data, _ := io.ReadAll(f)
	if skipFirst {
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			data = data[i+1:]
		}
	}
	var out []checkRun
	for _, l := range bytes.Split(data, []byte{'\n'}) {
		var r checkRun
		if json.Unmarshal(l, &r) == nil && r.Check != "" {
			out = append(out, r)
		}
	}
	if len(out) > max {
		out = out[len(out)-max:]
	}
	return out
}

// latestRuns maps each check to its newest run (runs are oldest first).
func latestRuns(runs []checkRun) map[string]checkRun {
	m := map[string]checkRun{}
	for _, r := range runs {
		m[r.Check] = r
	}
	return m
}

var metricRe = regexp.MustCompile(`(?m)^metric:\s*(-?[0-9.]+)\s*$`)

// parseMetric returns the value of the last `metric: <n>` line in out, or nil.
func parseMetric(out string) *float64 {
	ms := metricRe.FindAllStringSubmatch(out, -1)
	for i := len(ms) - 1; i >= 0; i-- {
		if v, err := strconv.ParseFloat(ms[i][1], 64); err == nil {
			return &v
		}
	}
	return nil
}
