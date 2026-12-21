package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Real qwen8080 command lines (2026-12-14): the shapes keep how the program is driven and drop plumbing and heredoc bodies.
func TestCommandShapes(t *testing.T) {
	for cmd, want := range map[string][]string{
		"tmux kill-session -t uxd 2>/dev/null; tmux new-session -d -s uxd -x 100 -y 40 'exec bash'; ./target/release/i8080 mkdisk --force /tmp/x.img >/dev/null; tmux send-keys -t uxd 'E'; sleep 1; tmux capture-pane -p -t uxd | grep -n '.'": {"tmux kill-session", "tmux new-session", "tmux send-keys", "sleep", "tmux capture-pane"},
		"cd /home/openloop/openloop-projects/qwen8080 && python3 - <<'EOF'\nimport re\nfor f in open('PLAN.md'): print(f)\nEOF":                                                                                                                 {"python3 -"},
		"timeout 20 python3 checks/pty_drive.py /tmp/c.txt 10 -- ./target/release/i8080 boot":                                                                                                                                                   {"python3 checks/pty_drive.py"},
		"cargo build --release 2>&1 | tail -3 && /home/openloop/.local/bin/openloop gate 2>&1 | tail -40":                                                                                                                                       {"openloop gate"},
		"./checks/z03.sh && git add -A && git commit -qm x":                                                                                                                                                                                     nil,
	} {
		if got := commandShapes(cmd); !reflect.DeepEqual(got, want) {
			t.Errorf("%.60q: got %q, want %q", cmd, got, want)
		}
	}
}

// The lead gets the digest only on a longer run, and only shapes seen in several sessions.
func TestToolDigest(t *testing.T) {
	repo := t.TempDir()
	os.MkdirAll(filepath.Join(repo, ".git"), 0755)
	for s := 0; s < 4; s++ {
		recordCommands(repo, "increment", "ses"+string(rune('a'+s)), []string{"tmux send-keys -t ui q; sleep 1", "python3 - <<'EOF'\nx\nEOF"})
	}
	recordCommands(repo, "qa", "sesz", []string{"perl -e 1"})
	if toolDigest(repo) != "" {
		t.Fatal("a short run (no closed items) pays nothing")
	}
	os.WriteFile(filepath.Join(repo, "PLAN.md"), []byte("# plan\n"+strings.Repeat("- [x] M done\n", toolDigestAfter)), 0644)
	d := toolDigest(repo)
	for _, want := range []string{"`tmux send-keys`: 4 calls in 4 sessions", "`sleep`", "`python3 -`", "tool:", "tools/"} {
		if !strings.Contains(d, want) {
			t.Errorf("digest lacks %q:\n%s", want, d)
		}
	}
	if strings.Contains(d, "perl") {
		t.Error("a shape seen in one session is not a tool candidate")
	}
}

func TestSlowChecksDigest(t *testing.T) {
	repo, _ := gitRepo(t)
	os.WriteFile(repo+"/CHECKS.md", []byte("- **zex** (M3): `./checks/zex.sh`\n- **quick** (M1): `true`\n"), 0644)
	if slowChecksDigest(repo) != "" {
		t.Fatal("digest without timed runs")
	}
	appendCheckRun(repo, checkRun{Check: "quick", Time: 1, Pass: true, Secs: 2})
	appendCheckRun(repo, checkRun{Check: "zex", Time: 1, Pass: true, Secs: 60})
	if slowChecksDigest(repo) != "" {
		t.Fatal("digest for a round under the minimum")
	}
	appendCheckRun(repo, checkRun{Check: "zex", Time: 2, Pass: true, Secs: 700})
	d := slowChecksDigest(repo)
	for _, w := range []string{"`zex` 11m", "`quick` <1m", "without making it weaker", "Never drop or loosen"} {
		if !strings.Contains(d, w) {
			t.Fatalf("digest lacks %q:\n%s", w, d)
		}
	}
	if strings.Index(d, "`zex`") > strings.Index(d, "`quick`") {
		t.Fatal("slowest first")
	}
}

