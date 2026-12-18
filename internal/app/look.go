package app

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/png"
	"openloop/internal/ppm"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// `openloop look FRAME [--before PREV] [--ref REFERENCE] -o OUT.png` makes what a vision model reads well and prints what
// a text model reads well. The picture: panels left to right (before, ours, changes, reference), each frame scaled up
// with a pixel grid (a line every 8 frame pixels, brighter every 32) and the reference scaled to the same size. The text:
// the shapes on the frame (connected pixels that differ from the background) with their positions, what moved since
// --before, and how many pixels agree with --ref, so a reading of the picture can be checked against numbers.
// Inputs may be PPM (P6), PNG or GIF.

type shape struct {
	X0, Y0, X1, Y1, N int
	C                 color.RGBA
}

func (s shape) W() int { return s.X1 - s.X0 + 1 }
func (s shape) H() int { return s.Y1 - s.Y0 + 1 }

func loadFrame(path string) (*image.RGBA, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if bytes.HasPrefix(b, []byte("P6")) {
		return ppm.ReadPPM(bytes.NewReader(b))
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		if bytes.Contains(b, []byte("\x1b[")) {
			if t := ansiFrame(b); t != nil {
				return t, nil
			}
		}
		if t := ttyFrame(b); t != nil {
			return t, nil
		}
		return nil, fmt.Errorf("%s: not a PPM, PNG, GIF or a terminal capture drawn with ▀ ▄ █", path)
	}
	out := image.NewRGBA(image.Rect(0, 0, img.Bounds().Dx(), img.Bounds().Dy()))
	draw.Draw(out, out.Bounds(), img, img.Bounds().Min, draw.Src)
	return out, nil
}

func rgba(img *image.RGBA, x, y int) color.RGBA {
	i := img.PixOffset(x, y)
	return color.RGBA{img.Pix[i], img.Pix[i+1], img.Pix[i+2], 255}
}

// background is the most common colour.
func background(img *image.RGBA) color.RGBA {
	n := map[color.RGBA]int{}
	b := img.Bounds()
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			n[rgba(img, x, y)]++
		}
	}
	var best color.RGBA
	for c, k := range n {
		if k > n[best] || (k == n[best] && fmt.Sprint(c) < fmt.Sprint(best)) {
			best = c
		}
	}
	return best
}

// shapesOf finds the 8-connected groups of non-background pixels, largest first; each takes its most common colour.
func shapesOf(img *image.RGBA, bg color.RGBA) []shape {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	seen := make([]bool, w*h)
	var out []shape
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if seen[y*w+x] || rgba(img, x, y) == bg {
				continue
			}
			s := shape{X0: x, Y0: y, X1: x, Y1: y}
			cols := map[color.RGBA]int{}
			stack := [][2]int{{x, y}}
			seen[y*w+x] = true
			for len(stack) > 0 {
				p := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				s.N++
				cols[rgba(img, p[0], p[1])]++
				s.X0, s.Y0, s.X1, s.Y1 = min(s.X0, p[0]), min(s.Y0, p[1]), max(s.X1, p[0]), max(s.Y1, p[1])
				for dy := -1; dy <= 1; dy++ {
					for dx := -1; dx <= 1; dx++ {
						nx, ny := p[0]+dx, p[1]+dy
						if nx >= 0 && ny >= 0 && nx < w && ny < h && !seen[ny*w+nx] && rgba(img, nx, ny) != bg {
							seen[ny*w+nx] = true
							stack = append(stack, [2]int{nx, ny})
						}
					}
				}
			}
			for c, k := range cols {
				if k > cols[s.C] {
					s.C = c
				}
			}
			out = append(out, s)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].N > out[j].N })
	return out
}

func hexOf(c color.RGBA) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

