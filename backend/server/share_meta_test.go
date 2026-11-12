package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// Link chiến dịch templates (owner, 2026-11-08: "Sửa lại thẻ meta SEO khi gửi link chiến dịch đi, cho phép tùy chỉnh
// trong setting").

func TestShareTemplateRender(t *testing.T) {
	vars := map[string]string{"chien_dich": "Tín Vay", "ma": "TINVAY", "hoa_hong": "5%", "nganh": "", "gioi_thieu": "Vay nhanh.", "doi_tac": "", "ten_trang": "3RDHub Vietnam"}
	cases := []struct{ tpl, want string }{
		{"{chien_dich} | {ten_trang}", "Tín Vay | 3RDHub Vietnam"},
		{"Hoa hồng {hoa_hong} · {nganh} · {gioi_thieu}", "Hoa hồng 5% · Vay nhanh."},
		{"{nganh} · {chien_dich}", "Tín Vay"},
		{"{chien_dich} - {doi_tac}", "Tín Vay"},
		{"{doi_tac} — {chien_dich} · {nganh}", "Tín Vay"},
		{"{chien_dich}·{nganh}|{ten_trang}", "Tín Vay | 3RDHub Vietnam"},
		{"Kiếm tiền với {chien_dich} ({ma})", "Kiếm tiền với Tín Vay (TINVAY)"},
		{"Đối tác {doi_tac} · {nganh}", ""},
		{"FE-Credit {chien_dich}", "FE-Credit Tín Vay"},
		{"  ", ""},
	}
	for _, c := range cases {
		if got := renderShareTemplate(c.tpl, vars); got != c.want {
			t.Errorf("%q → %q, want %q", c.tpl, got, c.want)
		}
	}
}

func TestShareExcerptCutsAtBoundary(t *testing.T) {
	if got := shareExcerpt("<p>Ngắn <b>gọn</b></p>", 150); got != "Ngắn gọn" {
		t.Fatalf("short %q", got)
	}
	long := strings.Repeat("Vay tiêu dùng nhanh gọn. ", 4) + strings.Repeat("thêm chữ ", 20)
	got := shareExcerpt(long, 150)
	if !strings.HasSuffix(got, "gọn.") || len([]rune(got)) > 150 {
		t.Fatalf("sentence cut %q", got)
	}
	words := strings.Repeat("hoahong ", 40)
	got = shareExcerpt(words, 150)
	if !strings.HasSuffix(got, "hoahong…") || len([]rune(got)) > 150 {
		t.Fatalf("word cut %q", got)
	}
}

func shareTestCampaign() shareCampaignInfo {
	return shareCampaignInfo{
		ID: uuid.MustParse("11111111-2222-3333-4444-555555555555"), Name: "Tín Vay", Slug: "TINVAY", Advertiser: "FE",
		Offer: campaignOffer{
			Category: "Tài chính", Banners: []offerArt{{URL: "/api/v1/campaign-art/b1"}},
			CommissionRates: []offerRate{{Kind: "percent", RateBps: 500}}, Sections: map[string]string{"intro": "<p>Giải ngân nhanh.</p>"},
		},
	}
}

func TestCampaignShareMetaDefaultsUnchanged(t *testing.T) {
	cfg := defaultShareMeta()
	var old shareMetaConfig // a setup saved before the templates existed
	_ = json.Unmarshal([]byte(`{"title":"3RDHub Vietnam","description":"D","image_url":"/og-image.png?v=1","campaigns":true,"pages":[]}`), &old)
	old = tidyShareConfig(old)
	for _, c := range []shareMetaConfig{cfg, old} {
		got := campaignShareMeta(c, shareTestCampaign())
		if got.Title != "Tín Vay | 3RDHub Vietnam" || got.Description != "Hoa hồng 5% · Tài chính · Giải ngân nhanh." || got.ImageURL != "/api/v1/campaign-art/b1" {
			t.Fatalf("default %+v", got)
		}
	}
	empty := shareTestCampaign()
	empty.Offer = campaignOffer{}
	if got := campaignShareMeta(cfg, empty); got.Description != cfg.Description || got.ImageURL != cfg.ImageURL {
		t.Fatalf("empty campaign falls back to the site: %+v", got)
	}
	cfg.Campaigns = false
	if got := campaignShareMeta(cfg, shareTestCampaign()); got.Title != cfg.Title || got.ImageURL != cfg.ImageURL {
		t.Fatalf("switched off %+v", got)
	}
}

