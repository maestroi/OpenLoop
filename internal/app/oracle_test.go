package app

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"openloop/internal/logx"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFirstDiff(t *testing.T) {
	d := t.TempDir()
	a, b := filepath.Join(d, "a"), filepath.Join(d, "b")
	os.WriteFile(a, []byte("1\n2\n3\n4\n"), 0644)
	os.WriteFile(b, []byte("1\n2\nX\n4\n"), 0644)
	got, _ := firstDiff(a, b, 2)
	if !strings.Contains(got, "line 3") || !strings.Contains(got, "A: 3") || !strings.Contains(got, "B: X") || !strings.Contains(got, "  1\n  2") {
		t.Fatal(got)
	}
	os.WriteFile(b, []byte("1\n2\n3\n"), 0644)
	if got, _ = firstDiff(a, b, 1); !strings.Contains(got, "line 4") || !strings.Contains(got, "<end of file>") {
		t.Fatal(got)
	}
	os.WriteFile(b, []byte("1\n2\n3\n4\n"), 0644)
	if got, _ = firstDiff(a, b, 1); got != "identical (4 lines)" {
		t.Fatal(got)
	}
}

func TestFirstBad(t *testing.T) {
	c := []string{"a", "b", "c", "d", "e", "f"}
	if got := firstBad(c, func(s string) bool { return s < "d" }); got != "d" {
		t.Fatal(got)
	}
	if got := firstBad(c[:1], func(string) bool { return false }); got != "a" {
		t.Fatal(got)
	}
}

func TestReadChecksAndQueue(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(d+"/CHECKS.md", []byte("# Checks\nprose line\n- **foo**: `echo hi` shows hi\n- bad line\n- **baz** - `a | b`\n"), 0644)
	cs := readChecks(d)
	if len(cs) != 2 || cs[0].Name != "foo" || cs[0].Cmd != "echo hi" || cs[1].Name != "baz" || cs[1].Cmd != "a | b" {
		t.Fatalf("%+v", cs)
	}
	os.Remove(d + "/CHECKS.md")
	os.WriteFile(d+"/CHECKS.txt", []byte("# c\nbar|exit 1\n"), 0644)
	if cs = readChecks(d); len(cs) != 1 || cs[0].Name != "bar" || cs[0].Cmd != "exit 1" {
		t.Fatalf("old format: %+v", cs)
	}
	p := d + "/PLAN.md"
	os.WriteFile(p, []byte("- [x] done\n- [ ] first\n- [ ] second\n"), 0644)
	if !queueRegression(p, "foo", "- [ ] regression [foo]: x") || queueRegression(p, "foo", "- [ ] regression [foo]: x") {
		t.Fatal("queue must insert once")
	}
	got, _ := os.ReadFile(p)
	if string(got) != "- [x] done\n- [ ] regression [foo]: x\n- [ ] first\n- [ ] second\n" {
		t.Fatal(string(got))
	}
}

func TestRefHostOK(t *testing.T) {
	for h, want := range map[string]bool{"raw.githubusercontent.com": true, "chip8.gulrak.net": true, "8.8.8.8": true, "localhost": false, "nas.local": false,
		"169.254.169.254": false, "192.168.50.130": false, "10.0.0.1": false, "127.0.0.1": false, "100.64.0.1": false, "::1": false, "": false} {
		if refHostOK(h) != want {
			t.Errorf("refHostOK(%q) != %v", h, want)
		}
	}
	// a public name that resolves to the LAN is refused at connect time
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("secret")) }))
	defer srv.Close()
	if err := download(srv.URL+"/x.txt", t.TempDir()+"/x.txt"); err == nil || !strings.Contains(err.Error(), "not a public address") {
		t.Fatalf("download from 127.0.0.1: %v", err)
	}
}

func TestExecutable(t *testing.T) {
	for _, c := range []struct {
		name string
		head string
		want bool
	}{{"spec.md", "# CH", false}, {"rom.ch8", "\x00\xe0", false}, {"ref.png", "\x89PNG", false}, {"tool", "\x7fELF", true}, {"setup.exe", "", true},
		{"x.txt", "MZ\x90\x00", true}, {"run", "#!/b", true}, {"install.sh", "echo", true}, {"opcodes.json", "{\"a\"", false}, {"TST8080.COM", "\xc3\xab\x01", false}} {
		if executable(c.name, []byte(c.head)) != c.want {
			t.Errorf("executable(%q, %q) != %v", c.name, c.head, c.want)
		}
	}
}

