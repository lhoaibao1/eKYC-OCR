package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// The installed phone app's own look (owner, 2026-10-09: "icon app với ảnh mở màn k cho thay đổi là sao"): the
// icon on the home screen, the launch screen (an image on a background colour) and the short name under the icon
// are set in Cài đặt → Giao diện → Ứng dụng điện thoại. The manifest, the icons in every size and the iPhone launch
// images for every screen are drawn from those here. Without a custom image the built-in ones under /pwa are used.
// Phones read the icon and launch screen when the app is added to the home screen: after a change, people re-add it.

type pwaApp struct {
	IconURL    string `json:"icon_url"`
	SplashURL  string `json:"splash_url"`
	SplashBg   string `json:"splash_bg"`   // #rrggbb, launch screen background
	SplashSize int    `json:"splash_size"` // launch image width, % of the screen width (20–100)
	ShortName  string `json:"short_name"`  // under the icon, ≤ 12 characters
}

const pwaAppKey = "pwa_app"
const pwaDefaultBg = "#011e6c"
const pwaThemeColor = "#07060f"

// pwaLaunchBg: the launch screen behind the icon is always the Aurora dark ground the app opens on
// (spa-loading-template.html), so the phone goes straight from it into the app (owner, 2026-10-30: "có màn hình xanh lè
// xong mới load"). The colour once picked in Cài đặt (splash_bg) is no longer used.
const pwaLaunchBg = pwaThemeColor

func (s *Server) pwaApp(ctx context.Context) pwaApp {
	app := pwaApp{SplashSize: 60}
	if raw, _ := s.lite.TenantSetting(ctx, uuid.Nil, pwaAppKey); raw != "" {
		_ = json.Unmarshal([]byte(raw), &app)
	}
	if app.SplashSize < 20 || app.SplashSize > 100 {
		app.SplashSize = 60
	}
	return app
}

func (s *Server) savePwaApp(ctx context.Context, app pwaApp) error {
	raw, _ := json.Marshal(app)
	pwaCache.Range(func(k, _ any) bool { pwaCache.Delete(k); return true })
	return s.lite.SaveTenantSetting(ctx, uuid.Nil, pwaAppKey, string(raw))
}

// applyPwaSettings takes the editable fields (not the images) from an appearance save.
func (s *Server) applyPwaSettings(ctx context.Context, in *pwaApp) error {
	if in == nil {
		return nil
	}
	app := s.pwaApp(ctx)
	bg := strings.TrimSpace(in.SplashBg)
	if bg != "" && !colorRE.MatchString(bg) {
		return fmt.Errorf("màu nền màn hình mở app phải dạng #rrggbb")
	}
	name := strings.TrimSpace(in.ShortName)
	if utf8.RuneCountInString(name) > 12 {
		return fmt.Errorf("tên dưới icon tối đa 12 ký tự")
	}
	app.SplashBg, app.ShortName = bg, name
	if in.SplashSize >= 20 && in.SplashSize <= 100 {
		app.SplashSize = in.SplashSize
	}
	return s.savePwaApp(ctx, app)
}

