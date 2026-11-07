package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Owner, 2026-11-03: a locked member statement goes straight onto a payment order — no mail, no withdrawal request —
// and is marked paid when the order is. Drives the real handlers as an admin.
func TestLockedStatementGoesOnPaymentOrderAndIsPaid(t *testing.T) {
	old := UATMode
	UATMode = true // every release switch on
	defer func() { UATMode = old }()

	f := newSettleFixture(t)
	s, tenant := f.s, f.tenant
	ctx := context.Background()
	var slug string
	if err := s.pool.QueryRow(ctx, `SELECT slug FROM tenants WHERE id = $1`, tenant).Scan(&slug); err != nil {
		t.Fatal(err)
	}
	adminEmail := "order-admin-" + uuid.NewString()[:8] + "@example.test"
	if _, err := s.CreateMember(ctx, MemberInput{Tenant: slug, Name: "Admin Lệnh", Email: adminEmail, Phone: "0912345679", Role: "admin", Code: fmt.Sprintf("RD96%06d", time.Now().UnixNano()%1000000)}); err != nil {
		t.Fatal(err)
	}
	var adminUser, adminTU uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT u.id, tu.id FROM users u JOIN tenant_users tu ON tu.user_id = u.id WHERE u.email = $1`, adminEmail).Scan(&adminUser, &adminTU); err != nil {
		t.Fatal(err)
	}
	s.ensureOrderStatements(ctx)
	var stmt uuid.UUID
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM payment_order_statement_lines WHERE publisher_id = $1`, f.pub)
		_, _ = s.pool.Exec(ctx, `DELETE FROM payment_orders WHERE tenant_id = $1 AND created_by = $2`, tenant, adminUser)
		_, _ = s.pool.Exec(ctx, `DELETE FROM member_statements WHERE publisher_id = $1`, f.pub)
		_, _ = s.pool.Exec(ctx, `DELETE FROM audit_logs WHERE actor_user_id = $1`, adminUser)
		_, _ = s.pool.Exec(ctx, `DELETE FROM platform_audit_logs WHERE actor_user_id = $1`, adminUser)
		_, _ = s.pool.Exec(ctx, `DELETE FROM tenant_users WHERE user_id = $1`, adminUser)
		_, _ = s.pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, adminUser)
	})
	if _, err := s.pool.Exec(ctx, `INSERT INTO member_profiles (publisher_id, bank_name, bank_account_number, bank_account_name) VALUES ($1, 'Vietcombank', '0123456789', 'CHI THU')
ON CONFLICT (publisher_id) DO UPDATE SET bank_name = excluded.bank_name, bank_account_number = excluded.bank_account_number, bank_account_name = excluded.bank_account_name`, f.pub); err != nil {
		t.Fatal(err)
	}
	if err := s.pool.QueryRow(ctx, `INSERT INTO member_statements (tenant_id, publisher_id, period, status, cases, gross, tax_bps, tax, net, locked_at)
VALUES ($1, $2, '2026-10', 'locked', 1, 1000000, 1000, 100000, 900000, now()) RETURNING id`, tenant, f.pub).Scan(&stmt); err != nil {
		t.Fatal(err)
	}

	call := func(h http.HandlerFunc, method string, body any, id string) (int, map[string]any) {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, "/", &buf)
		rc := chi.NewRouteContext()
		if id != "" {
			rc.URLParams.Add("id", id)
		}
		c := context.WithValue(req.Context(), chi.RouteCtxKey, rc)
		c = platformhttp.WithUser(c, adminUser)
		c = platformhttp.WithTenant(c, tenant, adminTU)
		rec := httptest.NewRecorder()
		h(rec, req.WithContext(c))
		var out struct {
			Data any `json:"data"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		m, _ := out.Data.(map[string]any)
		if m == nil {
			m = map[string]any{"_list": out.Data}
		}
		return rec.Code, m
	}
	candidateIDs := func() []string {
		code, m := call(s.payoutCandidates, "GET", nil, "")
		if code != 200 {
			t.Fatalf("candidates: %d", code)
		}
		var ids []string
		for _, it := range m["_list"].([]any) {
			c := it.(map[string]any)
			if c["kind"] == "statement" {
				ids = append(ids, c["id"].(string))
			}
		}
		return ids
	}

	// 1) Locked, not mailed, no withdrawal request: it is on offer.
	if ids := candidateIDs(); len(ids) == 0 || !hasID(ids, stmt.String()) {
		t.Fatalf("a locked statement is not offered for a payment order: %v", ids)
	}
	// 2) Put it on an order; the same statement cannot go on a second one.
	code, m := call(s.createPaymentOrder, "POST", map[string]any{"statement_ids": []string{stmt.String()}, "period": "2026-10", "note": "thử"}, "")
	if code != 201 {
		t.Fatalf("create order: %d %v", code, m)
	}
	order := m["id"].(string)
	if code, _ := call(s.createPaymentOrder, "POST", map[string]any{"statement_ids": []string{stmt.String()}, "period": "2026-10"}, ""); code != 400 {
		t.Fatalf("the same statement went on two orders: %d", code)
	}
	if code, _ := call(s.createPaymentOrder, "POST", map[string]any{"statement_ids": []string{stmt.String()}}, ""); code != 400 {
		t.Fatalf("statements without a period were accepted: %d", code)
	}
	if code, _ := call(s.createPaymentOrder, "POST", map[string]any{"statement_ids": []string{stmt.String()}, "period": "2026-09"}, ""); code != 400 {
		t.Fatalf("a statement of another month went on a September order: %d", code)
	}
	if hasID(candidateIDs(), stmt.String()) {
		t.Fatal("a statement on an order is still offered")
	}
	// 3) It stays locked while on the order.
	if code, m := call(s.unlockMemberStatements, "POST", map[string]any{"ids": []string{stmt.String()}, "reason": "thử"}, ""); code != 200 || m["done"].(float64) != 0 {
		t.Fatalf("unlock of a statement on an order: %d %v", code, m)
	}
	// 4) The order shows its line, then submit → approve → pay.
	if _, l := call(s.paymentOrderLines, "GET", nil, order); len(l["_list"].([]any)) != 1 || l["_list"].([]any)[0].(map[string]any)["kind"] != "statement" || l["_list"].([]any)[0].(map[string]any)["net"].(float64) != 900000 {
		t.Fatalf("order lines: %v", l)
	}
	for _, step := range []struct {
		name string
		h    http.HandlerFunc
	}{{"submit", s.submitPaymentOrder}, {"approve", s.approvePaymentOrder}} {
		if code, m := call(step.h, "POST", map[string]any{"note": ""}, order); code != 200 {
			t.Fatalf("%s: %d %v", step.name, code, m)
		}
	}
	pay := map[string]any{"paid_on": time.Now().In(vnZone).Format("2006-01-02"), "bank_ref": "REF-THU-1", "note": ""}
	code, m = call(s.payPaymentOrder, "POST", pay, order)
	if code != 200 || m["paid"].(float64) != 1 || m["skipped"].(float64) != 0 {
		t.Fatalf("pay: %d %v", code, m)
	}
	// 5) The statement is paid; paying again is refused; it cannot be unlocked any more.
	var paidAt *time.Time
	var paidRef string
	if err := s.pool.QueryRow(ctx, `SELECT paid_at, paid_ref FROM member_statements WHERE id = $1`, stmt).Scan(&paidAt, &paidRef); err != nil || paidAt == nil || paidRef != "REF-THU-1" {
		t.Fatalf("statement not marked paid: %v %v %q", err, paidAt, paidRef)
	}
	if code, _ := call(s.payPaymentOrder, "POST", pay, order); code != 409 {
		t.Fatalf("an order paid twice: %d", code)
	}
	if code, m := call(s.unlockMemberStatements, "POST", map[string]any{"ids": []string{stmt.String()}, "reason": "thử"}, ""); code != 200 || m["done"].(float64) != 0 {
		t.Fatalf("unlock of a paid statement: %d %v", code, m)
	}
	if hasID(candidateIDs(), stmt.String()) {
		t.Fatal("a paid statement is offered again")
	}
}

func hasID(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// The Giám đốc (an approver) must see the button that makes an order even when only an accountant is named as the
// maker (owner, 2026-11-03: Lệnh chi page showed no button at all).
func TestApproverMayAlsoMakeOrders(t *testing.T) {
	old := UATMode
	UATMode = true
	defer func() { UATMode = old }()
	f := newSettleFixture(t)
	s, tenant := f.s, f.tenant
	ctx := context.Background()
	var slug string
	_ = s.pool.QueryRow(ctx, `SELECT slug FROM tenants WHERE id = $1`, tenant).Scan(&slug)
	email := "approver-" + uuid.NewString()[:8] + "@example.test"
	if _, err := s.CreateMember(ctx, MemberInput{Tenant: slug, Name: "Giám đốc Thử", Email: email, Phone: "0912345680", Role: "admin", Code: fmt.Sprintf("RD95%06d", time.Now().UnixNano()%1000000)}); err != nil {
		t.Fatal(err)
	}
	var user, tu uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT u.id, tu.id FROM users u JOIN tenant_users tu ON tu.user_id = u.id WHERE u.email = $1`, email).Scan(&user, &tu); err != nil {
		t.Fatal(err)
	}
	prev, _ := s.lite.TenantSetting(ctx, tenant, financeRolesKey)
	t.Cleanup(func() {
		_ = s.lite.SaveTenantSetting(ctx, tenant, financeRolesKey, prev)
		_, _ = s.pool.Exec(ctx, `DELETE FROM audit_logs WHERE actor_user_id = $1`, user)
		_, _ = s.pool.Exec(ctx, `DELETE FROM tenant_users WHERE user_id = $1`, user)
		_, _ = s.pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, user)
	})
	roles, _ := json.Marshal(map[string]any{"makers": []string{uuid.NewString()}, "approvers": []string{tu.String()}}) // someone else makes; this person approves
	if err := s.lite.SaveTenantSetting(ctx, tenant, financeRolesKey, string(roles)); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/", nil)
	c := platformhttp.WithTenant(platformhttp.WithUser(req.Context(), user), tenant, tu)
	rec := httptest.NewRecorder()
	s.listPaymentOrders(rec, req.WithContext(c))
	var out struct {
		Data struct {
			CanMake    bool `json:"can_make"`
			CanApprove bool `json:"can_approve"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != 200 {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	if !out.Data.CanApprove || !out.Data.CanMake {
		t.Fatalf("an approver must also be able to make an order: %+v", out.Data)
	}
}