// moves pairs each shape of before with an unused shape of the same size and colour in after and reports the ones that
// moved, appeared or went away.
func moves(before, after []shape) []string {
	used := make([]bool, len(after))
	var out []string
	for _, a := range before {
		best, bd := -1, 1<<30
		for j, b := range after {
			if used[j] || b.W() != a.W() || b.H() != a.H() || b.N != a.N || b.C != a.C {
				continue
			}
			if d := abs(b.X0-a.X0) + abs(b.Y0-a.Y0); d < bd {
				best, bd = j, d
			}
		}
		if best < 0 {
			out = append(out, fmt.Sprintf("gone: %dx%d %s at (%d,%d)", a.W(), a.H(), hexOf(a.C), a.X0, a.Y0))
			continue
		}
		used[best] = true
		if b := after[best]; bd > 0 {
			out = append(out, fmt.Sprintf("moved: %dx%d %s from (%d,%d) to (%d,%d), x%+d y%+d", a.W(), a.H(), hexOf(a.C), a.X0, a.Y0, b.X0, b.Y0, b.X0-a.X0, b.Y0-a.Y0))
		}
	}
	for j, b := range after {
		if !used[j] {
			out = append(out, fmt.Sprintf("new: %dx%d %s at (%d,%d)", b.W(), b.H(), hexOf(b.C), b.X0, b.Y0))
		}
	}
	return out
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// refMatch samples the reference at the centre of each frame pixel's block and counts the pixels where both are lit
// (not their own background) or both unlit.
func refMatch(img, ref *image.RGBA) (agree, total int) {
	b, rb := img.Bounds(), ref.Bounds()
	bg, rbg := background(img), background(ref)
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			rx, ry := (2*x+1)*rb.Dx()/(2*b.Dx()), (2*y+1)*rb.Dy()/(2*b.Dy())
			if (rgba(img, x, y) != bg) == (rgba(ref, rx, ry) != rbg) {
				agree++
			}
			total++
		}
	}
	return agree, total
}

// panel draws src scaled to w x h at x0 on dst; grid adds lines every 8 (brighter every 32) source pixels.
func panel(dst *image.RGBA, src *image.RGBA, x0, w, h int, grid bool, mark func(x, y int) bool) {
	sb := src.Bounds()
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			sx, sy := x*sb.Dx()/w, y*sb.Dy()/h
			c := rgba(src, sx, sy)
			if mark != nil {
				if mark(sx, sy) {
					c = color.RGBA{255, 0, 0, 255}
				} else {
					c = color.RGBA{c.R / 3, c.G / 3, c.B / 3, 255}
				}
			}
			if grid {
				f := w / sb.Dx()
				if f >= 4 && (x%(8*f) == 0 || y%(8*f) == 0) {
					v := uint8(70)
					if x%(32*f) == 0 || y%(32*f) == 0 {
						v = 140
					}
					c = color.RGBA{max(c.R/2, v/2), max(c.G/2, v), max(c.B/2, v/2), 255}
				}
			}
			dst.SetRGBA(x0+x, y, c)
		}
	}
}

func runLook(args []string) {
	usage := "usage: openloop look FRAME [--before PREV] [--ref REFERENCE] -o OUT.png"
	var frame, before, ref, out string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case (a == "--before" || a == "--ref" || a == "-o") && i+1 < len(args):
			i++
			*map[string]*string{"--before": &before, "--ref": &ref, "-o": &out}[a] = args[i]
		case !strings.HasPrefix(a, "-") && frame == "":
			frame = a
		default:
			fmt.Fprintln(os.Stderr, usage)
			os.Exit(2)
		}
	}
	if frame == "" || out == "" {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	text, err := look(frame, before, ref, out)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Print(text)
	os.Exit(0)
}