// POST /tenant/appearance/app-asset (multipart kind=icon|splash, file) — and DELETE ?kind= to go back to the default.
func (s *Server) uploadAppAsset(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	app := s.pwaApp(r.Context())
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	if r.Method == http.MethodDelete {
		switch kind {
		case "icon":
			app.IconURL = ""
		case "splash":
			app.SplashURL = ""
		default:
			platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "unknown kind")
			return
		}
		if err := s.savePwaApp(r.Context(), app); err != nil {
			writeInternal(w, r, err)
			return
		}
		platformhttp.WriteData(w, http.StatusOK, s.loadAppearance(r.Context()))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, brandMaxBytes+64<<10)
	if err := r.ParseMultipartForm(brandMaxBytes); err != nil {
		platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "ảnh tối đa 5 MB")
		return
	}
	if kind == "" {
		kind = strings.TrimSpace(r.FormValue("kind"))
	}
	if kind != "icon" && kind != "splash" {
		platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "unknown kind")
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "file is required")
		return
	}
	defer file.Close()
	buf, err := io.ReadAll(io.LimitReader(file, brandMaxBytes+1))
	if err != nil || len(buf) == 0 || len(buf) > brandMaxBytes {
		platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "ảnh tối đa 5 MB")
		return
	}
	ext := sniffImage(buf)
	if ext != "png" && ext != "jpg" {
		platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "chỉ nhận ảnh PNG hoặc JPG")
		return
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(buf))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 8000 || cfg.Height > 8000 {
		platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "không đọc được ảnh")
		return
	}
	if kind == "icon" && (cfg.Width < 192 || cfg.Height < 192) {
		platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "icon cần ít nhất 192×192 px (nên 512×512 px, ảnh vuông)")
		return
	}
	maxSide := 1024
	if kind == "splash" {
		maxSide = 2048
	}
	if next, nextExt, ok := fitImage(buf, ext, maxSide); ok {
		buf, ext = next, nextExt
	}
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		writeInternal(w, r, err)
		return
	}
	name := hex.EncodeToString(raw[:]) + "." + ext
	if err := os.MkdirAll(s.brandDir(), 0o750); err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := s.putFile(r.Context(), areaBrand, name, buf, 0o640); err != nil {
		writeInternal(w, r, err)
		return
	}
	url := "/api/v1/brand-assets/" + name
	if kind == "icon" {
		app.IconURL = url
	} else {
		app.SplashURL = url
	}
	if err := s.savePwaApp(r.Context(), app); err != nil {
		writeInternal(w, r, err)
		return
	}
	_ = s.auditTenant(r, "appearance.app_asset", kind)
	platformhttp.WriteData(w, http.StatusOK, s.loadAppearance(r.Context()))
}

// brandImage opens an uploaded brand image by its /api/v1/brand-assets/ URL.
func (s *Server) brandImage(url string) (image.Image, error) {
	name := strings.TrimPrefix(url, "/api/v1/brand-assets/")
	if name == url || !assetNameOK(name) {
		return nil, fmt.Errorf("not a brand asset")
	}
	data, _, err := s.getFile(context.Background(), areaBrand, name)
	if err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	return img, err
}

var pwaCache sync.Map // key → []byte (png)

func parseHex(c string) color.NRGBA {
	v, err := strconv.ParseUint(strings.TrimPrefix(c, "#"), 16, 32)
	if err != nil || len(c) != 7 {
		v, _ = strconv.ParseUint(strings.TrimPrefix(pwaDefaultBg, "#"), 16, 32)
	}
	return color.NRGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 255}
}

// resample scales src to exactly w×h (bilinear; area-average when shrinking a lot).
func resample(src image.Image, w, h int) *image.NRGBA {
	b := src.Bounds()
	if b.Dx() >= 2*w && b.Dy() >= 2*h {
		// shrink in steps that keep detail, then finish bilinearly
		src = shrinkKeepAlpha(src, max(w, h)*2)
		b = src.Bounds()
	}
	flat := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(flat, flat.Bounds(), src, b.Min, draw.Src)
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	sw, sh := float64(b.Dx()), float64(b.Dy())
	for y := 0; y < h; y++ {
		fy := (float64(y)+0.5)*sh/float64(h) - 0.5
		y0 := int(fy)
		if fy < 0 {
			y0, fy = 0, 0
		}
		y1 := min(y0+1, b.Dy()-1)
		ty := fy - float64(y0)
		for x := 0; x < w; x++ {
			fx := (float64(x)+0.5)*sw/float64(w) - 0.5
			x0 := int(fx)
			if fx < 0 {
				x0, fx = 0, 0
			}
			x1 := min(x0+1, b.Dx()-1)
			tx := fx - float64(x0)
			c00, c10, c01, c11 := flat.NRGBAAt(x0, y0), flat.NRGBAAt(x1, y0), flat.NRGBAAt(x0, y1), flat.NRGBAAt(x1, y1)
			mix := func(a, b2, c, d uint8) uint8 {
				top := float64(a)*(1-tx) + float64(b2)*tx
				bot := float64(c)*(1-tx) + float64(d)*tx
				return uint8(top*(1-ty) + bot*ty + 0.5)
			}
			dst.SetNRGBA(x, y, color.NRGBA{mix(c00.R, c10.R, c01.R, c11.R), mix(c00.G, c10.G, c01.G, c11.G), mix(c00.B, c10.B, c01.B, c11.B), mix(c00.A, c10.A, c01.A, c11.A)})
		}
	}
	return dst
}

func encodePNG(img image.Image) []byte {
	var out bytes.Buffer
	_ = (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&out, img)
	return out.Bytes()
}

