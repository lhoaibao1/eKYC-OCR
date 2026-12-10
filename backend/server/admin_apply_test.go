package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/3rdvn/affiliate-saas/backend/internal/auth"
)

// Sửa được cả hai bên (owner, 2026-12-09): HUB applies Admin's people ops with compare-and-set, once each.

func aaTenant(t *testing.T, s *Server) (uuid.UUID, string) {
	t.Helper()
	ctx := context.Background()
	var b [4]byte
	_, _ = rand.Read(b[:])
	tag := hex.EncodeToString(b[:])
	tenant, plan := uuid.New(), uuid.New()
	slug := "lab-aa-" + tag
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO tenants(id,slug,name,status) VALUES($1,$2,'LAB admin-apply test','active')`, []any{tenant, slug}},
		{`INSERT INTO plans(id,code,name) VALUES($1,$2,'LAB admin-apply test')`, []any{plan, slug}},
		{`INSERT INTO plan_modules(plan_id,module_key) SELECT $1,key FROM modules`, []any{plan}},
		{`INSERT INTO licenses(tenant_id,plan_id,status,starts_at) VALUES($1,$2,'ACTIVE',now()-interval '1 hour')`, []any{tenant, plan}},
	} {
		if _, err := s.pool.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		for _, table := range []string{"outbox", "notifications", "audit_logs", "tenant_users", "licenses"} {
			_, _ = s.pool.Exec(ctx, `DELETE FROM `+table+` WHERE tenant_id=$1`, tenant)
		}
		_, _ = s.pool.Exec(ctx, `DELETE FROM tenants WHERE id=$1`, tenant)
		_, _ = s.pool.Exec(ctx, `DELETE FROM plan_modules WHERE plan_id=$1`, plan)
		_, _ = s.pool.Exec(ctx, `DELETE FROM plans WHERE id=$1`, plan)
	})
	if err := s.lite.ensureFixedRoles(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	return tenant, slug
}

// aaMember: a member with a login; returns the ids and the email.
func aaMember(t *testing.T, s *Server, tenant uuid.UUID, slug, name, role string) (personIDs, string) {
	t.Helper()
	ctx := context.Background()
	n, _ := rand.Int(rand.Reader, big.NewInt(900000))
	var b [4]byte
	_, _ = rand.Read(b[:])
	email := fmt.Sprintf("lab-aa-%s-%s@example.test", strings.ToLower(name), hex.EncodeToString(b[:]))
	id, err := s.CreateMember(ctx, MemberInput{Tenant: slug, Name: "LAB " + name, Email: email, Phone: "0912345678", Role: role, Code: fmt.Sprintf("RD96%06d", n.Int64()+100000)})
	if err != nil {
		t.Fatal(err)
	}
	pub := uuid.MustParse(id)
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM member_profiles WHERE publisher_id = $1`, pub)
		_, _ = s.pool.Exec(ctx, `DELETE FROM publishers WHERE id = $1`, pub)
		_, _ = s.pool.Exec(ctx, `DELETE FROM sessions WHERE user_id IN (SELECT id FROM users WHERE email = $1)`, email)
		_, _ = s.pool.Exec(ctx, `DELETE FROM tenant_users WHERE user_id IN (SELECT id FROM users WHERE email = $1)`, email)
		_, _ = s.pool.Exec(ctx, `DELETE FROM users WHERE email = $1`, email)
	})
	p := s.personBy(ctx, tenant, "publisher", pub)
	if p.User == uuid.Nil || p.Member == uuid.Nil {
		t.Fatalf("member %s has no login", name)
	}
	return p, email
}

func aaRole(t *testing.T, s *Server, tenant uuid.UUID, code string) string {
	t.Helper()
	var id string
	if err := s.lite.db.QueryRow(`SELECT id FROM roles WHERE tenant_id = ? AND code = ?`, tenant.String(), code).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func aaBundle(t *testing.T, made time.Time, ops ...peopleOp) string {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"version": 2, "made_at": made.UTC().Format(time.RFC3339), "ops": ops})
	path := filepath.Join(t.TempDir(), "bundle.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func aaOp(tenant uuid.UUID, op string, key uuid.UUID, before, after any) peopleOp {
	b, _ := json.Marshal(before)
	a, _ := json.Marshal(after)
	return peopleOp{ID: uuid.NewString(), Op: op, Tenant: tenant.String(), Key: key.String(), Before: b, After: a, ActorName: "LAB Admin"}
}

