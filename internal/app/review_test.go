package app

import (
	"strings"
	"testing"
)

func TestVisionNote(t *testing.T) {
	if n := visionNote(); !strings.Contains(n, " look FRAME ") || !strings.Contains(n, "the picture and the numbers agree") {
		t.Fatalf("note: %q", n)
	}
	t.Setenv("OPENLOOP_VISION", "off")
	if visionNote() != "" {
		t.Error("OPENLOOP_VISION=off must drop the note")
	}
}
