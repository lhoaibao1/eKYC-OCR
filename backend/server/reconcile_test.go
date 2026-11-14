package server

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func TestReconcileCommissionPaymentStates(t *testing.T) {
	for _, tc := range []struct {
		total, paid int64
		want        string
	}{{0, 0, "none"}, {100, 0, "unpaid"}, {100, 40, "partial"}, {100, 100, "paid"}, {100, 120, "paid"}} {
		if got := reconcileCommissionState(tc.total, tc.paid); got != tc.want {
			t.Fatalf("total=%d paid=%d: %s want %s", tc.total, tc.paid, got, tc.want)
		}
	}
}

// This fixture only runs against a separate *_test database, through bootSignupServer's safety gate.
func TestReconcileReadPermissionScopeAndApprovedOnly(t *testing.T) {
	s, _, _ := bootSignupServer(t)
	releaseAll(t, s)
	ctx := context.Background()
	tenant, plan, adv, project, camp := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO tenants(id,slug,name,status) VALUES($1,$2,'Reconcile isolated test','active')`, tenant, "rc-"+tenant.String())
	exec(`INSERT INTO plans(id,code,name) VALUES($1,$2,'Reconcile isolated test')`, plan, "rc-"+plan.String())
	exec(`INSERT INTO plan_modules(plan_id,module_key) SELECT $1,key FROM modules`, plan)
	exec(`INSERT INTO licenses(tenant_id,plan_id,status,starts_at) VALUES($1,$2,'ACTIVE',now()-interval '1 hour')`, tenant, plan)
	if err := s.lite.ensureFixedRoles(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO advertisers(id,tenant_id,name,status,integration_status) VALUES($1,$2,'Reconcile partner','active','unconfigured')`, adv, tenant)
	exec(`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,'Reconcile project','active')`, project, tenant, adv)
	exec(`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission) VALUES($1,$2,$3,'Reconcile campaign',$4,'active','https://example.test',$5,'open','{}')`, camp, tenant, project, "rc-"+camp.String(), hashToken(camp.String()))
	emptyProject := uuid.New()
	exec(`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,'Empty project without campaigns','inactive')`, emptyProject, tenant, adv)
	emptyCampaign := uuid.New()
	exec(`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission) VALUES($1,$2,$3,'TinVay zero approved','TINVAY','paused','https://example.test',$4,'open','{"advertiser":{"model":"percent","rate_bps":200},"publisher":{"model":"percent","rate_bps":100}}')`, emptyCampaign, tenant, emptyProject, hashToken(emptyCampaign.String()))
	type person struct {
		user, member, pub uuid.UUID
		role              string
	}
	people := []person{}
	t.Cleanup(func() {
		for _, table := range []string{"partner_payments", "payout_lines", "ledger_entries", "earnings", "conversions", "campaign_memberships", "campaigns", "projects", "advertisers", "publishers", "audit_logs", "tenant_users", "licenses"} {
			_, _ = s.pool.Exec(ctx, "DELETE FROM "+table+" WHERE tenant_id=$1", tenant)
		}
		for _, p := range people {
			_, _ = s.pool.Exec(ctx, `DELETE FROM users WHERE id=$1`, p.user)
		}
		_, _ = s.pool.Exec(ctx, `DELETE FROM tenants WHERE id=$1`, tenant)
		_, _ = s.pool.Exec(ctx, `DELETE FROM plans WHERE id=$1`, plan)
	})
	add := func(code, name string) person {
		t.Helper()
		var p person
		if err := s.lite.db.QueryRow(`SELECT id FROM roles WHERE tenant_id=? AND code=?`, tenant.String(), code).Scan(&p.role); err != nil {
			t.Fatal(err)
		}
		email := fmt.Sprintf("reconcile-%s-%s@example.test", name, tenant.String())
		if err := s.pool.QueryRow(ctx, `INSERT INTO publishers(tenant_id,name,email,status) VALUES($1,$2,$3,'approved') RETURNING id`, tenant, name, email).Scan(&p.pub); err != nil {
			t.Fatal(err)
		}
		if _, err := s.createPublisherAccount(ctx, tenant, name, email, "test-only-password-123", uuid.MustParse(p.role), "", memberProfile{}); err != nil {
			t.Fatal(err)
		}
		if err := s.pool.QueryRow(ctx, `SELECT u.id,tu.id FROM users u JOIN tenant_users tu ON tu.user_id=u.id WHERE u.email=$1 AND tu.tenant_id=$2`, email, tenant).Scan(&p.user, &p.member); err != nil {
			t.Fatal(err)
		}
		people = append(people, p)
		return p
	}
	admin, am, a, b := add("admin", "Admin"), add("am", "AM"), add("publisher", "Own-A"), add("publisher", "Outside-B")
	if err := s.lite.SetManager(ctx, tenant, a.member, am.member, "test"); err != nil {
		t.Fatal(err)
	}
	now := time.Now().In(vnZone)
	at := time.Date(now.Year(), now.Month(), 15, 12, 0, 0, 0, vnZone)
	month := at.Format("2006-01")
	conv := func(p person, name, status string, when time.Time) uuid.UUID {
		t.Helper()
		id := uuid.New()
		exec(`INSERT INTO conversions(id,tenant_id,campaign_id,project_id,publisher_id,external_order_id,status,sale_amount,advertiser_payout,publisher_commission,network_revenue,approved_at,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,1000000,200,100,100,$8,$8)`, id, tenant, camp, project, p.pub, name, status, when)
		return id
	}
	earn := func(id uuid.UUID, p person, part int, amount int64, status string) {
		exec(`INSERT INTO earnings(tenant_id,conversion_id,publisher_id,part,amount,status) VALUES($1,$2,$3,$4,$5,$6)`, tenant, id, p.pub, part, amount, status)
	}
	partial := conv(a, "A-PARTIAL", "approved", at)
	earn(partial, a, 1, 40, "settled")
	earn(partial, a, 2, 60, "payable")
	earn(partial, am, 1, 20, "settled")
	partnerPaid := conv(a, "A-PARTNER-PAID", "paid", at)
	earn(partnerPaid, a, 1, 100, "payable")
	ownPaid := conv(a, "A-COMMISSION-PAID", "approved", at)
	earn(ownPaid, a, 1, 100, "settled")
	conv(a, "A-ZERO", "approved", at)
	outside := conv(b, "OUTSIDE-SECRET", "approved", at)
	earn(outside, b, 1, 9999, "settled")
	for _, status := range []string{"pending", "hold", "rejected", "cancelled"} {
		conv(a, "EXCLUDE-"+status, status, at)
	}
	conv(a, "EXCLUDE-OLD", "approved", at.AddDate(0, -1, 0))
	as := func(p person, path string) *http.Request {
		return httptest.NewRequest("GET", path, nil).WithContext(platformhttp.WithTenant(platformhttp.WithUser(ctx, p.user), tenant, p.member))
	}
	get := func(p person) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		s.getReconcile(rr, as(p, "/api/v1/tenant/reconcile?from="+month+"&to="+month))
		return rr
	}
	allow := func(p person, effect string) {
		t.Helper()
		if _, err := s.lite.db.Exec(`INSERT OR REPLACE INTO user_permission_overrides(tenant_user_id,permission_key,effect) VALUES(?,'reconcile.read',?)`, p.member.String(), effect); err != nil {
			t.Fatal(err)
		}
	}
	_ = s.lite.SaveTenantSetting(ctx, uuid.Nil, "reconcile_open", "1")
	if r := get(a); r.Code != http.StatusForbidden {
		t.Fatalf("legacy switch granted access without RBAC: %d %s", r.Code, r.Body.String())
	}
	allow(a, "allow")
	allow(am, "allow")
	type response struct {
		Data struct {
			CanManage bool   `json:"can_manage"`
			Period    string `json:"period"`
			Campaigns []struct {
				Code  string `json:"code"`
				Count int    `json:"approved_count"`
			} `json:"campaigns"`
			Projects []struct {
				ID    uuid.UUID `json:"id"`
				Name  string    `json:"name"`
				Count int       `json:"approved_count"`
			} `json:"projects"`
			Rows []struct {
				Order  string `json:"order"`
				State  string `json:"commission_state"`
				Total  int64  `json:"mine_total"`
				Paid   int64  `json:"mine_paid"`
				Unpaid int64  `json:"mine_unpaid"`
				Owed   *int64 `json:"partner_owed"`
			} `json:"rows"`
		} `json:"data"`
	}
	decode := func(rr *httptest.ResponseRecorder) response {
		t.Helper()
		if rr.Code != 200 {
			t.Fatalf("GET %d: %s", rr.Code, rr.Body.String())
		}
		var out response
		if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	// The complete scoped catalog must survive empty approval months and contain inactive/zero-lead projects.
	emptyMonth := at.AddDate(0, -10, 0).Format("2006-01")
	empty := httptest.NewRecorder()
	s.getReconcile(empty, as(a, "/api/v1/tenant/reconcile?from="+emptyMonth+"&to="+emptyMonth))
	emptyData := decode(empty)
	if len(emptyData.Data.Campaigns) != 2 {
		t.Fatal("campaign catalog derived from approved rows", empty.Body.String())
	}
	foundTinVay := false
	for _, c := range emptyData.Data.Campaigns {
		if c.Code == "TINVAY" && c.Count == 0 {
			foundTinVay = true
		}
	}
	if !foundTinVay {
		t.Fatal("TINVAY absent with zero approved leads")
	}
	if len(emptyData.Data.Projects) != 2 || len(emptyData.Data.Rows) != 0 {
		t.Fatal("catalog incorrectly derived from approved rows", empty.Body.String())
	}
	for _, p := range emptyData.Data.Projects {
		if p.Count != 0 {
			t.Fatal("empty month count", p)
		}
	}
	allTime := httptest.NewRecorder()
	s.getReconcile(allTime, as(admin, "/api/v1/tenant/reconcile?period=all"))
	allData := decode(allTime)
	if allData.Data.Period != "all" || len(allData.Data.Rows) != 6 || len(allData.Data.Projects) != 2 {
		t.Fatal("all history/catalog incomplete", allTime.Body.String())
	}
	export := func(p person, ids []uuid.UUID) *httptest.ResponseRecorder {
		req := as(p, "/api/v1/tenant/reconcile/export?period=all")
		req.Method = "POST"
		payload, _ := json.Marshal(map[string]any{"rows": ids, "filters": []string{"Dự án: Tất cả", "Tìm kiếm: A-PARTIAL"}})
		req.Body = io.NopCloser(bytes.NewReader(payload))
		rr := httptest.NewRecorder()
		s.exportReconciliation(rr, req)
		return rr
	}
	book := export(a, []uuid.UUID{partial, outside, uuid.New()})
	if book.Code != 200 {
		t.Fatal("export failed", book.Code, book.Body.String())
	}
	z, err := zip.NewReader(bytes.NewReader(book.Body.Bytes()), int64(book.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	sheets := 0
	for _, f := range z.File {
		if strings.HasPrefix(f.Name, "xl/worksheets/sheet") {
			sheets++
		}
	}
	if sheets != 4 {
		t.Fatal("expected four reconciliation report sheets", sheets)
	}
	detail, err := readXLSX(book.Body.Bytes(), "Chi tiet lead")
	if err != nil {
		t.Fatal(err)
	}
	if len(detail) != 3 || detail[1][0].Text != "A-PARTIAL" || detail[1][9].Num != 100 || detail[1][10].Num != 40 || detail[1][11].Num != 60 {
		t.Fatal("export ignored scope/selection/own amounts", detail, err)
	}
	if len(detail[0]) != 14 {
		t.Fatal("partner accounting fields leaked to read user", detail[0])
	}
	projectSheet, err := readXLSX(book.Body.Bytes(), "Theo du an")
	if err != nil || len(projectSheet) != 4 {
		t.Fatal("zero-lead project missing from report", projectSheet, err)
	}
	if projectSheet[1][0].Text != "Empty project without campaigns" || projectSheet[1][2].Num != 0 {
		t.Fatal("zero project summary", projectSheet)
	}
	if rr := export(b, []uuid.UUID{outside}); rr.Code != 403 {
		t.Fatal("ungranted user exported", rr.Code)
	}

	mine := get(a)
	out := decode(mine)
	if out.Data.CanManage || len(out.Data.Rows) != 4 || strings.Contains(mine.Body.String(), "OUTSIDE-SECRET") || strings.Contains(mine.Body.String(), "EXCLUDE-") {
		t.Fatal("wrong scope/state", mine.Body.String())
	}
	states := map[string]string{}
	for _, row := range out.Data.Rows {
		states[row.Order] = row.State
		if row.Owed != nil {
			t.Fatal("partner rate leaked")
		}
		if row.Order == "A-PARTIAL" && (row.Total != 100 || row.Paid != 40 || row.Unpaid != 60) {
			t.Fatalf("own share wrong: %+v", row)
		}
	}
	if states["A-PARTIAL"] != "partial" || states["A-PARTNER-PAID"] != "unpaid" || states["A-COMMISSION-PAID"] != "paid" || states["A-ZERO"] != "none" {
		t.Fatal("partner and commission payments confused", states)
	}
	manager := decode(get(am))
	if len(manager.Data.Rows) != 4 {
		t.Fatal("manager scope")
	}
	for _, row := range manager.Data.Rows {
		if row.Order == "A-PARTIAL" && (row.Total != 20 || row.Paid != 20) {
			t.Fatal("manager saw someone else's commission", row)
		}
	}
	wide := decode(get(admin))
	if !wide.Data.CanManage || len(wide.Data.Rows) != 5 {
		t.Fatal("admin missing approved rows", wide)
	}
	for _, p := range []person{a, am} {
		rr := httptest.NewRecorder()
		s.recordPartnerPayments(rr, as(p, "/api/v1/tenant/reconcile/payments"))
		if rr.Code != 403 {
			t.Fatal("read grant allowed write", rr.Code)
		}
	}
	if _, err := s.lite.db.Exec(`INSERT INTO role_permissions(role_id,permission_key) VALUES(?,'reconcile.read')`, a.role); err != nil {
		t.Fatal(err)
	}
	other := decode(get(b))
	if len(other.Data.Rows) != 1 || other.Data.Rows[0].Order != "OUTSIDE-SECRET" {
		t.Fatal("role grant scope", other)
	}
	allow(a, "deny")
	if rr := get(a); rr.Code != 403 {
		t.Fatal("user deny did not revoke role grant")
	}
	var settled int64
	if err := s.pool.QueryRow(ctx, `SELECT sum(amount) FROM earnings WHERE tenant_id=$1 AND status='settled'`, tenant).Scan(&settled); err != nil || settled != 10159 {
		t.Fatalf("read changed earnings: %d %v", settled, err)
	}
	tooWide := httptest.NewRecorder()
	s.getReconcile(tooWide, as(admin, "/api/v1/tenant/reconcile?from=2025-01&to=2026-01"))
	if tooWide.Code != 400 {
		t.Fatal("13 calendar months accepted", tooWide.Code)
	}
	// Replay the owner's saved map while the partner is unavailable; approval uses the existing financial flow.
	if err := s.lite.SaveTenantSetting(ctx, tenant, "auto_earnings", "on"); err != nil {
		t.Fatal(err)
	}
	statuses := []orderStatus{{Key: "custom_wait", Label: "Chờ thử", Base: "hold", Color: "blue"}, {Key: "custom_disbursed", Label: "Giải ngân tùy chỉnh", Base: "approved", Color: "violet"}}
	saveStatuses := func(list []orderStatus) *httptest.ResponseRecorder {
		req := as(admin, "/api/v1/tenant/order-statuses")
		req.Method = "PUT"
		raw, _ := json.Marshal(map[string]any{"statuses": list})
		req.Body = io.NopCloser(bytes.NewReader(raw))
		rr := httptest.NewRecorder()
		s.putOrderStatuses(rr, req)
		return rr
	}
	if rr := saveStatuses(statuses); rr.Code != 200 {
		t.Fatal("save unit statuses", rr.Body.String())
	}
	addStored := func(status, biz string, assigned bool) uuid.UUID {
		id := uuid.New()
		var publisher any
		if assigned {
			publisher = a.pub
		}
		raw, _ := json.Marshal(map[string]any{"params": map[string]string{"status": "1", "is_confirmed": "0", "_biz_status": biz}})
		exec(`INSERT INTO conversions(id,tenant_id,campaign_id,project_id,publisher_id,external_order_id,status,sale_amount,advertiser_payout,publisher_commission,network_revenue,metadata) VALUES($1,$2,$3,$4,$5,$6,$7,10000,200,100,100,$8)`, id, tenant, emptyCampaign, emptyProject, publisher, "TINVAY-"+id.String(), status, string(raw))
		return id
	}
	mapped := addStored("hold", "custom_wait", true)
	unassigned := addStored("hold", "custom_wait", false)
	finished := addStored("paid", "custom_wait", true)
	earn(finished, a, 1, 75, "settled")
	mapRequest := as(admin, "/api/v1/projects/"+emptyProject.String()+"/status-map")
	mapRequest.Method = "PUT"
	routeCtx := chi.NewRouteContext()
	routeCtx.URLParams.Add("id", emptyProject.String())
	mapRequest = mapRequest.WithContext(context.WithValue(mapRequest.Context(), chi.RouteCtxKey, routeCtx))
	raw, _ := json.Marshal(projectStatusMap{Map: map[string]string{"1": "custom_disbursed"}})
	mapRequest.Body = io.NopCloser(bytes.NewReader(raw))
	applied := httptest.NewRecorder()
	s.putProjectStatusMap(applied, mapRequest)
	var appliedOut struct {
		Data struct {
			Application statusApplication `json:"application"`
		} `json:"data"`
	}
	if err := json.Unmarshal(applied.Body.Bytes(), &appliedOut); err != nil || applied.Code != 200 || appliedOut.Data.Application.Updated != 3 || appliedOut.Data.Application.Failed != 0 {
		t.Fatal("saved map did not apply synchronously", applied.Body.String(), err)
	}
	for _, id := range []uuid.UUID{mapped, unassigned, finished} {
		var status, biz string
		if err := s.pool.QueryRow(ctx, `SELECT status,metadata::jsonb#>>'{params,_biz_status}' FROM conversions WHERE id=$1`, id).Scan(&status, &biz); err != nil || biz != "custom_disbursed" || (id != finished && status != "approved") || (id == finished && status != "paid") {
			t.Fatal("wrong mapped state", id, status, biz, err)
		}
	}
	var earningsCount int
	var commissionTotal int64
	if err := s.pool.QueryRow(ctx, `SELECT count(*),COALESCE(sum(amount),0) FROM earnings WHERE conversion_id=$1`, mapped).Scan(&earningsCount, &commissionTotal); err != nil || earningsCount != 1 || commissionTotal != 100 {
		t.Fatal("approval bypassed normal earning flow", earningsCount, commissionTotal, err)
	}
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM earnings WHERE conversion_id=$1`, unassigned).Scan(&earningsCount); err != nil || earningsCount != 0 {
		t.Fatal("unmatched order credited a member", earningsCount, err)
	}
	again, err := s.applyStoredProjectStatuses(ctx, tenant, emptyProject, true)
	if err != nil || again.Updated != 0 || again.Unchanged != 3 {
		t.Fatal("map replay not idempotent", again, err)
	}
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM earnings WHERE conversion_id=$1`, mapped).Scan(&earningsCount); err != nil || earningsCount != 1 {
		t.Fatal("duplicate earnings", earningsCount, err)
	}
	// A unit-wide base change must report locked orders (booked or paid), then apply to still-open ones when enabled
	// again. An approved order nothing was booked on follows the change (owner, 2026-11-13: a fixed map must take effect).
	statuses[1].Base = "hold"
	statuses[1].Label = "Tên do quản trị đặt"
	statuses[1].Color = "pink"
	rr := saveStatuses(statuses)
	if rr.Code != 200 || !strings.Contains(rr.Body.String(), `"blocked":2`) || !strings.Contains(rr.Body.String(), `"updated":1`) {
		t.Fatal("locked orders silently rewritten", rr.Body.String())
	}
	fresh := addStored("hold", "custom_disbursed", true)
	statuses[1].Base = "approved"
	rr = saveStatuses(statuses)
	if rr.Code != 200 || !strings.Contains(rr.Body.String(), `"updated":2`) {
		t.Fatal("unit setting not applied to existing lead", rr.Body.String())
	}
	var status string
	if err := s.pool.QueryRow(ctx, `SELECT status FROM conversions WHERE id=$1`, fresh).Scan(&status); err != nil || status != "approved" {
		t.Fatal("unit base change ineffective", status, err)
	}
	realReport := httptest.NewRecorder()
	s.getReconcile(realReport, as(admin, "/api/v1/tenant/reconcile?period=all"))
	if realReport.Code != 200 || !strings.Contains(realReport.Body.String(), `"campaign_code":"TINVAY"`) || !strings.Contains(realReport.Body.String(), `"status_label":"Tên do quản trị đặt"`) || !strings.Contains(realReport.Body.String(), `"status_color":"pink"`) {
		t.Fatal("reconcile ignored configured status/campaign", realReport.Body.String())
	}

}
