package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/3rdvn/affiliate-saas/backend/internal/auth"
)

// Rút tiền hộ (owner, 2026-11-30): an admin with payments.manage makes a member's withdrawal request with the
// member's own rules; a plain member cannot; a member without định danh is refused with the reason.
func TestWithdrawForHTTP(t *testing.T) {
	s, base, _ := bootSignupServer(t)
	ctx := context.Background()
	tenant, slug, tag := wfTenant(t, s)
	s.ensureWallet(ctx)
	old, _ := s.lite.TenantSetting(ctx, uuid.Nil, releaseItemsKey)
	setFeatures(t, s, `{"on":["rut_tien_ho"]}`)
	t.Cleanup(func() { setFeatures(t, s, old) })

	payee, _ := wfMember(t, s, slug, tag, "WfPayee", "publisher")
	noKyc, _ := wfMember(t, s, slug, tag, "WfNoKyc", "publisher")
	_, adminEmail := wfMember(t, s, slug, tag, "WfAdmin", "admin")
	_, plainEmail := wfMember(t, s, slug, tag, "WfPlain", "publisher")
	password := "Test-only-withdraw-for"
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE users SET password_hash = $1 WHERE email IN ($2, $3)`, hash, adminEmail, plainEmail)
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM withdrawals WHERE publisher_id IN ($1, $2)`, payee, noKyc)
		_, _ = s.pool.Exec(ctx, `DELETE FROM wallet_credits WHERE publisher_id IN ($1, $2)`, payee, noKyc)
	})
	// The payee: định danh approved, bank filled, 2.000.000 đ withdrawable. noKyc: money but no định danh.
	exec(`UPDATE publishers SET status = 'approved' WHERE id = $1`, payee)
	exec(`INSERT INTO member_profiles (publisher_id, bank_name, bank_account_number, bank_account_name) VALUES ($1, 'Vietcombank', '0123456789', 'LAB THU')
ON CONFLICT (publisher_id) DO UPDATE SET bank_name = EXCLUDED.bank_name, bank_account_number = EXCLUDED.bank_account_number, bank_account_name = EXCLUDED.bank_account_name`, payee)
	for _, p := range []uuid.UUID{payee, noKyc} {
		exec(`INSERT INTO wallet_credits(tenant_id,publisher_id,period,gross,tax,amount,idempotency_key) VALUES($1,$2,'2026-10',2000000,0,2000000,$3)`, tenant, p, uuid.NewString())
	}

	login := func(email string) string {
		t.Helper()
		res, err := http.Post(base+"/api/v1/auth/login", "application/json", strings.NewReader(`{"email":"`+email+`","password":"`+password+`"}`))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("login %s: %d", email, res.StatusCode)
		}
		var parts []string
		for _, c := range res.Cookies() {
			parts = append(parts, c.Name+"="+c.Value)
		}
		return strings.Join(parts, "; ")
	}
	call := func(method, path, body, cookie string) (int, map[string]any) {
		t.Helper()
		req, _ := http.NewRequest(method, base+"/api/v1"+path, strings.NewReader(body))
		req.Header.Set("Cookie", cookie)
		req.Header.Set("X-Tenant-ID", tenant.String())
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		var out map[string]any
		_ = json.Unmarshal(raw, &out)
		return res.StatusCode, out
	}
	admin, plain := login(adminEmail), login(plainEmail)

	if code, _ := call("POST", "/withdrawals/for/"+payee.String(), `{"amount":500000}`, plain); code != http.StatusForbidden {
		t.Fatalf("a plain member made a withdrawal for someone else: %d", code)
	}
	code, view := call("GET", "/withdrawals/for/"+payee.String(), "", admin)
	data, _ := view["data"].(map[string]any)
	if code != 200 || data["available"] != float64(2000000) || data["blocked"] != "" {
		t.Fatalf("preview: %d %v", code, view)
	}
	code, made := call("POST", "/withdrawals/for/"+payee.String(), `{"amount":500000}`, admin)
	if code != http.StatusCreated {
		t.Fatalf("withdraw for: %d %v", code, made)
	}
	var n int
	var amount int64
	_ = s.pool.QueryRow(ctx, `SELECT count(*), coalesce(sum(amount),0) FROM withdrawals WHERE publisher_id = $1 AND status = 'pending'`, payee).Scan(&n, &amount)
	if n != 1 || amount != 500000 {
		t.Fatalf("pending requests: %d of %d đ", n, amount)
	}
	if code, out := call("POST", "/withdrawals/for/"+payee.String(), `{"amount":5000000}`, admin); code != http.StatusUnprocessableEntity {
		t.Fatalf("more than the balance was accepted: %d %v", code, out)
	}
	code, view = call("GET", "/withdrawals/for/"+noKyc.String(), "", admin)
	data, _ = view["data"].(map[string]any)
	if code != 200 || !strings.Contains(data["blocked"].(string), "định danh") {
		t.Fatalf("no-KYC preview: %d %v", code, view)
	}
	if code, out := call("POST", "/withdrawals/for/"+noKyc.String(), `{"amount":0}`, admin); code != http.StatusUnprocessableEntity {
		t.Fatalf("no-KYC request accepted: %d %v", code, out)
	} else if e, _ := out["error"].(map[string]any); !strings.Contains(e["message"].(string), "Thành viên cần") {
		t.Fatalf("refusal not worded for the admin: %v", out)
	}
}
