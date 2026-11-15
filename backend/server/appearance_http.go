package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"image"

	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

type appearanceRow struct {
	UI           string `json:"ui_system"`
	Mode         string `json:"color_mode"`
	ProductName  string `json:"product_name"`
	BrowserTitle string `json:"browser_title"`
	Tagline      string `json:"tagline"`
	SidebarTitle string `json:"sidebar_title"`
	LogoURL      string `json:"logo_url"`
	FaviconURL   string `json:"favicon_url"`
	TopbarLogo   string `json:"topbar_logo_url"`
	SidebarLogo  string `json:"sidebar_logo_url"`
	SidebarMark  string `json:"sidebar_mark_url"`
	SidebarDark  string `json:"sidebar_logo_dark_url"` // shown instead of SidebarLogo in dark mode
	MarkDark     string `json:"sidebar_mark_dark_url"` // shown instead of SidebarMark in dark mode
	Accent       string `json:"accent"`
	// Logo sizes (owner, 2026-09-30), percent of the logo cell; kept in SQLite with the other small settings.
	LogoSizes *logoSizes `json:"logo_sizes,omitempty"`
	// The installed phone app: icon, launch screen, name under the icon (pwa.go).
	App *pwaApp `json:"app,omitempty"`
}

type logoSizes struct {
	Wide int `json:"wide"` // logo when the sidebar is open, 40–160 (% of the cell height; above 100 it grows past the cell)
	Mark int `json:"mark"` // icon when the sidebar is closed, 40–140
}

const logoSizesKey = "logo_sizes"

