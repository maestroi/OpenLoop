package app

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"openloop/internal/logx"
)

func TestAnotherModelStandsInWhileOneIsDown(t *testing.T) {
	var xtxUp, deskUp atomic.Bool
	serve := func(up *atomic.Bool) string {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !up.Load() {
				w.WriteHeader(503)
			}
		}))
		t.Cleanup(s.Close)
		return s.URL
	}
	xtx, desk := serve(&xtxUp), serve(&deskUp)
	cfg := filepath.Join(t.TempDir(), "opencode.json")
	os.WriteFile(cfg, []byte(`{"provider":{"xtx":{"options":{"baseURL":"`+xtx+`"},"models":{"q":{}}},"desk":{"options":{"baseURL":"`+desk+`"},"models":{"g":{}}}}}`), 0644)
	t.Setenv("OPENCODE_CONFIG", cfg)
	for _, k := range []string{"OPENLOOP_MODEL_URL", "OPENLOOP_MODEL_PLAN", "OPENLOOP_MODEL_UX", "OPENLOOP_MODEL_REVIEW"} {
		t.Setenv(k, "")
	}
	oldL, oldW, oldP, oldB, oldD, oldI := ladder, modelWait, modelPoll, blind, modelDown, curIncrement
	defer func() {
		ladder, modelWait, modelPoll, blind, modelDown, curIncrement = oldL, oldW, oldP, oldB, oldD, oldI
		lastSessionErr = ""
	}()
	ladder, modelWait, modelPoll, blind, curIncrement = parseLadder("xtx/q"), 20*time.Millisecond, time.Millisecond, parseBlind("desk/g"), "M1 x"
	modelDown = map[string]time.Time{}
	log := logx.NewLogger(filepath.Join(t.TempDir(), "l"))
	want := func(what, m string) {
		t.Helper()
		if got := standIn("increment", "xtx/q", log); got != m {
			t.Fatalf("%s: runs on %s, want %s", what, got, m)
		}
	}
	deskUp.Store(true)
	want("down, and the project names no other model", "xtx/q")
	t.Setenv("OPENLOOP_MODEL_REVIEW", "desk/g")
	xtxUp.Store(true)
	want("both up", "xtx/q")
	xtxUp.Store(false)
	want("down", "desk/g")
	curIncrement = "[ux] play it"
	want("a play needs a model that sees", "xtx/q")
	curIncrement = "M1 x"
	xtxUp.Store(true)
	want("just back", "desk/g")
	modelDown[xtx] = time.Now().Add(-backAfter)
	want("back for a while", "xtx/q")
	xtxUp.Store(false)
	deskUp.Store(false)
	want("both down: wait for its own", "xtx/q")

	// through a real session: the server dies in the first one, answers again at once, and the next runs on the desk
	xtxUp.Store(true)
	deskUp.Store(true)
	modelDown = map[string]time.Time{}
	repo, _ := gitRepo(t)
	bin, ran := t.TempDir(), filepath.Join(t.TempDir(), "ran")
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	os.WriteFile(bin+"/opencode", []byte("#!/bin/sh\ncase \"$*\" in *--help*) exit 0;; esac\ncat >/dev/null\necho \"$*\" >> "+ran+"\n"+
		`case "$*" in *xtx/q*) echo '{"type":"error","error":{"type":"provider.transport","message":"socket closed"}}'; exit 1;; esac`+"\n"), 0755)
	first := runSession(repo, "increment", "xtx/q", "p", log)
	second := runSession(repo, "increment", "xtx/q", "p", log)
	b, _ := os.ReadFile(ran)
	l := strings.Split(strings.TrimSpace(string(b)), "\n")
	if first || !second || len(l) != 2 || !strings.Contains(l[0], "xtx/q") || !strings.Contains(l[1], "desk/g") {
		t.Fatalf("first ok %v, second ok %v, err %q, runs:\n%s", first, second, lastSessionErr, b)
	}
}