func look(frame, before, ref, out string) (string, error) {
	img, err := loadFrame(frame)
	if err != nil {
		return "", err
	}
	var prev, refImg *image.RGBA
	if before != "" {
		if prev, err = loadFrame(before); err != nil {
			return "", err
		}
		if prev.Bounds() != img.Bounds() {
			return "", fmt.Errorf("--before is %dx%d, the frame %dx%d", prev.Bounds().Dx(), prev.Bounds().Dy(), img.Bounds().Dx(), img.Bounds().Dy())
		}
	}
	refNote := ""
	if ref != "" {
		if refImg, err = loadFrame(ref); err != nil {
			return "", err
		}
		// an animated reference: compare with the frame that agrees most with ours
		if frames := gifFrames(ref); frames != nil {
			best, bestA := 0, -1
			for i, fr := range frames {
				if a, _ := refMatch(img, fr); a > bestA {
					best, bestA = i, a
				}
			}
			refImg = frames[best]
			refNote = fmt.Sprintf(" (an animation: frame %d of %d, the one closest to ours; run look on other frames' moments to compare them too)", best+1, len(frames))
		}
	}
	b := img.Bounds()
	f := max(1, min(16, 512/max(b.Dx(), 1)))
	w, h, gap := b.Dx()*f, b.Dy()*f, 8
	var names []string
	if prev != nil {
		names = append(names, "before")
	}
	names = append(names, "ours")
	if prev != nil {
		names = append(names, "changes (red = differs from before)")
	}
	if refImg != nil {
		names = append(names, "reference")
	}
	dst := image.NewRGBA(image.Rect(0, 0, len(names)*w+(len(names)-1)*gap, h))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.RGBA{255, 255, 255, 255}), image.Point{}, draw.Src)
	x0 := 0
	for _, n := range names {
		switch {
		case n == "before":
			panel(dst, prev, x0, w, h, true, nil)
		case n == "ours":
			panel(dst, img, x0, w, h, true, nil)
		case strings.HasPrefix(n, "changes"):
			panel(dst, img, x0, w, h, true, func(x, y int) bool { return rgba(img, x, y) != rgba(prev, x, y) })
		case n == "reference":
			panel(dst, refImg, x0, w, h, false, nil)
		}
		x0 += w + gap
	}
	o, err := os.Create(out)
	if err != nil {
		return "", err
	}
	if err := png.Encode(o, dst); err != nil || o.Close() != nil {
		return "", fmt.Errorf("write %s failed", out)
	}

	var t strings.Builder
	fmt.Fprintf(&t, "look: %s, panels left to right: %s; grid line every 8 frame pixels, brighter every 32\n", out, strings.Join(names, ", "))
	bg := background(img)
	sh := shapesOf(img, bg)
	fmt.Fprintf(&t, "frame %dx%d, background %s, %d shapes; colours: %s\n", b.Dx(), b.Dy(), hexOf(bg), len(sh), colours(img))
	for i, s := range sh {
		if i == 15 {
			fmt.Fprintf(&t, "  ... %d smaller shapes\n", len(sh)-15)
			break
		}
		fmt.Fprintf(&t, "  %dx%d %s at x=%d..%d y=%d..%d, %d px\n", s.W(), s.H(), hexOf(s.C), s.X0, s.X1, s.Y0, s.Y1, s.N)
	}
	if prev != nil {
		n, x0, y0, x1, y1 := 0, b.Dx(), b.Dy(), -1, -1
		for y := 0; y < b.Dy(); y++ {
			for x := 0; x < b.Dx(); x++ {
				if rgba(img, x, y) != rgba(prev, x, y) {
					n++
					x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
				}
			}
		}
		if n == 0 {
			fmt.Fprintln(&t, "changes since before: none, the frames are identical")
		} else {
			fmt.Fprintf(&t, "changes since before: %d px, within x=%d..%d y=%d..%d\n", n, x0, x1, y0, y1)
			// ponytail: pairing by size and colour is only meaningful for a few changes (a paddle, a ball); a screen of
			// text has many same-sized letters, so past 8 changes the pairs would be guesses
			if ms := moves(shapesOf(prev, background(prev)), sh); len(ms) > 8 {
				fmt.Fprintf(&t, "  %d shapes differ: the screen changed throughout, compare the panels\n", len(ms))
			} else {
				for _, m := range ms {
					fmt.Fprintln(&t, "  "+m)
				}
			}
		}
	}
	if refImg != nil {
		fmt.Fprintf(&t, "reference colours: %s\n", colours(refImg))
		a, n := refMatch(img, refImg)
		fmt.Fprintf(&t, "reference %dx%d%s: %d of %d frame pixels agree lit/unlit (%.1f%%)\n", refImg.Bounds().Dx(), refImg.Bounds().Dy(), refNote, a, n, 100*float64(a)/float64(n))
	}
	return t.String(), nil
}

