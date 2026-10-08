package server

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"testing"
)

func TestRenderArtKeepsJPEG(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 2400, 600))
	var j, p bytes.Buffer
	_ = jpeg.Encode(&j, img, &jpeg.Options{Quality: 95})
	_ = png.Encode(&p, img)
	full, _, err := renderArt(j.Bytes(), false)
	if err != nil || !bytes.Equal(full, j.Bytes()) {
		t.Fatalf("a JPEG within %d px must be stored untouched", artFullWidth)
	}
	full, small, err := renderArt(p.Bytes(), true)
	if err != nil || bytes.Equal(full, p.Bytes()) || len(small) == 0 {
		t.Fatal("a PNG is re-encoded and gets a thumbnail")
	}
	if c, _, _ := image.DecodeConfig(bytes.NewReader(full)); c.Width != 2400 {
		t.Fatalf("width kept: %d", c.Width)
	}
}

func TestRenderArtKeepsGIF(t *testing.T) {
	g := &gif.GIF{Image: []*image.Paletted{image.NewPaletted(image.Rect(0, 0, 80, 40), color.Palette{color.Black, color.White}), image.NewPaletted(image.Rect(0, 0, 80, 40), color.Palette{color.White, color.Black})}, Delay: []int{10, 10}}
	var b bytes.Buffer
	_ = gif.EncodeAll(&b, g)
	full, small, ext, err := renderArtExt(b.Bytes(), true)
	if err != nil || ext != "gif" || !bytes.Equal(full, b.Bytes()) || len(small) == 0 {
		t.Fatalf("gif: %v %s", err, ext)
	}
}
