package server

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// owner, 2026-11-18: Duyệt rút tiền → File chuyển khoản TCB — pending requests only, the net amount (withdrawal −
// thuế TNCN), the company account from Cài đặt → Lệnh chi & UNC; members may not download it.
func TestWithdrawalBankFile(t *testing.T) {
	s, _, _ := bootSignupServer(t)
	releaseAll(t, s)
	ctx := context.Background()
	tenant, plan := uuid.New(), uuid.New()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO tenants(id,slug,name,status) VALUES($1,$2,'Bank file test','active')`, tenant, "bf-"+tenant.String())
	exec(`INSERT INTO plans(id,code,name) VALUES($1,$2,'Bank file test')`, plan, "bf-"+plan.String())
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
	t.Cleanup(func() {
		for _, table := range []string{"withdrawals", "wallet_credits", "outbox", "publishers", "audit_logs", "tenant_users", "licenses"} {
			_, _ = s.pool.Exec(ctx, "DELETE FROM "+table+" WHERE tenant_id=$1", tenant)
		}
		_, _ = s.pool.Exec(ctx, `DELETE FROM tenants WHERE id=$1`, tenant)
		for _, p := range people {
			_, _ = s.pool.Exec(ctx, `DELETE FROM users WHERE id=$1`, p.user)
		}
		_, _ = s.pool.Exec(ctx, `DELETE FROM plans WHERE id=$1`, plan)
	})
	admin, member := add("admin", "BankFileAdmin"), add("publisher", "BankFileMember")
	s.ensurePayoutGatewayColumns(ctx)
	exec(`INSERT INTO withdrawals(tenant_id,publisher_id,amount,tax,status,bank_name,bank_account_number,bank_account_name) VALUES($1,$2,1000000,100000,'pending','Vietcombank','0071000123456','Nguyễn Văn Thử')`, tenant, member.pub)
	exec(`INSERT INTO withdrawals(tenant_id,publisher_id,amount,tax,status,bank_name,bank_account_number,bank_account_name,decided_at) VALUES($1,$2,777000,0,'paid','Vietcombank','0071000123456','Nguyễn Văn Thử',now())`, tenant, member.pub)
	get := func(p person) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/withdrawals/bank-file.xlsx", nil).WithContext(platformhttp.WithTenant(platformhttp.WithUser(ctx, p.user), tenant, p.member))
		rr := httptest.NewRecorder()
		s.withdrawalBankFile(rr, r)
		return rr
	}
	// No company account yet: a clear refusal.
	if rr := get(admin); rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "tài khoản công ty") {
		t.Fatalf("without company account: %d %s", rr.Code, rr.Body.String())
	}
	if err := s.lite.SaveTenantSetting(ctx, tenant, financeRolesKey, `{"company":{"account_number":"19036699999999"}}`); err != nil {
		t.Fatal(err)
	}
	if rr := get(member); rr.Code == http.StatusOK {
		t.Fatal("a member downloaded the bank file")
	}
	rr := get(admin)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Header().Get("Content-Disposition"), "_TCB_") {
		t.Fatalf("admin: %d %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.Bytes()
	if !bytes.HasPrefix(body, []byte("PK")) {
		t.Fatal("not an xlsx")
	}
	text := xlsxText(t, body)
	for _, want := range []string{"900000", "19036699999999", "0071000123456", "NGUYEN VAN THU"} {
		if !strings.Contains(text, want) {
			t.Errorf("file lacks %q", want)
		}
	}
	if strings.Contains(text, "777000") {
		t.Error("a paid request is in the file")
	}
}

// xlsxText: every cell of the first sheet, space-joined (test helper).
func xlsxText(t *testing.T, data []byte) string {
	t.Helper()
	rows, err := readXLSX(data, "")
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, row := range rows {
		for _, v := range row {
			b.WriteString(v.Text)
			b.WriteByte(' ')
		}
	}
	return b.String()
}