// ttyFrame turns a terminal capture (tmux capture-pane -p) of a screen drawn with half blocks into pixels: each
// character is 1 pixel wide and 2 tall, ▀ lights the top, ▄ the bottom, █ both; any other character is unlit.
// Returns nil when the text has no block characters.
func ttyFrame(b []byte) *image.RGBA {
	lines := strings.Split(strings.TrimRight(termCodeRe.ReplaceAllString(string(b), ""), "\n"), "\n")
	w, blocks := 0, false
	for _, l := range lines {
		w = max(w, len([]rune(l)))
		blocks = blocks || strings.ContainsAny(l, "▀▄█")
	}
	if !blocks {
		return nil
	}
	img := image.NewRGBA(image.Rect(0, 0, w, 2*len(lines)))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{0, 0, 0, 255}), image.Point{}, draw.Src)
	on := color.RGBA{255, 255, 255, 255}
	for y, l := range lines {
		for x, r := range []rune(l) {
			if r == '▀' || r == '█' {
				img.SetRGBA(x, 2*y, on)
			}
			if r == '▄' || r == '█' {
				img.SetRGBA(x, 2*y+1, on)
			}
		}
	}
	return img
}

var sgrRe = regexp.MustCompile(`^\x1b\[([0-9;]*)m`)

// ansiFrame is ttyFrame for a colour capture (tmux capture-pane -e -p) in the terminal's real colours: ▀ is the
// foreground on top and the background below, ▄ the reverse, █ both foreground, a space both background, any other
// character the foreground. Default colours as ttyFrame: black background, white foreground. A plain capture lost the
// shades: qwengb's Libbet drew only black and white and every play test passed it (2026-12-18).
// Returns nil when the text has no block characters.
func ansiFrame(b []byte) *image.RGBA {
	type cell struct{ top, bot color.RGBA }
	black, white := color.RGBA{0, 0, 0, 255}, color.RGBA{255, 255, 255, 255}
	fg, bg, rev := white, black, false
	var rows [][]cell
	blocks, w := false, 0
	for _, l := range strings.Split(strings.TrimRight(strings.ReplaceAll(string(b), "\r", ""), "\n"), "\n") {
		var row []cell
		for i := 0; i < len(l); {
			if m := sgrRe.FindStringSubmatch(l[i:]); m != nil {
				fg, bg, rev = sgr(m[1], fg, bg, rev, black, white)
				i += len(m[0])
				continue
			}
			if loc := termCodeRe.FindStringIndex(l[i:]); loc != nil && loc[0] == 0 {
				i += loc[1]
				continue
			}
			r, n := utf8.DecodeRuneInString(l[i:])
			i += n
			f, k := fg, bg
			if rev {
				f, k = bg, fg
			}
			switch r {
			case '▀':
				row, blocks = append(row, cell{f, k}), true
			case '▄':
				row, blocks = append(row, cell{k, f}), true
			case '█':
				row, blocks = append(row, cell{f, f}), true
			case ' ':
				row = append(row, cell{k, k})
			default:
				row = append(row, cell{f, f})
			}
		}
		rows, w = append(rows, row), max(w, len(row))
	}
	if !blocks {
		return nil
	}
	img := image.NewRGBA(image.Rect(0, 0, w, 2*len(rows)))
	draw.Draw(img, img.Bounds(), image.NewUniform(black), image.Point{}, draw.Src)
	for y, row := range rows {
		for x, c := range row {
			img.SetRGBA(x, 2*y, c.top)
			img.SetRGBA(x, 2*y+1, c.bot)
		}
	}
	return img
}

