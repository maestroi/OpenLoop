package main

import (
	"os"
	"os/exec"
	"os/signal"
	"path"
	"strings"
	"syscall"
)

// guardTERM keeps a stray SIGTERM from ending the loop or a bench run. Sessions run as the same user, and qwenban run G's
// tester "cleaned up" with `ps … | grep -E 'qwenban|script -q' | … | xargs kill`, which took down the loop, the bench
// runner and its own opencode mid-play (2026-12-16). Under systemd only our unit being stopped may end us: systemd marks
// the unit deactivating before it signals, so any SIGTERM while the unit is still active came from somewhere else.
// ponytail: SIGKILL cannot be caught; a session that uses kill -9 by pattern still wins. Separate users would stop that.
func guardTERM(note func(string)) {
	unit, user := ownUnit()
	if unit == "" {
		return // not a systemd service: a SIGTERM ends us as usual
	}
	ch := make(chan os.Signal, 4)
	signal.Notify(ch, syscall.SIGTERM)
	go func() {
		for range ch {
			args := []string{"show", "-p", "ActiveState", "--value", unit}
			if user {
				args = append([]string{"--user"}, args...)
			}
			out, err := exec.Command("systemctl", args...).Output()
			if err != nil || !unitStillActive(strings.TrimSpace(string(out))) {
				os.Exit(143) // what an unhandled SIGTERM would have done
			}
			note("ignored a SIGTERM: " + unit + " is still active, so it was not systemd stopping it (a session killing by pattern?)")
		}
	}()
}

func unitStillActive(state string) bool { return state == "active" || state == "reloading" }

// ownUnit reads the service this process runs in from its cgroup, e.g.
// 0::/user.slice/user-1001.slice/user@1001.service/app.slice/openloop@qwenban.service
func ownUnit() (unit string, user bool) {
	b, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return "", false
	}
	return unitOfCgroup(string(b))
}

func unitOfCgroup(cg string) (string, bool) {
	for _, l := range strings.Split(cg, "\n") {
		if !strings.HasPrefix(l, "0::") {
			continue
		}
		p := strings.TrimPrefix(l, "0::")
		if u := path.Base(p); strings.HasSuffix(u, ".service") && !strings.HasPrefix(u, "user@") {
			return u, strings.Contains(p, "/user@")
		}
	}
	return "", false
}
