package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"testing"

	"github.com/google/uuid"

	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// An account made with Google sign-up has no known password until one is set, changed or reset.
func TestPasswordUnknownAfterProviderSignup(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	ctx := context.Background()
	var b [4]byte
	_, _ = rand.Read(b[:])
	email := "sso-" + hex.EncodeToString(b[:]) + "@example.test"
	user, err := s.createMemberAccount(ctx, newMember{Tenant: tenant, Email: email, Name: "Thử SSO", PasswordHash: "x", Phone: "0912345678", Source: "member.signup.google"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM platform_audit_logs WHERE actor_user_id = $1`, user.ID)
		_, _ = s.pool.Exec(ctx, `DELETE FROM audit_logs WHERE actor_user_id = $1`, user.ID)
		_, _ = s.pool.Exec(ctx, `DELETE FROM publishers WHERE lower(email) = lower($1)`, email)
		_, _ = s.pool.Exec(ctx, `DELETE FROM tenant_users WHERE user_id = $1`, user.ID)
		_, _ = s.pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, user.ID)
	})
	if !s.passwordUnknown(ctx, user.ID) {
		t.Fatal("a Google sign-up should have no known password")
	}
	if err := s.q.InsertPlatformAudit(ctx, dbgen.InsertPlatformAuditParams{ActorUserID: pgUUID(user.ID), Action: "auth.password_set", Target: email, Metadata: "{}"}); err != nil {
		t.Fatal(err)
	}
	if s.passwordUnknown(ctx, user.ID) {
		t.Fatal("after setting a password the current one is required again")
	}
	if s.passwordUnknown(ctx, uuid.New()) {
		t.Fatal("an unknown user is not a provider sign-up")
	}
}
