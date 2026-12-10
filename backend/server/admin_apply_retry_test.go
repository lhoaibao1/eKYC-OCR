package server

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

// A database error between receiving and applying an op leaves the whole remaining sequence open.
// A failed acknowledgement after the mutation keeps a single audit entry when the sender replays it.
func TestAdminApplyRetriesInOrder(t *testing.T) {
	s, _, _ := bootSignupServer(t)
	ctx := context.Background()
	tenant, slug := aaTenant(t, s)
	admin, _ := aaMember(t, s, tenant, slug, "Admin", "admin")
	m, _ := aaMember(t, s, tenant, slug, "Member", "publisher")
	grant := aaOp(tenant, "kyc_exempt", m.User, exemptState{}, exemptState{Exempt: true, Note: "test"})
	revoke := aaOp(tenant, "kyc_exempt", m.User, exemptState{Exempt: true, Note: "test"}, exemptState{})
	grant.Actor, revoke.Actor = admin.User.String(), admin.User.String()
	bundle := aaBundle(t, time.Now(), grant, revoke)

	execLite := func(q string) {
		t.Helper()
		if _, err := s.lite.db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	receipts := func() int {
		t.Helper()
		var n int
		if err := s.lite.db.QueryRowContext(ctx, `SELECT count(*) FROM admin_applied_ops WHERE op_id IN (?,?)`, grant.ID, revoke.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if err := s.lite.ensureKYCExempt(ctx); err != nil {
		t.Fatal(err)
	}
	execLite(`CREATE TRIGGER fail_grant BEFORE INSERT ON kyc_exempt BEGIN SELECT RAISE(ABORT,'test write failure'); END`)
	if _, err := s.AdminApply(ctx, bundle); err == nil || receipts() != 0 {
		t.Fatalf("write failure must leave both ops pending: %v", err)
	}
	execLite(`DROP TRIGGER fail_grant`)
	execLite(`CREATE TRIGGER fail_receipt BEFORE INSERT ON admin_applied_ops BEGIN SELECT RAISE(ABORT,'test receipt failure'); END`)
	if _, err := s.AdminApply(ctx, bundle); err == nil || receipts() != 0 || !s.lite.kycExempt(ctx, m.User) {
		t.Fatalf("receipt failure must retain the applied grant and leave the revoke pending: %v", err)
	}
	execLite(`DROP TRIGGER fail_receipt`)
	// A HUB operator revokes the exemption while the sender waits for its receipt.
	// Replaying the acknowledged grant must preserve that edit.
	if _, err := s.lite.db.ExecContext(ctx, `DELETE FROM kyc_exempt WHERE user_id=?`, m.User.String()); err != nil {
		t.Fatal(err)
	}
	execLite(`CREATE TRIGGER fail_reapply BEFORE INSERT ON kyc_exempt BEGIN SELECT RAISE(ABORT,'duplicate grant'); END`)
	if _, err := s.AdminApply(ctx, bundle); err != nil {
		t.Fatal(err)
	}
	for _, op := range []peopleOp{grant, revoke} {
		if result, note := aaResult(t, s, op.ID); result != "applied" {
			t.Fatalf("retry %s: %s %s", op.Op, result, note)
		}
		var n int
		if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND actor_user_id=$2 AND request_id=$3`, tenant, admin.User, "admin-apply:"+op.ID).Scan(&n); err != nil || n != 1 {
			t.Fatalf("expected one audit for %s, got %d: %v", op.ID, n, err)
		}
	}
	if s.lite.kycExempt(ctx, m.User) {
		t.Fatal("revoke was lost")
	}
}

func TestAdminApplyBundleLimits(t *testing.T) {
	s, _, _ := bootSignupServer(t)
	ctx := context.Background()
	op := aaOp(uuid.New(), "unknown", uuid.New(), lockState{}, lockState{Locked: true})
	if _, err := s.AdminApply(ctx, aaBundle(t, time.Now(), make([]peopleOp, adminApplyMaxOps+1)...)); err == nil {
		t.Fatal("oversized bundle accepted")
	}
	if _, err := s.AdminApply(ctx, aaBundle(t, time.Now(), op)); err != nil {
		t.Fatal(err)
	}
	if result, _ := aaResult(t, s, op.ID); result != "conflict" {
		t.Fatalf("unknown operation: %s", result)
	}
}