func (s *Server) logoSizes(ctx context.Context) logoSizes {
	out := logoSizes{Wide: 100, Mark: 100}
	if raw, _ := s.lite.TenantSetting(ctx, uuid.Nil, logoSizesKey); raw != "" {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	clamp := func(v, hi int) int {
		if v < 40 || v > hi {
			return 100
		}
		return v
	}
	out.Wide, out.Mark = clamp(out.Wide, 160), clamp(out.Mark, 140)
	return out
}

func defaultAppearance() appearanceRow {
	return appearanceRow{
		UI: "astra", Mode: "dark",
		ProductName: "3RDHub Vietnam", BrowserTitle: "3RDHub Vietnam", SidebarTitle: "3RDHub Vietnam",
	}
}

func (s *Server) brandDir() string {
	base := "data"
	if s.cfg.ArtifactDir != "" {
		base = filepath.Dir(s.cfg.ArtifactDir)
	}
	return filepath.Join(base, "branding")
}

// ensureAppearanceColumns adds the logo columns that came after migration 0010. It is idempotent and runs at
// start-up, so an install that never ran the migrate tool still gets them (migrations/0013 records the same).
func ensureAppearanceColumns(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Exec(ctx, `
		ALTER TABLE install_appearance ADD COLUMN IF NOT EXISTS sidebar_mark_url text NOT NULL DEFAULT '';
		ALTER TABLE install_appearance ADD COLUMN IF NOT EXISTS sidebar_logo_dark_url text NOT NULL DEFAULT '';
		ALTER TABLE install_appearance ADD COLUMN IF NOT EXISTS sidebar_mark_dark_url text NOT NULL DEFAULT '';
		ALTER TABLE lost_order_tickets ADD COLUMN IF NOT EXISTS created_by_member uuid;`)
	return err
}

func (s *Server) loadAppearance(ctx context.Context) appearanceRow {
	row := defaultAppearance()
	err := s.pool.QueryRow(ctx, `
		SELECT ui_system, color_mode, product_name, browser_title, tagline, sidebar_title,
		       logo_url, favicon_url, topbar_logo_url, sidebar_logo_url, sidebar_mark_url,
		       sidebar_logo_dark_url, sidebar_mark_dark_url, accent
		FROM install_appearance WHERE id = true
	`).Scan(&row.UI, &row.Mode, &row.ProductName, &row.BrowserTitle, &row.Tagline, &row.SidebarTitle,
		&row.LogoURL, &row.FaviconURL, &row.TopbarLogo, &row.SidebarLogo, &row.SidebarMark,
		&row.SidebarDark, &row.MarkDark, &row.Accent)
	if err != nil {
		row = defaultAppearance()
	}
	sizes := s.logoSizes(ctx)
	row.LogoSizes = &sizes
	app := s.pwaApp(ctx)
	row.App = &app
	return row
}

func (s *Server) getPublicAppearance(w http.ResponseWriter, r *http.Request) {
	platformhttp.WriteData(w, http.StatusOK, s.loadAppearance(r.Context()))
}

func (s *Server) putAppearance(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	var body appearanceRow
	if err := platformhttp.Decode(r, &body); err != nil {
		platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "invalid json")
		return
	}
	next := s.loadAppearance(r.Context())
	if strings.TrimSpace(body.UI) != "" {
		next.UI = strings.ToLower(strings.TrimSpace(body.UI))
	}
	if strings.TrimSpace(body.Mode) != "" {
		next.Mode = strings.ToLower(strings.TrimSpace(body.Mode))
	}
	if strings.TrimSpace(body.ProductName) != "" {
		next.ProductName = strings.TrimSpace(body.ProductName)
	}
	if strings.TrimSpace(body.BrowserTitle) != "" {
		next.BrowserTitle = strings.TrimSpace(body.BrowserTitle)
	} else if next.BrowserTitle == "" {
		next.BrowserTitle = next.ProductName
	}
	next.Tagline = strings.TrimSpace(body.Tagline)
	next.SidebarTitle = strings.TrimSpace(body.SidebarTitle)
	next.Accent = strings.TrimSpace(body.Accent)
	if _, ok := map[string]bool{"astra": true, "bento": true, "executive": true, "charm": true, "perspective": true}[next.UI]; !ok {
		platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "unknown ui system")
		return
	}
	if next.Mode != "light" && next.Mode != "dark" {
		platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "color mode must be light or dark")
		return
	}
	if !colorRE.MatchString(next.Accent) {
		platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "accent must be empty or #rrggbb")
		return
	}
	if len(next.ProductName) > 80 || len(next.BrowserTitle) > 80 || len(next.Tagline) > 160 || len(next.SidebarTitle) > 80 {
		platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "text is too long")
		return
	}
	_, err := s.pool.Exec(r.Context(), `
		INSERT INTO install_appearance (
			id, ui_system, color_mode, product_name, browser_title, tagline, sidebar_title, accent
		) VALUES (true, $1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (id) DO UPDATE SET
			ui_system = EXCLUDED.ui_system,
			color_mode = EXCLUDED.color_mode,
			product_name = EXCLUDED.product_name,
			browser_title = EXCLUDED.browser_title,
			tagline = EXCLUDED.tagline,
			sidebar_title = EXCLUDED.sidebar_title,
			accent = EXCLUDED.accent,
			updated_at = now()
	`, next.UI, next.Mode, next.ProductName, next.BrowserTitle, next.Tagline, next.SidebarTitle, next.Accent)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if body.LogoSizes != nil {
		if body.LogoSizes.Wide < 40 || body.LogoSizes.Wide > 160 || body.LogoSizes.Mark < 40 || body.LogoSizes.Mark > 140 {
			platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "cỡ logo: bung 40–160%, thu 40–140%")
			return
		}
		raw, _ := json.Marshal(body.LogoSizes)
		if err := s.lite.SaveTenantSetting(r.Context(), uuid.Nil, logoSizesKey, string(raw)); err != nil {
			writeInternal(w, r, err)
			return
		}
	}
	if err := s.applyPwaSettings(r.Context(), body.App); err != nil {
		platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", err.Error())
		return
	}
	if err := s.auditTenant(r, "appearance.update", next.UI); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, s.loadAppearance(r.Context()))
}

