package server

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Referral codes and managers. Every member has one code (their staff / publisher code; admins can set it to
// the real employee code). Only a TeamLead's or an AM's code is accepted at sign-up; whoever signs up with it
// is managed by that person. Kept in SQLite next to roles, since it decides who looks after whom.

// The roles whose code a newcomer may enter: Server.referralRoles (referral_reward.go) — TeamLead and AM, or every
// member role once Mời CTV is on (owner, 2026-11-07).

// rolesIn: "?, ?, …" for the roles, and the roles as arguments (an empty list matches nothing).
func rolesIn(roles []string) (string, []any) {
	if len(roles) == 0 {
		return "NULL", nil
	}
	args := make([]any, len(roles))
	for i, r := range roles {
		args[i] = r
	}
	return strings.TrimSuffix(strings.Repeat("?, ", len(roles)), ", "), args
}

func (l *liteDB) ensureReferral(ctx context.Context) error {
	_, err := l.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS member_referral_code (
  tenant_user_id TEXT PRIMARY KEY,
  tenant_id TEXT NOT NULL,
  code TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  UNIQUE (tenant_id, code)
);
CREATE TABLE IF NOT EXISTS member_manager (
  tenant_user_id TEXT PRIMARY KEY,
  tenant_id TEXT NOT NULL,
  manager_tenant_user_id TEXT NOT NULL,
  source TEXT NOT NULL,
  created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS member_manager_by_manager ON member_manager(manager_tenant_user_id);`)
	return err
}

// normalizeReferral uppercases and trims; codes are 2–20 of A–Z, 0–9, "-" and "_". Returns "" otherwise.
func normalizeReferral(raw string) string {
	code := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(raw), " ", ""))
	if len(code) < 2 || len(code) > 20 {
		return ""
	}
	for _, c := range code {
		if !(c >= '0' && c <= '9') && !(c >= 'A' && c <= 'Z') && c != '-' && c != '_' {
			return ""
		}
	}
	return code
}

// ReferralCode returns the member's code — their RD employee code — numbering them the first time.
func (l *liteDB) ReferralCode(ctx context.Context, tenant, member uuid.UUID) (string, error) {
	n, err := l.assignMemberNumber(ctx, tenant, member, time.Now())
	return n.RD, err
}

// MemberByReferral finds the member holding one of roles who owns a code inside one tenant.
func (l *liteDB) MemberByReferral(ctx context.Context, tenant uuid.UUID, code string, roles []string) (uuid.UUID, bool, error) {
	if err := l.ensureReferral(ctx); err != nil {
		return uuid.Nil, false, err
	}
	// An invite link's code (member_invite.go) first: it names one TeamLead / AM and cannot be mistyped.
	if id, found, err := l.memberByInvite(ctx, tenant, code, roles); err != nil || found {
		return id, found, err
	}
	in, roleArgs := rolesIn(roles)
	var raw string
	err := l.db.QueryRowContext(ctx, `
SELECT c.tenant_user_id FROM member_referral_code c
WHERE c.tenant_id = ? AND c.code = ? AND EXISTS (
  SELECT 1 FROM user_roles ur JOIN roles r ON r.id = ur.role_id
  WHERE ur.tenant_user_id = c.tenant_user_id AND r.code IN (`+in+`))`, append([]any{tenant.String(), code}, roleArgs...)...).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, false, nil
	}
	if err != nil {
		return uuid.Nil, false, err
	}
	id, err := uuid.Parse(raw)
	return id, err == nil, err
}

// CodesByMember maps member → code for a tenant.
func (l *liteDB) CodesByMember(ctx context.Context, tenant uuid.UUID) (map[uuid.UUID]string, error) {
	if err := l.ensureReferral(ctx); err != nil {
		return nil, err
	}
	rows, err := l.db.QueryContext(ctx, `SELECT tenant_user_id, code FROM member_referral_code WHERE tenant_id = ?`, tenant.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]string{}
	for rows.Next() {
		var id, code string
		if err := rows.Scan(&id, &code); err != nil {
			return nil, err
		}
		if m, err := uuid.Parse(id); err == nil {
			out[m] = code
		}
	}
	return out, rows.Err()
}

// canRefer reports whether the member holds one of roles (those whose code is accepted at sign-up).
func (l *liteDB) canRefer(ctx context.Context, member uuid.UUID, roles []string) bool {
	in, roleArgs := rolesIn(roles)
	var n int
	_ = l.db.QueryRowContext(ctx, `SELECT count(*) FROM user_roles ur JOIN roles r ON r.id = ur.role_id WHERE ur.tenant_user_id = ? AND r.code IN (`+in+`)`,
		append([]any{member.String()}, roleArgs...)...).Scan(&n)
	return n > 0
}

func (l *liteDB) SetManager(ctx context.Context, tenant, member, manager uuid.UUID, source string) error {
	if err := l.ensureReferral(ctx); err != nil {
		return err
	}
	_, err := l.db.ExecContext(ctx, `
INSERT INTO member_manager(tenant_user_id, tenant_id, manager_tenant_user_id, source, created_at) VALUES (?,?,?,?,?)
ON CONFLICT(tenant_user_id) DO UPDATE SET manager_tenant_user_id = excluded.manager_tenant_user_id, source = excluded.source, created_at = excluded.created_at`,
		member.String(), tenant.String(), manager.String(), source, time.Now().Unix())
	return err
}

// Managers maps member → manager for a tenant.
func (l *liteDB) Managers(ctx context.Context, tenant uuid.UUID) (map[uuid.UUID]uuid.UUID, error) {
	if err := l.ensureReferral(ctx); err != nil {
		return nil, err
	}
	rows, err := l.db.QueryContext(ctx, `SELECT tenant_user_id, manager_tenant_user_id FROM member_manager WHERE tenant_id = ?`, tenant.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]uuid.UUID{}
	for rows.Next() {
		var a, b string
		if err := rows.Scan(&a, &b); err != nil {
			return nil, err
		}
		ma, e1 := uuid.Parse(a)
		mb, e2 := uuid.Parse(b)
		if e1 == nil && e2 == nil {
			out[ma] = mb
		}
	}
	return out, rows.Err()
}

type memberName struct {
	Name  string
	Email string
}

// memberNames reads display names for tenant members from Postgres.
func (s *Server) memberNames(ctx context.Context, tenant uuid.UUID) (map[uuid.UUID]memberName, error) {
	rows, err := s.pool.Query(ctx, `SELECT tu.id, u.display_name, u.email FROM tenant_users tu JOIN users u ON u.id = tu.user_id WHERE tu.tenant_id = $1`, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]memberName{}
	for rows.Next() {
		var id uuid.UUID
		var n memberName
		if err := rows.Scan(&id, &n.Name, &n.Email); err != nil {
			return nil, err
		}
		if n.Name == "" {
			n.Name = n.Email
		}
		out[id] = n
	}
	return out, rows.Err()
}

// ---- public: who owns this code (shown under the field on the sign-up form) ----

func (s *Server) lookupReferral(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	cfg, _, open := s.signupOpen(ctx)
	if !open {
		platformhttp.WriteError(w, r, http.StatusForbidden, "signup_disabled", "sign-up is turned off")
		return
	}
	if !signupLimiter.allow("ref:"+platformhttp.ClientIP(r), 40, 10*time.Minute) {
		tooMany(w, r)
		return
	}
	code := normalizeReferral(r.URL.Query().Get("code"))
	tenant, _ := uuid.Parse(cfg.TenantID)
	member, found, err := uuid.Nil, false, error(nil)
	if code != "" {
		member, found, err = s.lite.MemberByReferral(ctx, tenant, code, s.referralRoles(ctx))
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	var name string
	if found {
		err = s.pool.QueryRow(ctx, `SELECT u.display_name FROM tenant_users tu JOIN users u ON u.id = tu.user_id WHERE tu.id = $1 AND tu.status = 'active' AND u.status = 'active'`, member).Scan(&name)
		found = err == nil
	}
	if !found {
		platformhttp.WriteError(w, r, http.StatusNotFound, "referral_unknown", "referral code not found")
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]string{"code": code, "name": name})
}

// ---- member: my code, my link, the people I brought in ----

func (s *Server) myReferral(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tenant := s.tenantOf(r)
	uid, _ := platformhttp.UserID(ctx)
	var member uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT id FROM tenant_users WHERE tenant_id = $1 AND user_id = $2`, tenant, uid).Scan(&member); err != nil {
		writeInternal(w, r, err)
		return
	}
	// Only TeamLead and AM bring people in — or, with Mời CTV on, every member role (owner, 2026-11-07).
	roles := s.referralRoles(ctx)
	if !s.lite.canRefer(ctx, member, roles) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "this role has no referral code")
		return
	}
	code, err := s.lite.ReferralCode(ctx, tenant, member)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	managers, err := s.lite.Managers(ctx, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	names, err := s.memberNames(ctx, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	people := []map[string]string{}
	rewardOn := s.referralOn(ctx)
	referredTotal := 0
	if rewardOn {
		// The people I invited (member_referrals), newest first; the whole list is paged at /account/referral/people.
		list, total, err := s.referralPeople(ctx, tenant, member, 1, 50)
		if err != nil {
			writeInternal(w, r, err)
			return
		}
		for _, p := range list {
			people = append(people, map[string]string{"name": p.Name, "email": p.Email})
		}
		referredTotal = total
	} else {
		for m, mgr := range managers {
			if mgr == member {
				n := names[m]
				people = append(people, map[string]string{"name": n.Name, "email": n.Email})
			}
		}
		referredTotal = len(people)
	}
	var manager any
	if mgr, ok := managers[member]; ok {
		manager = map[string]string{"name": names[mgr].Name, "email": names[mgr].Email}
	}
	cfg, _ := s.signupConfig(ctx)
	// The link carries the member's own employee code (owner, 2026-11-07: "cái đăng ký tài khoản là link phải là mã
	// chứ sao lại là token"), e.g. /signup?ref=RD26001. Old CTV… invite links already handed out keep working
	// (MemberByReferral still reads member_invite); a member without a code yet falls back to the invite code.
	invite, err := s.lite.InviteToken(ctx, tenant, member, false)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	ref := code
	if ref == "" {
		ref = invite
	}
	link := ""
	if cfg.PublicURL != "" && cfg.TenantID == tenant.String() {
		link = cfg.PublicURL + "/signup?ref=" + url.QueryEscape(ref)
	}
	out := map[string]any{
		"code": code, "invite": invite, "link": link, "manager": manager, "referred": people, "referred_total": referredTotal,
		"signup_open": cfg.Enabled, "can_refer": true, "reward": nil,
	}
	if rewardOn {
		// Mời CTV: the MOI-CTV campaign and its tier table, read only (edited on the campaign's Bảng hoa hồng).
		program, err := s.referralProgramView(ctx, tenant)
		if err != nil {
			writeInternal(w, r, err)
			return
		}
		out["reward"] = program
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

// The sales line, top to bottom: HOD → AM → TeamLead → (Publisher, DSA, TSA). Each member is managed by
// someone one step up; the rest of the line above them follows from that person's own manager.

// managerRoleFor is the role a member's direct manager must hold ("" when the role has no manager).
func managerRoleFor(roleCode string) string {
	switch roleCode {
	case "publisher", "dsa", "tsa", "partner":
		return "team_lead"
	case "team_lead":
		return "am"
	case "am":
		return "hod"
	}
	return ""
}

// managerFits: the direct manager is one level up, or — for Publisher / DSA / TSA with no TeamLead — their AM
// (owner, 2026-10-08: "khi k có TL là AM … quản lý").
func managerFits(roleCode, managerCode string) bool {
	want := managerRoleFor(roleCode)
	if want == "" {
		return false
	}
	return managerCode == want || (want == "team_lead" && managerCode == "am")
}

// managerForInvitee: who manages someone who signed up with referrer's code (owner, 2026-11-07). A TeamLead or AM
// manages them; a Publisher / DSA / TSA hands them to their own manager (when that one fits a Publisher); a HOD, or a
// member with no manager, leaves them with nobody — an admin assigns one. Who invited them is kept apart
// (member_referrals), so the reward still goes to the referrer.
func (s *Server) managerForInvitee(ctx context.Context, referrer uuid.UUID) uuid.UUID {
	switch s.lite.memberRoleCode(ctx, referrer) {
	case "team_lead", "am":
		return referrer
	case "publisher", "dsa", "tsa":
		if s.lite.ensureReferral(ctx) != nil {
			return uuid.Nil
		}
		var raw string
		if err := s.lite.db.QueryRowContext(ctx, `SELECT manager_tenant_user_id FROM member_manager WHERE tenant_user_id = ?`, referrer.String()).Scan(&raw); err != nil {
			return uuid.Nil
		}
		mgr, err := uuid.Parse(raw)
		if err != nil || !managerFits("publisher", s.lite.memberRoleCode(ctx, mgr)) {
			return uuid.Nil
		}
		return mgr
	}
	return uuid.Nil
}

// memberRoleCode is the code of the member's (single) role, or "".
func (l *liteDB) memberRoleCode(ctx context.Context, member uuid.UUID) string {
	code, _ := l.readMemberRoleCode(ctx, member)
	return code
}

func (l *liteDB) readMemberRoleCode(ctx context.Context, member uuid.UUID) (string, error) {
	var code string
	err := l.db.QueryRowContext(ctx, `SELECT r.code FROM user_roles ur JOIN roles r ON r.id = ur.role_id WHERE ur.tenant_user_id = ? LIMIT 1`, member.String()).Scan(&code)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return code, err
}

func (l *liteDB) ClearManager(ctx context.Context, member uuid.UUID) error {
	if err := l.ensureReferral(ctx); err != nil {
		return err
	}
	_, err := l.db.ExecContext(ctx, `DELETE FROM member_manager WHERE tenant_user_id = ?`, member.String())
	return err
}

var errWrongManager = errors.New("wrong manager for this role")

// defaultManager: who manages a new member when the form names nobody (owner, 2026-10-28: "user tạo người dùng mới
// là mất luôn TL lẫn AM … AM tạo k auto luôn mà chuyển về k có ai") — the TeamLead / AM / HOD who is creating them
// when that fits the new role, else the head of the team they were put in. uuid.Nil when neither fits.
func (s *Server) defaultManager(r *http.Request, tenant uuid.UUID, roleCode string, group memberGroup) uuid.UUID {
	ctx := r.Context()
	if uid, ok := platformhttp.UserID(ctx); ok {
		var me uuid.UUID
		if s.pool.QueryRow(ctx, `SELECT id FROM tenant_users WHERE tenant_id = $1 AND user_id = $2`, tenant, uid).Scan(&me) == nil && managerFits(roleCode, s.lite.memberRoleCode(ctx, me)) {
			return me
		}
	}
	if head, err := uuid.Parse(group.ManagerID); err == nil && managerFits(roleCode, s.lite.memberRoleCode(ctx, head)) {
		return head
	}
	return uuid.Nil
}

// checkManager validates that manager (a tenant_user_id, may be "") fits a member with roleCode.
func (s *Server) checkManager(ctx context.Context, tenant uuid.UUID, roleCode, manager string) (uuid.UUID, error) {
	if strings.TrimSpace(manager) == "" {
		return uuid.Nil, nil
	}
	want := managerRoleFor(roleCode)
	mid, err := uuid.Parse(manager)
	if err != nil || want == "" {
		return uuid.Nil, errWrongManager
	}
	var n int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM tenant_users WHERE id = $1 AND tenant_id = $2`, mid, tenant).Scan(&n); err != nil {
		return uuid.Nil, err
	}
	managerCode, err := s.lite.readMemberRoleCode(ctx, mid)
	if err != nil {
		return uuid.Nil, err
	}
	if n == 0 || !managerFits(roleCode, managerCode) {
		return uuid.Nil, errWrongManager
	}
	return mid, nil
}
