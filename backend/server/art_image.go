package server

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
)

// Uploaded art is re-encoded so pages never ship multi-megabyte PNGs: a display copy capped at
// artFullWidth and, for campaign galleries, a card thumbnail capped at artThumbWidth. Both are JPEG on a
// white ground (banners have no meaningful transparency). Only the standard library is used, so the
// scaler is a plain area average, which is what downscaling photos needs anyway.

const (
	// Sharp on 2× screens (owner, 2026-09-30: 1920 px looked blurry on Retina / 2K displays).
	artFullWidth  = 3840
	artThumbWidth = 960
	artMaxPixels  = 5000 * 5000
)

// scaleToWidth returns src scaled down to at most maxW wide, keeping the aspect ratio, flattened on white.
func scaleToWidth(src image.Image, maxW int) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dw, dh := w, h
	if w > maxW {
		dw = maxW
		dh = int(float64(h)*float64(maxW)/float64(w) + 0.5)
		if dh < 1 {
			dh = 1
		}
	}
	flat := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(flat, flat.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	draw.Draw(flat, flat.Bounds(), src, b.Min, draw.Over)
	if dw == w && dh == h {
		return flat
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	sx := float64(w) / float64(dw)
	sy := float64(h) / float64(dh)
	for y := 0; y < dh; y++ {
		y0 := int(float64(y) * sy)
		y1 := int(float64(y+1) * sy)
		if y1 <= y0 {
			y1 = y0 + 1
		}
		if y1 > h {
			y1 = h
		}
		for x := 0; x < dw; x++ {
			x0 := int(float64(x) * sx)
			x1 := int(float64(x+1) * sx)
			if x1 <= x0 {
				x1 = x0 + 1
			}
			if x1 > w {
				x1 = w
			}
			var r, g, bl, n uint32
			for yy := y0; yy < y1; yy++ {
				row := flat.Pix[yy*flat.Stride:]
				for xx := x0; xx < x1; xx++ {
					p := row[xx*4:]
					r += uint32(p[0])
					g += uint32(p[1])
					bl += uint32(p[2])
					n++
				}
			}
			o := dst.Pix[y*dst.Stride+x*4:]
			o[0], o[1], o[2], o[3] = uint8(r/n), uint8(g/n), uint8(bl/n), 255
		}
	}
	return dst
}

func encodeJPEG(img image.Image, quality int) ([]byte, error) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// renderArt decodes an upload and returns the display JPEG and, when thumb is set, the card JPEG.
func renderArt(raw []byte, thumb bool) (full, small []byte, err error) {
	full, small, _, err = renderArtExt(raw, thumb)
	return full, small, err
}

// renderArtExt is renderArt that also says the display file's format: "gif" for a GIF kept as it is (so an
// animation keeps moving; owner, 2026-10-01), else "jpg".
func renderArtExt(raw []byte, thumb bool) (full, small []byte, ext string, err error) {
	src, format, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, nil, "", err
	}
	ext = "jpg"
	if format == "gif" && len(raw) <= 12<<20 {
		full, ext = raw, "gif"
	} else if format == "jpeg" && src.Bounds().Dx() <= artFullWidth {
		full = raw // already a JPEG of a fine size: keep it as it is, a second encode only loses detail
	} else if full, err = encodeJPEG(scaleToWidth(src, artFullWidth), 92); err != nil {
		return nil, nil, "", err
	}
	if thumb {
		if small, err = encodeJPEG(scaleToWidth(src, artThumbWidth), 88); err != nil {
			return nil, nil, "", err
		}
	}
	return full, small, ext, nil
}
