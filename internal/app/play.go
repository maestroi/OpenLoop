package app

import (
	"bufio"
	"fmt"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// `openloop play` drives a terminal program the way a person does and judges the screen a terminal renders.
// qwen8080 (2026-12-13/14): 413 hand-written tmux one-liners and 416 guessed sleeps in its sessions; fixed sleeps are
// slow on an idle box and flaky on a busy one, so steps here wait for what must appear instead.
// ponytail: wraps tmux (real rendering, already on the VM and on CI images via apt); a Go VT emulator only if tmux falls short.
const playUsage = `usage: openloop play [--terminal tmux|kitty] [--size 100x40] [--timeout 10s] [--pace 100ms] -- COMMAND [ARGS...] < SCRIPT

Starts COMMAND from a shell in a fresh terminal whose screen is already full of text, as after a login, then runs the
script from stdin, one step per line (# comments and blank lines are skipped). --terminal tmux (default) is a private
tmux server: text only, the settled screen. --terminal kitty is a real kitty window on a private X display: the program
sees the real kitty (TERM=xterm-kitty, its answers to probes, its graphics protocol), keys arrive as key presses, and
screenshots show what a person sees, pictures included. Use kitty for anything about kitty or terminal graphics.
  wait [30s] TEXT    wait until TEXT is on screen (default --timeout)
  gone [30s] TEXT    wait until TEXT is no longer on screen
  expect TEXT        TEXT must be on screen now
  absent TEXT        TEXT must not be on screen now
  type TEXT          type one key at a time, --pace apart, like a person; \n in a quoted TEXT is Enter
  key NAME...        press keys by tmux name: Enter Escape Space BSpace Tab Up Down Left Right C-c C-z F1 ...
  sleep 0.5          pause (prefer wait: a fixed pause is slow or flaky)
  screen [FILE]      print the screen, or save it to FILE (text); a screen drawn with ▀ ▄ █ also gets FILE's name
                     with .png in its real colours: judge shades and pictures from that, not from the text
  ended [30s] [CODE] wait until COMMAND exits with CODE (default 0); then the shell must still answer (echo works)
  watch [5s] [FILE]  kitty only: screenshot the window as fast as it can for the duration (default 5s) while the
                     program runs, and fail if pictures go blank or half drawn against the settled one (flicker, as
                     a person sees it), or if the window stays almost empty; the worst sample is saved to FILE (.png). In kitty, 'screen FILE' also saves
                     FILE's name with .png: a real screenshot of the window
TEXT is the rest of the line, or a Go-quoted string ("A>\n", "\x1b").
Exit 0 when every step passes; 1 at the first failing step, printing the step and the screen; 2 on bad usage.`

type playSession struct {
	sock    string
	timeout time.Duration
	pace    time.Duration
	kt      *kittyTerm // nil: tmux
}

func runPlay(args []string) {
	os.Exit(play(args, os.Stdin, os.Stdout))
}

func play(args []string, in io.Reader, out io.Writer) int {
	size, terminal, s := "100x40", "tmux", playSession{sock: fmt.Sprintf("olplay-%d-%d", os.Getpid(), time.Now().UnixNano()), timeout: 10 * time.Second, pace: 100 * time.Millisecond}
	var cmd []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			cmd = args[i+1:]
			break
		}
		if i+1 >= len(args) {
			fmt.Fprintln(out, playUsage)
			return 2
		}
		i++
		var err error
		switch a {
		case "--size":
			size = args[i]
		case "--terminal":
			terminal = args[i]
			if terminal != "tmux" && terminal != "kitty" {
				err = fmt.Errorf("--terminal is tmux or kitty")
			}
		case "--timeout":
			s.timeout, err = time.ParseDuration(args[i])
		case "--pace":
			s.pace, err = time.ParseDuration(args[i])
		default:
			err = fmt.Errorf("unknown flag %s", a)
		}
		if err != nil {
			fmt.Fprintf(out, "play: %v\n%s\n", err, playUsage)
			return 2
		}
	}
	w, h, ok := strings.Cut(size, "x")
	if len(cmd) == 0 || !ok {
		fmt.Fprintln(out, playUsage)
		return 2
	}
	if _, err := exec.LookPath("tmux"); err != nil && terminal == "tmux" {
		fmt.Fprintln(out, "play: tmux is not installed (apt install tmux)")
		return 2
	}
	steps, err := parsePlay(in)
	if err != nil {
		fmt.Fprintf(out, "play: %v\n", err)
		return 2
	}
	dir, _ := os.Getwd()
	// the command runs straight after a screen of old text (no typed command line for a wait to match by mistake), then
	// prints its exit code for `ended`; a shell stays so `ended` can check the terminal still answers
	// `trap :` (a handler, unlike `trap ''`, is reset at exec) keeps this shell alive when Ctrl-C quits the program
	start := "trap : INT; ls -la /; seq 30; " + shellJoin(cmd) + "; echo \"play-exit-$?\"; trap - INT; exec sh"
	if terminal == "kitty" {
		kt, err := startKitty(w, h, dir, start)
		if err != nil {
			fmt.Fprintf(out, "play: cannot start kitty: %v\n", err)
			return 2
		}
		defer kt.close()
		s.kt = kt
	} else {
		if err := s.tmux("new-session", "-d", "-s", "play", "-x", w, "-y", h, "-c", dir, start); err != nil {
			fmt.Fprintf(out, "play: cannot start tmux: %v\n", err)
			return 2
		}
		defer s.tmux("kill-server")
	}
	for i, st := range steps {
		if err := s.do(st, out); err != nil {
			fmt.Fprintf(out, "play: step %d (%s) failed: %v\n--- screen ---\n%s\n--- end ---\n", i+1, st.raw, err, s.screen())
			return 1
		}
	}
	fmt.Fprintf(out, "play: %d steps passed\n", len(steps))
	return 0
}

