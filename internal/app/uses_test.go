package app

import (
	"encoding/json"
	"openloop/internal/logx"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func usesFixture(t *testing.T, ghScript string) (repo, downloadCount string, log *logx.Logger) {
	t.Helper()
	root := t.TempDir()
	repo = filepath.Join(root, "repo")
	proj := filepath.Join(root, "projects")
	os.MkdirAll(repo, 0755)
	os.MkdirAll(proj, 0755)

	git := func(args ...string) {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "core.hooksPath=/dev/null"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	git("init", "-q", "-b", "openloop/2026-01-01-r1")
	os.WriteFile(filepath.Join(repo, "README"), []byte("init\n"), 0644)
	git("add", "-A")
	git("commit", "-qm", "init")

	os.WriteFile(filepath.Join(proj, "chip.env"), []byte("PROJECT_REMOTE_URL=git@github.com:o/chip.git\n"), 0600)
	downloadCount = filepath.Join(root, "download-count")
	os.WriteFile(downloadCount, nil, 0644)

	gh := filepath.Join(root, "gh")
	if err := os.WriteFile(gh, []byte(ghScript), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root+":"+os.Getenv("PATH"))
	t.Setenv("OPENLOOP_PROJECTS_DIR", proj)
	t.Setenv("OPENLOOP_USES", "chip")
	t.Setenv("OPENLOOP_REMOTE", "none")

	log = logx.NewLogger(filepath.Join(root, "openloop.log"))
	t.Cleanup(func() { log.Close() })
	return repo, downloadCount, log
}

func TestRefreshToolsNoRelease(t *testing.T) {
	repo, _, log := usesFixture(t, "#!/bin/sh\n"+
		"case \" $* \" in\n"+
		"*\" release view \"*) exit 1 ;;\n"+
		"*) echo 'unexpected gh:' \"$*\" >&2; exit 1 ;;\n"+
		"esac\n")
	refreshTools(repo, log)
	b, _ := os.ReadFile(repo + "/TOOLS.md")
	if !strings.Contains(string(b), "chip: no release yet") {
		t.Fatal(string(b))
	}
}

func TestRefreshToolsDownloads(t *testing.T) {
	repo, countPath, log := usesFixture(t, "")
	script := "#!/bin/sh\n" +
		"case \" $* \" in\n" +
		"*\" release view \"*) echo 'v0.2.0' ;;\n" +
		"*\" release download v0.2.0 \"*)\n" + // pinned to the tag it looked up (OL-25)
		"  dir=\"\"\n" +
		"  prev=\"\"\n" +
		"  for a in \"$@\"; do\n" +
		"    if [ \"$prev\" = \"-D\" ]; then dir=\"$a\"; fi\n" +
		"    prev=\"$a\"\n" +
		"  done\n" +
		"  mkdir -p \"$dir\"\n" +
		"  printf 'bin' > \"$dir/chip-linux-x86_64\"\n" +
		"  printf 'readme' > \"$dir/README.md\"\n" +
		"  echo 1 >> '" + countPath + "'\n" +
		"  ;;\n" +
		"*) echo 'unexpected gh:' \"$*\" >&2; exit 1 ;;\n" +
		"esac\n"
	gh := filepath.Join(filepath.Dir(countPath), "gh")
	if err := os.WriteFile(gh, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}

	refreshTools(repo, log)
	b, _ := os.ReadFile(repo + "/TOOLS.md")
	if !strings.Contains(string(b), "chip v0.2.0: .git/openloop-tools/chip/") {
		t.Fatal(string(b))
	}
	bin := filepath.Join(repo, ".git/openloop-tools/chip/chip-linux-x86_64")
	if _, err := os.Stat(bin); err != nil {
		t.Fatal(err)
	}
	c1, _ := os.ReadFile(countPath)
	if n := strings.Count(string(c1), "1"); n != 1 {
		t.Fatalf("download count after first call: %d (%q)", n, c1)
	}

	refreshTools(repo, log)
	c2, _ := os.ReadFile(countPath)
	if n := strings.Count(string(c2), "1"); n != 1 {
		t.Fatalf("second call should skip download; count=%d (%q)", n, c2)
	}
}

func TestRefreshToolsNoLinuxBinary(t *testing.T) {
	repo, countPath, log := usesFixture(t, "")
	script := "#!/bin/sh\n" +
		"case \" $* \" in\n" +
		"*\" release view \"*) echo 'v0.3.0' ;;\n" +
		"*\" release download \"*)\n" +
		"  dir=\"\"\n" +
		"  prev=\"\"\n" +
		"  for a in \"$@\"; do\n" +
		"    if [ \"$prev\" = \"-D\" ]; then dir=\"$a\"; fi\n" +
		"    prev=\"$a\"\n" +
		"  done\n" +
		"  mkdir -p \"$dir\"\n" +
		"  printf 'readme' > \"$dir/README.md\"\n" +
		"  echo 1 >> '" + countPath + "'\n" +
		"  ;;\n" +
		"*) echo 'unexpected gh:' \"$*\" >&2; exit 1 ;;\n" +
		"esac\n"
	gh := filepath.Join(filepath.Dir(countPath), "gh")
	if err := os.WriteFile(gh, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}

	refreshTools(repo, log)
	b, _ := os.ReadFile(repo + "/TOOLS.md")
	if !strings.Contains(string(b), "chip v0.3.0: download failed (no linux binary)") {
		t.Fatal(string(b))
	}
	if strings.Contains(string(b), "no release yet") {
		t.Fatal("must not say no release yet when a tag exists:", string(b))
	}
	ver := filepath.Join(repo, ".git/openloop-tools/chip/VERSION")
	if _, err := os.Stat(ver); err == nil {
		t.Fatal("VERSION must not be written without a linux binary")
	}

	refreshTools(repo, log)
	c, _ := os.ReadFile(countPath)
	if n := strings.Count(string(c), "1"); n != 2 {
		t.Fatalf("should retry download when VERSION was not pinned; count=%d", n)
	}
}

func TestRefreshToolsKeepsPriorOnFailedUpgrade(t *testing.T) {
	repo, countPath, log := usesFixture(t, "")
	dir := filepath.Join(repo, ".git/openloop-tools/chip")
	os.MkdirAll(dir, 0755)
	os.WriteFile(filepath.Join(dir, "VERSION"), []byte("v0.1.0\n"), 0644)
	os.WriteFile(filepath.Join(dir, "chip-linux-x86_64"), []byte("old\n"), 0755)

	script := "#!/bin/sh\n" +
		"case \" $* \" in\n" +
		"*\" release view \"*) echo 'v0.2.0' ;;\n" +
		"*\" release download \"*)\n" +
		"  dir=\"\"\n" +
		"  prev=\"\"\n" +
		"  for a in \"$@\"; do\n" +
		"    if [ \"$prev\" = \"-D\" ]; then dir=\"$a\"; fi\n" +
		"    prev=\"$a\"\n" +
		"  done\n" +
		"  mkdir -p \"$dir\"\n" +
		"  printf 'readme' > \"$dir/README.md\"\n" +
		"  echo 1 >> '" + countPath + "'\n" +
		"  ;;\n" +
		"*) echo 'unexpected gh:' \"$*\" >&2; exit 1 ;;\n" +
		"esac\n"
	gh := filepath.Join(filepath.Dir(countPath), "gh")
	if err := os.WriteFile(gh, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}

	refreshTools(repo, log)
	b, _ := os.ReadFile(repo + "/TOOLS.md")
	if !strings.Contains(string(b), "chip v0.1.0: .git/openloop-tools/chip/chip-linux-x86_64") {
		t.Fatal(string(b))
	}
	ver, _ := os.ReadFile(filepath.Join(dir, "VERSION"))
	if strings.TrimSpace(string(ver)) != "v0.1.0" {
		t.Fatalf("VERSION should stay on prior good tag, got %q", ver)
	}
}

// upstreamFixture makes repos a and b; chip.env points REPO at b; OPENLOOP_USES=chip.
func upstreamFixture(t *testing.T) (a, b, logPath string, log *logx.Logger) {
	t.Helper()
	root := t.TempDir()
	a = filepath.Join(root, "a")
	b = filepath.Join(root, "b")
	proj := filepath.Join(root, "projects")
	os.MkdirAll(a, 0755)
	os.MkdirAll(b, 0755)
	os.MkdirAll(proj, 0755)

	gitInit := func(repo string) {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "core.hooksPath=/dev/null"}, "init", "-q", "-b", "openloop/2026-01-01-r1")...).CombinedOutput()
		if err != nil {
			t.Fatalf("git init %s: %s", repo, out)
		}
		os.WriteFile(filepath.Join(repo, "README"), []byte("init\n"), 0644)
		out, err = exec.Command("git", "-C", repo, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "core.hooksPath=/dev/null", "add", "-A").CombinedOutput()
		if err != nil {
			t.Fatalf("git add %s: %s", repo, out)
		}
		out, err = exec.Command("git", "-C", repo, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "core.hooksPath=/dev/null", "commit", "-qm", "init").CombinedOutput()
		if err != nil {
			t.Fatalf("git commit %s: %s", repo, out)
		}
	}
	gitInit(a)
	gitInit(b)

	os.WriteFile(filepath.Join(proj, "chip.env"), []byte("REPO="+b+"\n"), 0600)
	t.Setenv("OPENLOOP_PROJECTS_DIR", proj)
	t.Setenv("OPENLOOP_USES", "chip")
	t.Setenv("OPENLOOP_REMOTE", "none")

	logPath = filepath.Join(root, "openloop.log")
	log = logx.NewLogger(logPath)
	t.Cleanup(func() { log.Close() })
	return a, b, logPath, log
}

