package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func TestStatementVATIntegerAmounts(t *testing.T) {
	for _, tc := range []struct {
		amount                 int64
		mode                   string
		rate, base, vat, total int64
	}{{100000, "none", 0, 100000, 0, 100000}, {100000, "exclusive", 800, 100000, 8000, 108000}, {108000, "inclusive", 800, 99360, 8640, 108000}, {13000000, "inclusive", 1000, 11700000, 1300000, 13000000}, {13000000, "exclusive", 1000, 13000000, 1300000, 14300000}, {3, "exclusive", 5000, 3, 2, 5}, {9_000_000_000_000_000, "exclusive", 10000, 9_000_000_000_000_000, 9_000_000_000_000_000, 18_000_000_000_000_000}} {
		got := statementVAT(tc.amount, tc.mode, tc.rate)
		if got.Base != tc.base || got.VAT != tc.vat || got.Total != tc.total {
			t.Fatal(tc, got)
		}
	}
}
func TestFinanceAccountingPaginationVATTaxAndPublisherAssignment(t *testing.T) {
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
	exec(`INSERT INTO tenants(id,slug,name,status) VALUES($1,$2,'Accounting isolated test','active')`, tenant, "acct-"+tenant.String())
	exec(`INSERT INTO plans(id,code,name) VALUES($1,$2,'Accounting isolated test')`, plan, "acct-"+plan.String())
	exec(`INSERT INTO plan_modules(plan_id,module_key) SELECT $1,key FROM modules`, plan)
	exec(`INSERT INTO licenses(tenant_id,plan_id,status,starts_at) VALUES($1,$2,'ACTIVE',now()-interval '1 hour')`, tenant, plan)
	if err := s.lite.ensureFixedRoles(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO advertisers(id,tenant_id,name,status,integration_status) VALUES($1,$2,'Accounting partner','active','unconfigured')`, adv, tenant)
	exec(`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,'Accounting project','active')`, project, tenant, adv)
	exec(`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission) VALUES($1,$2,$3,'Accounting campaign',$4,'paused','https://example.test',$5,'open','{"advertiser":{"model":"fixed","amount":1000},"publisher":{"model":"fixed","amount":500}}')`, camp, tenant, project, "ACCOUNT-"+camp.String(), hashToken(camp.String()))
	type person struct{ user, member, pub uuid.UUID }
	people := []person{}
	add := func(role, name string) person {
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
	t.Cleanup(func() {
		for _, table := range []string{"finance_case_moves", "finance_case_period", "finance_statement_adjustments", "conversion_status_history", "finance_statement_items", "finance_statements", "partner_payments", "finance_receipts", "payment_order_lines", "payment_orders", "wallet_credits", "withdrawals", "outbox", "ledger_entries", "earnings", "conversions", "campaigns", "projects", "advertisers", "publishers", "audit_logs", "tenant_users", "licenses"} {
			if table == "finance_statement_items" || table == "payment_order_lines" {
				continue
			}
			_, _ = s.pool.Exec(ctx, "DELETE FROM "+table+" WHERE tenant_id=$1", tenant)
		}
		_, _ = s.pool.Exec(ctx, `DELETE FROM tenants WHERE id=$1`, tenant)
		for _, p := range people {
			_, _ = s.pool.Exec(ctx, `DELETE FROM users WHERE id=$1`, p.user)
		}
		_, _ = s.pool.Exec(ctx, `DELETE FROM plans WHERE id=$1`, plan)
	})
	admin, viewer := add("admin", "AccountingAdmin"), add("publisher", "AccountingViewer")
	now := time.Now().In(vnZone)
	at := time.Date(now.Year(), now.Month(), 1, 12, 0, 0, 0, vnZone)
	month := at.Format("2006-01")
	exec(`INSERT INTO conversions(tenant_id,campaign_id,project_id,external_order_id,status,sale_amount,advertiser_payout,publisher_commission,network_revenue,approved_at,created_at) SELECT $1,$2,$3,'CASE-'||n,'approved',10000,1000,500,500,$4,$4 FROM generate_series(1,121)n`, tenant, camp, project, at)
	request := func(p person, method, path string, body any, id uuid.UUID) *http.Request {
		raw, _ := json.Marshal(body)
		r := httptest.NewRequest(method, path, bytes.NewReader(raw)).WithContext(platformhttp.WithTenant(platformhttp.WithUser(ctx, p.user), tenant, p.member))
		if id != uuid.Nil {
			route := chi.NewRouteContext()
			route.URLParams.Add("id", id.String())
			r = r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, route))
		}
		return r
	}
	call := func(handler http.HandlerFunc, r *http.Request, want int) *httptest.ResponseRecorder {
		t.Helper()
		rr := httptest.NewRecorder()
		handler(rr, r)
		if rr.Code != want {
			t.Fatalf("%s %s: %d want %d: %s", r.Method, r.URL, rr.Code, want, rr.Body.String())
		}
		return rr
	}
	created := call(s.createStatement, request(admin, "POST", "/", map[string]any{"advertiser_id": adv, "period": month}, uuid.Nil), 201)
	var made struct {
		Data struct {
			ID    uuid.UUID `json:"id"`
			Cases int       `json:"cases"`
		} `json:"data"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &made); err != nil || made.Data.Cases != 121 {
		t.Fatal("incomplete initial statement", created.Body.String(), err)
	}
	statement := made.Data.ID
	exec(`INSERT INTO conversions(tenant_id,campaign_id,project_id,external_order_id,status,sale_amount,advertiser_payout,publisher_commission,network_revenue,approved_at,created_at) VALUES($1,$2,$3,'NEW-CASE','approved',10000,1000,500,500,$4,$4)`, tenant, camp, project, at)
	changed := call(s.listStatements, request(admin, "GET", "/", nil, uuid.Nil), 200)
	if !strings.Contains(changed.Body.String(), `"needs_refresh":true`) {
		t.Fatal("source changes hidden", changed.Body.String())
	}
	call(s.refreshStatement, request(admin, "POST", "/", nil, statement), 200)
	seen := map[uuid.UUID]bool{}
	for page := 1; page <= 3; page++ {
		rr := call(s.statementItems, request(admin, "GET", fmt.Sprintf("/?page=%d&page_size=50", page), nil, statement), 200)
		var out struct {
			Data struct {
				Items []statementCase `json:"items"`
				Total int             `json:"total"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil || out.Data.Total != 122 {
			t.Fatal("wrong total", rr.Body.String(), err)
		}
		for _, i := range out.Data.Items {
			if seen[i.ID] {
				t.Fatal("duplicate page row")
			}
			seen[i.ID] = true
		}
	}
	if len(seen) != 122 {
		t.Fatal("cases lost across pages", len(seen))
	}
	call(s.updateStatement, request(admin, "PUT", "/", map[string]any{"vat_mode": "exclusive", "vat_rate_bps": 800, "partner_amount": 122000, "invoice_amount": 131760}, statement), 200)
	list := call(s.listStatements, request(admin, "GET", "/", nil, uuid.Nil), 200)
	if !strings.Contains(list.Body.String(), `"vat_amount":9760`) || !strings.Contains(list.Body.String(), `"invoice_total":131760`) {
		t.Fatal("wrong VAT snapshot", list.Body.String())
	}
	// Explicit null clears both money fields; omission must retain them. A stale editor cannot overwrite.
	var version time.Time
	if err := s.pool.QueryRow(ctx, `SELECT updated_at FROM finance_statements WHERE id=$1`, statement).Scan(&version); err != nil {
		t.Fatal(err)
	}
	call(s.updateStatement, request(admin, "PUT", "/", map[string]any{"partner_amount": nil, "invoice_amount": nil, "expected_updated_at": version}, statement), 200)
	var cleared bool
	if err := s.pool.QueryRow(ctx, `SELECT partner_amount IS NULL AND invoice_amount IS NULL FROM finance_statements WHERE id=$1`, statement).Scan(&cleared); err != nil || !cleared {
		t.Fatal("null did not clear money", err)
	}
	call(s.updateStatement, request(admin, "PUT", "/", map[string]any{"partner_amount": 99, "expected_updated_at": version}, statement), 409)
	call(s.updateStatement, request(admin, "PUT", "/", map[string]any{"partner_amount": "broken"}, statement), 400)
	call(s.updateStatement, request(admin, "PUT", "/", map[string]any{"partner_amount": 122000, "invoice_amount": 131760}, statement), 200)
	call(s.updateStatement, request(admin, "PUT", "/", map[string]any{"invoice_no": "AUDIT-01"}, statement), 200)
	var unchanged bool
	if err := s.pool.QueryRow(ctx, `SELECT partner_amount=122000 AND invoice_amount=131760 FROM finance_statements WHERE id=$1`, statement).Scan(&unchanged); err != nil || !unchanged {
		t.Fatal("omission cleared money", err)
	}
	call(s.updateStatement, request(admin, "PUT", "/", map[string]any{"vat_rate_bps": -1}, statement), 400)
	book := call(s.exportStatement, request(admin, "GET", "/?page=1&page_size=25", nil, statement), 200)
	cases, err := readXLSX(book.Body.Bytes(), "Tat ca case da loc")
	if err != nil || len(cases) != 123 {
		t.Fatal("export only exported current page", len(cases), err)
	}
	call(s.createReceipt, request(admin, "POST", "/", map[string]any{"advertiser_id": adv, "amount": 11000, "vat_amount": 1000, "received_on": now.Format("2006-01-02"), "auto": true}, uuid.Nil), 201)
	var allocated int64
	if err := s.pool.QueryRow(ctx, `SELECT COALESCE(sum(amount),0) FROM partner_payments WHERE tenant_id=$1`, tenant).Scan(&allocated); err != nil || allocated != 10000 {
		t.Fatal("VAT allocated to cases", allocated, err)
	}
	call(s.createReceipt, request(admin, "POST", "/", map[string]any{"advertiser_id": adv, "amount": 10, "vat_amount": 11, "received_on": now.Format("2006-01-02")}, uuid.Nil), 400)
	receipts := call(s.listReceipts, request(admin, "GET", "/", nil, uuid.Nil), 200)
	if !strings.Contains(receipts.Body.String(), `"unallocated":0`) {
		t.Fatal("receipt net budget", receipts.Body.String())
	}
	var receiptID uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT id FROM finance_receipts WHERE tenant_id=$1`, tenant).Scan(&receiptID); err != nil {
		t.Fatal(err)
	}
	trace := call(s.receiptAllocations, request(admin, "GET", "/", nil, receiptID), 200)
	var traceData struct {
		Data []struct {
			Amount int64 `json:"amount"`
		} `json:"data"`
	}
	if err := json.Unmarshal(trace.Body.Bytes(), &traceData); err != nil {
		t.Fatal(err)
	}
	var traced int64
	for _, row := range traceData.Data {
		traced += row.Amount
	}
	if len(traceData.Data) != 10 || traced != 10000 {
		t.Fatal("wrong receipt trace", trace.Body.String())
	}
	call(s.receiptAllocations, request(viewer, "GET", "/", nil, receiptID), 403)
	foreign := call(s.receiptAllocations, request(admin, "GET", "/", nil, uuid.New()), 200)
	if !strings.Contains(foreign.Body.String(), `"data":[]`) {
		t.Fatal("unknown receipt leaked allocations", foreign.Body.String())
	}
	// A legacy paid case is already collected even with no partner_payments row.
	legacyID := uuid.New()
	exec(`INSERT INTO conversions(id,tenant_id,campaign_id,project_id,external_order_id,status,sale_amount,advertiser_payout,publisher_commission,network_revenue,approved_at,created_at) VALUES($1,$2,$3,$4,'LEGACY-PAID','paid',10000,1000,500,500,$5,$5)`, legacyID, tenant, camp, project, at)
	exec(`INSERT INTO finance_statement_items(statement_id,conversion_id,owed) VALUES($1,$2,1000)`, statement, legacyID)
	legacyItems := call(s.statementItems, request(admin, "GET", "/?page=1&q=LEGACY-PAID", nil, statement), 200)
	if !strings.Contains(legacyItems.Body.String(), `"paid":1000`) {
		t.Fatal("legacy paid case appears unpaid", legacyItems.Body.String())
	}
	legacyStatement := call(s.listStatements, request(admin, "GET", "/", nil, uuid.Nil), 200)
	if !strings.Contains(legacyStatement.Body.String(), `"paid":11000`) {
		t.Fatal("statement lost legacy collected amount", legacyStatement.Body.String())
	}
	// Money that really came may go to a disbursed ("paid") case: its status is the loan at the partner, not money
	// received (owner, 2026-11-01). Removed again so the rest of the test keeps its counts.
	call(s.createReceipt, request(admin, "POST", "/", map[string]any{"advertiser_id": adv, "amount": 1, "received_on": now.Format("2006-01-02"), "bank_ref": "LEGACY-1", "allocations": []map[string]any{{"conversion_id": legacyID, "amount": 1}}}, uuid.Nil), 201)
	exec(`DELETE FROM partner_payments WHERE conversion_id=$1`, legacyID)
	exec(`DELETE FROM finance_receipts WHERE tenant_id=$1 AND bank_ref='LEGACY-1'`, tenant)
	call(s.recordPartnerPayments, request(admin, "POST", "/", map[string]any{"paid_on": now.Format("2006-01-02"), "items": []map[string]any{{"conversion_id": legacyID, "amount": 1}}}, uuid.Nil), 400)
	var receiptCount int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM finance_receipts WHERE tenant_id=$1`, tenant).Scan(&receiptCount); err != nil || receiptCount != 1 {
		t.Fatal("failed allocation left a receipt", receiptCount, err)
	}
	exec(`DELETE FROM conversions WHERE id=$1`, legacyID)
	// Named makers can reach payment orders without gaining access to partner balances.
	if _, err := s.lite.db.Exec(`INSERT OR REPLACE INTO user_permission_overrides(tenant_user_id,permission_key,effect) VALUES(?,'reconcile.read','allow')`, viewer.member.String()); err != nil {
		t.Fatal(err)
	}
	roles, _ := json.Marshal(financeRoles{Makers: []string{viewer.member.String()}})
	if err := s.lite.SaveTenantSetting(ctx, tenant, financeRolesKey, string(roles)); err != nil {
		t.Fatal(err)
	}
	rights := call(s.getReconcile, request(viewer, "GET", "/?period=all", nil, uuid.Nil), 200)
	if !strings.Contains(rights.Body.String(), `"can_make_orders":true`) || !strings.Contains(rights.Body.String(), `"can_manage":false`) {
		t.Fatal("maker report rights", rights.Body.String())
	}
	call(s.listPaymentOrders, request(viewer, "GET", "/", nil, uuid.Nil), 200)
	call(s.listReceipts, request(viewer, "GET", "/", nil, uuid.Nil), 403)
	if err := s.lite.SaveTenantSetting(ctx, tenant, financeRolesKey, "{}"); err != nil {
		t.Fatal(err)
	}
	call(s.listPaymentOrders, request(viewer, "GET", "/", nil, uuid.Nil), 403)
	if err := s.lite.SaveTenantSetting(ctx, tenant, "auto_earnings", "on"); err != nil {
		t.Fatal(err)
	}
	ids := []uuid.UUID{}
	for id := range seen {
		ids = append(ids, id)
		if len(ids) == 2 {
			break
		}
	}
	call(s.assignReconcilePublisher, request(viewer, "POST", "/", map[string]any{"publisher_id": viewer.pub, "conversion_ids": ids[:1]}, uuid.Nil), 403)
	call(s.assignReconcilePublisher, request(admin, "POST", "/", map[string]any{"publisher_id": viewer.pub, "conversion_ids": ids[:1]}, uuid.Nil), 200)
	var assigned uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT publisher_id FROM conversions WHERE id=$1`, ids[0]).Scan(&assigned); err != nil || assigned != viewer.pub {
		t.Fatal("HUB conversion not assigned", assigned, err)
	}
	var earnings int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM earnings WHERE conversion_id=$1`, ids[0]).Scan(&earnings); err != nil || earnings != 1 {
		t.Fatal("assignment did not use earning rules", earnings, err)
	}
	call(s.assignReconcilePublisher, request(admin, "POST", "/", map[string]any{"publisher_id": viewer.pub, "conversion_ids": ids[:1]}, uuid.Nil), 200)
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM earnings WHERE conversion_id=$1`, ids[0]).Scan(&earnings); err != nil || earnings != 1 {
		t.Fatal("duplicate assignment credited twice", earnings, err)
	}
	// Any case may move to anyone (owner, 2026-11-01), except one whose commission was paid out; nothing is kept from
	// a refused batch.
	exec(`UPDATE earnings SET status='settled' WHERE conversion_id=$1`, ids[0])
	call(s.assignReconcilePublisher, request(admin, "POST", "/", map[string]any{"publisher_id": admin.pub, "conversion_ids": []uuid.UUID{ids[1], ids[0]}}, uuid.Nil), 400)
	exec(`UPDATE earnings SET status='payable' WHERE conversion_id=$1`, ids[0])
	var null bool
	if err := s.pool.QueryRow(ctx, `SELECT publisher_id IS NULL FROM conversions WHERE id=$1`, ids[1]).Scan(&null); err != nil || !null {
		t.Fatal("failed bulk assignment partially committed", null, err)
	}
	call(s.assignReconcilePublisher, request(admin, "POST", "/", map[string]any{"publisher_id": admin.pub, "conversion_ids": ids[:1], "reason": "Gán nhầm người"}, uuid.Nil), 200)
	var owner uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT publisher_id FROM earnings WHERE conversion_id=$1 AND kind='own'`, ids[0]).Scan(&owner); err != nil || owner != admin.pub {
		t.Fatal("commission did not follow the new Publisher", owner, err)
	}
	call(s.assignReconcilePublisher, request(admin, "POST", "/", map[string]any{"publisher_id": viewer.pub, "conversion_ids": ids[:1]}, uuid.Nil), 200)
	if h := call(s.caseAssignments, request(admin, "GET", "/", nil, ids[0]), 200).Body.String(); !strings.Contains(h, "Gán nhầm người") || strings.Count(h, `"at"`) != 3 {
		t.Fatal("assignment history", h)
	}
	exec(`INSERT INTO wallet_credits(tenant_id,publisher_id,period,gross,tax,amount,idempotency_key) VALUES($1,$2,$3,10000,1000,10000,$4)`, tenant, viewer.pub, month, uuid.NewString())
	exec(`INSERT INTO withdrawals(tenant_id,publisher_id,amount,tax,status,bank_name,bank_account_number,bank_account_name,decided_at) VALUES($1,$2,3000,300,'paid','Bank','123','Test',$3)`, tenant, viewer.pub, at)
	tax := call(s.financeTaxReport, request(admin, "GET", "/?from="+month+"&to="+month, nil, uuid.Nil), 200)
	for _, value := range []string{`"planned_tax":1000`, `"withheld_tax":300`, `"paid_net":2700`, `"receipt_vat":1000`} {
		if !strings.Contains(tax.Body.String(), value) {
			t.Fatal("taxes recomputed or missing", value, tax.Body.String())
		}
	}

	// A bank order's chosen payment date takes precedence over the processing timestamp for withholding periods.
	otherWithdrawal, orderID := uuid.New(), uuid.New()
	exec(`INSERT INTO withdrawals(id,tenant_id,publisher_id,amount,tax,status,bank_name,bank_account_number,bank_account_name,decided_at) VALUES($1,$2,$3,700,70,'paid','Bank','123','Test',$4)`, otherWithdrawal, tenant, viewer.pub, at)
	exec(`INSERT INTO payment_orders(id,tenant_id,code,status,paid_on,paid_at) VALUES($1,$2,'DATE-TEST','paid',$3,$4)`, orderID, tenant, at.AddDate(0, -1, 0), at)
	exec(`INSERT INTO payment_order_lines(order_id,withdrawal_id,publisher_id,amount,tax,open) VALUES($1,$2,$3,700,70,false)`, orderID, otherWithdrawal, viewer.pub)
	bankDateTax := call(s.financeTaxReport, request(admin, "GET", "/?from="+month+"&to="+month, nil, uuid.Nil), 200)
	if !strings.Contains(bankDateTax.Body.String(), `"withheld_tax":300`) {
		t.Fatal("tax attributed to processing month instead of bank payment date", bankDateTax.Body.String())
	}
	call(s.financeTaxReport, request(viewer, "GET", "/?from="+month+"&to="+month, nil, uuid.Nil), 403)
	call(s.statementItems, request(viewer, "GET", "/?page=1", nil, statement), 403)
	call(s.updateStatement, request(admin, "PUT", "/", map[string]any{"status": "sent", "invoice_amount": 1}, statement), 200)
	call(s.updateStatement, request(admin, "PUT", "/", map[string]any{"status": "confirmed"}, statement), 400)
	call(s.updateStatement, request(admin, "PUT", "/", map[string]any{"status": "draft", "invoice_amount": 131760}, statement), 200)
	for _, status := range []string{"sent", "confirmed", "locked"} {
		call(s.updateStatement, request(admin, "PUT", "/", map[string]any{"status": status}, statement), 200)
	}
	call(s.updateStatement, request(admin, "PUT", "/", map[string]any{"vat_rate_bps": 1000}, statement), 400)
	call(s.refreshStatement, request(admin, "POST", "/", nil, statement), 400)

	// Tiền về from the statement itself (owner, 2026-10-31: "chỉ cần nhập mã tt"): only the bank reference is typed;
	// the receipt is the statement's whole "Thực nhận sau VAT" (money recorded elsewhere, not on this statement, does not
	// count: owner 2026-11-01), no VAT added on top; what the cases cannot take stays unallocated on the receipt.
	call(s.receiveStatement, request(admin, "POST", "/", map[string]any{"bank_ref": ""}, statement), 400)
	call(s.receiveStatement, request(viewer, "POST", "/", map[string]any{"bank_ref": "FT-1"}, statement), 403)
	got := call(s.receiveStatement, request(admin, "POST", "/", map[string]any{"bank_ref": "FT-1"}, statement), 201)
	if !strings.Contains(got.Body.String(), `"amount":122000`) || !strings.Contains(got.Body.String(), `"vat_amount":0`) || !strings.Contains(got.Body.String(), `"unallocated":10000`) {
		t.Fatal("statement receipt", got.Body.String())
	}
	var open int64
	if err := s.pool.QueryRow(ctx, `SELECT COALESCE(sum(i.owed - COALESCE((SELECT sum(amount) FROM partner_payments WHERE conversion_id=i.conversion_id),0)),0) FROM finance_statement_items i WHERE i.statement_id=$1`, statement).Scan(&open); err != nil || open != 0 {
		t.Fatal("statement cases still open", open, err)
	}
	call(s.receiveStatement, request(admin, "POST", "/", map[string]any{"bank_ref": "ft-1"}, statement), 400) // same reference
	call(s.receiveStatement, request(admin, "POST", "/", map[string]any{"bank_ref": "FT-2"}, statement), 400) // nothing left

	// A locked statement opens again only with a reason, back to "confirmed".
	call(s.unlockStatement, request(admin, "POST", "/", map[string]any{"reason": " "}, statement), 400)
	call(s.unlockStatement, request(viewer, "POST", "/", map[string]any{"reason": "sai số"}, statement), 403)
	call(s.unlockStatement, request(admin, "POST", "/", map[string]any{"reason": "Đối tác gửi lại số"}, statement), 200)
	call(s.unlockStatement, request(admin, "POST", "/", map[string]any{"reason": "lần hai"}, statement), 400)
	call(s.updateStatement, request(admin, "PUT", "/", map[string]any{"invoice_no": "AUDIT-02"}, statement), 200)

	// Lịch sử xử lý of a Đối soát case; a case that is not in Đối soát (pending) is not found.
	var caseID, pendingID uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT conversion_id FROM finance_statement_items WHERE statement_id=$1 LIMIT 1`, statement).Scan(&caseID); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO conversion_status_history(tenant_id,conversion_id,status,biz_status,partner_status,sale_amount,at) VALUES($1,$2,'approved','','1',10000,now())`, tenant, caseID)
	hist := call(s.reconcileCaseHistory, request(admin, "GET", "/", nil, caseID), 200)
	if !strings.Contains(hist.Body.String(), `"status":"approved"`) {
		t.Fatal("case history", hist.Body.String())
	}
	if err := s.pool.QueryRow(ctx, `INSERT INTO conversions(tenant_id,campaign_id,project_id,external_order_id,status,sale_amount,advertiser_payout,publisher_commission,network_revenue) VALUES($1,$2,$3,'PENDING-CASE','pending',1,1,0,0) RETURNING id`, tenant, camp, project).Scan(&pendingID); err != nil {
		t.Fatal(err)
	}
	call(s.reconcileCaseHistory, request(admin, "GET", "/", nil, pendingID), 200) // the whole unit reaches every order
	call(s.reconcileCaseHistory, request(admin, "GET", "/", nil, uuid.New()), 404)

	// Case thủ công: admin only, a reason, straight to approved through the normal order path (earnings included).
	manual := map[string]any{"campaign_code": "ACCOUNT-" + camp.String(), "order": "LOST-1", "publisher_id": viewer.pub, "sale_amount": 20000, "approved_on": now.Format("2006-01-02"), "note": "Đơn lost, đối tác xác nhận qua mail", "lead": map[string]string{"customer_name": "Nguyen Van A"}}
	call(s.createManualCase, request(viewer, "POST", "/", manual, uuid.Nil), 403)
	call(s.createManualCase, request(admin, "POST", "/", map[string]any{"campaign_code": "ACCOUNT-" + camp.String(), "order": "LOST-1", "publisher_id": viewer.pub, "sale_amount": 1}, uuid.Nil), 400) // no reason
	call(s.createManualCase, request(admin, "POST", "/", manual, uuid.Nil), 400)                                                                                                                       // campaign paused
	exec(`UPDATE campaigns SET status='active' WHERE id=$1`, camp)
	call(s.createManualCase, request(admin, "POST", "/", manual, uuid.Nil), 201)
	call(s.createManualCase, request(admin, "POST", "/", manual, uuid.Nil), 400) // same order again
	var mStatus string
	var mEarn int
	if err := s.pool.QueryRow(ctx, `SELECT c.status, (SELECT count(*) FROM earnings e WHERE e.conversion_id=c.id) FROM conversions c WHERE c.tenant_id=$1 AND c.external_order_id='LOST-1'`, tenant).Scan(&mStatus, &mEarn); err != nil || mStatus != "approved" || mEarn == 0 {
		t.Fatal("manual case not approved with earnings", mStatus, mEarn, err)
	}
	convs := call(s.reconcileConversions, request(admin, "GET", "/?q=lost-1", nil, uuid.Nil), 200)
	if !strings.Contains(convs.Body.String(), `"manual":true`) || !strings.Contains(convs.Body.String(), `"total":1`) || !strings.Contains(convs.Body.String(), "Nguyen Van A") {
		t.Fatal("conversion list", convs.Body.String())
	}

	// Lịch chi: 3 % the Monday after approval, the rest only once the month's statement is locked.
	project2, camp2 := uuid.New(), uuid.New()
	exec(`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,'Plan project','active')`, project2, tenant, adv)
	exec(`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission) VALUES($1,$2,$3,'Plan campaign',$4,'active','https://example.test',$5,'open','{"advertiser":{"model":"fixed","fixed_minor":1000},"publisher":{"model":"fixed","fixed_minor":500}}')`, camp2, tenant, project2, "PLAN-"+camp2.String(), hashToken(camp2.String()))
	route := chi.NewRouteContext()
	route.URLParams.Add("project", project2.String())
	planReq := request(admin, "PUT", "/", map[string]any{"first_bps": 300, "rest": "statement"}, uuid.Nil)
	planReq = planReq.WithContext(context.WithValue(planReq.Context(), chi.RouteCtxKey, route))
	call(s.putPayoutPlan, planReq, 200)
	s.notifyWG.Wait()
	manual2 := map[string]any{"campaign_code": "PLAN-" + camp2.String(), "order": "LOST-2", "publisher_id": viewer.pub, "sale_amount": 10000, "note": "Đơn lost 2"}
	call(s.createManualCase, request(admin, "POST", "/", manual2, uuid.Nil), 201)
	var lost2 uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT id FROM conversions WHERE tenant_id=$1 AND external_order_id='LOST-2'`, tenant).Scan(&lost2); err != nil {
		t.Fatal(err)
	}
	parts := func() map[int]string {
		out := map[int]string{}
		rows, err := s.pool.Query(ctx, `SELECT part, amount::text || '@' || to_char(due_on, 'YYYY') FROM earnings WHERE conversion_id=$1 AND publisher_id=$2`, lost2, viewer.pub)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var p int
			var v string
			_ = rows.Scan(&p, &v)
			out[p] = v
		}
		return out
	}
	if p := parts(); p[1] != "300@"+now.Format("2006") && p[1] != "300@"+now.AddDate(0, 0, 7).Format("2006") || p[2] != "200@2999" {
		t.Fatal("weekly 3 % then a waiting rest", p)
	}
	st2 := uuid.New()
	exec(`INSERT INTO finance_statements(id,tenant_id,advertiser_id,period,status,our_amount) VALUES($1,$2,$3,'2000-01','locked',0)`, st2, tenant, adv)
	exec(`INSERT INTO finance_statement_items(statement_id,conversion_id,owed) VALUES($1,$2,0)`, st2, lost2)
	s.releaseStatementRest(ctx, tenant, st2)
	if p := parts(); p[2] != "200@"+now.Format("2006") {
		t.Fatal("rest not released at lock", p)
	}
	s.holdStatementRest(ctx, tenant, st2)
	if p := parts(); p[2] != "200@2999" {
		t.Fatal("rest not held again at unlock", p)
	}
	s.notifyWG.Wait()

	// Ngoại lệ: a case of last month reconciled elsewhere and back; a money adjustment on a draft statement.
	prev := at.AddDate(0, -1, 0)
	var c1 uuid.UUID
	if err := s.pool.QueryRow(ctx, `INSERT INTO conversions(tenant_id,campaign_id,project_id,external_order_id,status,sale_amount,advertiser_payout,publisher_commission,network_revenue,approved_at,created_at) VALUES($1,$2,$3,'MOVE-1','approved',10000,7000,0,0,$4,$4) RETURNING id`, tenant, camp, project, prev).Scan(&c1); err != nil {
		t.Fatal(err)
	}
	mk := call(s.createStatement, request(admin, "POST", "/", map[string]any{"advertiser_id": adv, "period": prev.Format("2006-01")}, uuid.Nil), 201)
	var prevSt struct {
		Data struct {
			ID uuid.UUID `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(mk.Body.Bytes(), &prevSt)
	claim := func() (n int, amount int64) {
		_ = s.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM finance_statement_items WHERE statement_id=$1), our_amount FROM finance_statements WHERE id=$1`, prevSt.Data.ID).Scan(&n, &amount)
		return
	}
	n0, a0 := claim()
	call(s.moveStatementCase, request(admin, "POST", "/", map[string]any{"order": "MOVE-1", "period": "2099-01"}, prevSt.Data.ID), 400) // no reason
	call(s.moveStatementCase, request(admin, "POST", "/", map[string]any{"order": "MOVE-1", "period": "2099-01", "note": "Đối tác ghi nhận kỳ sau"}, prevSt.Data.ID), 200)
	if n, a := claim(); n != n0-1 || a != a0-7000 {
		t.Fatal("case not moved out", n0, a0, n, a)
	}
	call(s.moveStatementCase, request(admin, "POST", "/", map[string]any{"order": "MOVE-1", "period": prev.Format("2006-01"), "note": "Về lại kỳ cũ"}, prevSt.Data.ID), 200)
	if n, a := claim(); n != n0 || a != a0 {
		t.Fatal("case not moved back", n, a)
	}
	// Lịch sử chuyển kỳ: two moves logged; rolling back the newest puts the case where it was before it.
	moves := s.statementMovesOf(ctx, tenant, prevSt.Data.ID)
	if len(moves) != 2 || !moves[0].Latest || moves[0].To != prev.Format("2006-01") || moves[0].From != "2099-01" {
		t.Fatalf("move log %+v", moves)
	}
	undo := func(move uuid.UUID, want int) {
		t.Helper()
		rq := request(admin, "POST", "/", nil, prevSt.Data.ID)
		rc := chi.NewRouteContext()
		rc.URLParams.Add("id", prevSt.Data.ID.String())
		rc.URLParams.Add("move", move.String())
		call(s.undoCaseMove, rq.WithContext(context.WithValue(rq.Context(), chi.RouteCtxKey, rc)), want)
	}
	undo(moves[1].ID, 400) // not the newest
	undo(moves[0].ID, 200)
	if n, _ := claim(); n != n0-1 {
		t.Fatal("roll back did not return the case to 2099-01", n)
	}
	undo(moves[0].ID, 400) // already rolled back
	call(s.moveStatementCase, request(admin, "POST", "/", map[string]any{"order": "MOVE-1", "period": prev.Format("2006-01"), "note": "Về lại kỳ cũ lần hai"}, prevSt.Data.ID), 200)
	if n, a := claim(); n != n0 || a != a0 {
		t.Fatal("case not moved back again", n, a)
	}
	// Lịch sử xử lý (owner, 2026-10-31): who made the statement and every move / roll back, newest first; unknown id → nil.
	if tl, err := s.statementTimeline(ctx, tenant, prevSt.Data.ID); err != nil {
		t.Fatal(err)
	} else {
		count := map[string]int{}
		for i, e := range tl {
			count[e.Kind]++
			if i > 0 && e.At.After(tl[i-1].At) {
				t.Fatal("timeline not newest first", tl)
			}
		}
		if count["create"] != 1 || count["move"] != 3 || count["undo_move"] != 1 {
			t.Fatalf("timeline %+v", tl)
		}
	}
	if tl, _ := s.statementTimeline(ctx, tenant, uuid.New()); tl != nil {
		t.Fatal("timeline of a missing statement")
	}
	book2 := call(s.exportStatement, request(admin, "GET", "/", nil, prevSt.Data.ID), 200)
	if log, err := readXLSX(book2.Body.Bytes(), "Lich su chuyen ky"); err != nil || len(log) != 4 {
		t.Fatal("move log not in the file", len(log), err)
	}
	adj := call(s.addStatementAdjustment, request(admin, "POST", "/", map[string]any{"amount": -2500, "note": "Giải ngân sai case MOVE-1", "order": "MOVE-1"}, prevSt.Data.ID), 201)
	if _, a := claim(); a != a0-2500 {
		t.Fatal("adjustment not counted", a)
	}
	var adjID struct {
		Data struct {
			ID uuid.UUID `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(adj.Body.Bytes(), &adjID)
	del := request(admin, "DELETE", "/", nil, prevSt.Data.ID)
	rc := chi.NewRouteContext()
	rc.URLParams.Add("id", prevSt.Data.ID.String())
	rc.URLParams.Add("adj", adjID.Data.ID.String())
	del = del.WithContext(context.WithValue(del.Context(), chi.RouteCtxKey, rc))
	call(s.deleteStatementAdjustment, del, 200)
	if _, a := claim(); a != a0 {
		t.Fatal("adjustment not taken back", a)
	}
	// Ngày cập nhật: the first step is the order coming in, a repeat of the same state is no change, a real change
	// counts at its time.
	t1, t2, t3 := prev.Add(time.Hour), prev.Add(48*time.Hour), prev.Add(96*time.Hour)
	exec(`DELETE FROM conversion_status_history WHERE conversion_id=$1`, c1) // the row the insert trigger wrote today
	for _, st := range []struct {
		at     time.Time
		status string
	}{{t1, "approved"}, {t2, "approved"}, {t3, "paid"}} {
		exec(`INSERT INTO conversion_status_history(tenant_id,conversion_id,status,biz_status,partner_status,sale_amount,at) VALUES($1,$2,$3,'','1',10000,$4)`, tenant, c1, st.status, st.at)
	}
	if got := s.statusLastChange(ctx, tenant, []uuid.UUID{c1}); !got[c1].Equal(t3.UTC()) {
		t.Fatal("last real change", got[c1], t3)
	}
	exec(`DELETE FROM conversion_status_history WHERE conversion_id=$1 AND at=$2`, c1, t3)
	if got := s.statusLastChange(ctx, tenant, []uuid.UUID{c1}); !got[c1].IsZero() {
		t.Fatal("a repeated state is not a change", got[c1])
	}
	// Lịch sử xử lý of a payment order, read from the audit log by its code.
	actx := platformhttp.WithTenant(platformhttp.WithUser(ctx, admin.user), tenant, admin.member)
	s.financeAudit(actx, tenant, "finance.order.create", "DATE-TEST", map[string]any{"requests": 1})
	s.financeAudit(actx, tenant, "finance.order.approve", "DATE-TEST", map[string]any{"note": "Tự duyệt lệnh mình lập."})
	s.financeAudit(actx, tenant, "finance.order.paid", "DATE-TEST", map[string]any{"paid": 1, "skipped": 0, "bank_ref": "FT9"})
	ohist := call(s.paymentOrderHistory, request(admin, "GET", "/", nil, orderID), 200)
	for _, w := range []string{"Lập lệnh chi", "Duyệt chi", "Tự duyệt lệnh mình lập.", "Đã chi", "Mã tham chiếu NH FT9"} {
		if !strings.Contains(ohist.Body.String(), w) {
			t.Fatal("order history missing", w, ohist.Body.String())
		}
	}
	// A "đã giải ngân" (paid) case is not money from the partner, and a figure that includes VAT is received after
	// its VAT: 3 300 đ VAT included (10 % of 3 300 = 330, owner 2026-11-01) comes in as 2 970 đ, the paid case not taken off.
	stR, cPaid, cOpen := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO conversions(id,tenant_id,campaign_id,project_id,external_order_id,status,sale_amount,advertiser_payout,publisher_commission,network_revenue,approved_at,created_at) VALUES($1,$2,$3,$4,'RCV-PAID','paid',1,1000,0,0,$5,$5),($6,$2,$3,$4,'RCV-OPEN','approved',1,2000,0,0,$5,$5)`, cPaid, tenant, camp, project, prev, cOpen)
	exec(`INSERT INTO finance_statements(id,tenant_id,advertiser_id,period,status,our_amount,partner_amount,vat_mode,vat_rate_bps) VALUES($1,$2,$3,'2001-01','confirmed',3000,3300,'inclusive',1000)`, stR, tenant, adv)
	exec(`INSERT INTO finance_statement_items(statement_id,conversion_id,owed) VALUES($1,$2,1000),($1,$3,2000)`, stR, cPaid, cOpen)
	rcv := call(s.receiveStatement, request(admin, "POST", "/", map[string]any{"bank_ref": "RCV-1"}, stR), 201)
	if !strings.Contains(rcv.Body.String(), `"amount":2970`) || !strings.Contains(rcv.Body.String(), `"vat_amount":0`) {
		t.Fatal("paid case counted as received", rcv.Body.String())
	}
	var rcvID struct {
		Data struct {
			ID uuid.UUID `json:"receipt_id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(rcv.Body.Bytes(), &rcvID)
	rh := call(s.receiptHistory, request(admin, "GET", "/", nil, rcvID.Data.ID), 200)
	if !strings.Contains(rh.Body.String(), "Ghi nhận tiền về") || !strings.Contains(rh.Body.String(), "RCV-1") {
		t.Fatal("receipt history", rh.Body.String())
	}
	// The month's locked statement is never rebuilt by a move.
	call(s.moveStatementCase, request(admin, "POST", "/", map[string]any{"order": "MOVE-1", "period": month, "note": "x"}, prevSt.Data.ID), 400)

	// Đối soát thành viên: made for the month from earnings, locked, and e-mailed only when Gửi mail is pressed.
	t.Cleanup(func() { _, _ = s.pool.Exec(ctx, `DELETE FROM member_statements WHERE tenant_id=$1`, tenant) })
	// Worked out from the price tables (owner, 2026-11-01), not from booked earnings: the campaign's 500 đ per order.
	exec(`UPDATE conversions SET publisher_id=$2 WHERE tenant_id=$1 AND external_order_id IN ('CASE-1','CASE-2','CASE-3')`, tenant, viewer.pub)
	exec(`INSERT INTO earnings(tenant_id,conversion_id,publisher_id,amount,status) SELECT $1,c.id,$2,1,'settled' FROM conversions c WHERE c.tenant_id=$1 AND c.external_order_id='CASE-1'`, tenant, viewer.pub)
	call(s.makeMemberStatements, request(admin, "POST", "/", map[string]any{"period": month}, uuid.Nil), 200)
	call(s.makeMemberStatements, request(viewer, "POST", "/", map[string]any{"period": month}, uuid.Nil), 403)
	var ml struct {
		Data struct {
			Items []memberStatementRow `json:"items"`
		} `json:"data"`
	}
	_ = json.Unmarshal(call(s.listMemberStatements, request(admin, "GET", "/?period="+month, nil, uuid.Nil), 200).Body.Bytes(), &ml)
	var ms *memberStatementRow
	for i := range ml.Data.Items {
		if ml.Data.Items[i].Publisher == viewer.pub {
			ms = &ml.Data.Items[i]
		}
	}
	if ms == nil || ms.ID == nil || ms.Status != "draft" || ms.Cases < 3 || ms.Gross < 1500 || ms.TaxBps != 1000 || ms.Tax != (ms.Gross+5)/10 || ms.Net != ms.Gross-ms.Tax {
		t.Fatalf("member statement: %+v", ms)
	}
	sendBody := map[string]any{"ids": []uuid.UUID{*ms.ID}}
	was := UATMode
	UATMode = true // never a real e-mail from a test
	t.Cleanup(func() { UATMode = was })
	if r := call(s.sendMemberStatements, request(admin, "POST", "/", sendBody, uuid.Nil), 200); !strings.Contains(r.Body.String(), "chưa chốt") {
		t.Fatal("a draft was sent", r.Body.String())
	}
	call(s.updateMemberStatement, request(admin, "PUT", "/", map[string]any{"tax_bps": 0}, *ms.ID), 204)
	call(s.lockMemberStatements, request(admin, "POST", "/", sendBody, uuid.Nil), 200)
	call(s.updateMemberStatement, request(admin, "PUT", "/", map[string]any{"tax_bps": 500}, *ms.ID), 400)
	if r := call(s.sendMemberStatements, request(admin, "POST", "/", sendBody, uuid.Nil), 200); !strings.Contains(r.Body.String(), `"ok":true`) {
		t.Fatal("send", r.Body.String())
	}
	d := call(s.getMemberStatement, request(admin, "GET", "/", nil, *ms.ID), 200).Body.String()
	for _, want := range []string{fmt.Sprintf(`"net":%d`, ms.Gross), `"send_count":1`, "Chốt", "Gửi mail", "UAT: không gửi thật", "CASE-2"} {
		if !strings.Contains(d, want) {
			t.Fatalf("member statement detail lacks %q: %s", want, d)
		}
	}
	// Bảng hoa hồng: the HUB's campaign rates, read live, admin only.
	if ct := call(s.commissionTable, request(admin, "GET", "/", nil, uuid.Nil), 200).Body.String(); !strings.Contains(ct, `"partner_rate":{"kind":"fixed","amount":1000}`) {
		t.Fatal("commission table", ct)
	}
	call(s.commissionTable, request(viewer, "GET", "/", nil, uuid.Nil), 403)
	// …and by person: what the admin gave each one (Khoán), with what they really get.
	if err := s.lite.ensureSplit(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.lite.db.Exec(`INSERT INTO member_price(tenant_id,campaign_id,tenant_user_id,level,kind,amount,updated_at) VALUES(?,?,?,'','percent',250,?)`, tenant.String(), camp.String(), viewer.member.String(), time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	if cp := call(s.commissionPeople, request(admin, "GET", "/", nil, uuid.Nil), 200).Body.String(); !strings.Contains(cp, `"source":"price"`) || !strings.Contains(cp, `"effective":{"kind":"percent","amount":250}`) {
		t.Fatal("commission by person", cp)
	}
	// A disbursed ("paid") order whose commission is not paid out yet follows a new price (owner, 2026-11-01).
	paidCase := uuid.New()
	exec(`INSERT INTO conversions(id,tenant_id,campaign_id,project_id,publisher_id,external_order_id,status,sale_amount,advertiser_payout,publisher_commission,network_revenue,approved_at,created_at) VALUES($1,$2,$3,$4,$5,'REPRICE-PAID','paid',10000,1000,500,500,$6,$6)`, paidCase, tenant, camp, project, viewer.pub, at)
	exec(`INSERT INTO earnings(tenant_id,conversion_id,publisher_id,amount,status) VALUES($1,$2,$3,500,'payable')`, tenant, paidCase, viewer.pub)
	if _, err := s.recomputeCampaign(ctx, tenant, camp); err != nil {
		t.Fatal(err)
	}
	var repriced int64
	if err := s.pool.QueryRow(ctx, `SELECT COALESCE(sum(amount),0) FROM earnings WHERE conversion_id=$1 AND publisher_id=$2`, paidCase, viewer.pub).Scan(&repriced); err != nil || repriced != 250 {
		t.Fatal("disbursed order kept the old price", repriced, err)
	}
	if p := call(s.previewMemberMail, request(admin, "GET", "/", nil, *ms.ID), 200).Body.String(); !strings.Contains(p, "Thực nhận") || !strings.Contains(p, groupThousands(ms.Gross)+" đ") {
		t.Fatal("mail preview", p)
	}
	// Sửa hoa hồng in the statement: a campaign set by hand, kept through Cập nhật case trong kỳ; locked refuses.
	rateBody := map[string]any{"campaign": "ACCOUNT-" + camp.String(), "mode": "percent", "value": 300, "note": "PDV mới"}
	call(s.setMemberRates, request(admin, "POST", "/", rateBody, *ms.ID), 400)
	call(s.unlockMemberStatements, request(admin, "POST", "/", map[string]any{"ids": []uuid.UUID{*ms.ID}, "reason": "sửa PDV"}, uuid.Nil), 200)
	// The person's own Khoán (2.5 % set above) is what the statement uses — not the campaign's 500 đ, not booked earnings.
	call(s.makeMemberStatements, request(admin, "POST", "/", map[string]any{"period": month}, uuid.Nil), 200)
	var byKhoan memberStatementRow
	byKhoan, _, _ = s.memberStatement(ctx, tenant, *ms.ID)
	var wantKhoan int64
	if err := s.pool.QueryRow(ctx, `SELECT COALESCE(sum(CASE WHEN c.campaign_id=$2 THEN (COALESCE(c.sale_amount,0)*250+5000)/10000 ELSE i.amount END),0) FROM member_statement_items i JOIN conversions c ON c.id=i.conversion_id WHERE i.statement_id=$1`, *ms.ID, camp).Scan(&wantKhoan); err != nil || byKhoan.Gross != wantKhoan || wantKhoan == 0 {
		t.Fatalf("statement not on the person's Khoán: %d want %d (%v)", byKhoan.Gross, wantKhoan, err)
	}
	call(s.setMemberRates, request(admin, "POST", "/", rateBody, *ms.ID), 200)
	call(s.makeMemberStatements, request(admin, "POST", "/", map[string]any{"period": month}, uuid.Nil), 200)
	var rated memberStatementRow
	rated, _, _ = s.memberStatement(ctx, tenant, *ms.ID)
	var want int64
	if err := s.pool.QueryRow(ctx, `SELECT COALESCE(sum(CASE WHEN c.campaign_id=$2 THEN (COALESCE(c.sale_amount,0)*300+5000)/10000 ELSE i.amount END),0) FROM member_statement_items i JOIN conversions c ON c.id=i.conversion_id WHERE i.statement_id=$1`, *ms.ID, camp).Scan(&want); err != nil || rated.Gross != want || want == 0 {
		t.Fatalf("hand-set rate not applied / kept: %d want %d (%v)", rated.Gross, want, err)
	}
	// One case by hand: kept at the price tables' amount, paid half in kỳ 1 and the rest after the statement.
	var oneCase uuid.UUID
	_ = s.pool.QueryRow(ctx, `SELECT conversion_id FROM member_statement_items WHERE statement_id=$1 LIMIT 1`, *ms.ID).Scan(&oneCase)
	call(s.setMemberRates, request(admin, "POST", "/", map[string]any{"conversion_ids": []uuid.UUID{oneCase}, "mode": "fixed", "value": 1000, "pay": "split", "first_bps": 5000, "note": "chia đôi"}, *ms.ID), 200)
	var a1, p1, p2 int64
	if err := s.pool.QueryRow(ctx, `SELECT amount, part1, part2 FROM member_statement_items WHERE statement_id=$1 AND conversion_id=$2`, *ms.ID, oneCase).Scan(&a1, &p1, &p2); err != nil || a1 != 1000 || p1 != 500 || p2 != 500 {
		t.Fatal("per-case split", a1, p1, p2, err)
	}
	call(s.setMemberRates, request(admin, "POST", "/", map[string]any{"conversion_ids": []uuid.UUID{oneCase}, "mode": "keep", "pay": "full"}, *ms.ID), 200)
	if err := s.pool.QueryRow(ctx, `SELECT amount, part1, part2 FROM member_statement_items WHERE statement_id=$1 AND conversion_id=$2`, *ms.ID, oneCase).Scan(&a1, &p1, &p2); err != nil || p1 != a1 || p2 != 0 {
		t.Fatal("per-case full", a1, p1, p2, err)
	}
	if d := call(s.getMemberStatement, request(admin, "GET", "/", nil, *ms.ID), 200).Body.String(); !strings.Contains(d, "Sửa hoa hồng") || !strings.Contains(d, `"rate_mode":"percent"`) {
		t.Fatal("rate history", d)
	}
}