func TestMaybeRegressFindsCulprit(t *testing.T) {
	d := t.TempDir()
	sh := func(args ...string) {
		c := exec.Command("git", append([]string{"-C", d}, args...)...)
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
	}
	sh("init", "-q")
	os.WriteFile(d+"/CHECKS.md", []byte("- **works**: `grep -qx ok state.txt`\n"), 0644)
	os.WriteFile(d+"/PLAN.md", []byte("- [ ] next\n"), 0644)
	os.WriteFile(d+"/state.txt", []byte("ok\n"), 0644)
	sh("add", "-A")
	sh("commit", "-qm", "good")
	l := logx.NewLogger(d + "/log")
	n := triageEvery
	maybeRegress(d, d+"/PLAN.md", &n, l) // records the pass
	for _, step := range []struct{ file, content, msg string }{{"x.txt", "1", "unrelated"}, {"state.txt", "broken\n", "breaks it"}, {"y.txt", "2", "later"}} {
		os.WriteFile(d+"/"+step.file, []byte(step.content), 0644)
		sh("add", "-A")
		sh("commit", "-qm", step.msg)
	}
	n = triageEvery
	maybeRegress(d, d+"/PLAN.md", &n, l)
	plan, _ := os.ReadFile(d + "/PLAN.md")
	if milestoneCheck(string(plan)) == "" {
		t.Fatalf("a regression item must carry a check the loop can run: %s", plan)
	}
	if !strings.HasPrefix(string(plan), "- [ ] regression [works]") || !strings.Contains(string(plan), `"breaks it"`) {
		t.Fatal(string(plan))
	}
}

func TestDownloadRefusesRedirectToDisallowedHost(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://169.254.169.254/x", http.StatusFound)
	}))
	defer srv.Close()
	// the first hop is already a non-public address; redirects to one are refused by the same dialer and by refHostOK
	if err := download(srv.URL, filepath.Join(t.TempDir(), "f")); err == nil || !strings.Contains(err.Error(), "not a public address") {
		t.Fatalf("got %v", err)
	}
}

func TestRefLineParsing(t *testing.T) {
	for l, want := range map[string][2]string{
		"- https://raw.githubusercontent.com/o/r/master/a.zip `a.zip` known-good traces": {"https://raw.githubusercontent.com/o/r/master/a.zip", "a.zip"},
		"- [Pan Docs](https://gbdev.io/pandocs/) the spec":                               {"https://gbdev.io/pandocs/", ""},
		"- https://sinclair.wiki.zxnet.co.uk/wiki/TAP_format: `.tap` blocks, flag":       {"https://sinclair.wiki.zxnet.co.uk/wiki/TAP_format", ""},
		"- https://w.org/48kreference.htm: the 48K memory map, as in `.sna`":             {"https://w.org/48kreference.htm", ""},
		"- https://e.org/c.zip `c.zip`: a game as `castawy.tap`":                         {"https://e.org/c.zip", "c.zip"},
	} {
		if u, n := refLine(l); u != want[0] || n != want[1] {
			t.Errorf("%q: got %q %q, want %q", l, u, n, want)
		}
	}
}

func TestEnsureGitignoreUntracksBuildOutput(t *testing.T) {
	d := t.TempDir()
	g := func(args ...string) {
		if out, err := exec.Command("git", append([]string{"-C", d}, args...)...).CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
	}
	g("init", "-q")
	os.MkdirAll(d+"/target/release", 0755)
	os.WriteFile(d+"/Cargo.toml", []byte("[package]\n"), 0644)
	os.WriteFile(d+"/target/release/app", []byte("bin"), 0644)
	os.WriteFile(d+"/main.rs", []byte("fn main(){}"), 0644)
	g("add", "-A")
	g("commit", "-qm", "init")
	ensureGitignore(d, logx.NewLogger(t.TempDir()+"/log"))
	if gi, _ := os.ReadFile(d + "/.gitignore"); !strings.Contains(string(gi), "/target") {
		t.Fatal(string(gi))
	}
	if out, _ := exec.Command("git", "-C", d, "ls-files").Output(); strings.Contains(string(out), "target/") || !strings.Contains(string(out), "main.rs") || !strings.Contains(string(out), ".gitignore") {
		t.Fatal(string(out))
	}
	if gitDirty(d) {
		t.Fatal("left the tree dirty")
	}
	ensureGitignore(d, logx.NewLogger(t.TempDir()+"/log")) // idempotent
	if out, _ := exec.Command("git", "-C", d, "log", "--oneline").Output(); strings.Count(string(out), "\n") != 2 {
		t.Fatal(string(out))
	}
}

