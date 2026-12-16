package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// A shell stand-in for the game: the four checks must tell a clean game from one with run F's two defects.
const fakeGame = `#!/bin/bash
case "$1" in
  --level) if [ -n "$LEVEL0_BUG" ]; then :; else echo "qwenban: level 0 out of range 1-100"; exit 1; fi ;;
  --*) echo "qwenban: unknown flag $1"; exit 1 ;;
esac
printf '\033[?1049h\033[2J\033[Hlevel list\r\n'
lvl=1
while IFS= read -rsn1 k; do
  case "$k" in
    q) printf '\033[?1049l'; exit 0 ;;
    '') printf 'Level %d/100  moves 0\r\n' $lvl ;;
    $'\e') read -rsn2 -t 0.2 rest
      case "$rest" in
        '[B') lvl=$((lvl+1)) ;;
        '[A') [ -n "$FLICKER" ] && printf '\033[2J'; printf '\033[5;1Hmoved' ;;
        *) printf '\033[2J\033[Hlevel list\r\n' ;;
      esac ;;
  esac
done
`

func TestUXQwenban(t *testing.T) {
	for _, tool := range []string{"script", "tmux", "bash"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " not installed")
		}
	}
	bin := filepath.Join(t.TempDir(), "qwenban")
	os.WriteFile(bin, []byte(fakeGame), 0755)
	if p, of, failed := uxQwenban(bin); p != of || of != 4 {
		t.Fatalf("clean game: %d/%d, failed %s", p, of, failed)
	}
	// the game gets a bare environment, so a wrapper switches the defects on
	os.WriteFile(bin, []byte("#!/bin/bash\nFLICKER=1 LEVEL0_BUG=1 exec "+bin+".real \"$@\"\n"), 0755)
	os.WriteFile(bin+".real", []byte(fakeGame), 0755)
	if _, _, failed := uxQwenban(bin); failed != "level-0-one-line-error,no-full-clear-per-move" {
		t.Fatalf("broken game: failed %q", failed)
	}
}