func TestFileUpstream(t *testing.T) {
	a, b, _, log := upstreamFixture(t)
	line := "- [ ] chip: 8XY6 shifts wrong | repro: chip8 t.ch8 | expected: V0=2 | got: V0=4\n"
	os.WriteFile(filepath.Join(a, "UPSTREAM.md"), []byte(line), 0644)

	if n := fileUpstream(a, log); n != 1 {
		t.Fatal(n)
	}
	ents, err := os.ReadDir(b + "/.git/openloop-inbox")
	if err != nil || len(ents) != 1 {
		t.Fatalf("inbox ents=%v err=%v", ents, err)
	}
	raw, _ := os.ReadFile(filepath.Join(b, ".git/openloop-inbox", ents[0].Name()))
	var it inboxItem
	if err := json.Unmarshal(raw, &it); err != nil {
		t.Fatal(err)
	}
	if it.Kind != "bug" || it.ID != "normal" {
		t.Fatalf("kind/id: %+v", it)
	}
	if !strings.HasPrefix(it.Text, "from project a: 8XY6 shifts wrong") {
		t.Fatalf("text: %q", it.Text)
	}

	up, _ := os.ReadFile(filepath.Join(a, "UPSTREAM.md"))
	s := strings.TrimSpace(string(up))
	if !strings.HasPrefix(s, "- [~] chip:") {
		t.Fatalf("expected [~] mark: %q", s)
	}
	today := time.Now().Format("2006-01-02")
	if !strings.HasSuffix(s, "-> filed "+today) {
		t.Fatalf("expected filed date suffix: %q", s)
	}

	if n := fileUpstream(a, log); n != 0 {
		t.Fatalf("second call should file nothing, got %d", n)
	}
}

