package app

import (
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writePPM(t *testing.T, p string, w, h int, lit func(x, y int) bool) {
	t.Helper()
	b := []byte(fmt.Sprintf("P6\n%d %d\n255\n", w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if lit(x, y) {
				b = append(b, 255, 255, 255)
			} else {
				b = append(b, 0, 0, 0)
			}
		}
	}
	os.WriteFile(p, b, 0644)
}

func TestLook(t *testing.T) {
	d := t.TempDir()
	paddleAt := func(px int) func(x, y int) bool {
		return func(x, y int) bool { return (y == 30 && x >= px && x < px+8) || (x == 40 && y == 12) }
	}
	writePPM(t, d+"/a.ppm", 64, 32, paddleAt(24))
	writePPM(t, d+"/b.ppm", 64, 32, paddleAt(27))
	ref := image.NewRGBA(image.Rect(0, 0, 256, 128)) // the same screen at 4x, as reference pictures usually are
	for y := 0; y < 128; y++ {
		for x := 0; x < 256; x++ {
			c := color.RGBA{0, 0, 0, 255}
			if paddleAt(27)(x/4, y/4) {
				c = color.RGBA{255, 255, 255, 255}
			}
			ref.Set(x, y, c)
		}
	}
	f, _ := os.Create(d + "/ref.png")
	png.Encode(f, ref)
	f.Close()

	text, err := look(d+"/b.ppm", d+"/a.ppm", d+"/ref.png", d+"/out.png")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"panels left to right: before, ours, changes (red = differs from before), reference",
		"frame 64x32, background #000000, 2 shapes",
		"8x1 #ffffff at x=27..34 y=30..30, 8 px",
		"moved: 8x1 #ffffff from (24,30) to (27,30), x+3 y+0",
		"changes since before: 6 px, within x=24..34 y=30..30",
		"2048 of 2048 frame pixels agree lit/unlit (100.0%)",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if strings.Contains(text, "1x1 #ffffff from") {
		t.Error("the ball did not move but was reported as moved")
	}
	o, err := os.Open(d + "/out.png")
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(o)
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 4*512+3*8 || b.Dy() != 256 { // four 512x256 panels (64x32 at 8x) and three gaps
		t.Errorf("composite is %dx%d", b.Dx(), b.Dy())
	}
	if _, err := look(d+"/b.ppm", filepath.Join(d, "missing.ppm"), "", d+"/x.png"); err == nil {
		t.Error("a missing --before must be an error")
	}
}

func TestLookTTY(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(d+"/a.txt", []byte("  ▀▀▀▀\n\n ▄▄▄\n  A D  quit\n"), 0644)
	os.WriteFile(d+"/b.txt", []byte("  ▀▀▀▀\n\n    ▄▄▄\n  A D  quit\n"), 0644)
	text, err := look(d+"/b.txt", d+"/a.txt", "", d+"/o.png")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"frame 11x8", "4x1 #ffffff at x=2..5 y=0..0", "moved: 3x1 #ffffff from (1,5) to (4,5), x+3 y+0"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	os.WriteFile(d+"/plain.txt", []byte("A>dir\n"), 0644)
	if _, err := look(d+"/plain.txt", "", "", d+"/p.png"); err == nil {
		t.Error("text without blocks is not a frame")
	}
}

// A colour capture keeps its shades: ▀ is foreground over background, true colour and 256-colour greys both decode,
// and look lists the colours (qwengb's Libbet drew two shades where the game has four; the plain capture hid it).
func TestLookColourCapture(t *testing.T) {
	d := t.TempDir()
	cap := "\x1b[38;2;170;170;170m\x1b[48;2;85;85;85m▀▄\x1b[0m \x1b[38;5;232m█\n"
	os.WriteFile(d+"/c.txt", []byte(cap), 0644)
	img, err := loadFrame(d + "/c.txt")
	if err != nil {
		t.Fatal(err)
	}
	want := map[[2]int]string{{0, 0}: "#aaaaaa", {0, 1}: "#555555", {1, 0}: "#555555", {1, 1}: "#aaaaaa", {2, 0}: "#000000", {3, 1}: "#080808"}
	for p, c := range want {
		if got := hexOf(rgba(img, p[0], p[1])); got != c {
			t.Errorf("pixel %v = %s, want %s", p, got, c)
		}
	}
	text, err := look(d+"/c.txt", "", "", d+"/o.png")
	if err != nil || !strings.Contains(text, "colours: 4 (") {
		t.Fatalf("want 4 colours listed, got %v:\n%s", err, text)
	}
}

// An animated reference is compared with its frame closest to ours, not its first frame (Libbet's first frame is text).
func TestLookAnimatedReference(t *testing.T) {
	d := t.TempDir()
	pal := color.Palette{color.Black, color.White}
	frame := func(lit func(x, y int) bool) *image.Paletted {
		p := image.NewPaletted(image.Rect(0, 0, 16, 16), pal)
		for y := 0; y < 16; y++ {
			for x := 0; x < 16; x++ {
				if lit(x, y) {
					p.SetColorIndex(x, y, 1)
				}
			}
		}
		return p
	}
	text := func(x, y int) bool { return y < 2 }
	box := func(x, y int) bool { return x >= 4 && x < 12 && y >= 4 && y < 12 }
	f, _ := os.Create(d + "/ref.gif")
	gif.EncodeAll(f, &gif.GIF{Image: []*image.Paletted{frame(text), frame(box)}, Delay: []int{10, 10}, Disposal: []byte{gif.DisposalBackground, gif.DisposalBackground}})
	f.Close()
	writePPM(t, d+"/ours.ppm", 16, 16, box)
	out, err := look(d+"/ours.ppm", "", d+"/ref.gif", d+"/o.png")
	if err != nil || !strings.Contains(out, "frame 2 of 2") || !strings.Contains(out, "256 of 256") {
		t.Fatalf("want frame 2 matched fully, got %v:\n%s", err, out)
	}
}
