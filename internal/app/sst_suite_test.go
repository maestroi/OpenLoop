package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// qwen8080's TOOLS.md: a usage line with a placeholder adapter, a build line, a real run line with --op.
func TestSuiteCommandFromTools(t *testing.T) {
	repo := t.TempDir()
	tools := "- `openloop sst [--all] [--op NAME]... -- ADAPTER`: usage\n" +
		"- Run (build first: `cargo build --release -p i8080-core --example sst_adapter`):\n" +
		"  `/x/openloop sst --set z80 --all --op \"ed 4a\" -- ./target/release/examples/sst_adapter`\n"
	os.WriteFile(filepath.Join(repo, "TOOLS.md"), []byte(tools), 0644)
	got := suiteCommand(repo)
	want := "cargo build --release -p i8080-core --example sst_adapter >/dev/null 2>&1 && " + selfExe() + " sst --set z80 --all -- ./target/release/examples/sst_adapter"
	if got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	if strings.Contains(got, "--op") {
		t.Fatal("the whole suite must not keep --op")
	}
	os.WriteFile(filepath.Join(repo, "TOOLS.md"), []byte("no adapter here\n"), 0644)
	if c := suiteCommand(repo); c != "" {
		t.Fatalf("no adapter should give no command, got %q", c)
	}
}
