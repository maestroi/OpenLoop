package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestReadPPMAndScale(t *testing.T) {
	ppm := append([]byte("P6\n2 1\n255\n"), 255, 0, 0, 0, 255, 0)
	img, err := readPPM(bytes.NewReader(ppm))
	if err != nil {
		t.Fatal(err)
	}
	big := scaleUp(img, 4)
	if big.Bounds().Dx() != 8 || big.Bounds().Dy() != 4 {
		t.Fatalf("size %v", big.Bounds())
	}
	if r, g, _, _ := big.At(3, 3).RGBA(); r>>8 != 255 || g != 0 {
		t.Errorf("left block should be red")
	}
	if r, g, _, _ := big.At(4, 0).RGBA(); g>>8 != 255 || r != 0 {
		t.Errorf("right block should be green")
	}
	if _, err := readPPM(bytes.NewReader(ppm[:len(ppm)-2])); err == nil {
		t.Error("short pixel data must be an error")
	}
	if _, err := readPPM(bytes.NewReader([]byte("P5\n1 1\n255\nx"))); err == nil {
		t.Error("P5 must be rejected")
	}
}

func TestVisionNote(t *testing.T) {
	if n := visionNote(); !strings.Contains(n, " look FRAME ") || !strings.Contains(n, "the picture and the numbers agree") {
		t.Fatalf("note: %q", n)
	}
	t.Setenv("OPENLOOP_VISION", "off")
	if visionNote() != "" {
		t.Error("OPENLOOP_VISION=off must drop the note")
	}
}
