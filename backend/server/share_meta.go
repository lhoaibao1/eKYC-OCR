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
//   - a campaign page (/campaigns/CODE or /campaigns/<uuid>) shows the campaign: its own setting, else the campaign
//     templates (name, commission, intro… as variables) and its first banner;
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

// Link chiến dịch (owner, 2026-11-08: "Sửa lại thẻ meta SEO khi gửi link chiến dịch đi, cho phép tùy chỉnh trong
// setting"): the title and description of a campaign link are templates with variables ({chien_dich}, {hoa_hong}…),
// the picture is the campaign's banner or the site's default, and one campaign can be given its own by its id — so
// /campaigns/CODE and /campaigns/<uuid> show the same.
type shareMetaCampaign struct {
	CampaignID  string `json:"campaign_id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	ImageURL    string `json:"image_url"`
}

type shareMetaConfig struct {
	Title               string              `json:"title"`
	Description         string              `json:"description"`
	ImageURL            string              `json:"image_url"`
	Campaigns           bool                `json:"campaigns"` // campaign links show the campaign itself
	CampaignTitle       string              `json:"campaign_title"`
	CampaignDescription string              `json:"campaign_description"`
	CampaignImage       string              `json:"campaign_image"` // banner | default
	CampaignOverrides   []shareMetaCampaign `json:"campaign_overrides"`
	Pages               []shareMetaPage     `json:"pages"`
}

// The templates that give what campaign links showed before they could be set.
const (
	shareCampaignTitle       = "{chien_dich} | {ten_trang}"
	shareCampaignDescription = "Hoa hồng {hoa_hong} · {nganh} · {gioi_thieu}"
	shareTitleMax            = 200
	shareDescriptionMax      = 500
	shareOverridesMax        = 200
)

// shareVarNames: the variables a campaign template may use (the settings page shows them as chips).
var shareVarNames = []string{"chien_dich", "ma", "hoa_hong", "nganh", "gioi_thieu", "doi_tac", "ten_trang"}

func defaultShareMeta() shareMetaConfig {
	return shareMetaConfig{
		Title:               "3RDHub Vietnam",
		Description:         "Nền tảng affiliate: chiến dịch, tạo link, theo dõi đơn hàng và hoa hồng.",
		ImageURL:            "/og-image.png?v=1",
		Campaigns:           true,
		CampaignTitle:       shareCampaignTitle,
		CampaignDescription: shareCampaignDescription,
		CampaignImage:       "banner",
		CampaignOverrides:   []shareMetaCampaign{},
		Pages:               []shareMetaPage{},
	}
}

func (s *Server) shareMetaConfig(r *http.Request) shareMetaConfig {
	cfg := defaultShareMeta()
	if raw, _ := s.lite.TenantSetting(r.Context(), uuid.Nil, shareMetaKey); raw != "" {
		_ = json.Unmarshal([]byte(raw), &cfg)
	}
	return tidyShareConfig(cfg)
}

// tidyShareConfig fills what an older saved setup lacks with the defaults.
func tidyShareConfig(cfg shareMetaConfig) shareMetaConfig {
	if strings.TrimSpace(cfg.CampaignTitle) == "" {
		cfg.CampaignTitle = shareCampaignTitle
	}
	if strings.TrimSpace(cfg.CampaignDescription) == "" {
		cfg.CampaignDescription = shareCampaignDescription
	}
	if cfg.CampaignImage != "default" {
		cfg.CampaignImage = "banner"
	}
	if cfg.CampaignOverrides == nil {
		cfg.CampaignOverrides = []shareMetaCampaign{}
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

// shareExcerpt: a rich-text section as plain text of at most max characters, cut after a whole sentence when one
// ends in the second half, else after a whole word with "…" — never in the middle of a word.
func shareExcerpt(v string, max int) string {
	v = plainShare(v, 1<<30)
	r := []rune(v)
	if len(r) <= max {
		return v
	}
	cut := r[:max]
	for i := len(cut) - 1; i >= max/2; i-- {
		if (cut[i] == '.' || cut[i] == '!' || cut[i] == '?' || cut[i] == '…') && (i+1 >= len(r) || r[i+1] == ' ') {
			return string(cut[:i+1])
		}
	}
	end := max - 1 // room for "…"
	if r[end] != ' ' {
		for end > 0 && cut[end-1] != ' ' {
			end--
		}
		if end < max/2 { // one very long word: cut it
			end = max - 1
		}
	}
	return strings.TrimRight(string(r[:end]), " ,;:·-–—|") + "…"
}

// A template is cut into parts at its separators (" · ", " | ", " - ", " – ", " — ", "•"): a part whose variables are
// all empty is left out with its separator, so "Hoa hồng {hoa_hong} · {nganh}" without a commission is just the
// category, and nothing starts or ends with a separator.
var (
	shareSep = regexp.MustCompile(`\s*[·|•]\s*|(?:^|\s+)[-–—](?:\s+|$)`)
	shareVar = regexp.MustCompile(`\{([a-z_]+)\}`)
)

func renderShareTemplate(tpl string, vars map[string]string) string {
	tpl = strings.Join(strings.Fields(tpl), " ")
	seps := shareSep.FindAllString(tpl, -1)
	parts := shareSep.Split(tpl, -1)
	var b strings.Builder
	pending := ""
	for i, part := range parts {
		if i > 0 {
			pending = strings.TrimSpace(seps[i-1])
		}
		used, filled := 0, 0
		text := shareVar.ReplaceAllStringFunc(part, func(m string) string {
			v, ok := vars[m[1:len(m)-1]]
			if !ok {
				return m
			}
			used++
			v = strings.TrimSpace(v)
			if v != "" {
				filled++
			}
			return v
		})
		text = strings.Join(strings.Fields(text), " ")
		if text == "" || (used > 0 && filled == 0) {
			continue
		}
		if b.Len() > 0 {
			b.WriteString(" " + pending + " ")
		}
		b.WriteString(text)
	}
	return b.String()
}

// shareClip keeps a finished title / description within max characters, at a word.
func shareClip(v string, max int) string {
	if len([]rune(v)) <= max {
		return v
	}
	return shareExcerpt(v, max)
}

// shareCampaignInfo: what a campaign link is about.
type shareCampaignInfo struct {
	ID         uuid.UUID
	Name       string
	Slug       string
	Advertiser string
	Spec       string
	Offer      campaignOffer
}

func (c shareCampaignInfo) vars(cfg shareMetaConfig) map[string]string {
	return map[string]string{
		"chien_dich": c.Name,
		"ma":         c.Slug,
		"hoa_hong":   shareCommission(c.Offer.CommissionRates, c.Spec),
		"nganh":      c.Offer.Category,
		"gioi_thieu": shareExcerpt(c.Offer.Sections["intro"], 150),
		"doi_tac":    c.Advertiser,
		"ten_trang":  cfg.Title,
	}
}

func (c shareCampaignInfo) banner() string {
	if len(c.Offer.Banners) > 0 && c.Offer.Banners[0].URL != "" {
		return c.Offer.Banners[0].URL
	}
	return c.Offer.BannerURL
}

// lookupShareCampaign finds the campaign of a /campaigns/CODE or /campaigns/<uuid> link; ok false when the path is
// not a shown campaign. A campaign hidden from HUB has no preview (owner, 2026-12-02: "ẩn khỏi Hub").
func (s *Server) lookupShareCampaign(r *http.Request, path string) (shareCampaignInfo, bool) {
	code, found := strings.CutPrefix(path, "/campaigns/")
	if !found || code == "" || strings.Contains(code, "/") {
		return shareCampaignInfo{}, false
	}
	var c shareCampaignInfo
	var status string
	if err := s.pool.QueryRow(r.Context(), `SELECT c.id, c.name, c.slug, coalesce(a.name, ''), c.commission, c.status
		FROM campaigns c LEFT JOIN projects p ON p.id = c.project_id LEFT JOIN advertisers a ON a.id = p.advertiser_id
		WHERE (upper(c.slug) = upper($1) OR c.id::text = lower($1)) AND NOT c.hub_hidden ORDER BY c.created_at LIMIT 1`, code).Scan(&c.ID, &c.Name, &c.Slug, &c.Advertiser, &c.Spec, &status); err != nil || status == "draft" || status == "archived" {
		return shareCampaignInfo{}, false
	}
	c.Offer, _ = s.lite.Offer(r.Context(), c.ID)
	return c, true
}

// campaignShareMeta: what a campaign link shows. The campaign's own setting wins field by field; an empty field
// takes the templates (when campaign links show the campaign) or the site default.
func campaignShareMeta(cfg shareMetaConfig, c shareCampaignInfo) shareMetaPage {
	vars := c.vars(cfg)
	out := shareMetaPage{Title: cfg.Title, Description: cfg.Description, ImageURL: cfg.ImageURL}
	var own shareMetaCampaign
	for _, o := range cfg.CampaignOverrides {
		if strings.EqualFold(o.CampaignID, c.ID.String()) {
			own = o
			break
		}
	}
	title, desc := own.Title, own.Description
	if cfg.Campaigns {
		if title == "" {
			title = cfg.CampaignTitle
		}
		if desc == "" {
			desc = cfg.CampaignDescription
		}
		if cfg.CampaignImage != "default" && c.banner() != "" {
			out.ImageURL = c.banner()
		}
	}
	if v := renderShareTemplate(title, vars); v != "" {
		out.Title = shareClip(v, shareTitleMax)
	}
	if v := renderShareTemplate(desc, vars); v != "" {
		out.Description = shareClip(v, shareDescriptionMax)
	}
	if own.ImageURL != "" {
		out.ImageURL = own.ImageURL
	}
	return out
}

// shareMetaFor: what a link to this path shows under this setup — a page set by exact path wins, then a campaign,
// then the site default.
func (s *Server) shareMetaFor(r *http.Request, cfg shareMetaConfig, path string) shareMetaPage {
	out := shareMetaPage{Path: path, Title: cfg.Title, Description: cfg.Description, ImageURL: cfg.ImageURL}
	if c, ok := s.lookupShareCampaign(r, path); ok {
		out = campaignShareMeta(cfg, c)
		out.Path = path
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
	return out
}

// GET /share-meta?path= — public: the title, description and picture a link to this path shows.
func (s *Server) getShareMeta(w http.ResponseWriter, r *http.Request) {
	out := s.shareMetaFor(r, s.shareMetaConfig(r), cleanSharePath(r.URL.Query().Get("path")))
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

// cleanShareMeta checks a setup from the settings page; msg is what to tell the admin when it cannot be saved.
func (s *Server) cleanShareMeta(r *http.Request, in shareMetaConfig) (out shareMetaConfig, msg string, err error) {
	in.Title, in.Description = strings.TrimSpace(in.Title), strings.TrimSpace(in.Description)
	if in.Title == "" {
		return in, "Nhập tiêu đề mặc định", nil
	}
	if len(in.Pages) > 100 {
		return in, "Tối đa 100 link", nil
	}
	if len(in.CampaignOverrides) > shareOverridesMax {
		return in, fmt.Sprintf("Tối đa %d chiến dịch đặt riêng", shareOverridesMax), nil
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
	known := map[string]bool{}
	for _, v := range shareVarNames {
		known[v] = true
	}
	checkTemplate := func(title, desc, img string) string {
		switch {
		case len([]rune(title)) > shareTitleMax:
			return fmt.Sprintf("Tiêu đề tối đa %d ký tự", shareTitleMax)
		case len([]rune(desc)) > shareDescriptionMax:
			return fmt.Sprintf("Mô tả tối đa %d ký tự", shareDescriptionMax)
		case !shareImageOK(img):
			return "Ảnh phải tải lên hoặc là link https://"
		}
		for _, m := range shareVar.FindAllStringSubmatch(title+" "+desc, -1) {
			if !known[m[1]] {
				return "Không có biến {" + m[1] + "}"
			}
		}
		return ""
	}
	if msg := check(in.Title, in.Description, in.ImageURL); msg != "" {
		return in, msg, nil
	}
	in.CampaignTitle, in.CampaignDescription = strings.TrimSpace(in.CampaignTitle), strings.TrimSpace(in.CampaignDescription)
	if msg := checkTemplate(in.CampaignTitle, in.CampaignDescription, ""); msg != "" {
		return in, "Link chiến dịch: " + msg, nil
	}
	if in.CampaignImage != "" && in.CampaignImage != "banner" && in.CampaignImage != "default" {
		return in, "Ảnh link chiến dịch không hợp lệ", nil
	}
	seen := map[string]bool{}
	pages := []shareMetaPage{}
	for _, p := range in.Pages {
		p.Path = cleanSharePath(p.Path)
		p.Title, p.Description = strings.TrimSpace(p.Title), strings.TrimSpace(p.Description)
		p.Origin = ""
		if p.Path == "" && p.Title == "" && p.Description == "" && p.ImageURL == "" {
			continue
		}
		if !strings.HasPrefix(p.Path, "/") || strings.ContainsAny(p.Path, " \t") {
			return in, "Link phải là đường dẫn trong app, bắt đầu bằng / (vd. /campaigns/TINVAY)", nil
		}
		if seen[strings.ToLower(p.Path)] {
			return in, "Link " + p.Path + " bị trùng", nil
		}
		seen[strings.ToLower(p.Path)] = true
		if msg := check(p.Title, p.Description, p.ImageURL); msg != "" {
			return in, p.Path + ": " + msg, nil
		}
		pages = append(pages, p)
	}
	in.Pages = pages
	overrides := []shareMetaCampaign{}
	if len(in.CampaignOverrides) > 0 {
		tenant, _ := platformhttp.TenantID(r.Context())
		names := map[string]string{}
		rows, err := s.pool.Query(r.Context(), `SELECT id, name FROM campaigns WHERE tenant_id = $1`, tenant)
		if err != nil {
			return in, "", err
		}
		for rows.Next() {
			var id uuid.UUID
			var name string
			if rows.Scan(&id, &name) == nil {
				names[id.String()] = name
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return in, "", err
		}
		seen := map[string]bool{}
		for _, o := range in.CampaignOverrides {
			o.Title, o.Description, o.ImageURL = strings.TrimSpace(o.Title), strings.TrimSpace(o.Description), strings.TrimSpace(o.ImageURL)
			id, err := uuid.Parse(strings.TrimSpace(o.CampaignID))
			if strings.TrimSpace(o.CampaignID) == "" && o.Title == "" && o.Description == "" && o.ImageURL == "" {
				continue
			}
			if err != nil || names[id.String()] == "" {
				return in, "Chọn chiến dịch cho từng dòng đặt riêng", nil
			}
			o.CampaignID = id.String()
			if seen[o.CampaignID] {
				return in, "Chiến dịch " + names[o.CampaignID] + " được đặt riêng hai lần", nil
			}
			seen[o.CampaignID] = true
			if msg := checkTemplate(o.Title, o.Description, o.ImageURL); msg != "" {
				return in, names[o.CampaignID] + ": " + msg, nil
			}
			if o.Title == "" && o.Description == "" && o.ImageURL == "" {
				continue
			}
			overrides = append(overrides, o)
		}
	}
	in.CampaignOverrides = overrides
	return tidyShareConfig(in), "", nil
}

// PUT /share-meta/settings — the default, the campaign links and the pages (Admin).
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
	in, msg, err := s.cleanShareMeta(r, in)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if msg != "" {
		badRequest(w, r, msg)
		return
	}
	raw, _ := json.Marshal(in)
	if err := s.lite.SaveTenantSetting(r.Context(), uuid.Nil, shareMetaKey, string(raw)); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, in)
}

// POST /share-meta/preview {config, path} — what a link would show under a setup not saved yet (Admin): the settings
// page's preview, drawn by the same rules as the real tags.
func (s *Server) previewShareMeta(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	var in struct {
		Config shareMetaConfig `json:"config"`
		Path   string          `json:"path"`
	}
	if err := platformhttp.Decode(r, &in); err != nil {
		badRequest(w, r, "Nội dung không hợp lệ")
		return
	}
	cfg, msg, err := s.cleanShareMeta(r, in.Config)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if msg != "" {
		badRequest(w, r, msg)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, s.shareMetaFor(r, cfg, cleanSharePath(in.Path)))
}
