package server

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"sort"
)

// Uploaded brand images are shown small (sidebar, favicon, mails), so a 5 MB export is scaled down and
// re-encoded before it is stored: the page downloads a few dozen KB instead of megabytes.

const brandMaxBytes = 5 << 20

// brandMaxSide is the longest edge kept for each kind of brand image (2x the largest size it is drawn at).
func brandMaxSide(kind string) int {
	switch kind {
	case "favicon":
		return 256
	case "mark", "mark_dark":
		return 512
	default:
		return 800
	}
}

// fitImage returns a smaller png/jpeg when buf is bigger than maxSide, keeping transparency. GIF and ICO are
// kept as they are (animation, several sizes). ok is false when nothing needed to change.
func fitImage(buf []byte, ext string, maxSide int) ([]byte, string, bool) {
	if ext != "png" && ext != "jpg" {
		return nil, "", false
	}
	src, _, err := image.Decode(bytes.NewReader(buf))
	if err != nil {
		return nil, "", false
	}
	b := src.Bounds()
	if b.Dx() <= maxSide && b.Dy() <= maxSide && (ext != "png" || len(buf) < 96<<10) {
		return nil, "", false
	}
	small := shrinkKeepAlpha(src, maxSide)
	var out bytes.Buffer
	if ext == "jpg" {
		if err := jpeg.Encode(&out, small, &jpeg.Options{Quality: 86}); err != nil {
			return nil, "", false
		}
	} else if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&out, flatPalette(small)); err != nil {
		return nil, "", false
	}
	if out.Len() >= len(buf) {
		return nil, "", false
	}
	return out.Bytes(), ext, true
}

// shrinkKeepAlpha is an area-average downscale that weights colour by alpha, so edges of a transparent logo
// don't pick up a dark or white fringe.
func shrinkKeepAlpha(src image.Image, maxSide int) *image.NRGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dw, dh := w, h
	if w >= h && w > maxSide {
		dw, dh = maxSide, max(1, int(float64(h)*float64(maxSide)/float64(w)+0.5))
	} else if h > w && h > maxSide {
		dw, dh = max(1, int(float64(w)*float64(maxSide)/float64(h)+0.5)), maxSide
	}
	flat := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(flat, flat.Bounds(), src, b.Min, draw.Src)
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		y0, y1 := y*h/dh, max((y+1)*h/dh, y*h/dh+1)
		for x := 0; x < dw; x++ {
			x0, x1 := x*w/dw, max((x+1)*w/dw, x*w/dw+1)
			var r, g, bl, a, n float64
			for yy := y0; yy < y1; yy++ {
				for xx := x0; xx < x1; xx++ {
					c := flat.NRGBAAt(xx, yy)
					al := float64(c.A)
					r += float64(c.R) * al
					g += float64(c.G) * al
					bl += float64(c.B) * al
					a += al
					n++
				}
			}
			if a > 0 {
				dst.SetNRGBA(x, y, color.NRGBA{uint8(r/a + .5), uint8(g/a + .5), uint8(bl/a + .5), uint8(a/n + .5)})
			}
		}
	}
	return dst
}

// flatPalette turns a logo-like image (a few flat colours plus their anti-aliased edges) into a 256-colour
// PNG, which is several times smaller. Photos and gradients, where 256 colours would band, stay true colour.
func flatPalette(img *image.NRGBA) image.Image {
	counts := map[uint32]int{}
	total := 0
	for i := 0; i+3 < len(img.Pix); i += 4 {
		counts[bucket(img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3])]++
		total++
	}
	type entry struct {
		key uint32
		n   int
	}
	list := make([]entry, 0, len(counts))
	for k, n := range counts {
		list = append(list, entry{k, n})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].n > list[j].n })
	if len(list) > 255 {
		covered := 0
		for _, e := range list[:255] {
			covered += e.n
		}
		if float64(covered) < 0.995*float64(total) {
			return img
		}
		list = list[:255]
	}
	pal := color.Palette{color.NRGBA{}}
	for _, e := range list {
		if e.key>>24 == 0 {
			continue
		}
		pal = append(pal, color.NRGBA{uint8(e.key>>16) << 3, uint8(e.key>>8) << 3, uint8(e.key) << 3, uint8(e.key>>24) << 3})
	}
	for i := 1; i < len(pal); i++ { // bucket centres, not bucket floors; the top alpha bucket is fully opaque
		c := pal[i].(color.NRGBA)
		alpha := c.A | 4
		if c.A == 31<<3 {
			alpha = 255
		}
		pal[i] = color.NRGBA{c.R | 4, c.G | 4, c.B | 4, alpha}
	}
	out := image.NewPaletted(img.Bounds(), pal)
	draw.Draw(out, out.Bounds(), img, img.Bounds().Min, draw.Src)
	return out
}

// bucket keeps 5 bits per channel; fully transparent pixels share one bucket.
func bucket(r, g, b, a uint8) uint32 {
	if a < 8 {
		return 0
	}
	return uint32(a>>3)<<24 | uint32(r>>3)<<16 | uint32(g>>3)<<8 | uint32(b>>3)
}