func (s *Server) uploadBrandAsset(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, brandMaxBytes+64<<10)
	if err := r.ParseMultipartForm(brandMaxBytes); err != nil {
		platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "image must be 5 MB or smaller")
		return
	}
	kind := strings.TrimSpace(r.FormValue("kind"))
	column := map[string]string{
		"logo": "logo_url", "favicon": "favicon_url", "topbar": "topbar_logo_url", "sidebar": "sidebar_logo_url", "mark": "sidebar_mark_url",
		"sidebar_dark": "sidebar_logo_dark_url", "mark_dark": "sidebar_mark_dark_url",
	}[kind]
	if column == "" {
		platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "unknown asset kind")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "file is required")
		return
	}
	defer file.Close()
	if header.Size > brandMaxBytes {
		platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "image must be 5 MB or smaller")
		return
	}
	buf, err := io.ReadAll(io.LimitReader(file, brandMaxBytes+1))
	if err != nil || len(buf) == 0 || len(buf) > brandMaxBytes {
		platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "image must be 5 MB or smaller")
		return
	}
	ext := sniffImage(buf)
	if ext == "" {
		platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "only png, jpeg, gif, or ico")
		return
	}
	// Logos: the plain canvas around the drawing is cleared automatically (owner, 2026-10-01).
	if kind != "favicon" && (ext == "jpg" || ext == "png") {
		if next, ok := removeLogoBackground(buf); ok {
			buf = next
			ext = "png"
		}
	}
	if ext != "ico" {
		cfg, _, err := image.DecodeConfig(bytes.NewReader(buf))
		if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 8000 || cfg.Height > 8000 {
			platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "image could not be read")
			return
		}
		if next, nextExt, ok := fitImage(buf, ext, brandMaxSide(kind)); ok {
			buf, ext = next, nextExt
		}
	}
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		writeInternal(w, r, err)
		return
	}
	name := hex.EncodeToString(raw[:]) + "." + ext
	dir := s.brandDir()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		writeInternal(w, r, err)
		return
	}
	_ = dir
	if err := s.putFile(r.Context(), areaBrand, name, buf, 0o640); err != nil {
		writeInternal(w, r, err)
		return
	}
	url := "/api/v1/brand-assets/" + name
	q := `UPDATE install_appearance SET ` + column + ` = $1, updated_at = now() WHERE id = true`
	if _, err := s.pool.Exec(r.Context(), q, url); err != nil {
		s.deleteFile(r.Context(), areaBrand, name)
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, s.loadAppearance(r.Context()))
}

func sniffImage(buf []byte) string {
	if len(buf) >= 4 && buf[0] == 0x00 && buf[1] == 0x00 && buf[2] == 0x01 && buf[3] == 0x00 {
		return "ico"
	}
	switch http.DetectContentType(buf) {
	case "image/png":
		return "png"
	case "image/jpeg":
		return "jpg"
	case "image/gif":
		return "gif"
	default:
		return ""
	}
}

func (s *Server) getBrandAsset(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	if strings.Contains(name, "/") || strings.Contains(name, "..") || !assetNameOK(name) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "not found")
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// Every upload gets a new random name, so a URL never changes content: browsers and the Cloudflare edge
	// may keep it for a year.
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	if s.serveTrimmed(w, r, name) { // ?trim=1: margins cut (image_trim.go)
		return
	}
	if !s.serveFile(w, r, areaBrand, name) {
		w.Header().Del("Cache-Control")
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "not found")
	}
}

func assetNameOK(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	base := strings.TrimSuffix(name, filepath.Ext(name))
	if len(base) != 32 {
		return false
	}
	for _, c := range base {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	switch ext {
	case ".png", ".jpg", ".gif", ".ico":
		return true
	default:
		return false
	}
}

func (s *Server) clearBrandAsset(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	column := map[string]string{
		"logo": "logo_url", "favicon": "favicon_url", "topbar": "topbar_logo_url", "sidebar": "sidebar_logo_url", "mark": "sidebar_mark_url",
		"sidebar_dark": "sidebar_logo_dark_url", "mark_dark": "sidebar_mark_dark_url",
	}[kind]
	if column == "" {
		platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "unknown asset kind")
		return
	}
	q := `UPDATE install_appearance SET ` + column + ` = '', updated_at = now() WHERE id = true`
	if _, err := s.pool.Exec(r.Context(), q); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, s.loadAppearance(r.Context()))
}
