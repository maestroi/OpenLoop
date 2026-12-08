package main

import (
	"fmt"
	"strings"
	"time"
)

func fmtDur(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "<1m"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
}

func logTime(l string) (time.Time, bool) {
	if len(l) < 21 || l[0] != '[' {
		return time.Time{}, false
	}
	t, err := time.ParseInLocation("2006-01-02T15:04:05", l[1:20], time.Local)
	return t, err == nil
}

// timing summarises how long the project has been going: since the first log line, since the last (re)start of the
// loop, and how long ago the last green was. All from the log, so it survives restarts.
func timing(lines []string, now time.Time) string {
	var first, lastGreen, lastLine time.Time
	var run string
	for _, l := range lines {
		if i := strings.Index(l, "OPENLOOP  started "); i >= 0 && len(l) >= i+18+16 {
			if t, err := time.ParseInLocation("2006-01-02 15:04", l[i+18:i+18+16], time.Local); err == nil {
				run = fmt.Sprintf("this run %s (restarted %s)", fmtDur(now.Sub(t)), t.Format("15:04"))
			}
		}
		t, ok := logTime(l)
		if !ok {
			continue
		}
		if first.IsZero() {
			first = t
		}
		lastLine = t
		if strings.Contains(l, "] green:") {
			lastGreen = t
		}
	}
	if first.IsZero() {
		return ""
	}
	parts := []string{fmt.Sprintf("up %s (since %s)", fmtDur(now.Sub(first)), first.Format("15:04"))}
	if run != "" {
		parts = append(parts, run)
	}
	if !lastGreen.IsZero() {
		parts = append(parts, "last green "+fmtDur(now.Sub(lastGreen))+" ago")
	}
	parts = append(parts, "last log line "+fmtDur(now.Sub(lastLine))+" ago")
	return strings.Join(parts, " · ")
}
