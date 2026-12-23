package app

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"
)

func playRun(t *testing.T, script string, cmd ...string) (int, string) {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	var out bytes.Buffer
	code := play(append([]string{"--timeout", "5s", "--pace", "10ms", "--"}, cmd...), strings.NewReader(script), &out)
	return code, out.String()
}

// A person's session: wait for the prompt, type a line key by key, see the answer, quit cleanly.
func TestPlayDrivesAProgramLikeAPerson(t *testing.T) {
	prog := `printf 'name? '; read x; echo "hi $x"; read y; echo "bye $y"`
	code, out := playRun(t, "wait name?\ntype \"bob\\n\"\nwait hi bob\n# the typed key is not on screen as a command line\nabsent sh -c\ntype \"z\\n\"\nended\n", "sh", "-c", prog)
	if code != 0 {
		t.Fatalf("want a pass, got %d:\n%s", code, out)
	}
}

// A failing step names itself and shows the screen; a wrong exit code fails `ended`.
func TestPlayFailureShowsTheScreen(t *testing.T) {
	code, out := playRun(t, "wait 1s A>\n", "sh", "-c", "echo booting; sleep 5")
	if code != 1 || !strings.Contains(out, "step 1 (wait 1s A>)") || !strings.Contains(out, "booting") {
		t.Fatalf("want step 1 failing with the screen, got %d:\n%s", code, out)
	}
	if code, out = playRun(t, "ended\n", "sh", "-c", "exit 3"); code != 1 || !strings.Contains(out, "exited with 3") {
		t.Fatalf("want exit code 3 reported, got %d:\n%s", code, out)
	}
	if code, _ = playRun(t, "ended 3\n", "sh", "-c", "exit 3"); code != 0 {
		t.Fatal("ended 3 must accept exit code 3")
	}
	// Ctrl-C quits the program, not the terminal: the exit code is still read (qwen8080's i8080 quits on C-c)
	if code, out = playRun(t, "wait A>\nkey C-c\nended 130\n", "sh", "-c", "printf A; printf '>'; sleep 30"); code != 0 {
		t.Fatalf("Ctrl-C must end only the program, got %d:\n%s", code, out)
	}
	if code, _ = playRun(t, "bogus x\n", "true"); code != 2 {
		t.Fatal("an unknown step is bad usage")
	}
}

func TestMetricCommandCountsPlayAndTmux(t *testing.T) {
	for in, want := range map[string]string{
		`{"command":"printf 'wait A>' | /home/openloop/.local/bin/openloop play -- ./app"}`: "play",
		`{"command":"tmux send-keys -t ui q"}`:                                              "tmux",
		`{"command":"/home/openloop/.local/bin/openloop sst --op 00 -- ./ad"}`:              "sst",
		`{"command":"cargo test"}`:                                                          "command",
	} {
		if got := metricCommand("command", in); got != want {
			t.Errorf("%s: got %s, want %s", in, got, want)
		}
	}
	if metricCommand("editWrite", "tmux ") != "editWrite" {
		t.Error("only shell calls are split")
	}
}

// `screen FILE` of a half-block picture also saves FILE.png in its real colours.
func TestPlayScreenSavesColourPNG(t *testing.T) {
	d := t.TempDir()
	prog := `printf '\033[38;2;170;170;170m\033[48;2;85;85;85m▀▀▀▀\033[0m\n'; echo ready; sleep 5`
	if code, out := playRun(t, "wait ready\nscreen "+d+"/s.txt\n", "sh", "-c", prog); code != 0 {
		t.Fatalf("got %d:\n%s", code, out)
	}
	img, err := loadFrame(d + "/s.png")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(colours(img), "#aaaaaa") || !strings.Contains(colours(img), "#555555") {
		t.Fatalf("colours lost: %s", colours(img))
	}
}

// A picture that goes blank between frames is flicker; a steady one, or an almost empty screen, is not.
func TestFlashesFindsBlankSamples(t *testing.T) {
	if _, bad := flashes([]float64{0.4, 0.41, 0.39, 0.4, 0.4}); len(bad) != 0 {
		t.Fatalf("steady picture flagged: %v", bad)
	}
	if _, bad := flashes([]float64{0.4, 0.02, 0.4, 0.41, 0.15, 0.4}); len(bad) != 2 || bad[0] != 1 || bad[1] != 4 {
		t.Fatalf("want samples 1 and 4, got %v", bad)
	}
	if _, bad := flashes([]float64{0.001, 0, 0.002}); len(bad) != 0 {
		t.Fatal("an empty screen cannot flicker")
	}
	for in, want := range map[string]string{"Enter": "Return", "C-c": "ctrl+c", "M-x": "alt+x", "BSpace": "BackSpace", "Up": "Up", "q": "q"} {
		if got := xdoKey(in); got != want {
			t.Errorf("%s: got %s, want %s", in, got, want)
		}
	}
}

func TestPlayKeyNames(t *testing.T) {
	for in, want := range map[string]string{"Return": "Enter", "Enter": "Enter", "Page_Up": "PageUp", "x": "x", "é": "é", "C-c": "C-c", "S-Return": "S-Enter", "f5": "F5", "Bogus": "", "F13": "", "C-Bogus": ""} {
		if got := playKey(in); got != want {
			t.Errorf("%s: got %q, want %q", in, got, want)
		}
	}
	if code, out := playRun(t, "wait >\nkey Return\nwait got[]\nended\n", "sh", "-c", `printf '>'; read x; echo "got[$x]"`); code != 0 {
		t.Fatalf("Return must arrive as Enter, got %d:\n%s", code, out)
	}
	if code, out := playRun(t, "key Bogus\n", "true"); code != 2 || !strings.Contains(out, `unknown key "Bogus"`) {
		t.Fatalf("an unknown key is bad usage, got %d:\n%s", code, out)
	}
}
