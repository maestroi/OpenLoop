package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A NOP-only core: pc+1, r+1, everything else unchanged. It passes the NOP file and fails INC A at the first case.
const nopAdapter = `import sys, json
for line in sys.stdin:
    c = json.loads(line)["initial"]
    c["pc"] = (c["pc"] + 1) & 0xffff
    c["r"] = (c["r"] & 0x80) | ((c["r"] + 1) & 0x7f)
    c.pop("wz", None)
    print(json.dumps(c), flush=True)
`

func TestSSTFindsTheFirstWrongCase(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not installed")
	}
	dir := t.TempDir()
	mk := func(name string, a0, a1, f1, code int) string {
		return fmt.Sprintf(`{"name": %q, "initial": {"pc": 256, "sp": 0, "a": %d, "f": 0, "r": 5, "wz": 0, "ram": [[256, %d]]}, `+
			`"final": {"pc": 257, "sp": 0, "a": %d, "f": %d, "r": 6, "wz": 9, "ram": [[256, %d]]}, "ports": []}`, name, a0, code, a1, f1, code)
	}
	os.WriteFile(filepath.Join(dir, "00.json"), []byte("["+mk("00 0000", 7, 7, 0, 0)+","+mk("00 0001", 9, 9, 0, 0)+"]"), 0644)
	os.WriteFile(filepath.Join(dir, "3c.json"), []byte("["+mk("3C 0000", 0x0f, 0x10, 0x10, 0x3c)+"]"), 0644)
	ad := filepath.Join(dir, "ad.py")
	os.WriteFile(ad, []byte(nopAdapter), 0644)

	var out bytes.Buffer
	if code := sst([]string{"--set", dir, "--op", "00", "--", "python3", ad}, &out); code != 0 {
		t.Fatalf("NOP must pass, got %d:\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), "not compared") || !strings.Contains(out.String(), "wz") {
		t.Errorf("a key the adapter does not report must be listed:\n%s", out.String())
	}
	out.Reset()
	code := sst([]string{"--set", dir, "--op", "3c", "--", "python3", ad}, &out)
	o := out.String()
	if code != 1 || !strings.Contains(o, `FAIL 3c case "3C 0000"`) || !strings.Contains(o, "a: want 0x10 got 0xf") || !strings.Contains(o, "(differ: H)") {
		t.Fatalf("want the INC A case with a and the H flag named, got %d:\n%s", code, o)
	}
	out.Reset()
	if code := sst([]string{"--set", dir, "--all", "--", "python3", ad}, &out); code != 1 || !strings.Contains(out.String(), "2/3 cases pass in 2 files, 1 files fail") {
		t.Fatalf("--all summary wrong, got %d:\n%s", code, out.String())
	}
	out.Reset()
	if code := sst([]string{"--set", dir, "--op", "dd 09", "--", "python3", ad}, &out); code != 2 || !strings.Contains(out.String(), "no test file") {
		t.Fatalf("an unknown opcode is bad usage, got %d:\n%s", code, out.String())
	}
}

func TestSSTNoteOnlyForZ80Goals(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "GOAL.md"), []byte("# CHIP-8 emulator\n"), 0644)
	if sstNote(dir) != "" {
		t.Fatal("a non-Z80 goal must not pay for the sst note")
	}
	os.WriteFile(filepath.Join(dir, "GOAL.md"), []byte("# Add a Z80 core (`--cpu z80`)\n"), 0644)
	if !strings.Contains(sstNote(dir), " sst --op") {
		t.Fatal("a Z80 goal must name sst")
	}
}

// OL-30: an adapter answering `{}` passed every case, and an adapter error (exit 2) read as zero failing files.
func TestSSTIncompleteEvidenceIsNotAPass(t *testing.T) {
	c := sstCase{Final: map[string]json.RawMessage{"a": json.RawMessage("1"), "ram": json.RawMessage("[[0,1]]")}}
	if d := sstCompare(c, map[string]json.RawMessage{}, map[string]bool{}); len(d) == 0 {
		t.Fatal("an empty adapter answer passed")
	}
	if d := sstCompare(c, map[string]json.RawMessage{"a": json.RawMessage(`"x"`)}, map[string]bool{}); len(d) == 0 {
		t.Fatal("a malformed number passed")
	}
	if l := suiteLines("sst: 00.json case \"00 0000\": adapter died\n"); l != nil {
		t.Fatalf("an adapter error is no suite result: %v", l)
	}
	if l := suiteLines("FAIL ed_b0 0/10  first: x\nsst: 90/100 cases pass in 10 files, 1 files fail\n"); len(l) != 2 {
		t.Fatalf("a complete run: %v", l)
	}
}
