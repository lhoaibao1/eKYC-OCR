package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// owner, 2026-12-02: "ẩn luôn khỏi Hub con Tinvay CPS2 … link đã tạo giữ nguyên" — a hidden campaign is gone for
// members (list, code lookup, join, new links) while its old links still redirect; managers still see it.
func TestHubHiddenCampaign(t *testing.T) {
	s, _, _ := bootSignupServer(t)
	ctx := context.Background()
	tenant, plan := uuid.New(), uuid.New()
	adv, project, shown, hidden, pub, linkID := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	memberUser, member, adminUser, admin := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	tag := strings.ToUpper(uuid.NewString()[:8])
	hiddenCode, linkCode := "HID"+tag, "hh"+strings.ToLower(tag)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_, _ = s.lite.db.Exec(`DELETE FROM tracking_link WHERE id = ?`, linkID.String())
		_, _ = s.lite.db.Exec(`DELETE FROM user_permission_overrides WHERE tenant_user_id IN (?, ?)`, member.String(), admin.String())
		_, _ = s.pool.Exec(ctx, `DELETE FROM clicks WHERE tenant_id=$1`, tenant)
		_, _ = s.pool.Exec(ctx, `DELETE FROM campaign_memberships WHERE tenant_id=$1`, tenant)
		_, _ = s.pool.Exec(ctx, `DELETE FROM campaigns WHERE tenant_id=$1`, tenant)
		_, _ = s.pool.Exec(ctx, `DELETE FROM projects WHERE id=$1`, project)
		_, _ = s.pool.Exec(ctx, `DELETE FROM advertisers WHERE id=$1`, adv)
		_, _ = s.pool.Exec(ctx, `DELETE FROM publishers WHERE id=$1`, pub)
		_, _ = s.pool.Exec(ctx, `DELETE FROM tenant_users WHERE tenant_id=$1`, tenant)
		_, _ = s.pool.Exec(ctx, `DELETE FROM users WHERE id IN ($1, $2)`, memberUser, adminUser)
		_, _ = s.pool.Exec(ctx, `DELETE FROM usage_counters WHERE tenant_id=$1`, tenant)
		_, _ = s.pool.Exec(ctx, `DELETE FROM licenses WHERE tenant_id=$1`, tenant)
		_, _ = s.pool.Exec(ctx, `DELETE FROM tenants WHERE id=$1`, tenant)
		_, _ = s.pool.Exec(ctx, `DELETE FROM plans WHERE id=$1`, plan)
	})
	exec(`INSERT INTO tenants(id,slug,name,status) VALUES($1,$2,'Hidden test','active')`, tenant, "hh-"+tenant.String())
	exec(`INSERT INTO plans(id,code,name) VALUES($1,$2,'Hidden test')`, plan, "hh-"+plan.String())
	exec(`INSERT INTO plan_modules(plan_id,module_key) SELECT $1,key FROM modules`, plan)
	exec(`INSERT INTO licenses(tenant_id,plan_id,status,starts_at) VALUES($1,$2,'ACTIVE',now()-interval '1 hour')`, tenant, plan)
	exec(`INSERT INTO advertisers(id,tenant_id,name,status,integration_status) VALUES($1,$2,'Hidden test','active','unconfigured')`, adv, tenant)
	exec(`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,'Hidden test','active')`, project, tenant, adv)
	for _, c := range []struct {
		id   uuid.UUID
		slug string
		hide bool
	}{{shown, "SHW" + tag, false}, {hidden, hiddenCode, true}} {
		exec(`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission,hub_hidden) VALUES($1,$2,$3,$4,$4,'active','https://example.test/?x={sub1}',$5,'open','{}',$6)`, c.id, tenant, project, c.slug, hashToken(c.id.String()), c.hide)
	}
	for _, u := range []struct{ user, tu uuid.UUID }{{memberUser, member}, {adminUser, admin}} {
		exec(`INSERT INTO users(id,email,password_hash,display_name,status) VALUES($1,$2,'x','Hidden test','active')`, u.user, u.user.String()+"@example.test")
		exec(`INSERT INTO tenant_users(id,tenant_id,user_id,status) VALUES($1,$2,$3,'active')`, u.tu, tenant, u.user)
	}
	exec(`INSERT INTO publishers(id,tenant_id,name,email,status) VALUES($1,$2,'Hidden test',$3,'approved')`, pub, tenant, memberUser.String()+"@example.test")
	exec(`INSERT INTO campaign_memberships(tenant_id,campaign_id,publisher_id,status) VALUES($1,$2,$3,'approved')`, tenant, hidden, pub)
	allow := func(who uuid.UUID, perms ...string) {
		for _, p := range perms {
			if _, err := s.lite.db.Exec(`INSERT OR REPLACE INTO user_permission_overrides(tenant_user_id, permission_key, effect) VALUES (?,?,'allow')`, who.String(), p); err != nil {
				t.Fatal(err)
			}
		}
	}
	allow(member, "campaigns.read", "tracking.manage")
	allow(admin, "campaigns.read", "campaigns.manage", "tracking.manage")

	call := func(user, tu uuid.UUID, handler http.HandlerFunc, method, path string, body string, params map[string]string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		route := chi.NewRouteContext()
		for k, v := range params {
			route.URLParams.Add(k, v)
		}
		c := context.WithValue(r.Context(), chi.RouteCtxKey, route)
		c = platformhttp.WithTenant(platformhttp.WithUser(c, user), tenant, tu)
		r = r.WithContext(c)
		rr := httptest.NewRecorder()
		handler(rr, r)
		return rr
	}
	listed := func(user, tu uuid.UUID) map[string]bool {
		t.Helper()
		rr := call(user, tu, s.listCampaigns, http.MethodGet, "/campaigns", "", nil)
		if rr.Code != http.StatusOK {
			t.Fatalf("list %d %s", rr.Code, rr.Body.String())
		}
		var out struct {
			Data []map[string]any `json:"data"`
		}
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		ids := map[string]bool{}
		for _, c := range out.Data {
			ids[c["id"].(string)] = true
		}
		return ids
	}

	// A member: not listed, 404 by id and by code, no joining, no new link, not among link-ready campaigns.
	if ids := listed(memberUser, member); ids[hidden.String()] || !ids[shown.String()] {
		t.Fatalf("member list %v", ids)
	}
	if rr := call(memberUser, member, s.getCampaign, http.MethodGet, "/", "", map[string]string{"id": hidden.String()}); rr.Code != http.StatusNotFound {
		t.Fatalf("member detail %d", rr.Code)
	}
	if rr := call(memberUser, member, s.campaignByCode, http.MethodGet, "/", "", map[string]string{"code": hiddenCode}); rr.Code != http.StatusNotFound {
		t.Fatalf("member by code %d", rr.Code)
	}
	if rr := call(memberUser, member, s.campaignJoin, http.MethodPost, "/", "", map[string]string{"id": hidden.String()}); rr.Code != http.StatusNotFound {
		t.Fatalf("member join %d %s", rr.Code, rr.Body.String())
	}
	if rr := call(memberUser, member, s.createTrackingLink, http.MethodPost, "/", `{"campaign_id":"`+hidden.String()+`"}`, nil); rr.Code != http.StatusNotFound {
		t.Fatalf("member new link %d %s", rr.Code, rr.Body.String())
	}
	if rr := call(memberUser, member, s.joinedCampaigns, http.MethodGet, "/", "", nil); strings.Contains(rr.Body.String(), hidden.String()) {
		t.Fatalf("joined lists hidden: %s", rr.Body.String())
	}
	if rr := call(memberUser, member, s.myMemberships, http.MethodGet, "/", "", nil); strings.Contains(rr.Body.String(), hidden.String()) {
		t.Fatalf("memberships list hidden: %s", rr.Body.String())
	}

	// A manager still sees and opens it.
	if ids := listed(adminUser, admin); !ids[hidden.String()] || !ids[shown.String()] {
		t.Fatalf("admin list %v", ids)
	}
	if rr := call(adminUser, admin, s.getCampaign, http.MethodGet, "/", "", map[string]string{"id": hidden.String()}); rr.Code != http.StatusOK {
		t.Fatalf("admin detail %d %s", rr.Code, rr.Body.String())
	}
	if rr := call(adminUser, admin, s.campaignByCode, http.MethodGet, "/", "", map[string]string{"code": hiddenCode}); rr.Code != http.StatusOK {
		t.Fatalf("admin by code %d", rr.Code)
	}

	// The link made before it was hidden still redirects and records the click.
	if err := s.lite.ensureTrackingLinks(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.lite.db.ExecContext(ctx, `INSERT INTO tracking_link (`+trackingLinkCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		linkID.String(), tenant.String(), hidden.String(), project.String(), pub.String(), "", linkCode, "", "active", "", "", "", "", "", "", "", "", "", "", time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodGet, "/t/"+linkCode+"?sub1=old", nil)
	route := chi.NewRouteContext()
	route.URLParams.Add("code", linkCode)
	r = r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, route))
	rr := httptest.NewRecorder()
	s.trackClick(rr, r)
	if rr.Code != http.StatusFound && rr.Code != http.StatusTemporaryRedirect && rr.Code != http.StatusSeeOther {
		t.Fatalf("old link of a hidden campaign: %d %s", rr.Code, rr.Body.String())
	}
	if loc := rr.Header().Get("Location"); !strings.HasPrefix(loc, "https://example.test/") {
		t.Fatalf("redirect to %q", loc)
	}
	var clicks int
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM clicks WHERE campaign_id=$1`, hidden).Scan(&clicks)
	if clicks != 1 {
		t.Fatalf("click not recorded: %d", clicks)
	}
}

func TestHiddenCampaignPath(t *testing.T) {
	id := uuid.New()
	hidden := map[uuid.UUID]string{id: "TINVAYCPS2"}
	for link, want := range map[string]bool{
		"/campaigns/TinvayCPS2": true, "/campaigns/" + id.String(): true, "/campaigns/TINVAYCPS2?x=1": true,
		"/campaigns/OTHER": false, "https://example.test/campaigns/TINVAYCPS2": false, "/dang-ky": false,
	} {
		if got := hiddenCampaignPath(link, hidden); got != want {
			t.Errorf("%s: %v", link, got)
		}
	}
}
