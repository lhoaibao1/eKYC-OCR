package server

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestPwaRender(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 300, 200)) // not square, transparent with a red middle
	for y := 50; y < 150; y++ {
		for x := 100; x < 200; x++ {
			src.SetNRGBA(x, y, color.NRGBA{255, 0, 0, 255})
		}
	}
	for _, size := range []int{180, 192, 512} {
		img, err := png.Decode(bytes.NewReader(renderIcon(src, size)))
		if err != nil || img.Bounds().Dx() != size || img.Bounds().Dy() != size {
			t.Fatalf("icon %d: %v %v", size, err, img.Bounds())
		}
		if r, g, b, _ := img.At(size/2, size/2).RGBA(); r>>8 < 200 || g>>8 > 60 || b>>8 > 60 {
			t.Fatalf("icon %d centre not red", size)
		}
		if r, g, b, a := img.At(1, 1).RGBA(); a>>8 != 255 || r>>8 < 250 || g>>8 < 250 || b>>8 < 250 {
			t.Fatalf("icon %d corner should be white (no transparency on iOS)", size)
		}
	}
	boot, err := png.Decode(bytes.NewReader(renderBoot(src, parseHex("#112233"), 1320, 2868, 60)))
	if err != nil || boot.Bounds().Dx() != 1320 || boot.Bounds().Dy() != 2868 {
		t.Fatalf("boot %v %v", err, boot.Bounds())
	}
	if r, g, b, _ := boot.At(5, 5).RGBA(); r>>8 != 0x11 || g>>8 != 0x22 || b>>8 != 0x33 {
		t.Fatal("boot background colour")
	}
	if r, _, _, _ := boot.At(660, 1434).RGBA(); r>>8 < 200 {
		t.Fatal("boot image not centred")
	}
}

func TestPwaRoutesMatchSizes(t *testing.T) {
	r := chi.NewRouter()
	var got string
	r.Get("/pwa/icon-{size}.png", func(w http.ResponseWriter, r *http.Request) { got = chi.URLParam(r, "size") })
	r.Get("/pwa/boot-{w}-{h}-{s}.png", func(w http.ResponseWriter, r *http.Request) {
		got = chi.URLParam(r, "w") + "x" + chi.URLParam(r, "h") + "@" + chi.URLParam(r, "s")
	})
	for path, want := range map[string]string{"/pwa/icon-192.png": "192", "/pwa/boot-440-956-3.png": "440x956@3"} {
		got = ""
		r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
		if got != want {
			t.Fatalf("%s: %q", path, got)
		}
	}
}
