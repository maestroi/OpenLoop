package app

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// `openloop play --terminal kitty` runs the program in a real kitty window on a private X display (Xvfb). tmux shows only
// the settled text: qwengb's kitty picture flickered for its user while every check passed against a fake kitty the
// sessions wrote themselves (a pty answering the probe the way they believed kitty does). Here the program sees the real
// kitty (TERM, probe answers, graphics), keys arrive as X key presses, and `watch` samples what a person sees.
type kittyTerm struct {
	sock, win, display string
	auth, cookie       string
	xvfb, kitty        *exec.Cmd
	tmp                string
}

func startKitty(cols, rows, dir, start string) (*kittyTerm, error) {
	for _, b := range []string{"kitty", "Xvfb", "xauth", "xdotool", "import"} {
		if _, err := exec.LookPath(b); err != nil {
			return nil, fmt.Errorf("%s is not installed (apt install kitty xvfb xauth xdotool imagemagick)", b)
		}
	}
	tmp, err := os.MkdirTemp("", "olkitty-")
	if err != nil {
		return nil, err
	}
	k := &kittyTerm{sock: filepath.Join(tmp, "k.sock"), tmp: tmp}
	// -displayfd: Xvfb picks a free display and writes its number to fd 3
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	// a random MIT cookie in the private (0700) temp dir: no other local user can connect to the display
	cookie := make([]byte, 16)
	if _, err := rand.Read(cookie); err != nil {
		return nil, err
	}
	k.cookie, k.auth = hex.EncodeToString(cookie), filepath.Join(tmp, "Xauthority")
	if err := k.xauthAdd(":0"); err != nil {
		os.RemoveAll(tmp)
		return nil, err
	}
	k.xvfb = exec.Command("Xvfb", "-displayfd", "3", "-auth", k.auth, "-screen", "0", "2560x1600x24", "-nolisten", "tcp")
	k.xvfb.ExtraFiles = []*os.File{w}
	if err := k.xvfb.Start(); err != nil {
		return nil, fmt.Errorf("Xvfb: %v", err)
	}
	w.Close()
	num := make(chan string, 1)
	go func() { l, _ := bufio.NewReader(r).ReadString('\n'); num <- strings.TrimSpace(l) }()
	select {
	case n := <-num:
		k.display = ":" + n
		// the server took the cookie at start; clients look it up under the display it picked
		if err := k.xauthAdd(k.display); err != nil {
			k.close()
			return nil, err
		}
	case <-time.After(10 * time.Second):
		k.close()
		return nil, fmt.Errorf("Xvfb did not start")
	}
	k.kitty = exec.Command("kitty", "--config", "NONE", "-o", "allow_remote_control=socket-only", "--listen-on", "unix:"+k.sock,
		"-o", "initial_window_width="+cols+"c", "-o", "initial_window_height="+rows+"c", "-o", "remember_window_size=no",
		"-o", "font_size=10", "-o", "enable_audio_bell=no", "-o", "confirm_os_window_close=0", "--title", "olplay",
		"--directory", dir, "sh", "-c", start)
	k.kitty.Env = k.env(true)
	if err := k.kitty.Start(); err != nil {
		k.close()
		return nil, fmt.Errorf("kitty: %v", err)
	}
	out, err := k.x(20*time.Second, "xdotool", "search", "--sync", "--pid", fmt.Sprint(k.kitty.Process.Pid))
	if err != nil || strings.TrimSpace(out) == "" {
		k.close()
		return nil, fmt.Errorf("kitty opened no window (software OpenGL missing?): %s", strings.TrimSpace(out))
	}
	k.win = strings.Fields(out)[0]
	// no window manager: keyboard focus follows the pointer, so park it on the window
	k.x(5*time.Second, "xdotool", "mousemove", "--window", k.win, "20", "20")
	k.x(5*time.Second, "xdotool", "windowfocus", k.win)
	return k, nil
}

// xauthAdd records the cookie for display; it goes to xauth on stdin, never in argv where ps shows it.
func (k *kittyTerm) xauthAdd(display string) error {
	c := exec.Command("xauth", "-q", "-f", k.auth, "source", "-")
	c.Stdin = strings.NewReader("add " + display + " . " + k.cookie + "\n")
	if out, err := c.CombinedOutput(); err != nil {
		return fmt.Errorf("xauth: %v %s", err, out)
	}
	return nil
}

// env: the program gets kitty's own TERM and variables; nothing says tmux.
func (k *kittyTerm) env(forKitty bool) []string {
	var e []string
	for _, kv := range os.Environ() {
		n, _, _ := strings.Cut(kv, "=")
		if n == "TMUX" || n == "TMUX_PANE" || n == "TERM" || n == "DISPLAY" || n == "XAUTHORITY" || strings.HasPrefix(n, "KITTY_") {
			continue
		}
		e = append(e, kv)
	}
	e = append(e, "DISPLAY="+k.display, "XAUTHORITY="+k.auth, "LANG=C.UTF-8")
	if forKitty {
		e = append(e, "LIBGL_ALWAYS_SOFTWARE=1") // a VM has no GPU: Mesa's software renderer
	}
	return e
}

func (k *kittyTerm) x(limit time.Duration, name string, args ...string) (string, error) {
	c := exec.Command(name, args...)
	c.Env = k.env(false)
	done := make(chan struct{})
	var out []byte
	var err error
	go func() { out, err = c.CombinedOutput(); close(done) }()
	select {
	case <-done:
		return string(out), err
	case <-time.After(limit):
		if c.Process != nil {
			c.Process.Kill()
		}
		<-done
		return string(out), fmt.Errorf("%s timed out", name)
	}
}

