package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Banner frame and slide timing (owner, 2026-09-30): the admin sets the frame's shape (width:height), an optional
// height cap and how long each banner stays; uploads are cropped to that shape in the browser before they arrive.

const bannerStyleKey = "catalog_banner_style"

type bannerStyle struct {
	RatioW    int `json:"ratio_w"`    // frame width part, e.g. 4 in 4:1 (or 1920 in 1920×480)
	RatioH    int `json:"ratio_h"`    // frame height part
	MaxHeight int `json:"max_height"` // px; 0 = no cap, the frame grows and shrinks with the page like a picture
	Interval  int `json:"interval"`   // seconds each banner stays; 0 = no automatic slide
}

func defaultBannerStyle() bannerStyle {
	return bannerStyle{RatioW: 4, RatioH: 1, MaxHeight: 0, Interval: 6}
}

func (b bannerStyle) valid() bool {
	if b.RatioW < 1 || b.RatioH < 1 || b.RatioW > 10000 || b.RatioH > 10000 {
		return false
	}
	r := float64(b.RatioW) / float64(b.RatioH)
	return r >= 1 && r <= 12 && b.MaxHeight >= 0 && b.MaxHeight <= 1200 && b.Interval >= 0 && b.Interval <= 60
}

func (s *Server) bannerStyle(ctx context.Context) bannerStyle {
	out := defaultBannerStyle()
	tenant, _ := platformhttp.TenantID(ctx)
	if raw, _ := s.lite.TenantSetting(ctx, tenant, bannerStyleKey); raw != "" {
		var b bannerStyle
		if json.Unmarshal([]byte(raw), &b) == nil && b.valid() {
			out = b
		}
	}
	return out
}

func (s *Server) getBannerStyle(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "campaigns", "campaigns.read") {
		return
	}
	platformhttp.WriteData(w, http.StatusOK, s.bannerStyle(r.Context()))
}

func (s *Server) putBannerStyle(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "campaigns", "campaigns.manage") {
		return
	}
	var body bannerStyle
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	if !body.valid() {
		badRequest(w, r, "khung phải ngang (rộng ≥ cao, tối đa 12:1), chiều cao tối đa 0–1200 px, thời gian 0–60 giây")
		return
	}
	raw, _ := json.Marshal(body)
	if err := s.lite.SaveTenantSetting(r.Context(), s.tenantOf(r), bannerStyleKey, string(raw)); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.getBannerStyle(w, r)
}

// replaceCatalogBannerImage: PUT /catalog-banners/{bid}/image (multipart "file") — a re-cropped picture for a banner,
// keeping its place and link.
func (s *Server) replaceCatalogBannerImage(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "campaigns", "campaigns.manage") {
		return
	}
	if !s.parseArtForm(w, r) {
		return
	}
	fh := r.MultipartForm.File["file"]
	if len(fh) != 1 {
		badRequest(w, r, "send one image")
		return
	}
	ctx := r.Context()
	tenantID, _ := platformhttp.TenantID(ctx)
	id := chi.URLParam(r, "bid")
	if err := s.lite.ensureCatalogBanner(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	var old string
	err := s.lite.db.QueryRowContext(ctx, `SELECT image_url FROM catalog_banner WHERE id = ? AND tenant_id = ?`, id, tenantID.String()).Scan(&old)
	if errors.Is(err, sql.ErrNoRows) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "banner not found")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	art, written, err := s.storeArt(fh[0], false)
	if err != nil {
		artError(w, r, err)
		return
	}
	if _, err := s.lite.db.ExecContext(ctx, `UPDATE catalog_banner SET image_url = ? WHERE id = ? AND tenant_id = ?`, art.URL, id, tenantID.String()); err != nil {
		s.removeFiles(written)
		writeInternal(w, r, err)
		return
	}
	s.removeOfferArt(old)
	s.listCatalogBanners(w, r)
}
