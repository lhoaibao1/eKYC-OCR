package server

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/3rdvn/affiliate-saas/backend/internal/commission"
	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Thẻ chia sẻ link (owner, 2026-10-27: "chưa có thẻ SEO/Meta cho bản Desktop … khi dán link lên sẽ hiện ra banner và
// tiêu đề từng link t muốn, và link các chiến dịch luôn"). The app is a SPA, so Zalo / Facebook / Messenger read the
// title, description and picture from the HTML the web server sends; the web server (frontend/server/plugins/
// share-meta.ts) asks GET /share-meta?path= for them:
//   - a page the owner set (exact path, e.g. /campaigns/TINVAY or /dang-ky) wins;
//   - a campaign page (/campaigns/CODE) shows the campaign's name, commission and first banner;
//   - anything else, the site's default.
// Set up in Cài đặt → Chia sẻ link (SEO); stored in SQLite tenant setting "share_meta" (one site, tenant uuid.Nil).

const shareMetaKey = "share_meta"

type shareMetaPage struct {
	Path        string `json:"path"`
	Title       string `json:"title"`
	Description string `json:"description"`
	ImageURL    string `json:"image_url"`
	// Origin is the app's public address (signup PublicURL): the web server reads previews behind nginx, which hands it
	// only 127.0.0.1, and Zalo cannot load an image from there (owner, 2026-11-07: "sao nó k hiện ta? k có cái hình").
	Origin string `json:"origin,omitempty"`
}

type shareMetaConfig struct {
	Title       string          `json:"title"`
	Description string          `json:"description"`
	ImageURL    string          `json:"image_url"`
	Campaigns   bool            `json:"campaigns"` // campaign links show the campaign itself
	Pages       []shareMetaPage `json:"pages"`
}

func defaultShareMeta() shareMetaConfig {
	return shareMetaConfig{
		Title:       "3RDHub Vietnam",
		Description: "Nền tảng affiliate: chiến dịch, tạo link, theo dõi đơn hàng và hoa hồng.",
		ImageURL:    "/og-image.png?v=1",
		Campaigns:   true,
		Pages:       []shareMetaPage{},
	}
}

func (s *Server) shareMetaConfig(r *http.Request) shareMetaConfig {
	cfg := defaultShareMeta()
	if raw, _ := s.lite.TenantSetting(r.Context(), uuid.Nil, shareMetaKey); raw != "" {
		_ = json.Unmarshal([]byte(raw), &cfg)
	}
	if cfg.Pages == nil {
		cfg.Pages = []shareMetaPage{}
	}
	return cfg
}

func cleanSharePath(p string) string {
	p = strings.TrimSpace(p)
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}
	if len(p) > 1 {
		p = strings.TrimRight(p, "/")
	}
	return p
}

var shareTags = regexp.MustCompile(`<[^>]*>`)

// plainShare: a rich-text section as one short line for a description.
func plainShare(v string, max int) string {
	v = html.UnescapeString(shareTags.ReplaceAllString(v, " "))
	v = strings.Join(strings.Fields(v), " ")
	if r := []rune(v); len(r) > max {
		v = strings.TrimSpace(string(r[:max-1])) + "…"
	}
	return v
}

func sharePercent(bps int64) string {
	return strings.Replace(strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", float64(bps)/100), "0"), "."), ".", ",", 1) + "%"
}

func shareMoney(v int64) string {
	s := fmt.Sprint(v)
	var out []byte
	for i := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, '.')
		}
		out = append(out, s[i])
	}
	return string(out) + " đ"
}

// shareCommission: the commission line of a campaign — its Bảng hoa hồng, else the campaign price.
func shareCommission(table []offerRate, spec string) string {
	var parts []string
	for _, r := range table {
		v := shareMoney(r.AmountMinor) + "/đơn"
		if r.Kind == "percent" {
			v = sharePercent(r.RateBps)
		}
		if l := strings.TrimSpace(r.Label); l != "" && len(table) > 1 {
			v = l + " " + v
		}
		parts = append(parts, v)
	}
	if len(parts) == 0 {
		if sp, err := commission.Parse(spec); err == nil {
			switch {
			case sp.Publisher.Model == "percent" && sp.Publisher.RateBps > 0:
				parts = append(parts, sharePercent(int64(sp.Publisher.RateBps)))
			case sp.Publisher.FixedMinor > 0:
				parts = append(parts, shareMoney(sp.Publisher.FixedMinor)+"/đơn")
			}
		}
	}
	return strings.Join(parts, " · ")
}

