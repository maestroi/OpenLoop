package ppm

import (
	"bytes"
	"testing"
)

func TestReadPPMAndScale(t *testing.T) {
	img, err := ReadPPM(bytes.NewReader(append([]byte("P6\n2 1\n255\n"), 255, 0, 0, 0, 255, 0)))
	if err != nil {
		t.Fatal(err)
	}
	big := ScaleUp(img, 4)
	if big.Bounds().Dx() != 8 || big.Bounds().Dy() != 4 {
		t.Fatalf("size %v", big.Bounds())
	}
	if r, g, _, _ := big.At(3, 3).RGBA(); r>>8 != 255 || g != 0 {
		t.Errorf("left block should be red")
	}
	if r, g, _, _ := big.At(4, 0).RGBA(); g>>8 != 255 || r != 0 {
		t.Errorf("right block should be green")
	}
	short := append([]byte("P6\n2 1\n255\n"), 255, 0, 0, 0, 255, 0)
	if _, err := ReadPPM(bytes.NewReader(short[:len(short)-2])); err == nil {
		t.Error("short pixel data must be an error")
	}
	if _, err := ReadPPM(bytes.NewReader([]byte("P5\n1 1\n255\nx"))); err == nil {
		t.Error("P5 must be rejected")
	}
}
