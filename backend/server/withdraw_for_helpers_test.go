package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math/big"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// Test unit and members for TestWithdrawForHTTP (ported from the Network Lab helpers labTenant / labMember).
func wfTenant(t *testing.T, s *Server) (uuid.UUID, string, string) {
	t.Helper()
	ctx := context.Background()
	var b [4]byte
	_, _ = rand.Read(b[:])
	tag := hex.EncodeToString(b[:])
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	tenant, plan := uuid.New(), uuid.New()
	slug := "wf-test-" + tag
	exec(`INSERT INTO tenants(id,slug,name,status) VALUES($1,$2,'WF test','active')`, tenant, slug)
	exec(`INSERT INTO plans(id,code,name) VALUES($1,$2,'WF test')`, plan, slug)
	exec(`INSERT INTO plan_modules(plan_id,module_key) SELECT $1,key FROM modules`, plan)
	exec(`INSERT INTO licenses(tenant_id,plan_id,status,starts_at) VALUES($1,$2,'ACTIVE',now()-interval '1 hour')`, tenant, plan)
	t.Cleanup(func() {
		for _, table := range []string{"outbox", "conversion_status_history", "conversion_assignments", "notifications", "audit_logs", "tenant_users", "licenses"} {
			_, _ = s.pool.Exec(ctx, `DELETE FROM `+table+` WHERE tenant_id=$1`, tenant)
		}
		_, _ = s.pool.Exec(ctx, `DELETE FROM tenants WHERE id=$1`, tenant)
		_, _ = s.pool.Exec(ctx, `DELETE FROM plan_modules WHERE plan_id=$1`, plan)
		_, _ = s.pool.Exec(ctx, `DELETE FROM plans WHERE id=$1`, plan)
	})
	if err := s.lite.ensureFixedRoles(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	return tenant, slug, tag
}

func wfMember(t *testing.T, s *Server, slug, tag, name, role string) (uuid.UUID, string) {
	t.Helper()
	ctx := context.Background()
	n, _ := rand.Int(rand.Reader, big.NewInt(900000))
	email := fmt.Sprintf("wf-%s-%s@example.test", strings.ToLower(name), tag)
	id, err := s.CreateMember(ctx, MemberInput{Tenant: slug, Name: "WF " + name, Email: email, Phone: "0912345678", Role: role, Code: fmt.Sprintf("RD95%06d", n.Int64()+100000)})
	if err != nil {
		t.Fatal(err)
	}
	pub := uuid.MustParse(id)
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM member_profiles WHERE publisher_id = $1`, pub)
		_, _ = s.pool.Exec(ctx, `DELETE FROM publishers WHERE id = $1`, pub)
		_, _ = s.pool.Exec(ctx, `DELETE FROM sessions WHERE user_id IN (SELECT id FROM users WHERE email = $1)`, email)
		_, _ = s.pool.Exec(ctx, `DELETE FROM audit_logs WHERE actor_user_id IN (SELECT id FROM users WHERE email = $1)`, email)
		_, _ = s.pool.Exec(ctx, `DELETE FROM tenant_users WHERE user_id IN (SELECT id FROM users WHERE email = $1)`, email)
		_, _ = s.pool.Exec(ctx, `DELETE FROM users WHERE email = $1`, email)
	})
	return pub, email
}
