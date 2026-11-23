package server

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// owner, 2026-11-20: Đối soát → Nhập báo cáo — the partner's raw report file through the API sync's own path.
func TestReportImport(t *testing.T) {
	s, _, _ := bootSignupServer(t)
	releaseAll(t, s)
	ctx := context.Background()
	tenant, plan, adv, project, camp := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	slug := "rpi-" + tenant.String()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO tenants(id,slug,name,status) VALUES($1,$2,'Report import test','active')`, tenant, slug)
	exec(`INSERT INTO plans(id,code,name) VALUES($1,$2,'Report import test')`, plan, "rpi-"+plan.String())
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
		_, _ = s.lite.db.Exec(`DELETE FROM tenant_setting WHERE tenant_id = ?`, tenant.String())
		for _, table := range []string{"earnings", "ledger_entries", "conversion_status_history", "conversions", "clicks", "campaigns", "projects", "advertisers", "publishers", "audit_logs", "outbox", "tenant_users", "licenses"} {
			_, _ = s.pool.Exec(ctx, "DELETE FROM "+table+" WHERE tenant_id=$1", tenant)
		}
		_, _ = s.pool.Exec(ctx, `DELETE FROM tenants WHERE id=$1`, tenant)
		for _, p := range people {
			_, _ = s.pool.Exec(ctx, `DELETE FROM users WHERE id=$1`, p.user)
		}
		_, _ = s.pool.Exec(ctx, `DELETE FROM plans WHERE id=$1`, plan)
	})
	admin := add("admin", "RpiAdmin", "")
	a := add("publisher", "RpiA", "RD777001")
	b := add("publisher", "RpiB", "RD777002")
	exec(`INSERT INTO advertisers(id,tenant_id,name,status,integration_status) VALUES($1,$2,'Rpi adv','active','unconfigured')`, adv, tenant)
	exec(`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,'Rpi project','active')`, project, tenant, adv)
	exec(`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission) VALUES($1,$2,$3,'Rpi camp','RPICPS','active','https://example.test',$4,'open','{"advertiser":{"model":"percent","rate_bps":200},"publisher":{"model":"percent","rate_bps":100}}')`, camp, tenant, project, hashToken(camp.String()))
	click := uuid.New()
	exec(`INSERT INTO clicks (id, public_id, tenant_id, tracking_link_id, publisher_id, campaign_id, project_id, destination) VALUES ($1,'clk_1111222233334444555566667777aaaa',$2,$3,$4,$5,$6,'https://example.test')`, click, tenant, uuid.New(), b.pub, camp, project)
	// Already in from the API sync, under ACCESSTRADE's key.
	exec(`INSERT INTO conversions(tenant_id,campaign_id,project_id,publisher_id,external_order_id,status,sale_amount,advertiser_payout,publisher_commission,network_revenue,metadata) VALUES($1,$2,$3,$4,'at:C-OLD','pending',0,0,0,0,'{"params":{"conversion_id":"C-OLD"}}')`, tenant, camp, project, a.pub)
	csv := "\xef\xbb\xbfconversion_id,Trạng thái,transaction_value,commission,transaction_time,sub1,aff_sub,click_time,Tên khách hàng,link\n" +
		"C-1,Đã duyệt,10000000,200000,18/11/2026 00:45:28,RD777001,,,Khách Một,https://go.example/t/x?sub1=RD777001\n" +
		"C-2,Từ chối,0,0,18/11/2026 01:00:00,,clk_1111222233334444555566667777aaaa,,Khách Hai,\n" +
		"C-OLD,Đã duyệt,15000000,300000,17/11/2026 10:00:00,RD777001,,,,\n" +
		"C-3,Lạ quá,1,1,18/11/2026 02:00:00,RD777001,,,,\n" +
		"C-4,Chờ duyệt,1,1,18/11/2026 03:00:00,,,,,\n"
	call := func(p person, path string, form map[string]string) (int, map[string]any) {
		t.Helper()
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		fw, _ := mw.CreateFormFile("file", "bao-cao.csv")
		_, _ = fw.Write([]byte(csv))
		_ = mw.WriteField("campaign_code", "rpicps")
		for k, v := range form {
			_ = mw.WriteField(k, v)
		}
		_ = mw.Close()
		r := httptest.NewRequest(http.MethodPost, path, &body).WithContext(platformhttp.WithTenant(platformhttp.WithUser(ctx, p.user), tenant, p.member))
		r.Header.Set("Content-Type", mw.FormDataContentType())
		rr := httptest.NewRecorder()
		if strings.Contains(path, "inspect") {
			s.inspectReportImport(rr, r)
		} else {
			s.runReportImport(rr, r)
		}
		var out struct {
			Data map[string]any `json:"data"`
		}
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		if rr.Code != http.StatusOK && p.user == admin.user {
			t.Fatalf("%s: %d %s", path, rr.Code, rr.Body.String())
		}
		return rr.Code, out.Data
	}
	if code, _ := call(a, "/reconcile/import/inspect", nil); code != http.StatusForbidden {
		t.Fatalf("member: %d", code)
	}
	_, insp := call(admin, "/reconcile/import/inspect", nil)
	raw, _ := json.Marshal(insp["map"])
	var m reportImportMap
	_ = json.Unmarshal(raw, &m)
	if m.Order != "conversion_id" || m.Status != "trang_thai" || m.Sale != "transaction_value" || m.Payout != "commission" || m.Time != "transaction_time" || m.Member != "sub1" || m.Lead["customer_name"] != "ten_khach_hang" {
		t.Fatalf("suggested map: %+v", m)
	}
	m.Click = "" // search every column for HUB's click id
	m.Statuses = map[string]string{"Đã duyệt": "approved", "Từ chối": "rejected", "Chờ duyệt": "pending"}
	mapJSON, _ := json.Marshal(m)
	_, check := call(admin, "/reconcile/import/run", map[string]string{"map": string(mapJSON)})
	counts := check["counts"].(map[string]any)
	if counts["new"] != float64(3) || counts["update"] != float64(1) || counts["error"] != float64(1) {
		t.Fatalf("check: %v", check)
	}
	var n int
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM conversions WHERE campaign_id=$1`, camp).Scan(&n)
	if n != 1 {
		t.Fatalf("check wrote orders: %d", n)
	}
	_, done := call(admin, "/reconcile/import/run?commit=1", map[string]string{"map": string(mapJSON)})
	counts = done["counts"].(map[string]any)
	if counts["created"] != float64(3) || counts["error"] != float64(1) || (counts["updated"] == nil) {
		t.Fatalf("commit: %v", done)
	}
	type order struct {
		pub, clk *uuid.UUID
		status   string
		sale     int64
		src, nm  string
		link     string
	}
	get := func(id string) order {
		t.Helper()
		var o order
		if err := s.pool.QueryRow(ctx, `SELECT publisher_id, click_id, status, sale_amount, coalesce(metadata::jsonb#>>'{params,sync_source}',''), coalesce(metadata::jsonb#>>'{params,customer_name}',''), coalesce(metadata::jsonb#>>'{params,link}','') FROM conversions WHERE campaign_id=$1 AND external_order_id=$2`, camp, id).Scan(&o.pub, &o.clk, &o.status, &o.sale, &o.src, &o.nm, &o.link); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		return o
	}
	if o := get("C-1"); o.pub == nil || *o.pub != a.pub || o.status != "approved" || o.sale != 10000000 || o.src != "file" || o.nm != "Khách Một" || o.link == "" {
		t.Fatalf("C-1: %+v", o)
	}
	if o := get("C-2"); o.pub == nil || *o.pub != b.pub || o.clk == nil || *o.clk != click || o.status != "rejected" {
		t.Fatalf("C-2 by click: %+v", o)
	}
	if o := get("at:C-OLD"); o.status != "approved" || o.sale != 15000000 {
		t.Fatalf("existing order not updated: %+v", o)
	}
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM conversions WHERE campaign_id=$1`, camp).Scan(&n)
	if n != 4 {
		t.Fatalf("orders after import: %d (want 4: C-1, C-2, C-4, at:C-OLD)", n)
	}
	if o := get("C-4"); o.pub != nil {
		t.Fatalf("C-4 should wait in Gán Publisher: %+v", o)
	}
	if saved, _ := s.lite.TenantSetting(ctx, tenant, reportImportSetting(project)); !strings.Contains(saved, "conversion_id") {
		t.Fatalf("map not remembered: %q", saved)
	}

	// Thêm case thủ công with the partner's parameters instead of a picked sale (owner, 2026-11-22).
	manual := func(c manualCase) (uuid.UUID, error) {
		c.Campaign, c.Note = "rpicps", "test"
		return s.addManualCase(ctx, tenant, admin.user, c)
	}
	owner := func(id uuid.UUID) (pub, clk *uuid.UUID) {
		_ = s.pool.QueryRow(ctx, `SELECT publisher_id, click_id FROM conversions WHERE id=$1`, id).Scan(&pub, &clk)
		return
	}
	if id, err := manual(manualCase{Order: "M-1", Params: map[string]string{"var3": "RD777001", "link": "https://x"}}); err != nil {
		t.Fatalf("M-1: %v", err)
	} else if p, _ := owner(id); p == nil || *p != a.pub {
		t.Fatalf("M-1 by member code in var3: %v", p)
	}
	if id, err := manual(manualCase{Order: "M-2", ClickID: "clk_1111222233334444555566667777aaaa"}); err != nil {
		t.Fatalf("M-2: %v", err)
	} else if p, c := owner(id); p == nil || *p != b.pub || c == nil || *c != click {
		t.Fatalf("M-2 by click: %v %v", p, c)
	}
	if _, err := manual(manualCase{Order: "M-3", Publisher: a.pub, ClickID: "clk_1111222233334444555566667777aaaa"}); err == nil {
		t.Fatal("M-3: a click of another sale must be refused")
	}
	if _, err := manual(manualCase{Order: "M-4", Params: map[string]string{"var3": "nobody"}}); err == nil {
		t.Fatal("M-4: no sale found must be refused")
	}
	// The partner's own click id (their sub1) names one click: the order gets that click and all its parameters.
	click2 := uuid.New()
	exec(`INSERT INTO clicks (id, public_id, tenant_id, tracking_link_id, publisher_id, campaign_id, project_id, destination, sub1, sub2, raw_query) VALUES ($1,'clk_9999222233334444555566667777bbbb',$2,$3,$4,$5,$6,'https://adv.example/r?aff_sub=clk_9999222233334444555566667777bbbb&aff_click_id=cf3f95d3dddcc749','cf3f95d3dddcc749','25557','sub1=cf3f95d3dddcc749&sub2=25557')`, click2, tenant, uuid.New(), b.pub, camp, project)
	if got := s.campaignClicks(ctx, tenant, camp, "cf3f95d3dddcc749", 20); len(got) != 1 || got[0].public != "clk_9999222233334444555566667777bbbb" {
		t.Fatalf("click lookup: %+v", got)
	}
	if id, err := manual(manualCase{Order: "M-5", Params: map[string]string{"sub1": "cf3f95d3dddcc749"}}); err != nil {
		t.Fatalf("M-5: %v", err)
	} else {
		var sub2, aff string
		_ = s.pool.QueryRow(ctx, `SELECT coalesce(metadata::jsonb#>>'{params,sub2}',''), coalesce(metadata::jsonb#>>'{params,aff_click_id}','') FROM conversions WHERE id=$1`, id).Scan(&sub2, &aff)
		if p, c := owner(id); p == nil || *p != b.pub || c == nil || *c != click2 || sub2 != "25557" || aff != "cf3f95d3dddcc749" {
			t.Fatalf("M-5 by the partner's sub1: %v %v %q %q", p, c, sub2, aff)
		}
	}
}
