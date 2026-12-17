// Package ppm reads the P6 screenshots the emulator projects write with --screenshot, scales them, and converts them for browsers.
package ppm

import (
	"bufio"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"strconv"
)

// ReadPPM parses a binary P6 PPM (8-bit): the frame format the emulator projects write with --screenshot.
func ReadPPM(r io.Reader) (*image.RGBA, error) {
	br := bufio.NewReader(r)
	var magic string
	var w, h, maxv int
	if _, err := fmt.Fscan(br, &magic, &w, &h, &maxv); err != nil || magic != "P6" {
		return nil, fmt.Errorf("not a P6 PPM")
	}
	if w <= 0 || h <= 0 || w > 8192 || h > 8192 || maxv != 255 {
		return nil, fmt.Errorf("unsupported PPM size %dx%d max %d", w, h, maxv)
	}
	if _, err := br.ReadByte(); err != nil { // the single whitespace byte after the header
		return nil, err
	}
	buf := make([]byte, w*h*3)
	if _, err := io.ReadFull(br, buf); err != nil {
		return nil, fmt.Errorf("short pixel data: %w", err)
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < w*h; i++ {
		img.Set(i%w, i/w, color.RGBA{buf[3*i], buf[3*i+1], buf[3*i+2], 255})
	}
	return img, nil
}

// ScaleUp enlarges by an integer factor with nearest neighbour, so pixels stay crisp and a vision model can see them.
func ScaleUp(src *image.RGBA, f int) *image.RGBA {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx()*f, b.Dy()*f))
	for y := 0; y < dst.Bounds().Dy(); y++ {
		for x := 0; x < dst.Bounds().Dx(); x++ {
			dst.Set(x, y, src.At(x/f, y/f))
		}
	}
	return dst
}

// RunPNG: `openloop png IN.ppm OUT.png [scale]` (default scale 8: a 64x32 frame becomes 512x256, a few hundred image tokens).
func RunPNG(args []string) {
	if len(args) < 2 || len(args) > 3 {
		fmt.Fprintln(os.Stderr, "usage: openloop png IN.ppm OUT.png [scale]")
		os.Exit(2)
	}
	scale := 8
	if len(args) == 3 {
		n, err := strconv.Atoi(args[2])
		if err != nil || n < 1 || n > 32 {
			fmt.Fprintln(os.Stderr, "scale must be 1..32")
			os.Exit(2)
		}
		scale = n
	}
	in, err := os.Open(args[0])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer in.Close()
	img, err := ReadPPM(in)
	if err != nil {
		fmt.Fprintln(os.Stderr, args[0]+":", err)
		os.Exit(1)
	}
	out, err := os.Create(args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := png.Encode(out, ScaleUp(img, scale)); err != nil || out.Close() != nil {
		fmt.Fprintln(os.Stderr, "write failed")
		os.Exit(1)
	}
	b := img.Bounds()
	fmt.Printf("%s: %dx%d -> %dx%d\n", args[1], b.Dx(), b.Dy(), b.Dx()*scale, b.Dy()*scale)
	os.Exit(0)
}

// ToPNG converts a binary P6 image (what nes-cli --screenshot writes) so browsers can show it.
func ToPNG(r io.Reader, w io.Writer) error {
	var wd, ht, maxv int
	if _, err := fmt.Fscanf(r, "P6\n%d %d\n%d\n", &wd, &ht, &maxv); err != nil || wd <= 0 || ht <= 0 || wd > 4096 || ht > 4096 || maxv != 255 {
		return fmt.Errorf("not a P6 ppm")
	}
	buf := make([]byte, wd*ht*3)
	if _, err := io.ReadFull(r, buf); err != nil {
		return err
	}
	img := image.NewRGBA(image.Rect(0, 0, wd, ht))
	for i := 0; i < wd*ht; i++ {
		img.Set(i%wd, i/wd, color.RGBA{buf[i*3], buf[i*3+1], buf[i*3+2], 255})
	}
	return png.Encode(w, img)
}
