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
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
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
	var pubOf uuid.UUID
	for _, m := range members {
		if m.code == code {
			pubOf = m.pub
		}
	}
	rates := rateSheet{columns: []string{"VPBank · NTB"}, rates: map[uuid.UUID][]string{pubOf: {"3 %"}}}
	data, err := payoutTemplateXLSX(members, rates)
	if err != nil {
		t.Fatal(err)
	}
	sheet, err := readXLSX(data, payoutSheet)
	if err != nil {
		t.Fatal(err)
	}
	col := map[string]int{}
	for c, v := range sheet[0] {
		for _, pc := range payoutCols[:payoutTemplateCols] {
			if v.Text == pc.title {
				col[pc.key] = c
			}
		}
	}
	if len(sheet[0]) != payoutTemplateCols || len(col) != payoutTemplateCols {
		t.Fatalf("template header %v", sheet[0])
	}
	found := false
	for _, row := range sheet[1:] {
		if row[col["code"]].Text == code {
			found = true
			// The owner works the amounts out (owner, 2026-10-11): nothing prefilled.
			if _, has := row[col["gross"]]; has {
				t.Fatal("the template must leave the amount for the owner")
			}
		}
	}
	if !found {
		t.Fatalf("member %s not in the template", code)
	}
	rateRows, err := readXLSX(data, "Mức hoa hồng")
	if err != nil || len(rateRows) < 2 || rateRows[0][3].Text != "VPBank · NTB" {
		t.Fatalf("rate sheet %v %v", rateRows, err)
	}
	seenRate := false
	for _, row := range rateRows[1:] {
		if row[0].Text == code && row[3].Text == "3 %" {
			seenRate = true
		}
	}
	if !seenRate {
		t.Fatal("member's rate missing from the rate sheet")
	}

	// The file as the owner fills it (2026-10-19): Hoa hồng and, for whoever is taxed, Thuế TNCN.
	titles := []string{"Mã NV", "Họ tên", "Kỳ *", "Hoa hồng *", "Thuế TNCN", "Ghi chú"}
	keys := []string{"code", "name", "period", "gross", "tax", "note"}
	fileOf := func(titles, keys []string, rows ...map[string]xlsxCell) []byte {
		head := make([]xlsxCell, len(titles))
		for i, h := range titles {
			head[i] = xlsxCell{Text: h}
		}
		out := [][]xlsxCell{head}
		for _, r := range rows {
			line := make([]xlsxCell, len(keys))
			for i, k := range keys {
				line[i] = r[k]
			}
			out = append(out, line)
		}
		f, err := writeXLSX([]xlsxSheet{{Name: payoutSheet, Rows: out}})
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	fill := func(rows ...map[string]xlsxCell) []byte { return fileOf(titles, keys, rows...) }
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
	good := map[string]xlsxCell{"code": {Text: code}, "period": {Text: "T10/2026"}, "gross": {Text: "1.000.000"}, "tax": {Text: "10%"}}
	bad := map[string]xlsxCell{"code": {Text: code}, "period": {Text: "T9/2026"}, "gross": {Num: 500000, IsNum: true}, "tax": {Num: 600000, IsNum: true}}
	again := map[string]xlsxCell{"code": {Text: code}, "period": {Text: "t10/2026"}, "gross": {Num: 5, IsNum: true}}
	empty := map[string]xlsxCell{"code": {Text: code}}
	unknown := map[string]xlsxCell{"code": {Text: "RD00000000"}, "period": {Text: "x"}, "gross": {Num: 1, IsNum: true}}
	rows := check(fill(good, bad, again, empty, unknown))
	if len(rows) != 4 || rows[0].Status != "ok" || rows[0].Amount != 1000000 || rows[0].Gross != 1000000 || rows[0].Tax != 100000 || rows[0].TaxRate != 10 ||
		rows[1].Status != "error" || !strings.Contains(rows[1].Error, "không nhỏ hơn") ||
		rows[2].Status != "ok" || rows[2].Amount != 5 || rows[2].idemKey == rows[0].idemKey ||
		rows[3].Status != "error" || !strings.Contains(rows[3].Error, "thành viên") {
		t.Fatalf("checked rows %+v", rows)
	}
	// No tax for this member: the template says so, a tax amount is refused, the template's own text passes.
	if err := s.lite.setNoTax(ctx, tenant, pub, true); err != nil {
		t.Fatal(err)
	}
	if members, _ := s.payoutMembers(ctx, req); true {
		data, _ := payoutTemplateXLSX(members, rateSheet{})
		sh, _ := readXLSX(data, payoutSheet)
		ok := false
		for _, row := range sh[1:] {
			ok = ok || (row[0].Text == code && row[4].Text == noTaxText)
		}
		if !ok {
			t.Fatal("template does not mark the member as not taxed")
		}
	}
	if rows := check(fill(good)); rows[0].Status != "error" || !strings.Contains(rows[0].Error, "không trừ thuế") {
		t.Fatalf("tax for a no-tax member %+v", rows)
	}
	noTaxRow := map[string]xlsxCell{"code": {Text: code}, "period": {Text: "T8/2026"}, "gross": {Num: 300000, IsNum: true}, "tax": {Text: noTaxText}}
	if rows := check(fill(noTaxRow)); rows[0].Status != "ok" || rows[0].Amount != 300000 || rows[0].Tax != 0 {
		t.Fatalf("no-tax row %+v", rows)
	}
	if err := s.lite.setNoTax(ctx, tenant, pub, false); err != nil {
		t.Fatal(err)
	}
	// Rows typed on the web (importPayoutRows builds this sheet): same check as the file.
	web := []map[int]xlsxValue{{0: {Text: "Mã NV"}, 1: {Text: "Kỳ *"}, 2: {Text: "Hoa hồng *"}, 3: {Text: "Thuế TNCN"}, 4: {Text: "Ghi chú"}},
		{0: {Text: code}, 1: {Text: "T6/2026"}, 2: {Text: "2.500.000"}, 3: {Text: "10%"}, 4: {Text: "web"}}}
	if rows, problem := s.checkPayoutRows(ctx, req, tenant, web); problem != "" || len(rows) != 1 || rows[0].Status != "ok" || rows[0].Amount != 2500000 || rows[0].Tax != 250000 || rows[0].Note != "web" {
		t.Fatalf("web rows %+v %q", rows, problem)
	}
	// A file made before (Số tiền khả dụng) still reads.
	old := fileOf([]string{"Mã NV", "Kỳ *", "Số tiền khả dụng *"}, []string{"code", "period", "amount"},
		map[string]xlsxCell{"code": {Text: code}, "period": {Text: "T7/2026"}, "amount": {Num: 250000, IsNum: true}})
	if rows := check(old); len(rows) != 1 || rows[0].Status != "ok" || rows[0].Amount != 250000 {
		t.Fatalf("old file %+v", rows)
	}

	actor := uuid.Nil
	added, err := s.recordPayoutRows(ctx, tenant, actor, check(fill(good)), nil)
	if err != nil || len(added) != 1 {
		t.Fatalf("record %v %v", added, err)
	}
	bal, _ := walletBalanceOf(ctx, s.pool, tenant, pub)
	if bal.Available != 1000000 || bal.Credited != 1000000 {
		t.Fatalf("balance %+v", bal)
	}
	// Same file again: skipped; a different amount for the same period: one more khoản, said out loud.
	if rows := check(fill(good)); rows[0].Status != "duplicate" {
		t.Fatalf("re-upload %+v", rows)
	}
	changed := map[string]xlsxCell{"code": {Text: code}, "period": {Text: "T10/2026"}, "gross": {Num: 900000, IsNum: true}}
	if rows := check(fill(changed)); rows[0].Status != "ok" || !strings.Contains(rows[0].Error, "nạp thêm") || !strings.HasSuffix(rows[0].idemKey, "#2") {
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
	// Số dư tạm: a credit held until a later day counts in the balance but cannot be withdrawn before then.
	later := time.Now().Add(72 * time.Hour)
	heldRows := check(fill(map[string]xlsxCell{"code": {Text: code}, "period": {Text: "T11/2026"}, "gross": {Num: 300000, IsNum: true}}))
	if added, err := s.recordPayoutRows(ctx, tenant, actor, heldRows, &later); err != nil || len(added) != 1 {
		t.Fatalf("record held %v %v", added, err)
	}
	if bal, _ = walletBalanceOf(ctx, s.pool, tenant, pub); bal.Held != 300000 || bal.Available != 400000 || bal.Credited != 1300000 || bal.NextRelease == nil {
		t.Fatalf("held %+v", bal)
	}
	refused(400001, "chỉ còn")
	if _, err := s.pool.Exec(ctx, `UPDATE wallet_credits SET release_at = NULL WHERE tenant_id = $1 AND publisher_id = $2 AND period = 'T11/2026'`, tenant, pub); err != nil {
		t.Fatal(err)
	}
	if bal, _ = walletBalanceOf(ctx, s.pool, tenant, pub); bal.Held != 0 || bal.Available != 700000 {
		t.Fatalf("released %+v", bal)
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM wallet_credits WHERE tenant_id = $1 AND publisher_id = $2 AND period = 'T11/2026'`, tenant, pub); err != nil {
		t.Fatal(err)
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
	// The balance held the whole Hoa hồng; its 10 % Thuế TNCN is kept back on the withdrawal.
	if bal.TaxWithheld != 100000 || bal.Received != 900000 {
		t.Fatalf("tax on withdrawal %+v", bal)
	}
	refused(1, "chỉ còn")

	// Several khoản for one person in one Kỳ (owner, 2026-11-25): Hoa hồng with 10 % thuế and a Thưởng without.
	split := check(fill(
		map[string]xlsxCell{"code": {Text: code}, "period": {Text: "T12/2026"}, "gross": {Num: 1000000, IsNum: true}, "tax": {Text: "10%"}},
		map[string]xlsxCell{"code": {Text: code}, "period": {Text: "T12/2026"}, "gross": {Num: 500000, IsNum: true}, "note": {Text: "Thưởng"}},
		map[string]xlsxCell{"code": {Text: code}, "period": {Text: "T12/2026"}, "gross": {Num: 500000, IsNum: true}, "note": {Text: "Thưởng 2"}}))
	if len(split) != 3 || split[0].Status != "ok" || split[1].Status != "ok" || split[2].Status != "ok" || split[1].Tax != 0 || split[0].Tax != 100000 {
		t.Fatalf("split %+v", split)
	}
	if added, err := s.recordPayoutRows(ctx, tenant, actor, split, nil); err != nil || len(added) != 3 {
		t.Fatalf("record split %v %v", added, err)
	}
	if bal, _ = walletBalanceOf(ctx, s.pool, tenant, pub); bal.Available != 2000000 {
		t.Fatalf("after split %+v", bal)
	}
	// The same file again adds nothing; one more Thưởng later is one more khoản.
	again2 := check(fill(
		map[string]xlsxCell{"code": {Text: code}, "period": {Text: "T12/2026"}, "gross": {Num: 1000000, IsNum: true}, "tax": {Text: "10%"}},
		map[string]xlsxCell{"code": {Text: code}, "period": {Text: "T12/2026"}, "gross": {Num: 500000, IsNum: true}},
		map[string]xlsxCell{"code": {Text: code}, "period": {Text: "T12/2026"}, "gross": {Num: 500000, IsNum: true}},
		map[string]xlsxCell{"code": {Text: code}, "period": {Text: "T12/2026"}, "gross": {Num: 500000, IsNum: true}}))
	if again2[0].Status != "duplicate" || again2[1].Status != "duplicate" || again2[2].Status != "duplicate" || again2[3].Status != "ok" || !strings.HasSuffix(again2[3].idemKey, "#4") {
		t.Fatalf("split again %+v", again2)
	}
}

func TestWithholding(t *testing.T) {
	if withholding(1000000, 1000) != 100000 || withholding(155555, 1000) != 15556 || withholding(500000, 0) != 0 {
		t.Fatal("withholding")
	}
	// Tax comes from the commission file since 2026-10-19: withdrawals withhold nothing, whatever the old setting.
	ten := int64(1000)
	if (payoutSettings{}).taxBps() != 0 || (payoutSettings{TaxBps: &ten}).taxBps() != 0 {
		t.Fatal("withdrawals must not withhold tax any more")
	}
}
