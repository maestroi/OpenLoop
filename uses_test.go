package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func usesFixture(t *testing.T, ghScript string) (repo, downloadCount string, log *logger) {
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

	log = newLogger(filepath.Join(root, "openloop.log"))
	t.Cleanup(func() { log.close() })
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
		"*\" release download \"*)\n" +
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