func TestRefetchOnlyWhenReferencesChange(t *testing.T) {
	dir := t.TempDir()
	log := logx.NewLogger(dir + "/openloop.log")
	var seen time.Time
	refetchReferences(dir, &seen, log) // no REFERENCES.md: nothing happens
	if !seen.IsZero() {
		t.Fatal("no file, seen must stay zero")
	}
	os.WriteFile(dir+"/REFERENCES.md", []byte("# none yet\n"), 0644)
	refetchReferences(dir, &seen, log)
	first := seen
	if first.IsZero() {
		t.Fatal("a new REFERENCES.md must be picked up")
	}
	refetchReferences(dir, &seen, log)
	if !seen.Equal(first) {
		t.Fatal("unchanged file must not be fetched again")
	}
	later := first.Add(time.Hour)
	os.Chtimes(dir+"/REFERENCES.md", later, later)
	refetchReferences(dir, &seen, log)
	if !seen.Equal(later) {
		t.Fatal("a changed file must be fetched again")
	}
}

func TestReadChecksMilestoneTag(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(d+"/CHECKS.md", []byte("- **flags** (M4): `cmd1`\n- **logo**: `cmd2`\n- **hud** (M10/T1): `echo 'x' | cmd4`\n- flags-old | cmd3\n- run 22: m8 fails on\n  `grep -c '^version' ... | grep -q 3` is unsatisfiable\n"), 0644)
	got := readChecks(d)
	want := []check{{"flags", "cmd1", "M4"}, {"logo", "cmd2", ""}, {"hud", "echo 'x' | cmd4", "M10"}, {"flags-old", "cmd3", ""}}
	if len(got) != 4 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] || got[3] != want[3] {
		t.Fatalf("%+v", got)
	}
}

func TestTextifyRef(t *testing.T) {
	dir := t.TempDir()
	page := filepath.Join(dir, "page")
	long := strings.Repeat("word ", 20000) // one 100 KB line, like a saved GitHub page
	os.WriteFile(page, []byte("<!DOCTYPE html><html><head><style>x{}</style></head><body><script>var a=1;</script><h1>CHIP-8</h1><p>00E0 &amp; clear</p>"+long+"</body></html>"), 0644)
	textifyRef(page)
	b, _ := os.ReadFile(page)
	s := string(b)
	if strings.Contains(s, "<") || strings.Contains(s, "var a") || !strings.Contains(s, "00E0 & clear") || !strings.Contains(s, "CHIP-8") {
		t.Fatalf("not plain text: %.200q", s)
	}
	for _, l := range strings.Split(s, "\n") {
		if len(l) > refLineMax {
			t.Fatalf("line of %d bytes left", len(l))
		}
	}
	textifyRef(page) // idempotent
	if b2, _ := os.ReadFile(page); string(b2) != s {
		t.Fatal("second pass changed the file")
	}
	bin := filepath.Join(dir, "rom.ch8")
	raw := []byte{0x00, 0xe0, 0xa2, 0x2a, 0x60, 0x0c, 0x00, 0x00}
	os.WriteFile(bin, raw, 0644)
	textifyRef(bin)
	if b, _ := os.ReadFile(bin); !bytes.Equal(b, raw) {
		t.Fatal("binary changed")
	}
}

func TestTextifyRefHostileInput(t *testing.T) {
	if got := wrapLong("x"+strings.Repeat("\x80", 1000), 300); len(got) < 1001 { // continuation bytes only: must terminate
		t.Fatal("bytes lost")
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "secret")
	orig := strings.Repeat("a ", 400)
	os.WriteFile(target, []byte(orig), 0644)
	link := filepath.Join(dir, "ref")
	os.Symlink(target, link)
	textifyRef(link)
	if b, _ := os.ReadFile(target); string(b) != orig {
		t.Fatal("followed a symlink")
	}
}