// renderIcon: the uploaded icon cropped to a square from the centre, on white (iOS shows transparency as black).
func renderIcon(src image.Image, size int) []byte {
	b := src.Bounds()
	side := min(b.Dx(), b.Dy())
	x0, y0 := b.Min.X+(b.Dx()-side)/2, b.Min.Y+(b.Dy()-side)/2
	crop := image.Rect(x0, y0, x0+side, y0+side)
	sq := image.NewNRGBA(image.Rect(0, 0, side, side))
	draw.Draw(sq, sq.Bounds(), src, crop.Min, draw.Src)
	scaled := resample(sq, size, size)
	out := image.NewNRGBA(image.Rect(0, 0, size, size))
	draw.Draw(out, out.Bounds(), &image.Uniform{color.White}, image.Point{}, draw.Src)
	draw.Draw(out, out.Bounds(), scaled, image.Point{}, draw.Over)
	return encodePNG(out)
}

// renderBoot: a launch screen W×H px — background colour, the image centred at the chosen width.
func renderBoot(src image.Image, bg color.NRGBA, W, H, percent int) []byte {
	out := image.NewNRGBA(image.Rect(0, 0, W, H))
	draw.Draw(out, out.Bounds(), &image.Uniform{bg}, image.Point{}, draw.Src)
	if src != nil {
		b := src.Bounds()
		w := W * percent / 100
		h := max(1, w*b.Dy()/b.Dx())
		if h > H*85/100 {
			h = H * 85 / 100
			w = max(1, h*b.Dx()/b.Dy())
		}
		img := resample(src, w, h)
		at := image.Pt((W-w)/2, (H-h)/2)
		draw.Draw(out, image.Rectangle{Min: at, Max: at.Add(image.Pt(w, h))}, img, image.Point{}, draw.Over)
	}
	return encodePNG(out)
}

func writePNG(w http.ResponseWriter, body []byte) {
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=600")
	_, _ = w.Write(body)
}

// GET /api/v1/pwa/favicon — the tab icon set in Cài đặt → Thương hiệu, or the default one. The page head points
// here, so the icon is right from the first paint and never swapped by script (owner, 2026-10-18: "favicon nó nhảy
// loạn xạ, k đi theo cài đặt").
func (s *Server) pwaFavicon(w http.ResponseWriter, r *http.Request) {
	target := "/favicon-32x32.png"
	if u := strings.TrimSpace(s.loadAppearance(r.Context()).FaviconURL); u != "" && strings.HasPrefix(u, "/") && !strings.HasPrefix(u, "//") {
		target = u
	}
	w.Header().Set("Cache-Control", "public, max-age=300")
	http.Redirect(w, r, target, http.StatusFound)
}

// GET /api/v1/pwa/icon-{size}.png, /api/v1/pwa/apple-touch-icon.png
func (s *Server) pwaIcon(w http.ResponseWriter, r *http.Request) {
	size := 180
	if v := chi.URLParam(r, "size"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 48 || n > 1024 {
			http.NotFound(w, r)
			return
		}
		size = n
	}
	app := s.pwaApp(r.Context())
	if app.IconURL == "" && !UATMode {
		if size == 180 {
			http.Redirect(w, r, "/apple-touch-icon.png", http.StatusFound)
		} else if size <= 192 {
			http.Redirect(w, r, "/pwa/icon-192.png", http.StatusFound)
		} else {
			http.Redirect(w, r, "/pwa/icon-512.png", http.StatusFound)
		}
		return
	}
	key := fmt.Sprintf("icon|%s|%d", app.IconURL, size)
	if v, ok := pwaCache.Load(key); ok {
		writePNG(w, v.([]byte))
		return
	}
	var src image.Image
	var err error
	if app.IconURL != "" {
		src, err = s.brandImage(app.IconURL)
	} else {
		src, err = s.builtinIcon()
	}
	if err != nil {
		http.Redirect(w, r, "/pwa/icon-512.png", http.StatusFound)
		return
	}
	if UATMode {
		src = uatBadge(src)
	}
	body := renderIcon(src, size)
	pwaCache.Store(key, body)
	writePNG(w, body)
}

