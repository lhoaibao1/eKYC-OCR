package server

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

// A logo drawn in the middle of a wide transparent canvas comes back cropped to the drawing (plus a small edge);
// an already tight one is left alone.
func TestTrimMargins(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 800, 400))
	for y := 150; y < 250; y++ {
		for x := 100; x < 700; x++ {
			img.Set(x, y, color.NRGBA{0x0d, 0x2a, 0x66, 0xff})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	out, ok := trimMargins(buf.Bytes())
	if !ok {
		t.Fatal("not trimmed")
	}
	got, _ := png.Decode(bytes.NewReader(out))
	if b := got.Bounds(); b.Dx() < 600 || b.Dx() > 620 || b.Dy() < 100 || b.Dy() > 115 {
		t.Fatalf("trimmed to %v", b)
	}
	if _, ok := trimMargins(out); ok {
		t.Fatal("a tight logo was trimmed again")
	}
}