func TestReadChecksAnyTag(t *testing.T) {
	text := "- **verify-gate** (pre-M1): `./verify.sh` — gate\n" +
		"- **m1** (harness part 1): `./checks/m1.sh` — end to end\n" +
		"- **fixb** (fix: `B:` with no disk): `cargo test fixb` — ok\n" +
		"- **pair** (M10/M11 fix): `x` — y\n" +
		"- **m1-conflict** (M11 note): m1.sh legs 5–6 | prose, not a check\n"
	var got []string
	for _, c := range parseChecks(text, true) {
		got = append(got, c.Name+"|"+c.Milestone+"|"+c.Cmd)
	}
	want := "verify-gate|M1|./verify.sh,m1||./checks/m1.sh,fixb||cargo test fixb,pair|M10|x"
	if strings.Join(got, ",") != want {
		t.Errorf("got  %s\nwant %s", strings.Join(got, ","), want)
	}
}

func TestEnvDuration(t *testing.T) {
	t.Setenv("OPENLOOP_T_DUR", "20m")
	if d := envDuration("OPENLOOP_T_DUR", time.Minute); d != 20*time.Minute {
		t.Fatal(d)
	}
	t.Setenv("OPENLOOP_T_DUR", "junk")
	if d := envDuration("OPENLOOP_T_DUR", time.Minute); d != time.Minute {
		t.Fatal(d)
	}
}

func TestParallelPassesKeepsFailuresForTheSerialRun(t *testing.T) {
	repo := t.TempDir()
	os.Mkdir(filepath.Join(repo, ".git"), 0755)
	cs := []check{{Name: "a", Cmd: "true"}, {Name: "b", Cmd: "false"}, {Name: "c", Cmd: "sleep 0.2"}}
	if got := parallelPasses(repo, "h", cs, nil); len(got) != 0 {
		t.Fatal("serial by default", got)
	}
	t.Setenv("OPENLOOP_GATE_JOBS", "3")
	got := parallelPasses(repo, "h", cs, nil)
	if !got["a\x00true"] || got["b\x00false"] || !got["c\x00sleep 0.2"] {
		t.Fatal(got)
	}
	for _, r := range readCheckRuns(repo, 10) {
		if !r.Pass {
			t.Fatal("a parallel failure must not be recorded", r)
		}
	}
}

func TestChecksThatShareAPortTakeTurns(t *testing.T) {
	repo := t.TempDir()
	os.Mkdir(filepath.Join(repo, ".git"), 0755)
	os.Mkdir(filepath.Join(repo, "checks"), 0755)
	// mkdir is the port: a second one at the same time fails
	script := func(name, port, lock string) check {
		os.WriteFile(filepath.Join(repo, "checks", name+".sh"), []byte("PORT=${PORT:-"+port+"}\nmkdir "+lock+" || exit 1\nsleep 0.3\nrmdir "+lock+"\n"), 0755)
		return check{Name: name, Cmd: "sh checks/" + name + ".sh"}
	}
	cs := []check{script("a", "8941", "one"), script("b", "8941", "one"), script("c", "8941", "one"), script("d", "8950", "two"), script("e", "8951", "three")}
	t.Setenv("OPENLOOP_GATE_JOBS", "4")
	if got := parallelPasses(repo, "h", cs, nil); len(got) != 5 {
		t.Fatal("checks on one port ran together", got)
	}
	for cmd, want := range map[string]string{
		"sh checks/a.sh":                              "port 8941",
		"PORT=8991; x $((PORT+1000))":                 "port 8991,port 9991",
		"curl http://localhost:8995/api":              "port 8995",
		"./app serve & curl $URL":                     "a server",
		"x >/tmp/opencode/g4.json; ls /tmp/opencode/": "/tmp/opencode/g4.json",
		"go test ./internal/sim -run TestX":           "",
	} {
		if got := strings.Join(sharedThings(repo, cmd), ","); got != want {
			t.Errorf("%s: %q, want %q", cmd, got, want)
		}
	}
}
