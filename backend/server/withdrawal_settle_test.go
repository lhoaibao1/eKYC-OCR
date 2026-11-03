package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math/big"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
)

// Review 2026-11-02: a withdrawal is settled by exactly one path — manual, a payment order, or the gateway.

type settleFixture struct {
	s      *Server
	tenant uuid.UUID
	pub    uuid.UUID
}

func newSettleFixture(t *testing.T) settleFixture {
	t.Helper()
	s, _, tenant := bootSignupServer(t)
	ctx := context.Background()
	if err := s.lite.ensureFixedRoles(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	s.ensureWallet(ctx)
	s.ensureFinance(ctx)
	s.ensurePayoutGatewayColumns(ctx)
	var slug string
	if err := s.pool.QueryRow(ctx, `SELECT slug FROM tenants WHERE id = $1`, tenant).Scan(&slug); err != nil {
		t.Fatal(err)
	}
	var b [4]byte
	_, _ = rand.Read(b[:])
	tag := hex.EncodeToString(b[:])
	n, _ := rand.Int(rand.Reader, big.NewInt(900000))
	email := "settle-" + tag + "@example.test"
	id, err := s.CreateMember(ctx, MemberInput{Tenant: slug, Name: "Settle Thử", Email: email, Phone: "0912345678", Role: "publisher", Code: fmt.Sprintf("RD97%06d", n.Int64()+100000)})
	if err != nil {
		t.Fatal(err)
	}
	pub := uuid.MustParse(id)
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM payment_order_lines WHERE publisher_id = $1`, pub)
		_, _ = s.pool.Exec(ctx, `DELETE FROM payment_orders WHERE tenant_id = $1 AND code LIKE 'TEST-%'`, tenant)
		_, _ = s.pool.Exec(ctx, `DELETE FROM withdrawals WHERE publisher_id = $1`, pub)
		_, _ = s.pool.Exec(ctx, `DELETE FROM member_profiles WHERE publisher_id = $1`, pub)
		_, _ = s.pool.Exec(ctx, `DELETE FROM publishers WHERE id = $1`, pub)
		_, _ = s.pool.Exec(ctx, `DELETE FROM audit_logs WHERE actor_user_id IN (SELECT id FROM users WHERE email = $1)`, email)
		_, _ = s.pool.Exec(ctx, `DELETE FROM tenant_users WHERE user_id IN (SELECT id FROM users WHERE email = $1)`, email)
		_, _ = s.pool.Exec(ctx, `DELETE FROM users WHERE email = $1`, email)
	})
	return settleFixture{s, tenant, pub}
}

func (f settleFixture) withdrawal(t *testing.T) withdrawalView {
	t.Helper()
	var id uuid.UUID
	if err := f.s.pool.QueryRow(context.Background(), `INSERT INTO withdrawals (tenant_id, publisher_id, amount, status, bank_name, bank_account_number, bank_account_name)
VALUES ($1, $2, 500000, 'pending', 'Vietcombank', '0123456789', 'SETTLE THU') RETURNING id`, f.tenant, f.pub).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return withdrawalView{ID: id, Publisher: f.pub, Amount: 500000, Net: 500000}
}

func (f settleFixture) onOrder(t *testing.T, v withdrawalView) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	var order uuid.UUID
	if err := f.s.pool.QueryRow(ctx, `INSERT INTO payment_orders (tenant_id, code, status) VALUES ($1, $2, 'approved') RETURNING id`, f.tenant, "TEST-"+uuid.NewString()[:8]).Scan(&order); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.pool.Exec(ctx, `INSERT INTO payment_order_lines (order_id, withdrawal_id, publisher_id, amount) VALUES ($1, $2, $3, $4)`, order, v.ID, f.pub, v.Amount); err != nil {
		t.Fatal(err)
	}
	return order
}

func TestSettleWithdrawalGuards(t *testing.T) {
	f := newSettleFixture(t)
	ctx := context.Background()

	// On an open payment-order line: the manual path may not settle it, the order's own path may.
	v := f.withdrawal(t)
	f.onOrder(t, v)
	if done, err := f.s.settleWithdrawal(ctx, f.tenant, uuid.Nil, v, "paid", "tay", ""); err != nil || done {
		t.Fatalf("manual settle of a request on an order: done=%v err=%v", done, err)
	}
	tx, _ := f.s.pool.Begin(ctx)
	done, err := f.s.settleWithdrawalTx(ctx, tx, f.tenant, uuid.Nil, v, "paid", "lệnh chi", true)
	if err != nil || !done {
		t.Fatalf("settle through its own order: done=%v err=%v", done, err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	// Already paid: nothing more happens.
	if done, _ := f.s.settleWithdrawal(ctx, f.tenant, uuid.Nil, v, "paid", "lần hai", ""); done {
		t.Fatal("a paid request was settled twice")
	}

	// The gateway has it: nobody else settles it.
	g := f.withdrawal(t)
	if _, err := f.s.pool.Exec(ctx, `UPDATE withdrawals SET gateway_state = 'processing' WHERE id = $1`, g.ID); err != nil {
		t.Fatal(err)
	}
	if done, _ := f.s.settleWithdrawal(ctx, f.tenant, uuid.Nil, g, "paid", "tay", ""); done {
		t.Fatal("a request being sent by the gateway was settled by hand")
	}
}

func TestSettleWithdrawalOnlyOnceUnderRace(t *testing.T) {
	f := newSettleFixture(t)
	ctx := context.Background()
	v := f.withdrawal(t)
	var wins atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if done, err := f.s.settleWithdrawal(ctx, f.tenant, uuid.Nil, v, "paid", "đua", ""); err == nil && done {
				wins.Add(1)
			}
		}()
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatalf("%d settles won, want exactly 1", wins.Load())
	}
}

// A request is either taken onto an order or settled by hand, never both (the row lock queues them).
func TestOrderLineVersusManualSettle(t *testing.T) {
	f := newSettleFixture(t)
	ctx := context.Background()
	for i := 0; i < 20; i++ {
		v := f.withdrawal(t)
		var order uuid.UUID
		if err := f.s.pool.QueryRow(ctx, `INSERT INTO payment_orders (tenant_id, code, status) VALUES ($1, $2, 'draft') RETURNING id`, f.tenant, "TEST-"+uuid.NewString()[:8]).Scan(&order); err != nil {
			t.Fatal(err)
		}
		var manual, ordered bool
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			manual, _ = f.s.settleWithdrawal(ctx, f.tenant, uuid.Nil, v, "paid", "tay", "")
		}()
		go func() {
			defer wg.Done()
			// What createPaymentOrder does: lock the row, then test and insert in later statements.
			tx, err := f.s.pool.Begin(ctx)
			if err != nil {
				return
			}
			defer tx.Rollback(ctx)
			if _, err := tx.Exec(ctx, `SELECT id FROM withdrawals WHERE id = ANY($1) ORDER BY id FOR UPDATE`, []uuid.UUID{v.ID}); err != nil {
				return
			}
			tag, err := tx.Exec(ctx, `INSERT INTO payment_order_lines (order_id, withdrawal_id, publisher_id, amount)
SELECT $1, w.id, w.publisher_id, w.amount FROM withdrawals w WHERE w.id = $2 AND w.status = 'pending' AND w.gateway_state IN ('', 'failed')
  AND NOT EXISTS (SELECT 1 FROM payment_order_lines l WHERE l.withdrawal_id = w.id AND l.open)`, order, v.ID)
			if err == nil && tag.RowsAffected() == 1 && tx.Commit(ctx) == nil {
				ordered = true
			}
		}()
		wg.Wait()
		if manual && ordered {
			t.Fatalf("round %d: the request was settled by hand AND put on an order", i)
		}
	}
}
