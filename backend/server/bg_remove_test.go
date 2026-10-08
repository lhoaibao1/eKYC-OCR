package server

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestRemoveLogoBackground(t *testing.T) {
	// Light grey canvas, a dark ring, a white inside the ring.
	img := image.NewNRGBA(image.Rect(0, 0, 60, 40))
	for y := 0; y < 40; y++ {
		for x := 0; x < 60; x++ {
			c := color.NRGBA{250, 250, 250, 255}
			if x >= 15 && x < 45 && y >= 10 && y < 30 {
				c = color.NRGBA{10, 30, 120, 255}
				if x >= 20 && x < 40 && y >= 15 && y < 25 {
					c = color.NRGBA{255, 255, 255, 255}
				}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	out, ok := removeLogoBackground(buf.Bytes())
	if !ok {
		t.Fatal("not processed")
	}
	res, _ := png.Decode(bytes.NewReader(out))
	n := res.(*image.NRGBA)
	if n.NRGBAAt(2, 2).A != 0 {
		t.Fatal("background kept")
	}
	if n.NRGBAAt(30, 20).A != 255 {
		t.Fatal("white inside the drawing was removed")
	}
	if n.NRGBAAt(17, 12).A != 255 {
		t.Fatal("the drawing was removed")
	}
	if _, ok := removeLogoBackground(out); ok {
		t.Fatal("an already transparent picture must be left alone")
	}
}
