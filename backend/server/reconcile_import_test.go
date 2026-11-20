package server

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// owner, 2026-11-20: TinVay CPS 2 has no API — orders come in by a file in Đối soát → Conversion.
func TestImportManualCases(t *testing.T) {
	s, _, _ := bootSignupServer(t)
	releaseAll(t, s)
	ctx := context.Background()
	tenant, plan, adv, project, camp := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	slug := "imp-" + tenant.String()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO tenants(id,slug,name,status) VALUES($1,$2,'Import test','active')`, tenant, slug)
	exec(`INSERT INTO plans(id,code,name) VALUES($1,$2,'Import test')`, plan, "imp-"+plan.String())
	exec(`INSERT INTO plan_modules(plan_id,module_key) SELECT $1,key FROM modules`, plan)
	exec(`INSERT INTO licenses(tenant_id,plan_id,status,starts_at) VALUES($1,$2,'ACTIVE',now()-interval '1 hour')`, tenant, plan)
	if err := s.lite.ensureFixedRoles(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	type person struct{ user, member, pub uuid.UUID }
	var people []person
	add := func(role, name, code string) person {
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
		if code != "" {
			if err := s.SetMemberCode(ctx, slug, email, code); err != nil {
				t.Fatal(err)
			}
		}
		people = append(people, p)
		return p
	}
	t.Cleanup(func() {
		for _, table := range []string{"earnings", "ledger_entries", "conversion_status_history", "conversions", "clicks", "campaigns", "projects", "advertisers", "publishers", "audit_logs", "outbox", "tenant_users", "licenses"} {
			_, _ = s.pool.Exec(ctx, "DELETE FROM "+table+" WHERE tenant_id=$1", tenant)
		}
		_, _ = s.pool.Exec(ctx, `DELETE FROM tenants WHERE id=$1`, tenant)
		for _, p := range people {
			_, _ = s.pool.Exec(ctx, `DELETE FROM users WHERE id=$1`, p.user)
		}
		_, _ = s.pool.Exec(ctx, `DELETE FROM plans WHERE id=$1`, plan)
	})
	admin := add("admin", "ImpAdmin", "")
	member := add("publisher", "ImpMember", "RD999001")
	exec(`INSERT INTO advertisers(id,tenant_id,name,status,integration_status) VALUES($1,$2,'Imp adv','active','unconfigured')`, adv, tenant)
	exec(`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,'Imp project','active')`, project, tenant, adv)
	exec(`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission) VALUES($1,$2,$3,'Imp camp','IMPCPS2','active','https://example.test',$4,'open','{"advertiser":{"model":"percent","rate_bps":200},"publisher":{"model":"percent","rate_bps":100}}')`, camp, tenant, project, hashToken(camp.String()))
	exec(`INSERT INTO conversions(tenant_id,campaign_id,project_id,publisher_id,external_order_id,status,sale_amount,advertiser_payout,publisher_commission,network_revenue) VALUES($1,$2,$3,$4,'OLD-1','approved',1,0,0,0)`, tenant, camp, project, member.pub)
	click := uuid.New()
	exec(`INSERT INTO clicks (id, public_id, tenant_id, tracking_link_id, publisher_id, campaign_id, project_id, destination) VALUES ($1,'clk_aaaabbbbccccddddeeeeffff00001111',$2,$3,$4,$5,$6,'https://example.test')`, click, tenant, uuid.New(), member.pub, camp, project)
	timed := uuid.New() // the member's click at 00:31:24 VN on 18/11
	exec(`INSERT INTO clicks (id, public_id, tenant_id, tracking_link_id, publisher_id, campaign_id, project_id, destination, occurred_at) VALUES ($1,'clk_timedtimedtimedtimedtimedtime',$2,$3,$4,$5,$6,'https://example.test','2026-11-17 17:31:24+00')`, timed, tenant, uuid.New(), member.pub, camp, project)
	text := func(v string) xlsxCell { return xlsxCell{Text: v} }
	num := func(v float64) xlsxCell { return xlsxCell{Num: v, IsNum: true} }
	file, err := writeXLSX([]xlsxSheet{{Name: "Don", Rows: [][]xlsxCell{
		{text("Mã đơn"), text("Mã NV"), text("Giá trị đơn"), text("Trạng thái"), text("Ngày duyệt"), text("Tên khách hàng"), text("sub1"), text("var3"), text("click_time")},
		{text("NEW-1"), text("rd999001"), num(10000000), text("Đã duyệt"), text("18/11/2026"), text("Khách A"), text(""), text(""), text("")},
		{text("NEW-2"), text("RD999001"), text("5.000.000"), text("Chờ duyệt"), text(""), text(""), text(""), text(""), text("")},
		{text("NEW-3"), text("RD000000"), num(1), text(""), text(""), text(""), text(""), text(""), text("")},
		{text("NEW-4"), text("RD999001"), num(1), text("lạ"), text(""), text(""), text(""), text(""), text("")},
		{text("OLD-1"), text("RD999001"), num(1), text(""), text(""), text(""), text(""), text(""), text("")},
		{text("NEW-1"), text("RD999001"), num(1), text(""), text(""), text(""), text(""), text(""), text("")},
		{text("NEW-5"), text(""), num(2), text(""), text(""), text(""), text("x_clk_aaaabbbbccccddddeeeeffff00001111"), text(""), text("")},
		{text("NEW-6"), text(""), num(3), text(""), text(""), text(""), text("LOAN"), text("RD999001_abc"), text("")},
		{text("NEW-8"), text(""), num(5), text(""), text(""), text(""), text("RD999001"), text(""), text("2026-11-18T00:31:26")},
		{text("NEW-7"), text(""), num(4), text(""), text(""), text(""), text("nobody"), text(""), text("")},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	post := func(p person, commit bool) (int, map[string]any) {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		fw, _ := mw.CreateFormFile("file", "don.xlsx")
		_, _ = fw.Write(file)
		_ = mw.WriteField("campaign_code", "impcps2")
		_ = mw.Close()
		url := "/reconcile/conversions/import"
		if commit {
			url += "?commit=1"
		}
		r := httptest.NewRequest(http.MethodPost, url, &body).WithContext(platformhttp.WithTenant(platformhttp.WithUser(ctx, p.user), tenant, p.member))
		r.Header.Set("Content-Type", mw.FormDataContentType())
		rr := httptest.NewRecorder()
		s.importManualCases(rr, r)
		var out struct {
			Data map[string]any `json:"data"`
		}
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		return rr.Code, out.Data
	}
	if code, _ := post(member, false); code != http.StatusForbidden {
		t.Fatalf("member: %d", code)
	}
	code, dry := post(admin, false)
	if code != http.StatusOK || dry["failed"] != float64(4) || dry["created"] != float64(0) {
		t.Fatalf("dry run: %d %v", code, dry)
	}
	var n int
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM conversions WHERE campaign_id=$1`, camp).Scan(&n)
	if n != 1 {
		t.Fatalf("dry run wrote: %d orders", n)
	}
	_, done := post(admin, true)
	if done["created"] != float64(6) || done["failed"] != float64(4) {
		t.Fatalf("commit: %v", done)
	}
	var status, src, name string
	var sale int64
	if err := s.pool.QueryRow(ctx, `SELECT status, sale_amount, metadata::jsonb#>>'{params,sync_source}', coalesce(metadata::jsonb#>>'{params,customer_name}','') FROM conversions WHERE campaign_id=$1 AND external_order_id='NEW-1'`, camp).Scan(&status, &sale, &src, &name); err != nil {
		t.Fatal(err)
	}
	if status != "approved" || sale != 10000000 || src != "file" || name != "Khách A" {
		t.Fatalf("NEW-1: %s %d %s %q", status, sale, src, name)
	}
	if err := s.pool.QueryRow(ctx, `SELECT status, sale_amount FROM conversions WHERE campaign_id=$1 AND external_order_id='NEW-2'`, camp).Scan(&status, &sale); err != nil || status != "pending" || sale != 5000000 {
		t.Fatalf("NEW-2: %s %d %v", status, sale, err)
	}
	// The sale found from the partner's own columns: the click (kept on the order), a member code, nobody.
	who := func(order string) (pub, clk *uuid.UUID, raw string) {
		t.Helper()
		if err := s.pool.QueryRow(ctx, `SELECT publisher_id, click_id, coalesce(metadata::jsonb#>>'{params,sub1}','') FROM conversions WHERE campaign_id=$1 AND external_order_id=$2`, camp, order).Scan(&pub, &clk, &raw); err != nil {
			t.Fatal(err)
		}
		return
	}
	if pub, clk, raw := who("NEW-5"); pub == nil || *pub != member.pub || clk == nil || *clk != click || raw == "" {
		t.Fatalf("NEW-5 by click: %v %v %q", pub, clk, raw)
	}
	if pub, _, _ := who("NEW-6"); pub == nil || *pub != member.pub {
		t.Fatalf("NEW-6 by member code: %v", pub)
	}
	if pub, clk, _ := who("NEW-8"); pub == nil || *pub != member.pub || clk == nil || *clk != timed {
		t.Fatalf("NEW-8 by member code + click time: %v %v", pub, clk)
	}
	if pub, _, _ := who("NEW-7"); pub != nil {
		t.Fatalf("NEW-7 should wait in Gán Publisher: %v", pub)
	}
}