// The shapes are qwen8080's sp07 (names in a list, run through $1), its sw01 (a prefix and $i) and OpenEmergence's
// donegate (paths written out); a comment, a check's own name in its messages and a shared helper are no re-run.
func TestNestedChecks(t *testing.T) {
	repo, _ := gitRepo(t)
	os.MkdirAll(repo+"/checks", 0755)
	for name, body := range map[string]string{
		"sp07.sh":  "# also covers z09\ngates=\"sw01 m01 \\\nm08-fixed\"\nrun() { \"$wt/checks/$1.sh\"; }\nfor g in $gates; do run $g; done\n",
		"sw01.sh":  "for i in 01 02; do \"$REPO_DIR/checks/cpm$i.sh\" || exit 1; done\n",
		"wrap.sh":  "sh checks/m01.sh && ./checks/fetch.sh\n",
		"gate.sh":  "openloop gate\n",
		"m01.sh":   "# like checks/cpm01.sh\n./checks/fetch.sh\necho 'checks/m01.sh: PASS'\npython3 checks/png.py $1\n",
		"cpm01.sh": "true\n", "cpm02.sh": "true\n", "m08-fixed.sh": "true\n", "z09.sh": "true\n", "fetch.sh": "true\n",
		"test_m01.py": "GATE = 'checks/m01.sh'\n",
	} {
		os.WriteFile(repo+"/checks/"+name, []byte(body), 0755)
	}
	md := "- **fetch** (M1): `./checks/fetch.sh --check`\n"
	for _, n := range []string{"sp07", "sw01", "wrap", "gate", "m01", "cpm01", "cpm02", "m08-fixed", "z09"} {
		md += "- **" + n + "** (M1): `sh ./checks/" + n + ".sh`\n"
	}
	md += "- **t** (M1): `python3 checks/test_m01.py`\n"
	os.WriteFile(repo+"/CHECKS.md", []byte(md), 0644)
	got := strings.Join(nestedChecks(repo), "; ")
	want := "`checks/sp07.sh` re-runs 3 (m01.sh, m08-fixed.sh, sw01.sh); `checks/sw01.sh` re-runs 2 (cpm01.sh, cpm02.sh); " +
		"`checks/wrap.sh` re-runs 1 (m01.sh); `checks/gate.sh` re-runs all of them (openloop gate)"
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	appendCheckRun(repo, checkRun{Check: "sp07", Time: 1, Pass: true, Secs: 700})
	if d := slowChecksDigest(repo); !strings.Contains(d, want) || !strings.Contains(d, "not weakening") {
		t.Fatalf("the lead is not told:\n%s", d)
	}
}

func TestVerifyOnlyRe(t *testing.T) {
	for cmd, want := range map[string]bool{"./verify.sh": true, "./verify.sh && echo $?": true, "sh ./verify.sh": true, "./verify.sh && cargo run": false, "./checks/cpm01.sh": false} {
		if verifyOnlyRe.MatchString(cmd) != want {
			t.Errorf("%q: want %v", cmd, want)
		}
	}
}

func TestRecordedChecksDigest(t *testing.T) {
	dir := t.TempDir()
	exec.Command("git", "-C", dir, "init", "-q", "-b", "main").Run()
	os.WriteFile(filepath.Join(dir, "CHECKS.md"), []byte("- **ok**: `true`\n- **bad**: `false`\n- **new**: `true`\n"), 0644)
	if d := recordedChecksDigest(dir); d != "" {
		t.Fatalf("no runs yet: %q", d)
	}
	appendCheckRun(dir, checkRun{Check: "ok", Pass: true, Time: time.Now().Unix()})
	appendCheckRun(dir, checkRun{Check: "bad", Tail: "x\nwrong output", Time: time.Now().Unix()})
	d := recordedChecksDigest(dir)
	for _, want := range []string{"1 pass", "`bad` (", "wrong output", "never run: `new`", "never loop over the checks"} {
		if !strings.Contains(d, want) {
			t.Fatalf("missing %q in %q", want, d)
		}
	}
}