// sgr applies one Select Graphic Rendition sequence's parameters: resets, reverse video, the 16 basic colours, 256
// colours (38;5;n) and true colour (38;2;r;g;b), foreground and background.
func sgr(params string, fg, bg color.RGBA, rev bool, dbg, dfg color.RGBA) (color.RGBA, color.RGBA, bool) {
	p := strings.Split(params, ";")
	num := func(i int) int { n, _ := strconv.Atoi(p[i]); return n }
	for i := 0; i < len(p); i++ {
		switch n := num(i); {
		case n == 0:
			fg, bg, rev = dfg, dbg, false
		case n == 7:
			rev = true
		case n == 27:
			rev = false
		case n == 39:
			fg = dfg
		case n == 49:
			bg = dbg
		case n >= 30 && n <= 37, n >= 90 && n <= 97:
			fg = xterm256(n%10 + 8*boolInt(n >= 90))
		case n >= 40 && n <= 47, n >= 100 && n <= 107:
			bg = xterm256(n%10 + 8*boolInt(n >= 100))
		case (n == 38 || n == 48) && i+2 < len(p) && p[i+1] == "5":
			c := xterm256(num(i + 2))
			if n == 38 {
				fg = c
			} else {
				bg = c
			}
			i += 2
		case (n == 38 || n == 48) && i+4 < len(p) && p[i+1] == "2":
			c := color.RGBA{uint8(num(i + 2)), uint8(num(i + 3)), uint8(num(i + 4)), 255}
			if n == 38 {
				fg = c
			} else {
				bg = c
			}
			i += 4
		}
	}
	return fg, bg, rev
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// xterm256 is the standard xterm palette: 16 basic colours, a 6x6x6 cube, then 24 greys.
func xterm256(n int) color.RGBA {
	basic := [16][3]uint8{{0, 0, 0}, {205, 0, 0}, {0, 205, 0}, {205, 205, 0}, {0, 0, 238}, {205, 0, 205}, {0, 205, 205}, {229, 229, 229},
		{127, 127, 127}, {255, 0, 0}, {0, 255, 0}, {255, 255, 0}, {92, 92, 255}, {255, 0, 255}, {0, 255, 255}, {255, 255, 255}}
	switch {
	case n < 16 && n >= 0:
		return color.RGBA{basic[n][0], basic[n][1], basic[n][2], 255}
	case n < 232 && n >= 16:
		lv := func(v int) uint8 {
			if v == 0 {
				return 0
			}
			return uint8(55 + 40*v)
		}
		n -= 16
		return color.RGBA{lv(n / 36), lv(n / 6 % 6), lv(n % 6), 255}
	case n < 256 && n >= 232:
		g := uint8(8 + 10*(n-232))
		return color.RGBA{g, g, g, 255}
	}
	return color.RGBA{0, 0, 0, 255}
}

// gifFrames decodes every frame of an animated GIF as the viewer sees it (each frame drawn over the ones before);
// nil for anything else. image.Decode gives only the first frame: Libbet's reference is an animation whose first frame
// is the story text, so the play floor it shows later was never compared (qwengb 2026-12-18).
func gifFrames(path string) []*image.RGBA {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	g, err := gif.DecodeAll(f)
	if err != nil || len(g.Image) < 2 {
		return nil
	}
	r := image.Rect(0, 0, g.Config.Width, g.Config.Height)
	canvas := image.NewRGBA(r)
	var out []*image.RGBA
	for _, fr := range g.Image {
		draw.Draw(canvas, fr.Bounds(), fr, fr.Bounds().Min, draw.Over)
		c := image.NewRGBA(r)
		copy(c.Pix, canvas.Pix)
		out = append(out, c)
	}
	return out
}

// colours lists a frame's colours, most used first (at most 6), so a frame drawn in fewer shades than its reference
// shows in the numbers, not only in the picture.
func colours(img *image.RGBA) string {
	n := map[color.RGBA]int{}
	b := img.Bounds()
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			n[rgba(img, x, y)]++
		}
	}
	cs := make([]color.RGBA, 0, len(n))
	for c := range n {
		cs = append(cs, c)
	}
	sort.Slice(cs, func(i, j int) bool { return n[cs[i]] > n[cs[j]] || n[cs[i]] == n[cs[j]] && hexOf(cs[i]) < hexOf(cs[j]) })
	var parts []string
	for i, c := range cs {
		if i == 6 {
			parts = append(parts, fmt.Sprintf("+%d more", len(cs)-6))
			break
		}
		parts = append(parts, fmt.Sprintf("%s %d px", hexOf(c), n[c]))
	}
	return fmt.Sprintf("%d (%s)", len(cs), strings.Join(parts, ", "))
}