// campaignShare: what a campaign link shows; ok false when the path is not a known campaign.
func (s *Server) campaignShare(r *http.Request, path string) (shareMetaPage, bool) {
	code, found := strings.CutPrefix(path, "/campaigns/")
	if !found || code == "" || strings.Contains(code, "/") {
		return shareMetaPage{}, false
	}
	var id uuid.UUID
	var name, spec, status string
	if err := s.pool.QueryRow(r.Context(), `SELECT id, name, commission, status FROM campaigns WHERE upper(slug) = upper($1) OR id::text = $1 ORDER BY created_at LIMIT 1`, code).Scan(&id, &name, &spec, &status); err != nil || status == "draft" || status == "archived" {
		return shareMetaPage{}, false
	}
	offer, _ := s.lite.Offer(r.Context(), id)
	desc := []string{}
	if c := shareCommission(offer.CommissionRates, spec); c != "" {
		desc = append(desc, "Hoa hồng "+c)
	}
	if offer.Category != "" {
		desc = append(desc, offer.Category)
	}
	if intro := plainShare(offer.Sections["intro"], 150); intro != "" {
		desc = append(desc, intro)
	}
	out := shareMetaPage{Path: path, Title: name, Description: strings.Join(desc, " · ")}
	if len(offer.Banners) > 0 {
		out.ImageURL = offer.Banners[0].URL
	} else if offer.BannerURL != "" {
		out.ImageURL = offer.BannerURL
	}
	return out, true
}

// GET /share-meta?path= — public: the title, description and picture a link to this path shows.
func (s *Server) getShareMeta(w http.ResponseWriter, r *http.Request) {
	cfg := s.shareMetaConfig(r)
	path := cleanSharePath(r.URL.Query().Get("path"))
	out := shareMetaPage{Path: path, Title: cfg.Title, Description: cfg.Description, ImageURL: cfg.ImageURL}
	if cfg.Campaigns {
		if c, ok := s.campaignShare(r, path); ok {
			out.Title = c.Title + " | " + cfg.Title
			if c.Description != "" {
				out.Description = c.Description
			}
			if c.ImageURL != "" {
				out.ImageURL = c.ImageURL
			}
		}
	}
	for _, p := range cfg.Pages {
		if strings.EqualFold(p.Path, path) {
			if p.Title != "" {
				out.Title = p.Title
			}
			if p.Description != "" {
				out.Description = p.Description
			}
			if p.ImageURL != "" {
				out.ImageURL = p.ImageURL
			}
			break
		}
	}
	if c, err := s.signupConfig(r.Context()); err == nil && c.PublicURL != "" {
		out.Origin = strings.TrimSuffix(c.PublicURL, "/")
	}
	w.Header().Set("Cache-Control", "no-store")
	platformhttp.WriteData(w, http.StatusOK, out)
}

// GET /share-meta/settings — the whole setup (Admin).
func (s *Server) getShareMetaSettings(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	platformhttp.WriteData(w, http.StatusOK, s.shareMetaConfig(r))
}

func shareImageOK(v string) bool {
	return v == "" || strings.HasPrefix(v, "/api/v1/campaign-art/") || strings.HasPrefix(v, "/og-image.png") || strings.HasPrefix(v, "https://")
}

// PUT /share-meta/settings — the default, the campaign switch and the pages (Admin).
func (s *Server) putShareMetaSettings(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	var in shareMetaConfig
	if err := platformhttp.Decode(r, &in); err != nil {
		badRequest(w, r, "Nội dung không hợp lệ")
		return
	}
	in.Title, in.Description = strings.TrimSpace(in.Title), strings.TrimSpace(in.Description)
	if in.Title == "" {
		badRequest(w, r, "Nhập tiêu đề mặc định")
		return
	}
	if len(in.Pages) > 100 {
		badRequest(w, r, "Tối đa 100 link")
		return
	}
	check := func(title, desc, img string) string {
		switch {
		case len([]rune(title)) > 120:
			return "Tiêu đề tối đa 120 ký tự"
		case len([]rune(desc)) > 300:
			return "Mô tả tối đa 300 ký tự"
		case !shareImageOK(img):
			return "Ảnh phải tải lên hoặc là link https://"
		}
		return ""
	}
	if msg := check(in.Title, in.Description, in.ImageURL); msg != "" {
		badRequest(w, r, msg)
		return
	}
	seen := map[string]bool{}
	pages := []shareMetaPage{}
	for _, p := range in.Pages {
		p.Path = cleanSharePath(p.Path)
		p.Title, p.Description = strings.TrimSpace(p.Title), strings.TrimSpace(p.Description)
		if p.Path == "" && p.Title == "" && p.Description == "" && p.ImageURL == "" {
			continue
		}
		if !strings.HasPrefix(p.Path, "/") || strings.ContainsAny(p.Path, " \t") {
			badRequest(w, r, "Link phải là đường dẫn trong app, bắt đầu bằng / (vd. /campaigns/TINVAY)")
			return
		}
		if seen[strings.ToLower(p.Path)] {
			badRequest(w, r, "Link "+p.Path+" bị trùng")
			return
		}
		seen[strings.ToLower(p.Path)] = true
		if msg := check(p.Title, p.Description, p.ImageURL); msg != "" {
			badRequest(w, r, p.Path+": "+msg)
			return
		}
		pages = append(pages, p)
	}
	in.Pages = pages
	raw, _ := json.Marshal(in)
	if err := s.lite.SaveTenantSetting(r.Context(), uuid.Nil, shareMetaKey, string(raw)); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, in)
}