type playStep struct {
	verb, text, raw string
	limit           time.Duration
}

func parsePlay(in io.Reader) ([]playStep, error) {
	var steps []playStep
	sc := bufio.NewScanner(in)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		verb, rest, _ := strings.Cut(line, " ")
		st := playStep{verb: verb, raw: line}
		rest = strings.TrimSpace(rest)
		switch verb {
		case "wait", "gone", "ended", "watch":
			if f, r, _ := strings.Cut(rest, " "); strings.HasSuffix(f, "s") {
				if d, err := time.ParseDuration(f); err == nil {
					st.limit, rest = d, strings.TrimSpace(r)
				}
			}
		case "expect", "absent", "type", "key", "sleep", "screen":
		default:
			return nil, fmt.Errorf("line %d: unknown step %q", n, verb)
		}
		if strings.HasPrefix(rest, `"`) {
			t, err := strconv.Unquote(rest)
			if err != nil {
				return nil, fmt.Errorf("line %d: bad quoted text: %s", n, rest)
			}
			rest = t
		}
		if rest == "" && verb != "screen" && verb != "ended" && verb != "watch" {
			return nil, fmt.Errorf("line %d: %s needs an argument", n, verb)
		}
		if verb == "key" {
			ks := strings.Fields(rest)
			for i, k := range ks {
				if ks[i] = playKey(k); ks[i] == "" {
					return nil, fmt.Errorf("line %d: unknown key %q; use one character or Enter Escape Space BSpace Tab BTab Up Down Left Right Home End PageUp PageDown Insert Delete F1-F12, with C- M- S- in front; `type` sends text", n, k)
				}
			}
			rest = strings.Join(ks, " ")
		}
		st.text = rest
		steps = append(steps, st)
	}
	return steps, sc.Err()
}

var playKeys = map[string]string{"enter": "Enter", "return": "Enter", "escape": "Escape", "esc": "Escape", "space": "Space",
	"bspace": "BSpace", "backspace": "BSpace", "tab": "Tab", "btab": "BTab", "up": "Up", "down": "Down", "left": "Left", "right": "Right",
	"home": "Home", "end": "End", "pageup": "PageUp", "pgup": "PageUp", "ppage": "PageUp", "pagedown": "PageDown", "pgdn": "PageDown",
	"npage": "PageDown", "insert": "IC", "ic": "IC", "delete": "DC", "del": "DC", "dc": "DC"}

var fKeyRe = regexp.MustCompile(`^[Ff]([1-9]|1[0-2])$`)

// playKey is tmux's name for a key, "" when there is no such key: tmux types an unknown name as letters, and "key Return"
// made Renegade Rush look deaf to every button (OpenGB 2026-12-23).
func playKey(k string) string {
	if utf8.RuneCountInString(k) == 1 {
		return k
	}
	if len(k) > 2 && (k[:2] == "C-" || k[:2] == "M-" || k[:2] == "S-") {
		if rest := playKey(k[2:]); rest != "" {
			return k[:2] + rest
		}
		return ""
	}
	if fKeyRe.MatchString(k) {
		return strings.ToUpper(k)
	}
	return playKeys[strings.ReplaceAll(strings.ToLower(k), "_", "")]
}

