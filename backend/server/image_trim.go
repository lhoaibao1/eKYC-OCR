package server

import (
	"bytes"
	"image"
	"image/draw"
	"image/png"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Logos with wide empty margins (owner, 2026-11-15: "Sửa lại cái logo kìa" — the 3RDVN robot logo is 800×400 with
// the drawing in the middle, so at 44 px high it showed tiny and off to the side). /brand-assets/{name}?trim=1
// serves the same image cropped to its drawing (transparent or near-white margins cut, a small edge kept). Used
// where a logo sits in a header (legal pages, consent, sign-in, eKYC, e-contract) and in the app brand kit; app
// icons and favicons keep their own padding (they never ask for trim).

var trimCache sync.Map // name → trimmed PNG

// trimMargins crops the empty border of an image; ok is false when there is nothing worth cutting.
func trimMargins(buf []byte) ([]byte, bool) {
	src, _, err := image.Decode(bytes.NewReader(buf))
	if err != nil {
		return nil, false
	}
	b := src.Bounds()
	empty := func(x, y int) bool {
		r, g, bl, a := src.At(x, y).RGBA()
		if a < 0x1800 { // (almost) transparent
			return true
		}
		// near-white on an opaque pixel (a logo exported on a white background)
		return a > 0xf000 && r > 0xf200 && g > 0xf200 && bl > 0xf200
	}
	minX, minY, maxX, maxY := b.Max.X, b.Max.Y, b.Min.X-1, b.Min.Y-1
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if !empty(x, y) {
				minX, minY, maxX, maxY = min(minX, x), min(minY, y), max(maxX, x), max(maxY, y)
			}
		}
	}
	if maxX < minX { // nothing drawn
		return nil, false
	}
	pad := max(2, (maxY-minY)/40)
	crop := image.Rect(max(b.Min.X, minX-pad), max(b.Min.Y, minY-pad), min(b.Max.X, maxX+pad+1), min(b.Max.Y, maxY+pad+1))
	if crop.Dx()*crop.Dy() > b.Dx()*b.Dy()*92/100 { // already tight
		return nil, false
	}
	out := image.NewNRGBA(image.Rect(0, 0, crop.Dx(), crop.Dy()))
	draw.Draw(out, out.Bounds(), src, crop.Min, draw.Src)
	var w bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&w, out); err != nil {
		return nil, false
	}
	return w.Bytes(), true
}

// serveTrimmed answers ?trim=1 for a brand image; false = serve the original.
func (s *Server) serveTrimmed(w http.ResponseWriter, r *http.Request, name string) bool {
	low := strings.ToLower(name)
	if r.URL.Query().Get("trim") != "1" || !(strings.HasSuffix(low, ".png") || strings.HasSuffix(low, ".jpg") || strings.HasSuffix(low, ".jpeg") || strings.HasSuffix(low, ".webp")) {
		return false
	}
	if v, ok := trimCache.Load(name); ok {
		serveBytes(w, r, strings.TrimSuffix(name, filepathExt(name))+".png", time.Time{}, v.([]byte))
		return true
	}
	data, _, err := s.getFile(r.Context(), areaBrand, name)
	if err != nil {
		return false
	}
	out, ok := trimMargins(data)
	if !ok {
		return false
	}
	trimCache.Store(name, out)
	serveBytes(w, r, strings.TrimSuffix(name, filepathExt(name))+".png", time.Time{}, out)
	return true
}

func filepathExt(name string) string {
	if i := strings.LastIndex(name, "."); i >= 0 {
		return name[i:]
	}
	return ""
}