// GET /api/v1/pwa/boot-{w}-{h}-{s}.png — iPhone launch image for a screen of w×h points at scale s.
func (s *Server) pwaBoot(w http.ResponseWriter, r *http.Request) {
	pw, e1 := strconv.Atoi(chi.URLParam(r, "w"))
	ph, e2 := strconv.Atoi(chi.URLParam(r, "h"))
	sc, e3 := strconv.Atoi(chi.URLParam(r, "s"))
	if e1 != nil || e2 != nil || e3 != nil || pw < 200 || pw > 1400 || ph < 300 || ph > 1400 || sc < 1 || sc > 3 {
		http.NotFound(w, r)
		return
	}
	app := s.pwaApp(r.Context())
	if app.SplashURL == "" && app.IconURL == "" && !UATMode {
		static := fmt.Sprintf("/pwa/boot/boot-%d-%d-%d.png", pw, ph, sc)
		if _, err := os.Stat(filepath.Join(s.publicDir(), static)); err == nil {
			http.Redirect(w, r, static, http.StatusFound)
			return
		}
	}
	key := fmt.Sprintf("boot|%s|%s|%d|%d|%d|%d", app.SplashURL, app.IconURL, app.SplashSize, pw, ph, sc)
	if v, ok := pwaCache.Load(key); ok {
		writePNG(w, v.([]byte))
		return
	}
	var src image.Image
	percent := app.SplashSize
	if app.SplashURL != "" {
		src, _ = s.brandImage(app.SplashURL)
	} else if app.IconURL != "" {
		if img, err := s.brandImage(app.IconURL); err == nil {
			src, _ = png.Decode(bytes.NewReader(renderIcon(img, 512)))
			percent = 28
		}
	} else {
		// No image of their own: the built-in mark.
		if f, err := http.Dir(s.publicDir()).Open("/pwa/icon-512.png"); err == nil {
			src, _, _ = image.Decode(f)
			f.Close()
			percent = 28
		}
	}
	if src != nil && UATMode && app.SplashURL == "" {
		src = uatBadge(src)
	}
	body := renderBoot(src, parseHex(pwaLaunchBg), pw*sc, ph*sc, percent)
	pwaCache.Store(key, body)
	writePNG(w, body)
}

// publicDir: the web app's public folder (for the built-in images), next to the backend in the source tree.
func (s *Server) publicDir() string {
	for _, p := range []string{"frontend/public", "../../frontend/public"} {
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			return p
		}
	}
	return "frontend/public"
}

// GET /api/v1/pwa/manifest.webmanifest
func (s *Server) pwaManifest(w http.ResponseWriter, r *http.Request) {
	look := s.loadAppearance(r.Context())
	app := s.pwaApp(r.Context())
	name := look.ProductName
	if name == "" {
		name = "3RDHub Vietnam"
	}
	short := app.ShortName
	if short == "" {
		short = name
		if utf8.RuneCountInString(short) > 12 {
			short = string([]rune(short)[:12])
		}
	}
	id := "/"
	v := app.IconURL // a new icon gets new icon addresses, so phones fetch it
	if v == "" {
		v = "default"
	}
	if UATMode {
		name, short, id, v = uatName(name, 0), uatName(short, 12), "/?app=uat", v+"|uat"
	}
	ver := hex.EncodeToString([]byte(v))
	if len(ver) > 12 {
		ver = ver[len(ver)-12:]
	}
	m := map[string]any{
		"id": id, "name": name, "short_name": short, "lang": "vi",
		"start_url": "/dashboard?source=pwa", "scope": "/", "display": "standalone", "orientation": "portrait",
		// The status bar takes the Aurora dark ground of the phone app (owner, 2026-10-24: a blue band from the old
		// app showed above the sign-in), and so does the launch screen (pwaLaunchBg).
		"background_color": pwaLaunchBg, "theme_color": pwaThemeColor,
		"icons": []map[string]string{
			{"src": "/api/v1/pwa/icon-192.png?v=" + ver, "sizes": "192x192", "type": "image/png", "purpose": "any"},
			{"src": "/api/v1/pwa/icon-512.png?v=" + ver, "sizes": "512x512", "type": "image/png", "purpose": "any"},
			{"src": "/api/v1/pwa/icon-512.png?v=" + ver, "sizes": "512x512", "type": "image/png", "purpose": "maskable"},
		},
	}
	w.Header().Set("Content-Type", "application/manifest+json")
	w.Header().Set("Cache-Control", "public, max-age=300")
	_ = json.NewEncoder(w).Encode(m)
}
