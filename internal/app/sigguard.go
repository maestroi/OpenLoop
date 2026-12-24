package app

import (
	"fmt"
	"openloop/internal/logx"
	"os"
	"os/exec"
	"os/signal"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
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

// sessionMemoryMax caps a session's processes (opencode and every command it runs) in their own scope, so a runaway
// program a session tests is killed there instead of taking the loop down: qwenban run I (2026-12-17), the game's own
// solver grew to 15.6 GB on a hard level and the kernel OOM-killed openloop@qwenban mid-solo.
const sessionMemoryMax = "75%"

var scopeProps = sync.OnceValue(func() []string {
	unit, user := ownUnit()
	if unit == "" || !user {
		return nil
	}
	// BindsTo: a stop or restart of the loop's unit stops its session too. Unbound, qwen8080's 16:20 increment outlived
	// a 16:22 restart and shared the model's one slot with every later session for over an hour, so each lead hit its
	// 12-minute cap (2026-12-17); the new run discards that attempt anyway.
	bind := []string{"-p", "BindsTo=" + unit}
	for _, props := range [][]string{
		append([]string{"-p", "MemoryMax=" + sessionMemoryMax, "-p", "MemorySwapMax=0", "-p", "OOMPolicy=continue"}, bind...),
		append([]string{"-p", "MemoryMax=" + sessionMemoryMax, "-p", "MemorySwapMax=0"}, bind...), // older systemd: no OOMPolicy on a scope
	} {
		if exec.Command("systemd-run", append(append([]string{"--user", "--scope", "--quiet", "--collect"}, props...), "true")...).Run() == nil {
			return props
		}
	}
	return nil
})

// sessionCommand returns how to start name with args: inside a memory-capped scope when the loop runs as a systemd
// user service and such a scope starts here, else as is. systemd-run --scope execs the command, so its PID and
// process group stay the session's own.
// No D-Bus: with it Chrome asks systemd for a scope of its own and endScope misses it. Four browsers of ended sessions,
// up to two days old, held 6.4 of the VM's 8 cores and slowed every check of both loops (2026-12-24).
func sessionCommand(props []string, name string, args ...string) (string, []string) {
	if len(props) == 0 {
		return name, args
	}
	return "systemd-run", append(append(append([]string{"--user", "--scope", "--quiet", "--collect"}, props...), "--", "env", "DBUS_SESSION_BUS_ADDRESS=disabled:", name), args...)
}

// stopStaleSessions stops session scopes left bound to this loop's unit. BindsTo stops them when the unit stops, but
// systemd does not propagate a restart to a scope (PartOf neither): qwen8080's regression session outlived the
// 2026-12-21 08:32 restart and ran sp07 beside the new loop's own run. The new run discards that attempt anyway.
func stopStaleSessions(log *logx.Logger) {
	unit, user := ownUnit()
	if unit == "" || !user {
		return
	}
	out, _ := exec.Command("systemctl", "--user", "show", "-p", "Id", "-p", "BindsTo", "run-*.scope").Output()
	for _, s := range boundScopes(string(out), unit) {
		if exec.Command("systemctl", "--user", "stop", s).Run() == nil {
			log.Log("stopped %s: a session the last run left behind", s)
		}
	}
}

// boundScopes picks the Ids of the scopes in systemctl show output whose BindsTo names unit.
func boundScopes(show, unit string) (ids []string) {
	for _, block := range strings.Split(show, "\n\n") {
		var id string
		bound := false
		for _, l := range strings.Split(block, "\n") {
			if v, ok := strings.CutPrefix(l, "Id="); ok {
				id = v
			}
			if v, ok := strings.CutPrefix(l, "BindsTo="); ok && slices.Contains(strings.Fields(v), unit) {
				bound = true
			}
		}
		if bound && strings.HasSuffix(id, ".scope") {
			ids = append(ids, id)
		}
	}
	return ids
}

// sessionScopeRe: systemd-run calls its scopes run-u12.scope or run-r<32 hex>.scope, depending on its version and on how
// it reaches the manager. Matching only the first kind, nothing was ever cleaned up on the VM (2026-12-22).
var sessionScopeRe = regexp.MustCompile(`^run-(u\d+|r[0-9a-f]+)\.scope$`)

// sessionScope names the transient scope pid runs in ("" outside one: no systemd, or not moved there yet).
// systemd-run moves itself into the scope before it execs, so this waits up to 2s for that when sessions get scopes.
func sessionScope(pid int) string {
	for range 20 {
		b, err := os.ReadFile(fmt.Sprintf("/proc/%d/cgroup", pid))
		if err != nil {
			return ""
		}
		for _, l := range strings.Split(string(b), "\n") {
			if u := path.Base(strings.TrimPrefix(l, "0::")); strings.HasPrefix(l, "0::") && sessionScopeRe.MatchString(u) {
				return u
			}
		}
		if len(scopeProps()) == 0 {
			return ""
		}
		time.Sleep(100 * time.Millisecond)
	}
	return ""
}

// endScope kills what a finished session left running in its scope: a check it started in the background outlives
// opencode (its own process group escapes killGroup), and qwen8080's QA left sp07.sh running into the next items
// (2026-12-21), so two sp07 runs shared the CPU and one ran past the time it was given.
func endScope(scope string) {
	if scope != "" {
		exec.Command("systemctl", "--user", "kill", "--signal=KILL", scope).Run()
	}
}
