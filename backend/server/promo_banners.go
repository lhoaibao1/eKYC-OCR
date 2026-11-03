package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Banner thông báo (owner, 2026-10-26: "thêm 1 kiểu thông báo banner … giới thiệu camp hot … k phải reload là nó
// xuất hiện mà khi người dùng lâu k truy cập sẽ hiện ra, banner bấm vào sẽ qua link … tùy lúc t set … kiểu slider").
// The owner keeps a list of banners (picture, title, link, on/off, optional dates) and how long someone must have
// been away before the slider shows again; the app shows the live ones (components/layout/PromoBanners.vue).
// Stored in SQLite tenant setting "promo_banners"; pictures go through the campaign-art store.

const promoKey = "promo_banners"

type promoBanner struct {
	ID       string `json:"id"`
	ImageURL string `json:"image_url"`
	Title    string `json:"title"`
	Link     string `json:"link"`
	Active   bool   `json:"active"`
	Start    string `json:"start,omitempty"` // yyyy-mm-dd, Vietnam time
	End      string `json:"end,omitempty"`
}

type promoConfig struct {
	EveryHours int           `json:"every_hours"`
	Items      []promoBanner `json:"items"`
}

func (s *Server) promoConfig(r *http.Request) promoConfig {
	cfg := promoConfig{EveryHours: 24, Items: []promoBanner{}}
	if raw, _ := s.lite.TenantSetting(r.Context(), s.tenantOf(r), promoKey); raw != "" {
		_ = json.Unmarshal([]byte(raw), &cfg)
	}
	if cfg.EveryHours <= 0 {
		cfg.EveryHours = 24
	}
	if cfg.Items == nil {
		cfg.Items = []promoBanner{}
	}
	return cfg
}

// GET /promo-banners — the banners showing now (everyone signed in); ?all=1 gives Admins the whole list.
func (s *Server) getPromoBanners(w http.ResponseWriter, r *http.Request) {
	cfg := s.promoConfig(r)
	if r.URL.Query().Get("all") == "1" && s.can(r, "settings.manage") {
		platformhttp.WriteData(w, http.StatusOK, cfg)
		return
	}
	today := time.Now().In(vnLocation()).Format("2006-01-02")
	live := []promoBanner{}
	for _, b := range cfg.Items {
		if b.Active && b.ImageURL != "" && (b.Start == "" || b.Start <= today) && (b.End == "" || today <= b.End) {
			live = append(live, b)
		}
	}
	platformhttp.WriteData(w, http.StatusOK, promoConfig{EveryHours: cfg.EveryHours, Items: live})
}

// PUT /promo-banners — the whole list and the frequency (Admin).
func (s *Server) putPromoBanners(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	var in promoConfig
	if err := platformhttp.Decode(r, &in); err != nil {
		badRequest(w, r, "Nội dung không hợp lệ")
		return
	}
	if in.EveryHours < 1 || in.EveryHours > 24*90 {
		badRequest(w, r, "Tần suất từ 1 giờ đến 90 ngày")
		return
	}
	if len(in.Items) > 12 {
		badRequest(w, r, "Tối đa 12 banner")
		return
	}
	for i := range in.Items {
		b := &in.Items[i]
		if b.ID == "" {
			b.ID = uuid.NewString()
		}
		b.Title = strings.TrimSpace(b.Title)
		if len([]rune(b.Title)) > 120 {
			badRequest(w, r, "Tiêu đề tối đa 120 ký tự")
			return
		}
		if !strings.HasPrefix(b.ImageURL, "/api/v1/campaign-art/") {
			badRequest(w, r, "Banner phải có ảnh tải lên")
			return
		}
		link, ok := bannerLink(b.Link)
		if !ok {
			badRequest(w, r, "Link phải là đường dẫn trong app (/campaigns/…) hoặc http(s)://")
			return
		}
		b.Link = link
		for _, d := range []string{b.Start, b.End} {
			if d != "" {
				if _, err := time.Parse("2006-01-02", d); err != nil {
					badRequest(w, r, "Ngày dạng yyyy-mm-dd")
					return
				}
			}
		}
	}
	raw, _ := json.Marshal(in)
	if err := s.lite.SaveTenantSetting(r.Context(), s.tenantOf(r), promoKey, string(raw)); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, in)
}

// POST /promo-banners/image — one picture (multipart "file"); answers its URL for the next PUT.
func (s *Server) uploadPromoImage(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	if !s.parseArtForm(w, r) {
		return
	}
	fh := r.MultipartForm.File["file"]
	if len(fh) == 0 {
		badRequest(w, r, "Chọn một ảnh")
		return
	}
	art, _, err := s.storeArt(fh[0], false)
	if err != nil {
		artError(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]string{"url": art.URL})
}