func TestFileUpstreamUnknownProject(t *testing.T) {
	a, _, logPath, log := upstreamFixture(t)
	line := "- [ ] other: x | repro: r | expected: e | got: g\n"
	os.WriteFile(filepath.Join(a, "UPSTREAM.md"), []byte(line), 0644)

	if n := fileUpstream(a, log); n != 0 {
		t.Fatal(n)
	}
	up, _ := os.ReadFile(filepath.Join(a, "UPSTREAM.md"))
	if string(up) != line {
		t.Fatalf("line should be unchanged: %q", up)
	}
	lb, _ := os.ReadFile(logPath)
	if !strings.Contains(string(lb), "other") {
		t.Fatalf("expected a log line about unknown project, got %q", lb)
	}
}

func TestFileUpstreamCap(t *testing.T) {
	a, b, _, log := upstreamFixture(t)
	body := "" +
		"- [~] chip: one | repro: r | expected: e | got: g -> filed 2026-01-01\n" +
		"- [~] chip: two | repro: r | expected: e | got: g -> filed 2026-01-02\n" +
		"- [~] chip: three | repro: r | expected: e | got: g -> filed 2026-01-03\n" +
		"- [ ] chip: four | repro: r | expected: e | got: g\n"
	os.WriteFile(filepath.Join(a, "UPSTREAM.md"), []byte(body), 0644)

	if n := fileUpstream(a, log); n != 0 {
		t.Fatal(n)
	}
	if _, err := os.Stat(b + "/.git/openloop-inbox"); err == nil {
		ents, _ := os.ReadDir(b + "/.git/openloop-inbox")
		if len(ents) != 0 {
			t.Fatalf("cap should block filing: %v", ents)
		}
	}
	up, _ := os.ReadFile(filepath.Join(a, "UPSTREAM.md"))
	if !strings.Contains(string(up), "- [ ] chip: four") {
		t.Fatalf("open line must stay: %q", up)
	}
}