func aaResult(t *testing.T, s *Server, id string) (string, string) {
	t.Helper()
	var result, note string
	if err := s.lite.db.QueryRow(`SELECT result, note FROM admin_applied_ops WHERE op_id = ?`, id).Scan(&result, &note); err != nil {
		t.Fatalf("op %s: %v", id, err)
	}
	return result, note
}

func TestAdminApplyPeopleOps(t *testing.T) {
	s, base, _ := bootSignupServer(t)
	ctx := context.Background()
	tenant, slug := aaTenant(t, s)
	m, email := aaMember(t, s, tenant, slug, "Member", "publisher")
	tl, _ := aaMember(t, s, tenant, slug, "Lead", "team_lead")
	admin, _ := aaMember(t, s, tenant, slug, "Admin", "admin")
	if err := s.recordConsent((&http.Request{}).WithContext(ctx), m.User, consentBank, "test"); err != nil {
		t.Fatal(err)
	}
	apply := func(ops ...peopleOp) []string {
		t.Helper()
		for i := range ops {
			ops[i].Actor = admin.User.String()
			if ops[i].Op == "account" {
				ops[i].Actor = m.User.String()
			}
		}
		lines, err := s.AdminApply(ctx, aaBundle(t, time.Now(), ops...))
		if err != nil {
			t.Fatal(err)
		}
		return lines
	}
	expect := func(op peopleOp, want string) {
		t.Helper()
		if got, note := aaResult(t, s, op.ID); got != want {
			t.Fatalf("%s: %s (%s), want %s", op.Op, got, note, want)
		}
	}

	// A signed-in session of the member, to see the lock end it.
	password := "Test-only-admin-apply-1"
	hash, _ := auth.HashPassword(password)
	if _, err := s.pool.Exec(ctx, `UPDATE users SET password_hash = $1 WHERE id = $2`, hash, m.User); err != nil {
		t.Fatal(err)
	}
	res, err := http.Post(base+"/api/v1/auth/login", "application/json", strings.NewReader(`{"email":"`+email+`","password":"`+password+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("login: %d", res.StatusCode)
	}
	cookies := res.Cookies()
	account := func() int {
		req, _ := http.NewRequest("GET", base+"/api/v1/tenant/account", nil)
		for _, c := range cookies {
			req.AddCookie(c)
		}
		req.Header.Set("X-Tenant-ID", tenant.String())
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if code := account(); code != 200 {
		t.Fatalf("session before the lock: %d", code)
	}

	// lock: applied, the session ends; the same bundle again changes nothing; the same change again is a no-op.
	lock := aaOp(tenant, "lock", m.Publisher, lockState{}, lockState{Locked: true})
	apply(lock)
	expect(lock, "applied")
	var uStatus, pStatus string
	_ = s.pool.QueryRow(ctx, `SELECT u.status, p.status FROM users u, publishers p WHERE u.id = $1 AND p.id = $2`, m.User, m.Publisher).Scan(&uStatus, &pStatus)
	if uStatus != "locked" || pStatus != "disabled" {
		t.Fatalf("lock on HUB: user %s, member %s", uStatus, pStatus)
	}
	if code := account(); code != http.StatusUnauthorized {
		t.Fatalf("session after the lock: %d", code)
	}
	lines, err := s.AdminApply(ctx, aaBundle(t, time.Now(), lock))
	if err != nil || !strings.Contains(lines[0], "đã có 1") {
		t.Fatalf("idempotent re-run: %v %v", lines, err)
	}
	again := aaOp(tenant, "lock", m.Publisher, lockState{}, lockState{Locked: true})
	apply(again)
	if r, note := aaResult(t, s, again.ID); r != "applied" || note != "HUB đã giống" {
		t.Fatalf("no-op: %s %s", r, note)
	}
	unlock := aaOp(tenant, "lock", m.Publisher, lockState{Locked: true}, lockState{})
	apply(unlock)
	expect(unlock, "applied")

	// member: name, email, phone and bank; identity stays.
	if _, err := s.pool.Exec(ctx, `UPDATE member_profiles SET id_number = '012345678901', address = 'HN' WHERE publisher_id = $1`, m.Publisher); err != nil {
		t.Fatal(err)
	}
	cur, err := s.peopleState(ctx, tenant, "member", m.Publisher)
	if err != nil {
		t.Fatal(err)
	}
	var ms memberState
	_ = json.Unmarshal(cur, &ms)
	next := ms
	next.Name, next.Email, next.BankName, next.BankAccountNumber, next.BankAccountName = "LAB Member 2", "new-"+email, "VCB", "0123456789", "LAB MEMBER"
	t.Cleanup(func() { _, _ = s.pool.Exec(ctx, `DELETE FROM users WHERE email = $1`, "new-"+email) })
	mem := aaOp(tenant, "member", m.Publisher, ms, next)
	apply(mem)
	expect(mem, "applied")
	profiles, _ := s.memberProfiles(ctx, []uuid.UUID{m.Publisher})
	if p := profiles[m.Publisher]; p.IDNumber != "012345678901" || p.Address != "HN" || p.BankAccountNumber != "0123456789" {
		t.Fatalf("member profile on HUB: %+v", p)
	}
	var loginEmail, display string
	_ = s.pool.QueryRow(ctx, `SELECT email, display_name FROM users WHERE id = $1`, m.User).Scan(&loginEmail, &display)
	if loginEmail != "new-"+email || display != "LAB Member 2" {
		t.Fatalf("login after member op: %s %s", loginEmail, display)
	}
	// conflict: HUB changed the name meanwhile — HUB wins, nothing written.
	stale := next
	stale.Name = "LAB Somebody"
	other := next
	other.Name = "LAB Member 3"
	conflict := aaOp(tenant, "member", m.Publisher, stale, other)
	apply(conflict)
	expect(conflict, "conflict")
	var name string
	_ = s.pool.QueryRow(ctx, `SELECT name FROM publishers WHERE id = $1`, m.Publisher).Scan(&name)
	if name != "LAB Member 2" {
		t.Fatalf("conflict wrote: %s", name)
	}

	// account: display name and bank on the own account; identity stays.
	acc, _, _ := s.lite.Account(ctx, m.User)
	acc.IDNumber, acc.Address = "012345678901", "HN"
	if err := s.lite.SaveAccount(ctx, m.User, acc); err != nil {
		t.Fatal(err)
	}
	cur, _ = s.peopleState(ctx, tenant, "account", m.User)
	var as accountState
	_ = json.Unmarshal(cur, &as)
	an := as
	an.DisplayName, an.BankName, an.BankAccountNumber, an.BankAccountName = "LAB Own", "ACB", "999888777", "LAB OWN"
	accOp := aaOp(tenant, "account", m.User, as, an)
	apply(accOp)
	expect(accOp, "applied")
	acc, _, _ = s.lite.Account(ctx, m.User)
	if acc.IDNumber != "012345678901" || acc.Address != "HN" || acc.BankAccountNumber != "999888777" {
		t.Fatalf("account on HUB: %+v", acc)
	}

	// roles (as a set) and manager set / clear.
	pubRole, tlRole := aaRole(t, s, tenant, "publisher"), aaRole(t, s, tenant, "team_lead")
	roles := aaOp(tenant, "roles", m.Member, rolesState{Roles: []string{pubRole}}, rolesState{Roles: []string{tlRole}})
	apply(roles)
	expect(roles, "applied")
	if code := s.lite.memberRoleCode(ctx, m.Member); code != "team_lead" {
		t.Fatalf("role on HUB: %s", code)
	}
	back := aaOp(tenant, "roles", m.Member, rolesState{Roles: []string{tlRole}}, rolesState{Roles: []string{pubRole}})
	cur, _ = s.peopleState(ctx, tenant, "manager", m.Member)
	var mgr managerState
	_ = json.Unmarshal(cur, &mgr)
	set := aaOp(tenant, "manager", m.Member, mgr, managerState{Manager: tl.Member.String()})
	apply(back, set)
	expect(back, "applied")
	expect(set, "applied")
	clear := aaOp(tenant, "manager", m.Member, managerState{Manager: tl.Member.String()}, managerState{})
	apply(clear)
	expect(clear, "applied")
	if cur, _ := s.peopleState(ctx, tenant, "manager", m.Member); !sameState(cur, json.RawMessage(`{"manager":""}`)) {
		t.Fatalf("manager after clear: %s", cur)
	}

	// kyc: approve a pending identity (the member record follows), but never one HUB already decided.
	if err := s.lite.ensureKYC(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.lite.db.Exec(`INSERT INTO kyc_request (user_id, tenant_id, status, id_number, full_name, front_file, back_file, note, submitted_at, reviewed_by, reviewed_at)
		VALUES (?,?,'pending','012345678901','LAB','','','',1,'',0)`, m.User.String(), tenant.String()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = s.lite.db.Exec(`DELETE FROM kyc_request WHERE user_id = ?`, m.User.String()) })
	if _, err := s.pool.Exec(ctx, `UPDATE publishers SET status = 'pending' WHERE id = $1`, m.Publisher); err != nil {
		t.Fatal(err)
	}
	approve := aaOp(tenant, "kyc", m.User, kycState{Status: "pending"}, kycState{Status: "approved"})
	reject := aaOp(tenant, "kyc", m.User, kycState{Status: "pending"}, kycState{Status: "rejected", Note: "mờ"})
	apply(approve, reject)
	expect(approve, "applied")
	expect(reject, "conflict") // HUB already approved: the pending guard holds
	_ = s.pool.QueryRow(ctx, `SELECT status FROM publishers WHERE id = $1`, m.Publisher).Scan(&pStatus)
	if k, _, _ := s.lite.KYC(ctx, m.User); k.Status != "approved" || pStatus != "approved" {
		t.Fatalf("kyc on HUB: %s, member %s", k.Status, pStatus)
	}
	// The guard itself: decideKYC refuses what is not pending.
	if _, err := s.decideKYC((&http.Request{}).WithContext(ctx), m.User, "rejected", "x"); err != errKYCNotPending {
		t.Fatalf("decideKYC on an approved identity: %v", err)
	}
	ask := aaOp(tenant, "kyc", m.User, kycState{Status: "approved"}, kycState{Status: "requested", Note: "chụp lại"})
	apply(ask)
	expect(ask, "applied")

	// kyc_exempt grant and revoke.
	grant := aaOp(tenant, "kyc_exempt", m.User, exemptState{}, exemptState{Exempt: true, Note: "nội bộ"})
	apply(grant)
	expect(grant, "applied")
	if !s.lite.kycExempt(ctx, m.User) {
		t.Fatal("exempt not granted")
	}
	revoke := aaOp(tenant, "kyc_exempt", m.User, exemptState{Exempt: true, Note: "nội bộ"}, exemptState{})
	apply(revoke)
	expect(revoke, "applied")
	if s.lite.kycExempt(ctx, m.User) {
		t.Fatal("exempt not revoked")
	}

	// An audit row per applied change.
	var audits int
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE tenant_id = $1 AND action LIKE 'admin_sync.%' AND metadata LIKE '%Admin: LAB Admin%'`, tenant).Scan(&audits)
	if audits < 12 {
		t.Fatalf("audit rows: %d", audits)
	}

	// An old bundle is refused before anything is applied; an op for nobody is a conflict.
	late := aaOp(tenant, "lock", m.Publisher, lockState{}, lockState{Locked: true})
	if _, err := s.AdminApply(ctx, aaBundle(t, time.Now().Add(-10*time.Minute), late)); err == nil {
		t.Fatal("old bundle applied")
	}
	var n int
	_ = s.lite.db.QueryRow(`SELECT count(*) FROM admin_applied_ops WHERE op_id = ?`, late.ID).Scan(&n)
	if n != 0 {
		t.Fatal("old bundle recorded")
	}
	nobody := aaOp(tenant, "lock", uuid.New(), lockState{}, lockState{Locked: true})
	apply(nobody)
	expect(nobody, "conflict")
	// A version-1 bundle has nothing for admin-apply.
	path := filepath.Join(t.TempDir(), "v1.json")
	_ = os.WriteFile(path, []byte(`{"version":1,"made_at":"`+time.Now().UTC().Format(time.RFC3339)+`","tables":{}}`), 0o600)
	if lines, err := s.AdminApply(ctx, path); err != nil || len(lines) != 1 {
		t.Fatalf("v1 bundle: %v %v", lines, err)
	}
}
