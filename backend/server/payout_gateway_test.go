package server

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
)

type fakeSender struct {
	sends      int
	sendState  string
	sendErr    error
	status     string
	lastRef    string
	lastBin    string
	lastAmount int64
}

func (f *fakeSender) Send(_ context.Context, reference, _ string, amount int64, _, bin, _ string) (string, string, error) {
	f.sends++
	f.lastRef, f.lastBin, f.lastAmount = reference, bin, amount
	return "po_" + reference, f.sendState, f.sendErr
}
func (f *fakeSender) Status(context.Context, string, string) (string, string, error) {
	return f.status, "", nil
}
func (f *fakeSender) Balance(context.Context) (string, error) { return "ok", nil }

func TestPayoutGatewaySend(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	ctx := context.Background()
	s.ensureWallet(ctx)
	s.ensurePayoutGatewayColumns(ctx)
	fake := &fakeSender{}
	defer func(f func(*Server, payoutGatewayConfig) (payoutSender, error)) { newPayoutSender = f }(newPayoutSender)
	newPayoutSender = func(*Server, payoutGatewayConfig) (payoutSender, error) { return fake, nil }

	var pub uuid.UUID
	if err := s.pool.QueryRow(ctx, `INSERT INTO publishers (tenant_id, name, email, status) VALUES ($1, 'Rút Thử', $2, 'approved') RETURNING id`, tenant, "payout-"+uuid.NewString()[:8]+"@example.test").Scan(&pub); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM withdrawals WHERE publisher_id = $1`, pub)
		_, _ = s.pool.Exec(ctx, `DELETE FROM publishers WHERE id = $1`, pub)
		_ = s.lite.SaveTenantSetting(ctx, tenant, payoutGatewayKey, "")
	})
	save := func(c payoutGatewayConfig) {
		raw, _ := json.Marshal(c)
		if err := s.lite.SaveTenantSetting(ctx, tenant, payoutGatewayKey, string(raw)); err != nil {
			t.Fatal(err)
		}
	}
	ask := func(amount int64, bank string) uuid.UUID {
		var id uuid.UUID
		if err := s.pool.QueryRow(ctx, `INSERT INTO withdrawals (tenant_id, publisher_id, amount, status, bank_name, bank_account_number, bank_account_name) VALUES ($1,$2,$3,'pending',$4,'0123456789','RUT THU') RETURNING id`, tenant, pub, amount, bank).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	state := func(id uuid.UUID) (string, string) {
		var st, gs string
		_ = s.pool.QueryRow(ctx, `SELECT status, gateway_state FROM withdrawals WHERE id = $1`, id).Scan(&st, &gs)
		return st, gs
	}

	// Off: nothing is sent.
	first := ask(500000, "Vietcombank")
	if _, err := s.sendWithdrawal(ctx, tenant, first, "test"); err == nil || fake.sends != 0 {
		t.Fatalf("sent while off: %v %d", err, fake.sends)
	}
	save(payoutGatewayConfig{Active: "payos", MaxPerTx: 1_000_000})

	// Success: paid at once, the right bank BIN, never twice.
	fake.sendState = "succeeded"
	if st, err := s.sendWithdrawal(ctx, tenant, first, "test"); err != nil || st != "succeeded" {
		t.Fatalf("send: %s %v", st, err)
	}
	if fake.lastBin != "970436" || fake.lastAmount != 500000 {
		t.Fatalf("sent to bin %s amount %d", fake.lastBin, fake.lastAmount)
	}
	if st, gs := state(first); st != "paid" || gs != "succeeded" {
		t.Fatalf("after success: %s %s", st, gs)
	}
	if _, err := s.sendWithdrawal(ctx, tenant, first, "test"); !errors.Is(err, errGatewayBusy) || fake.sends != 1 {
		t.Fatalf("a paid request was sent again: %v %d", err, fake.sends)
	}

	// Over the per-transfer limit: refused before sending.
	big := ask(2_000_000, "Vietcombank")
	if _, err := s.sendWithdrawal(ctx, tenant, big, "test"); err == nil || fake.sends != 1 {
		t.Fatalf("limit not enforced: %v", err)
	}

	// Unknown bank: refused before sending.
	odd := ask(100000, "Ngân hàng Không Có")
	if _, err := s.sendWithdrawal(ctx, tenant, odd, "test"); err == nil || fake.sends != 1 {
		t.Fatalf("unknown bank sent: %v", err)
	}

	// The gateway refuses: failed, still pending, can be retried.
	refused := ask(200000, "MBBank")
	fake.sendState, fake.sendErr = "", errors.New("API error (status 400, code 20): sai tài khoản")
	if _, err := s.sendWithdrawal(ctx, tenant, refused, "test"); err == nil {
		t.Fatal("a refused transfer reported success")
	}
	if st, gs := state(refused); st != "pending" || gs != "failed" {
		t.Fatalf("after refusal: %s %s", st, gs)
	}
	// No clear answer: processing until the status check settles it; meanwhile it cannot be sent again.
	fake.sendErr = errors.New("context deadline exceeded")
	if st, err := s.sendWithdrawal(ctx, tenant, refused, "test"); err != nil || st != "processing" {
		t.Fatalf("unclear send: %s %v", st, err)
	}
	if _, err := s.sendWithdrawal(ctx, tenant, refused, "test"); !errors.Is(err, errGatewayBusy) {
		t.Fatalf("a transfer in progress was sent again: %v", err)
	}
	fake.status = "succeeded"
	s.checkWithdrawals(ctx)
	if st, gs := state(refused); st != "paid" || gs != "succeeded" {
		t.Fatalf("status check: %s %s", st, gs)
	}
	if fake.lastRef == "" || fake.lastRef[:2] != "WD" {
		t.Fatalf("reference %q", fake.lastRef)
	}
}

func TestPayoutGatewayOnlyWired(t *testing.T) {
	for _, g := range payoutGateways {
		if g.Ready != (g.Key == "payos") {
			t.Fatalf("%s ready=%v: only payOS is wired", g.Key, g.Ready)
		}
	}
	if bankBIN("VPBank") != "970432" || bankBIN("mbbank") == "" || bankBIN("") != "" {
		t.Fatal("bank BIN lookup")
	}
	if !refusedByGateway(errors.New("API error (status 401, code 01): bad key")) || refusedByGateway(errors.New("API error (status 502, code x): gateway")) {
		t.Fatal("refusal detection")
	}
}