func (s playSession) do(st playStep, out io.Writer) error {
	limit := st.limit
	if limit == 0 {
		limit = s.timeout
	}
	switch st.verb {
	case "wait":
		return s.until(limit, func() bool { return strings.Contains(s.screen(), st.text) }, "not on screen after "+limit.String())
	case "gone":
		return s.until(limit, func() bool { return !strings.Contains(s.screen(), st.text) }, "still on screen after "+limit.String())
	case "expect":
		if !strings.Contains(s.screen(), st.text) {
			return fmt.Errorf("not on screen")
		}
	case "absent":
		if strings.Contains(s.screen(), st.text) {
			return fmt.Errorf("on screen")
		}
	case "type":
		for _, r := range st.text {
			switch {
			case s.kt != nil:
				if err := s.kt.typeRune(r); err != nil {
					return fmt.Errorf("type: %v", err)
				}
			case r == '\n':
				s.tmux("send-keys", "-t", "play", "Enter")
			default:
				s.tmux("send-keys", "-t", "play", "-l", string(r))
			}
			time.Sleep(s.pace)
		}
	case "key":
		for _, k := range strings.Fields(st.text) {
			if s.kt != nil {
				if err := s.kt.key(k); err != nil {
					return fmt.Errorf("key %s: %v", k, err)
				}
			} else if err := s.tmux("send-keys", "-t", "play", k); err != nil {
				return fmt.Errorf("key %s: %v", k, err)
			}
			time.Sleep(s.pace)
		}
	case "sleep":
		d, err := strconv.ParseFloat(st.text, 64)
		if err != nil {
			return fmt.Errorf("sleep takes seconds, e.g. sleep 0.5")
		}
		time.Sleep(time.Duration(d * float64(time.Second)))
	case "screen":
		if st.text == "" {
			fmt.Fprintf(out, "--- screen ---\n%s\n--- end ---\n", s.screen())
			return nil
		}
		os.MkdirAll(filepath.Dir(st.text), 0755)
		if err := os.WriteFile(st.text, []byte(s.screen()+"\n"), 0644); err != nil {
			return err
		}
		if s.kt != nil {
			return s.kt.shot(strings.TrimSuffix(st.text, filepath.Ext(st.text)) + ".png")
		}
		// the text keeps the characters only; a screen drawn with half blocks also gets a PNG in its real colours
		col, _ := exec.Command("tmux", "-L", s.sock, "capture-pane", "-e", "-p", "-t", "play").Output()
		if img := ansiFrame(col); img != nil {
			f, err := os.Create(strings.TrimSuffix(st.text, filepath.Ext(st.text)) + ".png")
			if err != nil {
				return err
			}
			defer f.Close()
			return png.Encode(f, img)
		}
	case "ended":
		want := "0"
		if st.text != "" {
			want = st.text
		}
		code := ""
		if err := s.until(limit, func() bool { code = exitCode(s.screen()); return code != "" }, "COMMAND still running after "+limit.String()); err != nil {
			return err
		}
		if code != want {
			return fmt.Errorf("COMMAND exited with %s, want %s", code, want)
		}
		if s.kt != nil {
			for _, r := range "echo play-$((6*7))\n" {
				s.kt.typeRune(r)
			}
		} else {
			s.tmux("send-keys", "-t", "play", "-l", "echo play-$((6*7))")
			s.tmux("send-keys", "-t", "play", "Enter")
		}
		return s.until(5*time.Second, func() bool { return strings.Contains(s.screen(), "play-42") }, "the shell does not answer after the exit (terminal left in raw mode?)")
	case "watch":
		if s.kt == nil {
			return fmt.Errorf("watch needs --terminal kitty (tmux shows only the settled screen)")
		}
		d := st.limit
		if d == 0 {
			d = 5 * time.Second
		}
		return s.kt.watch(d, st.text, out)
	}
	return nil
}

func (s playSession) until(limit time.Duration, ok func() bool, why string) error {
	for end := time.Now().Add(limit); ; time.Sleep(100 * time.Millisecond) {
		if ok() {
			return nil
		}
		if time.Now().After(end) {
			return fmt.Errorf("%s", why)
		}
	}
}

func (s playSession) tmux(args ...string) error {
	c := exec.Command("tmux", append([]string{"-L", s.sock, "-f", "/dev/null"}, args...)...)
	c.Env = append(os.Environ(), "TMUX=") // works from inside another tmux too
	return c.Run()
}

func (s playSession) screen() string {
	if s.kt != nil {
		return s.kt.screen()
	}
	out, _ := exec.Command("tmux", "-L", s.sock, "capture-pane", "-p", "-t", "play").Output()
	return strings.TrimRight(string(out), "\n ")
}

var playExitRe = regexp.MustCompile(`play-exit-(\d+)`)

// exitCode is COMMAND's exit code once it has printed its end marker, else "".
func exitCode(screen string) string {
	if m := playExitRe.FindStringSubmatch(screen); m != nil {
		return m[1]
	}
	return ""
}

// shellJoin quotes args for sh, so the command line typed into the shell runs exactly these args.
func shellJoin(args []string) string {
	q := make([]string, len(args))
	for i, a := range args {
		if a != "" && strings.Trim(a, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_./=:,+") == "" {
			q[i] = a
		} else {
			q[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
	}
	return strings.Join(q, " ")
}
