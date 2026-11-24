package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// owner, 2026-11-18: Đối soát → Nhật ký — clicks as they arrived, postbacks sent and received; admins only.
func TestReconcileLogs(t *testing.T) {
	s, _, _ := bootSignupServer(t)
	releaseAll(t, s)
	ctx := context.Background()
	tenant, plan, adv, project, camp := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO tenants(id,slug,name,status) VALUES($1,$2,'Log test','active')`, tenant, "lg-"+tenant.String())
	exec(`INSERT INTO plans(id,code,name) VALUES($1,$2,'Log test')`, plan, "lg-"+plan.String())
	exec(`INSERT INTO plan_modules(plan_id,module_key) SELECT $1,key FROM modules`, plan)
	exec(`INSERT INTO licenses(tenant_id,plan_id,status,starts_at) VALUES($1,$2,'ACTIVE',now()-interval '1 hour')`, tenant, plan)
	if err := s.lite.ensureFixedRoles(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	type person struct{ user, member, pub uuid.UUID }
	var people []person
	add := func(role, name string) person {
		t.Helper()
		var p person
		email := name + "-" + tenant.String() + "@example.test"
		var roleID uuid.UUID
		if err := s.lite.db.QueryRow(`SELECT id FROM roles WHERE tenant_id=? AND code=?`, tenant.String(), role).Scan(&roleID); err != nil {
			t.Fatal(err)
		}
		if err := s.pool.QueryRow(ctx, `INSERT INTO publishers(tenant_id,name,email,status) VALUES($1,$2,$3,'approved') RETURNING id`, tenant, name, email).Scan(&p.pub); err != nil {
			t.Fatal(err)
		}
		if _, err := s.createPublisherAccount(ctx, tenant, name, email, "test-only-password-123", roleID, "", memberProfile{}); err != nil {
			t.Fatal(err)
		}
		if err := s.pool.QueryRow(ctx, `SELECT u.id,tu.id FROM users u JOIN tenant_users tu ON tu.user_id=u.id WHERE tu.tenant_id=$1 AND u.email=$2`, tenant, email).Scan(&p.user, &p.member); err != nil {
			t.Fatal(err)
		}
		people = append(people, p)
		return p
	}
	hook := uuid.NewString()
	t.Cleanup(func() {
		_, _ = s.lite.db.Exec(`DELETE FROM partner_delivery WHERE hook_id = ?`, hook)
		_, _ = s.lite.db.Exec(`DELETE FROM partner_hook WHERE id = ?`, hook)
		for _, table := range []string{"postback_events", "conversions", "clicks", "campaigns", "projects", "advertisers", "publishers", "audit_logs", "tenant_users", "licenses"} {
			_, _ = s.pool.Exec(ctx, "DELETE FROM "+table+" WHERE tenant_id=$1", tenant)
		}
		_, _ = s.pool.Exec(ctx, `DELETE FROM tenants WHERE id=$1`, tenant)
		for _, p := range people {
			_, _ = s.pool.Exec(ctx, `DELETE FROM users WHERE id=$1`, p.user)
		}
		_, _ = s.pool.Exec(ctx, `DELETE FROM plans WHERE id=$1`, plan)
	})
	admin, member := add("admin", "LogAdmin"), add("publisher", "LogMember")
	exec(`INSERT INTO advertisers(id,tenant_id,name,status,integration_status) VALUES($1,$2,'Log adv','active','unconfigured')`, adv, tenant)
	exec(`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,'Log project','active')`, project, tenant, adv)
	exec(`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission) VALUES($1,$2,$3,'Log camp','LOGCAMP-'||left($4::text,6),'active','https://example.test',$5,'open','{}')`, camp, tenant, project, camp, hashToken(camp.String()))
	s.ensureClickLinkKey(ctx)
	click := uuid.New()
	exec(`INSERT INTO clicks (id, public_id, tenant_id, tracking_link_id, publisher_id, campaign_id, project_id, destination, sub1, sub2, raw_query) VALUES ($1,'clk_log1',$2,$3,$4,$5,$6,'https://example.test/x','818a6d','57316','s1=818a6d&s2=57316')`, click, tenant, uuid.New(), member.pub, camp, project)
	var convID uuid.UUID
	if err := s.pool.QueryRow(ctx, `INSERT INTO conversions(tenant_id,campaign_id,project_id,publisher_id,click_id,external_order_id,status,sale_amount,advertiser_payout,publisher_commission,network_revenue) VALUES($1,$2,$3,$4,$5,'at:LOG-1','approved',1000,100,40,60) RETURNING id`, tenant, camp, project, member.pub, click).Scan(&convID); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO postback_events(tenant_id,campaign_id,raw_body,normalized,result,error) VALUES($1,$2,'click_id=clk_log1&external_order_id=LOG-1','{}','accepted','')`, tenant, camp)
	if err := s.lite.ensurePartnerAPI(ctx); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	if _, err := s.lite.db.Exec(`INSERT INTO partner_hook (id, tenant_id, member_id, name, url, method, created_at, cursor_at) VALUES (?,?,?,?,?,?,?,?)`, hook, tenant.String(), member.member.String(), "Dinos test", "https://example.test/pb", "GET", now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.lite.db.Exec(`INSERT INTO partner_delivery (hook_id, conversion_id, order_id, status, event, url, attempts, http_status, response, error, next_at, sent_at, created_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		hook, convID.String(), "LOG-1", "approved", "new", "https://example.test/pb?click_id=818a6d", 1, 200, `{"status":"error"}`, "đối tác báo lỗi", now+60, 0, now); err != nil {
		t.Fatal(err)
	}
	get := func(p person, query string) (int, map[string]any) {
		r := httptest.NewRequest(http.MethodGet, "/reconcile/logs?"+query, nil).WithContext(platformhttp.WithTenant(platformhttp.WithUser(ctx, p.user), tenant, p.member))
		rr := httptest.NewRecorder()
		s.reconcileLogs(rr, r)
		var body struct {
			Data map[string]any `json:"data"`
		}
		_ = json.Unmarshal(rr.Body.Bytes(), &body)
		return rr.Code, body.Data
	}
	if code, _ := get(member, "kind=clicks"); code != http.StatusForbidden {
		t.Fatalf("member: %d", code)
	}
	first := func(query string) map[string]any {
		t.Helper()
		code, d := get(admin, query)
		items, _ := d["items"].([]any)
		if code != http.StatusOK || len(items) != 1 {
			t.Fatalf("%s: %d %v", query, code, d)
		}
		return items[0].(map[string]any)
	}
	if c := first("kind=clicks&q=818a6d"); c["raw_query"] != "s1=818a6d&s2=57316" || c["order"] != "LOG-1" || c["sub1"] != "818a6d" {
		t.Fatalf("click: %v", c)
	}
	if o := first("kind=out&q=LOG-1"); o["state"] != "Lỗi, sẽ thử lại" || o["partner"] == "" || o["http_status"] != float64(200) {
		t.Fatalf("out: %v", o)
	}
	if i := first("kind=in&q=clk_log1"); i["result"] != "accepted" {
		t.Fatalf("in: %v", i)
	}
	if _, d := get(admin, "kind=clicks&q=nothing-like-this"); d["total"] != float64(0) {
		t.Fatalf("no match: %v", d)
	}
	// Khung giờ (owner, 2026-11-24): the click is now, so a window ending an hour ago has nothing.
	vn := time.Now().In(vnZone)
	if _, d := get(admin, "kind=clicks&q=818a6d&from="+vn.Add(-time.Hour).Format("2006-01-02T15:04")+"&to="+vn.Add(time.Minute).Format("2006-01-02T15:04")); d["total"] != float64(1) {
		t.Fatalf("time window: %v", d)
	}
	if _, d := get(admin, "kind=clicks&q=818a6d&from="+vn.Add(-3*time.Hour).Format("2006-01-02T15:04")+"&to="+vn.Add(-time.Hour).Format("2006-01-02T15:04")); d["total"] != float64(0) {
		t.Fatalf("time window before the click: %v", d)
	}
	// Chiến dịch / Thành viên filters (owner, 2026-11-24).
	code := "LOGCAMP-" + camp.String()[:6]
	for _, k := range []string{"clicks", "out", "in"} {
		if _, d := get(admin, "kind="+k+"&campaign="+code); d["total"] == float64(0) {
			t.Fatalf("%s by campaign: %v", k, d)
		}
	}
	for _, k := range []string{"clicks", "out"} {
		if _, d := get(admin, "kind="+k+"&publisher="+member.pub.String()); d["total"] == float64(0) {
			t.Fatalf("%s by member: %v", k, d)
		}
		if _, d := get(admin, "kind="+k+"&publisher="+uuid.NewString()); d["total"] != float64(0) {
			t.Fatalf("%s by another member: %v", k, d)
		}
	}
}
