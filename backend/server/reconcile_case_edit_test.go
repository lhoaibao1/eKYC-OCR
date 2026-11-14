package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// Sửa case trong Đối soát → Conversion (owner, 2026-11-13).
func TestReconcileCaseEdit(t *testing.T) {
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
	exec(`INSERT INTO tenants(id,slug,name,status) VALUES($1,$2,'Case edit test','active')`, tenant, "caseedit-"+tenant.String())
	exec(`INSERT INTO plans(id,code,name) VALUES($1,$2,'Case edit test')`, plan, "caseedit-"+plan.String())
	exec(`INSERT INTO plan_modules(plan_id,module_key) SELECT $1,key FROM modules`, plan)
	exec(`INSERT INTO licenses(tenant_id,plan_id,status,starts_at) VALUES($1,$2,'ACTIVE',now()-interval '1 hour')`, tenant, plan)
	if err := s.lite.ensureFixedRoles(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO advertisers(id,tenant_id,name,status,integration_status) VALUES($1,$2,'Edit partner','active','unconfigured')`, adv, tenant)
	exec(`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,'Edit project','active')`, project, tenant, adv)
	exec(`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission) VALUES($1,$2,$3,'Edit campaign',$4,'active','https://example.test',$5,'open','{"advertiser":{"model":"fixed","amount":1000},"publisher":{"model":"fixed","amount":500}}')`, camp, tenant, project, "EDIT-"+camp.String()[:8], hashToken(camp.String()))
	type person struct{ user, member uuid.UUID }
	var users []uuid.UUID
	add := func(role, name string) person {
		var p person
		email := name + "-" + tenant.String() + "@example.test"
		var roleID uuid.UUID
		if err := s.lite.db.QueryRow(`SELECT id FROM roles WHERE tenant_id=? AND code=?`, tenant.String(), role).Scan(&roleID); err != nil {
			t.Fatal(err)
		}
		exec(`INSERT INTO publishers(tenant_id,name,email,status) VALUES($1,$2,$3,'approved')`, tenant, name, email)
		if _, err := s.createPublisherAccount(ctx, tenant, name, email, "test-only-password-123", roleID, "", memberProfile{}); err != nil {
			t.Fatal(err)
		}
		if err := s.pool.QueryRow(ctx, `SELECT u.id,tu.id FROM users u JOIN tenant_users tu ON tu.user_id=u.id WHERE tu.tenant_id=$1 AND u.email=$2`, tenant, email).Scan(&p.user, &p.member); err != nil {
			t.Fatal(err)
		}
		users = append(users, p.user)
		return p
	}
	t.Cleanup(func() {
		for _, table := range []string{"conversion_status_history", "ledger_entries", "earnings", "conversions", "campaigns", "projects", "advertisers", "publishers", "audit_logs", "tenant_users", "licenses"} {
			_, _ = s.pool.Exec(ctx, "DELETE FROM "+table+" WHERE tenant_id=$1", tenant)
		}
		_, _ = s.pool.Exec(ctx, `DELETE FROM tenants WHERE id=$1`, tenant)
		for _, u := range users {
			_, _ = s.pool.Exec(ctx, `DELETE FROM users WHERE id=$1`, u)
		}
		_, _ = s.pool.Exec(ctx, `DELETE FROM plans WHERE id=$1`, plan)
	})
	admin, viewer := add("admin", "EditAdmin"), add("publisher", "EditViewer")
	var id uuid.UUID
	if err := s.pool.QueryRow(ctx, `INSERT INTO conversions(tenant_id,campaign_id,project_id,external_order_id,status,sale_amount,advertiser_payout,publisher_commission,network_revenue,metadata) VALUES($1,$2,$3,'ORD-1','pending',10000,1000,0,1000,'{"params":{"customer_name":"Nguyen Van A","customer_phone":"84900000001"}}') RETURNING id`, tenant, camp, project).Scan(&id); err != nil {
		t.Fatal(err)
	}
	call := func(p person, h http.HandlerFunc, method string, body any, want int) string {
		t.Helper()
		raw, _ := json.Marshal(body)
		r := httptest.NewRequest(method, "/", bytes.NewReader(raw)).WithContext(platformhttp.WithTenant(platformhttp.WithUser(ctx, p.user), tenant, p.member))
		route := chi.NewRouteContext()
		route.URLParams.Add("id", id.String())
		r = r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, route))
		rr := httptest.NewRecorder()
		h(rr, r)
		if rr.Code != want {
			t.Fatalf("%d want %d: %s", rr.Code, want, rr.Body.String())
		}
		return rr.Body.String()
	}
	call(viewer, s.editCase, "PATCH", map[string]any{"order": "X", "note": "n"}, 403)
	call(admin, s.editCase, "PATCH", map[string]any{"order": "ORD-2"}, 400)              // no reason
	call(admin, s.editCase, "PATCH", map[string]any{"order": "ORD-1", "note": "n"}, 400) // nothing changed
	call(admin, s.editCase, "PATCH", map[string]any{"order": "ORD-2", "sale_amount": 20000, "lead": map[string]string{"customer_name": "Tran Thi B", "province": "Hà Nội"}, "note": "khách báo sai tên"}, 200)
	var order, meta string
	var sale int64
	if err := s.pool.QueryRow(ctx, `SELECT external_order_id, sale_amount, metadata FROM conversions WHERE id=$1`, id).Scan(&order, &sale, &meta); err != nil {
		t.Fatal(err)
	}
	if order != "ORD-2" || sale != 20000 {
		t.Fatal("not saved", order, sale)
	}
	if lv := leadValues(s.leadFields(ctx, tenant), nil, meta, false); lv["customer_name"] != "Tran Thi B" || lv["province"] != "Hà Nội" {
		t.Fatal("lead edit not shown", lv)
	}
	// The partner's next update keeps the hand edit.
	if lv := leadValues(s.leadFields(ctx, tenant), nil, mergeLeadParams(meta, map[string]string{"customer_name": "Nguyen Van A"}), false); lv["customer_name"] != "Tran Thi B" {
		t.Fatal("partner wrote over the hand edit", lv)
	}
	call(admin, s.editCase, "PATCH", map[string]any{"status": "approved", "note": "đối tác duyệt qua email"}, 200)
	call(admin, s.editCase, "PATCH", map[string]any{"status": "paid", "note": "x"}, 400)
	call(admin, s.editCase, "PATCH", map[string]any{"status": "cancelled", "note": "đối tác hủy"}, 200)
	var status string
	_ = s.pool.QueryRow(ctx, `SELECT status FROM conversions WHERE id=$1`, id).Scan(&status)
	if status != "cancelled" {
		t.Fatal("status", status)
	}
	// Tìm kiếm: whole code only — order code (any case), phone as 0…/84…, a hand-edited lead value; never a part.
	search := func(q string) string {
		t.Helper()
		r := httptest.NewRequest("GET", "/?q="+strings.Replace(url.QueryEscape(q), "%26by%3D", "&by=", 1), nil).WithContext(platformhttp.WithTenant(platformhttp.WithUser(ctx, admin.user), tenant, admin.member))
		rr := httptest.NewRecorder()
		s.reconcileSearch(rr, r)
		if rr.Code != 200 {
			t.Fatalf("search %q: %d %s", q, rr.Code, rr.Body.String())
		}
		return rr.Body.String()
	}
	for _, q := range []string{"ord-2", "0900000001", "84900000001", "Tran Thi B", id.String()} {
		if !strings.Contains(search(q), `"order":"ORD-2"`) {
			t.Fatal("search missed", q)
		}
	}
	if !strings.Contains(search("0900000001&by=phone"), `"order":"ORD-2"`) || strings.Contains(search("0900000001&by=order"), `"order":"ORD-2"`) || !strings.Contains(search("ord-2&by=order"), `"order":"ORD-2"`) {
		t.Fatal("Tìm theo ignored")
	}
	for _, q := range []string{"ORD", "0900000", "Tran"} {
		if strings.Contains(search(q), `"order":"ORD-2"`) {
			t.Fatal("search matched a part", q)
		}
	}
	hist := call(admin, s.caseEdits, "GET", nil, 200)
	if strings.Count(hist, `"note"`) != 3 || !strings.Contains(hist, "khách báo sai tên") || !strings.Contains(hist, `"field":"Mã đơn"`) {
		t.Fatal("history", hist)
	}
}