func TestFileUpstreamTitleDedupePerProject(t *testing.T) {
	a, chipRepo, _, log := upstreamFixture(t)
	root := filepath.Dir(a)
	emu := filepath.Join(root, "emu")
	os.MkdirAll(emu, 0755)
	out, err := exec.Command("git", "-C", emu, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "core.hooksPath=/dev/null", "init", "-q", "-b", "openloop/2026-01-01-r1").CombinedOutput()
	if err != nil {
		t.Fatalf("git init emu: %s", out)
	}
	os.WriteFile(filepath.Join(emu, "README"), []byte("init\n"), 0644)
	exec.Command("git", "-C", emu, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "core.hooksPath=/dev/null", "add", "-A").Run()
	exec.Command("git", "-C", emu, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "core.hooksPath=/dev/null", "commit", "-qm", "init").Run()

	proj := os.Getenv("OPENLOOP_PROJECTS_DIR")
	os.WriteFile(filepath.Join(proj, "emu.env"), []byte("REPO="+emu+"\n"), 0600)
	t.Setenv("OPENLOOP_USES", "chip,emu")

	body := "" +
		"- [~] chip: same title | repro: r | expected: e | got: g -> filed 2026-01-01\n" +
		"- [ ] emu: same title | repro: r | expected: e | got: g\n"
	os.WriteFile(filepath.Join(a, "UPSTREAM.md"), []byte(body), 0644)

	if n := fileUpstream(a, log); n < 1 {
		t.Fatalf("same title on a different used project must file, got %d", n)
	}
	ents, err := os.ReadDir(emu + "/.git/openloop-inbox")
	if err != nil || len(ents) != 1 {
		t.Fatalf("emu inbox: ents=%v err=%v", ents, err)
	}
	raw, _ := os.ReadFile(filepath.Join(emu, ".git/openloop-inbox", ents[0].Name()))
	var it inboxItem
	if err := json.Unmarshal(raw, &it); err != nil {
		t.Fatal(err)
	}
	if it.Kind != "bug" || !strings.Contains(it.Text, "same title") {
		t.Fatalf("emu inbox item: %+v", it)
	}
	if _, err := os.Stat(chipRepo + "/.git/openloop-inbox"); err == nil {
		if c, _ := os.ReadDir(chipRepo + "/.git/openloop-inbox"); len(c) != 0 {
			t.Fatalf("chip must not get a new filing: %v", c)
		}
	}
	up, _ := os.ReadFile(filepath.Join(a, "UPSTREAM.md"))
	if !strings.Contains(string(up), "- [~] emu: same title") {
		t.Fatalf("emu line should be marked filed: %q", up)
	}
}

func TestLoopToolsBlockInToolsMD(t *testing.T) {
	repo := t.TempDir()
	os.WriteFile(filepath.Join(repo, "TOOLS.md"), []byte("# TOOLS.md\n\nmine\n"), 0644)
	os.WriteFile(filepath.Join(repo, "GOAL.md"), []byte("A Z80 core\n"), 0644)
	if !rewriteToolsBlock(repo, loopToolsBegin, loopToolsEnd, loopToolsBlock(repo)) {
		t.Fatal("block not written")
	}
	if rewriteToolsBlock(repo, loopToolsBegin, loopToolsEnd, loopToolsBlock(repo)) {
		t.Fatal("rewrite of the same block changed the file")
	}
	b, _ := os.ReadFile(filepath.Join(repo, "TOOLS.md"))
	for _, w := range []string{"mine", " play ", " look ", " gate`", " sst "} {
		if !strings.Contains(string(b), w) {
			t.Fatalf("TOOLS.md lacks %q:\n%s", w, b)
		}
	}
	os.WriteFile(filepath.Join(repo, "GOAL.md"), []byte("A CHIP-8 emulator\n"), 0644)
	if strings.Contains(loopToolsBlock(repo), " sst ") {
		t.Fatal("sst listed for a non-Z80 goal")
	}
}