func (k *kittyTerm) screen() string {
	out, _ := k.x(5*time.Second, "kitty", "@", "--to", "unix:"+k.sock, "get-text")
	return strings.TrimRight(out, "\n ")
}

// xdoKey maps play's tmux key names to X keysyms.
func xdoKey(name string) string {
	switch name {
	case "Enter":
		return "Return"
	case "Space":
		return "space"
	case "BSpace":
		return "BackSpace"
	case "PageUp":
		return "Prior"
	case "PageDown":
		return "Next"
	case "IC":
		return "Insert"
	case "DC":
		return "Delete"
	case "BTab":
		return "shift+Tab"
	}
	if len(name) > 2 && (strings.HasPrefix(name, "C-") || strings.HasPrefix(name, "M-") || strings.HasPrefix(name, "S-")) {
		mod := map[string]string{"C-": "ctrl+", "M-": "alt+", "S-": "shift+"}[name[:2]]
		return mod + xdoKey(name[2:])
	}
	return name
}

func (k *kittyTerm) key(name string) error {
	if out, err := k.x(5*time.Second, "xdotool", "key", "--clearmodifiers", xdoKey(name)); err != nil {
		return fmt.Errorf("%v %s", err, strings.TrimSpace(out))
	}
	return nil
}

func (k *kittyTerm) typeRune(r rune) error {
	if r == '\n' {
		return k.key("Return")
	}
	_, err := k.x(5*time.Second, "xdotool", "type", "--delay", "0", "--", string(r))
	return err
}

// shot saves the kitty window as PNG: what a person sees, graphics included.
func (k *kittyTerm) shot(path string) error {
	_, err := k.x(10*time.Second, "import", "-window", k.win, "png:"+path)
	return err
}

func (k *kittyTerm) frame() (image.Image, error) {
	c := exec.Command("import", "-window", k.win, "png:-")
	c.Env = k.env(false)
	b, err := c.Output()
	if err != nil {
		return nil, err
	}
	return png.Decode(bytes.NewReader(b))
}

func (k *kittyTerm) close() {
	for _, c := range []*exec.Cmd{k.kitty, k.xvfb} {
		if c != nil && c.Process != nil {
			c.Process.Kill()
			c.Wait()
		}
	}
	os.RemoveAll(k.tmp)
}

// ink is the share of pixels that differ from the window's background (its top-left corner, kitty's padding).
func ink(img image.Image) float64 {
	b := img.Bounds()
	if b.Empty() {
		return 0
	}
	r0, g0, b0, _ := img.At(b.Min.X, b.Min.Y).RGBA()
	n := 0
	for y := b.Min.Y; y < b.Max.Y; y += 2 {
		for x := b.Min.X; x < b.Max.X; x += 2 {
			if r, g, bl, _ := img.At(x, y).RGBA(); r != r0 || g != g0 || bl != b0 {
				n++
			}
		}
	}
	return float64(n) / float64(((b.Dx()+1)/2)*((b.Dy()+1)/2))
}

// flashes: samples whose ink falls below half of the settled (median) level, a blank or half-drawn picture a person sees
// as flicker. A screen that is itself almost empty has no picture to judge (watch fails on it).
func flashes(inks []float64) (settled float64, bad []int) {
	if len(inks) == 0 {
		return 0, nil
	}
	s := append([]float64(nil), inks...)
	sort.Float64s(s)
	settled = s[len(s)/2]
	if settled < 0.01 {
		return settled, nil
	}
	for i, v := range inks {
		if v < settled/2 {
			bad = append(bad, i)
		}
	}
	return settled, bad
}

// watch samples the window for d and fails on flicker; the worst sample is saved to file (if given) to look at.
func (k *kittyTerm) watch(d time.Duration, file string, out io.Writer) error {
	var inks []float64
	var imgs []image.Image
	for end := time.Now().Add(d); time.Now().Before(end); {
		img, err := k.frame()
		if err != nil {
			return fmt.Errorf("screenshot: %v", err)
		}
		inks = append(inks, ink(img))
		imgs = append(imgs, img)
		if len(imgs) > 400 { // bounded memory: keep the samples' inks, only the latest pictures
			imgs[len(imgs)-401] = nil
		}
	}
	settled, bad := flashes(inks)
	fmt.Fprintf(out, "watch: %d samples in %s, settled picture covers %.1f%% of the window", len(inks), d, 100*settled)
	if settled < 0.01 {
		fmt.Fprintln(out)
		if file != "" && imgs[len(imgs)-1] != nil {
			os.MkdirAll(filepath.Dir(file), 0755)
			if f, err := os.Create(file); err == nil {
				png.Encode(f, imgs[len(imgs)-1])
				f.Close()
			}
		}
		return fmt.Errorf("the window is almost empty (%.1f%% drawn): no picture to judge, the program draws nothing a person can see here", 100*settled)
	}
	if len(bad) == 0 {
		fmt.Fprint(out, ", no flicker\n")
		return nil
	}
	fmt.Fprintln(out)
	worst := bad[0]
	for _, i := range bad {
		if inks[i] < inks[worst] {
			worst = i
		}
	}
	if file != "" && imgs[worst] != nil {
		os.MkdirAll(filepath.Dir(file), 0755)
		if f, err := os.Create(file); err == nil {
			png.Encode(f, imgs[worst])
			f.Close()
		}
	}
	return fmt.Errorf("flicker: %d of %d samples were blank or half drawn (worst %.1f%% vs settled %.1f%%)%s", len(bad), len(inks), 100*inks[worst], 100*settled, map[bool]string{true: ", worst saved to " + file, false: ""}[file != ""])
}