func TestCampaignShareMetaTemplatesAndOverride(t *testing.T) {
	cfg := defaultShareMeta()
	cfg.CampaignTitle = "{chien_dich} ({ma}) - {doi_tac}"
	cfg.CampaignDescription = "{nganh} | {gioi_thieu}"
	cfg.CampaignImage = "default"
	got := campaignShareMeta(cfg, shareTestCampaign())
	if got.Title != "Tín Vay (TINVAY) - FE" || got.Description != "Tài chính | Giải ngân nhanh." || got.ImageURL != cfg.ImageURL {
		t.Fatalf("templates %+v", got)
	}
	cfg.CampaignOverrides = []shareMetaCampaign{{CampaignID: "11111111-2222-3333-4444-555555555555", Title: "Ưu đãi {chien_dich}", ImageURL: "https://x.test/a.png"}}
	got = campaignShareMeta(cfg, shareTestCampaign())
	if got.Title != "Ưu đãi Tín Vay" || got.Description != "Tài chính | Giải ngân nhanh." || got.ImageURL != "https://x.test/a.png" {
		t.Fatalf("override %+v", got)
	}
}

// Through the API: the campaign's own setting applies to its slug link and its id link; a page set by path wins.
func TestShareMetaCampaignLinks(t *testing.T) {
	s, base, tenant := bootSignupServer(t)
	ctx := context.Background()
	adv, project, camp := uuid.New(), uuid.New(), uuid.New()
	slug := "SHARE" + camp.String()[:6]
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO advertisers(id,tenant_id,name,status,integration_status) VALUES($1,$2,$3,'active','unconfigured')`, adv, tenant, "Share Adv")
	exec(`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,$4,'active')`, project, tenant, adv, "Share "+slug)
	exec(`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission) VALUES($1,$2,$3,$4,$5,'active','https://example.test',$6,'open','{}')`, camp, tenant, project, "Share Camp", slug, hashToken(camp.String()))
	prev, _ := s.lite.TenantSetting(ctx, uuid.Nil, shareMetaKey)
	t.Cleanup(func() {
		_ = s.lite.SaveTenantSetting(ctx, uuid.Nil, shareMetaKey, prev)
		_, _ = s.pool.Exec(ctx, `DELETE FROM campaigns WHERE id = $1`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM projects WHERE id = $1`, project)
		_, _ = s.pool.Exec(ctx, `DELETE FROM advertisers WHERE id = $1`, adv)
	})
	cfg := defaultShareMeta()
	cfg.CampaignTitle = "{chien_dich} · {doi_tac}"
	cfg.CampaignOverrides = []shareMetaCampaign{{CampaignID: camp.String(), Description: "Riêng {ma}"}}
	raw, _ := json.Marshal(cfg)
	if err := s.lite.SaveTenantSetting(ctx, uuid.Nil, shareMetaKey, string(raw)); err != nil {
		t.Fatal(err)
	}
	get := func(path string) shareMetaPage {
		t.Helper()
		res, err := http.Get(base + "/api/v1/share-meta?path=" + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var body struct{ Data shareMetaPage }
		if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		return body.Data
	}
	for _, p := range []string{"/campaigns/" + slug, "/campaigns/" + strings.ToLower(slug), "/campaigns/" + camp.String()} {
		if got := get(p); got.Title != "Share Camp · Share Adv" || got.Description != "Riêng "+slug {
			t.Fatalf("%s → %+v", p, got)
		}
	}
	cfg.Pages = []shareMetaPage{{Path: "/campaigns/" + slug, Title: "Trang riêng"}}
	raw, _ = json.Marshal(cfg)
	_ = s.lite.SaveTenantSetting(ctx, uuid.Nil, shareMetaKey, string(raw))
	if got := get("/campaigns/" + slug); got.Title != "Trang riêng" || got.Description != "Riêng "+slug {
		t.Fatalf("page wins %+v", got)
	}
}
