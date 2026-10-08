package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/internal/platform/http"
)

// The owner's commission file: the template lists the member with no amounts; the filled rows are checked and add
// to the member's balance once; the member withdraws from that balance only when identified with a bank account.
func TestWalletFromOwnerFile(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	ctx := context.Background()
	if err := s.lite.ensureFixedRoles(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	s.ensureWallet(ctx)
	var slug string
	if err := s.pool.QueryRow(ctx, `SELECT slug FROM tenants WHERE id = $1`, tenant).Scan(&slug); err != nil {
		t.Fatal(err)
	}
	var b [4]byte
	_, _ = rand.Read(b[:])
	tag := hex.EncodeToString(b[:])
	n, _ := rand.Int(rand.Reader, big.NewInt(900000))
	code := fmt.Sprintf("RD98%06d", n.Int64()+100000)
	email := "pay-" + tag + "@example.test"
	id, err := s.CreateMember(ctx, MemberInput{Tenant: slug, Name: "Chi Thử", Email: email, Phone: "0912345678", Role: "publisher", Code: code})
	if err != nil {
		t.Fatal(err)
	}
	pub := uuid.MustParse(id)
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM withdrawals WHERE publisher_id = $1`, pub)
		_, _ = s.pool.Exec(ctx, `DELETE FROM wallet_credits WHERE publisher_id = $1`, pub)
		_, _ = s.pool.Exec(ctx, `DELETE FROM member_profiles WHERE publisher_id = $1`, pub)
		_, _ = s.pool.Exec(ctx, `DELETE FROM publishers WHERE id = $1`, pub)
		_, _ = s.pool.Exec(ctx, `DELETE FROM audit_logs WHERE actor_user_id IN (SELECT id FROM users WHERE email = $1)`, email)
		_, _ = s.pool.Exec(ctx, `DELETE FROM tenant_users WHERE user_id IN (SELECT id FROM users WHERE email = $1)`, email)
		_, _ = s.pool.Exec(ctx, `DELETE FROM users WHERE email = $1`, email)
	})
	req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(platformhttp.WithPlatformRole(platformhttp.WithTenant(ctx, tenant, uuid.New()), "owner"))

	members, err := s.payoutMembers(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	data, err := payoutTemplateXLSX(members)
	if err != nil {
		t.Fatal(err)
	}
	sheet, err := readXLSX(data, payoutSheet)
	if err != nil {
		t.Fatal(err)
	}
	col := map[string]int{}
	for c, v := range sheet[0] {
		for _, pc := range payoutCols {
			if v.Text == pc.title {
				col[pc.key] = c
			}
		}
	}
	if len(col) != len(payoutCols) {
		t.Fatalf("template header %v", sheet[0])
	}
	found := false
	for _, row := range sheet[1:] {
		if row[col["code"]].Text == code {
			found = true
			if _, has := row[col["amount"]]; has {
				t.Fatal("the template must leave the amount for the owner")
			}
		}
	}
	if !found {
		t.Fatalf("member %s not in the template", code)
	}

	fill := func(rows ...map[string]xlsxCell) []byte {
		head := make([]xlsxCell, len(payoutCols))
		for i, pc := range payoutCols {
			head[i] = xlsxCell{Text: pc.title}
		}
		out := [][]xlsxCell{head}
		for _, r := range rows {
			line := make([]xlsxCell, len(payoutCols))
			for k, v := range r {
				line[col[k]] = v
			}
			out = append(out, line)
		}
		f, err := writeXLSX([]xlsxSheet{{Name: payoutSheet, Rows: out}})
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	check := func(file []byte) []payoutImportRow {
		sh, err := readXLSX(file, payoutSheet)
		if err != nil {
			t.Fatal(err)
		}
		rows, problem := s.checkPayoutRows(ctx, req, tenant, sh)
		if problem != "" {
			t.Fatal(problem)
		}
		return rows
	}
	good := map[string]xlsxCell{"code": {Text: code}, "period": {Text: "T10/2026"}, "gross": {Text: "1.100.000"}, "tax": {Num: 100000, IsNum: true}, "amount": {Num: 1000000, IsNum: true}}
	bad := map[string]xlsxCell{"code": {Text: code}, "period": {Text: "T9/2026"}, "gross": {Num: 500000, IsNum: true}, "amount": {Num: 400000, IsNum: true}}
	again := map[string]xlsxCell{"code": {Text: code}, "period": {Text: "t10/2026"}, "amount": {Num: 5, IsNum: true}}
	empty := map[string]xlsxCell{"code": {Text: code}}
	unknown := map[string]xlsxCell{"code": {Text: "RD00000000"}, "period": {Text: "x"}, "amount": {Num: 1, IsNum: true}}
	rows := check(fill(good, bad, again, empty, unknown))
	if len(rows) != 4 || rows[0].Status != "ok" || rows[0].Amount != 1000000 ||
		rows[1].Status != "error" || !strings.Contains(rows[1].Error, "khả dụng") ||
		rows[2].Status != "error" || !strings.Contains(rows[2].Error, "trùng") ||
		rows[3].Status != "error" || !strings.Contains(rows[3].Error, "thành viên") {
		t.Fatalf("checked rows %+v", rows)
	}

	actor := uuid.Nil
	added, err := s.recordPayoutRows(ctx, tenant, actor, check(fill(good)))
	if err != nil || len(added) != 1 {
		t.Fatalf("record %v %v", added, err)
	}
	bal, _ := walletBalanceOf(ctx, s.pool, tenant, pub)
	if bal.Available != 1000000 || bal.Credited != 1000000 {
		t.Fatalf("balance %+v", bal)
	}
	// Same file again: skipped; a different amount for the same period: refused.
	if rows := check(fill(good)); rows[0].Status != "duplicate" {
		t.Fatalf("re-upload %+v", rows)
	}
	changed := map[string]xlsxCell{"code": {Text: code}, "period": {Text: "T10/2026"}, "amount": {Num: 900000, IsNum: true}}
	if rows := check(fill(changed)); rows[0].Status != "error" || !strings.Contains(rows[0].Error, "đã nạp") {
		t.Fatalf("changed amount %+v", rows)
	}

	refused := func(amount int64, want string) {
		t.Helper()
		_, _, err := s.withdraw(ctx, tenant, pub, amount)
		var r withdrawRefusal
		if !errors.As(err, &r) || !strings.Contains(r.msg, want) {
			t.Fatalf("withdraw %d: %v, want %q", amount, err, want)
		}
	}
	refused(100000, "định danh")
	if _, err := s.pool.Exec(ctx, `UPDATE publishers SET status = 'approved' WHERE id = $1`, pub); err != nil {
		t.Fatal(err)
	}
	refused(100000, "ngân hàng")
	if _, err := s.pool.Exec(ctx, `INSERT INTO member_profiles (publisher_id, bank_name, bank_account_number, bank_account_name) VALUES ($1, 'Vietcombank', '0123456789', 'CHI THU')
ON CONFLICT (publisher_id) DO UPDATE SET bank_name = excluded.bank_name, bank_account_number = excluded.bank_account_number, bank_account_name = excluded.bank_account_name`, pub); err != nil {
		t.Fatal(err)
	}
	refused(1000001, "chỉ còn")
	w1, bank, err := s.withdraw(ctx, tenant, pub, 600000)
	if err != nil || bank.label() != "Vietcombank · 0123456789 · CHI THU" {
		t.Fatalf("withdraw: %v %q", err, bank.label())
	}
	refused(400001, "chỉ còn")
	if bal, _ = walletBalanceOf(ctx, s.pool, tenant, pub); bal.Available != 400000 || bal.Pending != 600000 {
		t.Fatalf("after request %+v", bal)
	}
	// Refused by the admin: the money is back.
	if _, err := s.pool.Exec(ctx, `UPDATE withdrawals SET status = 'rejected' WHERE id = $1`, w1); err != nil {
		t.Fatal(err)
	}
	if bal, _ = walletBalanceOf(ctx, s.pool, tenant, pub); bal.Available != 1000000 {
		t.Fatalf("after reject %+v", bal)
	}
	w2, _, err := s.withdraw(ctx, tenant, pub, 1000000)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE withdrawals SET status = 'paid' WHERE id = $1`, w2); err != nil {
		t.Fatal(err)
	}
	if bal, _ = walletBalanceOf(ctx, s.pool, tenant, pub); bal.Available != 0 || bal.Withdrawn != 1000000 {
		t.Fatalf("after paid %+v", bal)
	}
	refused(1, "chỉ còn")
}
