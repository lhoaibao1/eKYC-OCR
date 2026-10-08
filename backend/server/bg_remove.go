package server

import (
	"bytes"
	"image"

	"image/draw"
	"image/png"
	"sort"
)

// removeLogoBackground makes a logo's flat background transparent (owner, 2026-10-01). It reads the colour along
// the picture's edge; if the edge is one plain colour (a white or light-grey canvas), it floods inward from the
// edge through pixels close to that colour and clears them, softening the border so the outline stays smooth.
// Colour enclosed by the drawing (the white face of the mascot, the inside of letters) is not touched, because the
// flood only reaches what is connected to the edge. Pictures that are already transparent or have a busy edge
// (a photo) are left alone. Returns PNG bytes.
func removeLogoBackground(buf []byte) ([]byte, bool) {
	src, _, err := image.Decode(bytes.NewReader(buf))
	if err != nil {
		return buf, false
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 8 || h < 8 || w*h > 25_000_000 {
		return buf, false
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), src, b.Min, draw.Src)
	at := func(x, y int) []uint8 { i := y*img.Stride + x*4; return img.Pix[i : i+4] }

	// The edge: mostly transparent already → nothing to do; otherwise its typical colour is the background.
	var edge [][3]int
	clear := 0
	for x := 0; x < w; x++ {
		for _, y := range []int{0, h - 1} {
			p := at(x, y)
			if p[3] < 40 {
				clear++
			}
			edge = append(edge, [3]int{int(p[0]), int(p[1]), int(p[2])})
		}
	}
	for y := 1; y < h-1; y++ {
		for _, x := range []int{0, w - 1} {
			p := at(x, y)
			if p[3] < 40 {
				clear++
			}
			edge = append(edge, [3]int{int(p[0]), int(p[1]), int(p[2])})
		}
	}
	if clear*2 > len(edge) {
		return buf, false
	}
	med := func(c int) int {
		v := make([]int, len(edge))
		for i, e := range edge {
			v[i] = e[c]
		}
		sort.Ints(v)
		return v[len(v)/2]
	}
	bg := [3]int{med(0), med(1), med(2)}
	dist := func(p []uint8) int {
		d := 0
		for c := 0; c < 3; c++ {
			x := int(p[c]) - bg[c]
			if x < 0 {
				x = -x
			}
			if x > d {
				d = x
			}
		}
		return d
	}
	const tol = 30
	near := 0
	for _, e := range edge {
		if dist([]uint8{uint8(e[0]), uint8(e[1]), uint8(e[2])}) <= tol {
			near++
		}
	}
	if near*100 < len(edge)*85 { // a busy edge: a photo or art that runs to the border
		return buf, false
	}

	// Flood from the edge through background-coloured pixels.
	bgMask := make([]bool, w*h)
	queue := make([]int, 0, 2*(w+h))
	push := func(x, y int) {
		i := y*w + x
		if bgMask[i] || dist(at(x, y)) > tol {
			return
		}
		bgMask[i] = true
		queue = append(queue, i)
	}
	for x := 0; x < w; x++ {
		push(x, 0)
		push(x, h-1)
	}
	for y := 0; y < h; y++ {
		push(0, y)
		push(w-1, y)
	}
	for len(queue) > 0 {
		i := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		x, y := i%w, i/w
		if x > 0 {
			push(x-1, y)
		}
		if x < w-1 {
			push(x+1, y)
		}
		if y > 0 {
			push(x, y-1)
		}
		if y < h-1 {
			push(x, y+1)
		}
	}
	removed := 0
	for i := range bgMask {
		if bgMask[i] {
			removed++
		}
	}
	if removed*100 < w*h*3 || removed*100 > w*h*97 {
		return buf, false
	}
	// Clear the background; pixels on its border that are still close to it fade out (anti-aliased outline).
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			p := at(x, y)
			if bgMask[y*w+x] {
				p[3] = 0
				continue
			}
			touches := (x > 0 && bgMask[y*w+x-1]) || (x < w-1 && bgMask[y*w+x+1]) || (y > 0 && bgMask[(y-1)*w+x]) || (y < h-1 && bgMask[(y+1)*w+x])
			if !touches {
				continue
			}
			if d := dist(p); d < 3*tol {
				k := float64(d-tol) / float64(2*tol)
				if k < 0 {
					k = 0
				}
				p[3] = uint8(float64(p[3]) * (0.35 + 0.65*k))
			}
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return buf, false
	}
	return out.Bytes(), true
}
