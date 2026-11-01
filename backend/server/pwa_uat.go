package server

import (
	"image"
	"image/color"
	"image/draw"
	"net/http"
	"unicode/utf8"
)

// The UAT app on a phone next to the real one (owner, 2026-10-30: "PWA khi cài thì UAT nó vẫn nhận thành 1 cả PROD"):
// the two are separate apps already (different addresses), but they had the same name and icon. In UAT mode the
// name ends in "UAT" and the icon, iPhone launch image included, carries an orange UAT band.

// uatName: name + " UAT", the name cut so the whole fits in max characters (0: no limit).
func uatName(name string, max int) string {
	const tag = " UAT"
	if max > 0 && utf8.RuneCountInString(name)+len(tag) > max {
		name = string([]rune(name)[:max-len(tag)])
	}
	return name + tag
}

// builtinIcon: the default app icon from the public folder.
func (s *Server) builtinIcon() (image.Image, error) {
	f, err := http.Dir(s.publicDir()).Open("/pwa/icon-512.png")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	return img, err
}

// uatGlyphs: U, A, T on a 5×5 grid.
var uatGlyphs = [3][5]string{
	{"X...X", "X...X", "X...X", "X...X", ".XXX."},
	{".XXX.", "X...X", "XXXXX", "X...X", "X...X"},
	{"XXXXX", "..X..", "..X..", "..X..", "..X.."},
}

// uatBadge: the image cropped to a centred square with an orange band and "UAT" in white across its lower part,
// inside the circle Android keeps of a maskable icon.
func uatBadge(src image.Image) image.Image {
	b := src.Bounds()
	side := min(b.Dx(), b.Dy())
	x0, y0 := b.Min.X+(b.Dx()-side)/2, b.Min.Y+(b.Dy()-side)/2
	out := image.NewNRGBA(image.Rect(0, 0, side, side))
	draw.Draw(out, out.Bounds(), src, image.Pt(x0, y0), draw.Src)
	top, h := side*60/100, side*20/100
	draw.Draw(out, image.Rect(0, top, side, top+h), &image.Uniform{color.NRGBA{0xf9, 0x73, 0x16, 0xff}}, image.Point{}, draw.Src)
	cell := max(1, h*12/100)
	left := (side - 17*cell) / 2
	y := top + (h-5*cell)/2
	white := &image.Uniform{color.White}
	for g, rows := range uatGlyphs {
		gx := left + g*6*cell
		for ry, row := range rows {
			for rx, c := range row {
				if c == 'X' {
					at := image.Pt(gx+rx*cell, y+ry*cell)
					draw.Draw(out, image.Rectangle{Min: at, Max: at.Add(image.Pt(cell, cell))}, white, image.Point{}, draw.Src)
				}
			}
		}
	}
	return out
}
