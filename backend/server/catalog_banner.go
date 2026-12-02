package server

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Promo banners shown above the campaign catalog. An admin uploads them; nothing is shown until one exists.

const catalogBannerMax = 8

type catalogBanner struct {
	ID       string `json:"id"`
	ImageURL string `json:"image_url"`
	LinkURL  string `json:"link_url"`
}

func (l *liteDB) ensureCatalogBanner(ctx context.Context) error {
	_, err := l.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS catalog_banner (
  id TEXT PRIMARY KEY,
  tenant_id TEXT NOT NULL,
  image_url TEXT NOT NULL,
  link_url TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);`)
	return err
}

func (l *liteDB) CatalogBanners(ctx context.Context, tenant uuid.UUID) ([]catalogBanner, error) {
	if err := l.ensureCatalogBanner(ctx); err != nil {
		return nil, err
	}
	rows, err := l.db.QueryContext(ctx, `SELECT id, image_url, link_url FROM catalog_banner WHERE tenant_id = ? ORDER BY created_at`, tenant.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []catalogBanner{}
	for rows.Next() {
		var b catalogBanner
		if err := rows.Scan(&b.ID, &b.ImageURL, &b.LinkURL); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (l *liteDB) AddCatalogBanner(ctx context.Context, tenant uuid.UUID, image, link string) error {
	if err := l.ensureCatalogBanner(ctx); err != nil {
		return err
	}
	_, err := l.db.ExecContext(ctx, `INSERT INTO catalog_banner(id, tenant_id, image_url, link_url, created_at) VALUES (?,?,?,?,?)`,
		uuid.NewString(), tenant.String(), image, link, time.Now().UTC().Format(time.RFC3339Nano))
	return err
}

func (l *liteDB) DeleteCatalogBanner(ctx context.Context, tenant uuid.UUID, id string) (string, error) {
	if err := l.ensureCatalogBanner(ctx); err != nil {
		return "", err
	}
	var image string
	if err := l.db.QueryRowContext(ctx, `SELECT image_url FROM catalog_banner WHERE id = ? AND tenant_id = ?`, id, tenant.String()).Scan(&image); err != nil {
		return "", err
	}
	_, err := l.db.ExecContext(ctx, `DELETE FROM catalog_banner WHERE id = ? AND tenant_id = ?`, id, tenant.String())
	return image, err
}

// bannerLink accepts an in-app path ("/campaigns/…") or an absolute http(s) URL.
func bannerLink(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", true
	}
	if len(raw) > 500 {
		return "", false
	}
	if strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "//") {
		return raw, true
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", false
	}
	return raw, true
}

func (s *Server) listCatalogBanners(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "campaigns", "campaigns.read") {
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	out, err := s.lite.CatalogBanners(r.Context(), tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	// A banner that opens a campaign hidden from HUB is not shown (owner, 2026-12-02).
	if hidden := s.hiddenCampaigns(r); len(hidden) > 0 {
		kept := out[:0]
		for _, b := range out {
			if !hiddenCampaignPath(b.LinkURL, hidden) {
				kept = append(kept, b)
			}
		}
		out = kept
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) createCatalogBanner(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "campaigns", "campaigns.manage") {
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	current, err := s.lite.CatalogBanners(r.Context(), tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if len(current) >= catalogBannerMax {
		badRequest(w, r, "at most 8 banners")
		return
	}
	if !s.parseArtForm(w, r) {
		return
	}
	fh := r.MultipartForm.File["file"]
	if len(fh) == 0 {
		platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "file is required")
		return
	}
	link, ok := bannerLink(r.FormValue("link_url"))
	if !ok {
		badRequest(w, r, "link must be an app path or an http(s) URL")
		return
	}
	art, written, err := s.storeArt(fh[0], false)
	if err != nil {
		artError(w, r, err)
		return
	}
	image := art.URL
	if err := s.lite.AddCatalogBanner(r.Context(), tenantID, image, link); err != nil {
		s.removeFiles(written)
		writeInternal(w, r, err)
		return
	}
	s.listCatalogBanners(w, r)
}

func (s *Server) deleteCatalogBanner(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "campaigns", "campaigns.manage") {
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	image, err := s.lite.DeleteCatalogBanner(r.Context(), tenantID, chi.URLParam(r, "bid"))
	if err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "banner not found")
		return
	}
	s.removeOfferArt(image)
	s.listCatalogBanners(w, r)
}
