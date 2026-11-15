package server

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Brand kit for the owner's own apps (owner, 2026-11-14: "Viết thêm api logo này kia để t build app"): one public
// call with every logo, icon, launch screen and mascot as full URLs, light and dark, plus a version that changes
// whenever any of them changes (the app keeps its copies until then). The images are the ones set in Cài đặt →
// Giao diện, so changing them there reaches the app without a new build.
type brandKit struct {
	Version   string            `json:"version"`
	Name      string            `json:"name"`
	ShortName string            `json:"short_name"`
	Tagline   string            `json:"tagline"`
	Colors    brandColors       `json:"colors"`
	Logo      brandLogos        `json:"logo"`
	Icon      map[string]string `json:"icon"`
	Splash    brandSplash       `json:"splash"`
	Mascot    map[string]string `json:"mascot"`
}

type brandColors struct {
	Accent   string `json:"accent"`    // "" = the theme's own
	SplashBg string `json:"splash_bg"` // launch screen background
	Theme    string `json:"theme"`     // status bar / app chrome
}

type brandLogos struct {
	Full     string `json:"full"`      // the main logo (sign-in page, share card)
	Wide     string `json:"wide"`      // horizontal logo on a light background
	WideDark string `json:"wide_dark"` // the same on a dark background
	Mark     string `json:"mark"`      // square mark on a light background
	MarkDark string `json:"mark_dark"` // the same on a dark background
	Topbar   string `json:"topbar"`    // top bar logo
	Favicon  string `json:"favicon"`   // small square icon
}

type brandSplash struct {
	Image      string `json:"image"`        // image shown in the middle ("" = the app icon)
	Background string `json:"background"`   // #rrggbb
	SizePct    int    `json:"size_percent"` // image width, % of the screen width
	// Ready-made launch screen: replace {w} {h} (points, 200–1400) and {scale} (1–3).
	Rendered string `json:"rendered"`
}

var brandMascots = []string{"wave", "wink", "cheer", "check", "cross", "alert", "wait", "typing", "laptop"}

func (s *Server) getBrandKit(w http.ResponseWriter, r *http.Request) {
	base := strings.TrimRight(s.publicBase(r.Context()), "/")
	abs := func(u string) string {
		if u == "" || strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
			return u
		}
		if !strings.HasPrefix(u, "/") {
			u = "/" + u
		}
		return base + u
	}
	// Logos come with their empty margins cut (image_trim.go), so the app can size them by their drawing.
	logo := func(u string) string {
		if u == "" || !strings.HasPrefix(u, "/api/v1/brand-assets/") {
			return abs(u)
		}
		return abs(u) + "?trim=1"
	}
	or := func(a, b string) string {
		if a != "" {
			return a
		}
		return b
	}
	ap := s.loadAppearance(r.Context())
	app := s.pwaApp(r.Context())
	k := brandKit{
		Name:      ap.ProductName,
		ShortName: or(app.ShortName, ap.ProductName),
		Tagline:   ap.Tagline,
		Colors:    brandColors{Accent: ap.Accent, SplashBg: app.SplashBg, Theme: pwaThemeColor},
		Logo: brandLogos{
			Full:     logo(ap.LogoURL),
			Wide:     logo(or(ap.SidebarLogo, ap.LogoURL)),
			WideDark: logo(or(ap.SidebarDark, or(ap.SidebarLogo, ap.LogoURL))),
			Mark:     logo(ap.SidebarMark),
			MarkDark: logo(or(ap.MarkDark, ap.SidebarMark)),
			Topbar:   logo(or(ap.TopbarLogo, ap.LogoURL)),
			Favicon:  abs(ap.FaviconURL),
		},
		Icon: map[string]string{},
		Splash: brandSplash{
			Image:      abs(app.SplashURL),
			Background: app.SplashBg,
			SizePct:    app.SplashSize,
			Rendered:   base + "/api/v1/pwa/boot-{w}-{h}-{scale}.png",
		},
		Mascot: map[string]string{},
	}
	// Square app icons cut from the icon set in Cài đặt (any size 48–1024 works the same way).
	for _, n := range []int{1024, 512, 192, 180, 96, 48} {
		k.Icon[fmt.Sprint(n)] = fmt.Sprintf("%s/api/v1/pwa/icon-%d.png", base, n)
	}
	for _, m := range brandMascots {
		k.Mascot[m] = fmt.Sprintf("%s/mascot/%s.png?v=2", base, m)
	}
	// The version: a hash of everything above plus the icon source, so a new icon (same URL pattern) shows up too.
	raw, _ := json.Marshal(k)
	sum := sha256.Sum256(append(raw, app.IconURL...))
	k.Version = fmt.Sprintf("%x", sum[:6])
	w.Header().Set("Cache-Control", "public, max-age=300")
	platformhttp.WriteData(w, http.StatusOK, k)
}
