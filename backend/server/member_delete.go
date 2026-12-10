package server

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Deleting a member (owner, 2026-09-30) and the softer alternative, locking. A member with orders, clicks,
// commission or payouts is never deleted — that history is money — so the answer there is "lock instead".
// Neither can be used on yourself or on the last admin, and a login that also belongs to another unit is only
// removed from this one.

type memberTarget struct {
	row       dbgen.Publisher
	hasLogin  bool
	member    uuid.UUID // tenant_users.id
	user      uuid.UUID
	role      string
	isSelf    bool
	lastAdmin bool
}

// memberRefusal is why a member cannot be touched: an HTTP status, a machine code and a message.
type memberRefusal struct {
	status    int
	code, msg string
}

// resolveMember finds {id} among this unit's members inside the caller's data scope and checks who may touch it.
func (s *Server) resolveMember(r *http.Request, id uuid.UUID) (memberTarget, *memberRefusal) {
	var t memberTarget
	ctx := r.Context()
	tenant, _ := platformhttp.TenantID(ctx)
	row, err := s.q.GetPublisher(ctx, dbgen.GetPublisherParams{ID: id, TenantID: tenant})
	if isNotFound(err) || (err == nil && !s.dataScope(r).Publisher(row.ID)) {
		return t, &memberRefusal{http.StatusNotFound, "not_found", "member not found"}
	}
	if err != nil {
		return t, &memberRefusal{http.StatusInternalServerError, "internal", "could not read the member"}
	}
	t.row = row
	err = s.pool.QueryRow(ctx, `SELECT tu.id, u.id FROM tenant_users tu JOIN users u ON u.id = tu.user_id WHERE tu.tenant_id = $1 AND u.email = $2`, tenant, row.Email).Scan(&t.member, &t.user)
	if err != nil && !isNotFound(err) {
		return t, &memberRefusal{http.StatusInternalServerError, "internal", "could not read the member login"}
	}
	if err == nil {
		t.hasLogin = true
		t.role, err = s.lite.readMemberRoleCode(ctx, t.member)
		if err != nil {
			return t, &memberRefusal{http.StatusInternalServerError, "internal", "could not read the member role"}
		}
		actor, _ := platformhttp.UserID(ctx)
		t.isSelf = t.user == actor
		if t.role == "admin" {
			var admins int
			if err := s.lite.db.QueryRowContext(ctx, `SELECT count(*) FROM user_roles ur JOIN roles r ON r.id = ur.role_id WHERE r.tenant_id = ? AND r.code = 'admin'`, tenant.String()).Scan(&admins); err != nil {
				return t, &memberRefusal{http.StatusInternalServerError, "internal", "could not count admins"}
			}
			t.lastAdmin = admins <= 1
			if !s.can(r, "rbac.manage") {
				return t, &memberRefusal{http.StatusForbidden, "forbidden", "only people who manage permissions can change an admin"}
			}
		}
		var platform bool
		if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM platform_users WHERE user_id = $1)`, t.user).Scan(&platform); err != nil {
			return t, &memberRefusal{http.StatusInternalServerError, "internal", "could not check system account"}
		}
		if platform {
			return t, &memberRefusal{http.StatusConflict, "conflict", "this is a system account and cannot be changed here"}
		}
	}
	return t, nil
}

// memberTargetFor: the handlers' front door — module licence and permission first, then resolveMember.
func (s *Server) memberTargetFor(w http.ResponseWriter, r *http.Request) (memberTarget, bool) {
	if !s.allow(w, r, "publishers", "publishers.manage") {
		return memberTarget{}, false
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return memberTarget{}, false
	}
	t, refusal := s.resolveMember(r, id)
	if refusal != nil {
		platformhttp.WriteError(w, r, refusal.status, refusal.code, refusal.msg)
		return t, false
	}
	return t, true
}

// memberHistory counts what a member has on record that must be kept.
func (s *Server) memberHistory(ctx context.Context, publisher uuid.UUID) int {
	var n int
	_ = s.pool.QueryRow(ctx, `
SELECT (SELECT count(*) FROM clicks WHERE publisher_id = $1) + (SELECT count(*) FROM conversions WHERE publisher_id = $1)
     + (SELECT count(*) FROM earnings WHERE publisher_id = $1) + (SELECT count(*) FROM ledger_entries WHERE publisher_id = $1)
     + (SELECT count(*) FROM payouts WHERE publisher_id = $1)`, publisher).Scan(&n)
	// Links live in SQLite (tracking_links.go).
	if s.lite.ensureTrackingLinks(ctx) == nil {
		var links int
		_ = s.lite.db.QueryRowContext(ctx, `SELECT count(*) FROM tracking_link WHERE publisher_id = ?`, publisher.String()).Scan(&links)
		n += links
	}
	return n
}

// deletePublisher: DELETE /publishers/{id}.
func (s *Server) deletePublisher(w http.ResponseWriter, r *http.Request) {
	t, ok := s.memberTargetFor(w, r)
	if !ok {
		return
	}
	if refusal := s.removeMember(r, t); refusal != nil {
		platformhttp.WriteError(w, r, refusal.status, refusal.code, refusal.msg)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]bool{"deleted": true})
}

// removeMember deletes a member: the record, the login (unless it also belongs to another unit) and everything
// the access database and the disk hold about them.
func (s *Server) removeMember(r *http.Request, t memberTarget) *memberRefusal {
	ctx := r.Context()
	tenant, _ := platformhttp.TenantID(ctx)
	internal := &memberRefusal{http.StatusInternalServerError, "internal", "could not delete the member"}
	if t.isSelf {
		return &memberRefusal{http.StatusConflict, "self", "you cannot delete your own account"}
	}
	if t.lastAdmin {
		return &memberRefusal{http.StatusConflict, "last_admin", "cannot delete the last admin"}
	}
	if s.memberHistory(ctx, t.row.ID) > 0 {
		return &memberRefusal{http.StatusConflict, "has_data", "this member has orders, clicks, commission or payouts on record — lock the account instead"}
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return internal
	}
	defer tx.Rollback(ctx)
	actor, _ := platformhttp.UserID(ctx)
	if err := s.q.WithTx(tx).InsertTenantAudit(ctx, dbgen.InsertTenantAuditParams{
		TenantID: tenant, ActorUserID: pgUUID(actor), Action: "member.delete", Target: t.row.Email,
		Metadata: `{"role":"` + t.role + `"}`, RequestID: platformhttp.RequestID(ctx),
	}); err != nil {
		return internal
	}
	if _, err := tx.Exec(ctx, `DELETE FROM publishers WHERE id = $1 AND tenant_id = $2`, t.row.ID, tenant); err != nil {
		return internal
	}
	// Mời CTV: the invitations they made or came in by go with them (an inviter who is gone gets no order);
	// referral_rewards rows stay with the MOI-CTV orders already made.
	if t.hasLogin {
		if _, err := tx.Exec(ctx, `DELETE FROM member_referrals WHERE tenant_id = $1 AND (invitee_member_id = $2 OR referrer_member_id = $2)`, tenant, t.member); err != nil {
			return internal
		}
	}
	removeUser := false
	if t.hasLogin {
		var elsewhere bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM tenant_users WHERE user_id = $1 AND tenant_id <> $2)`, t.user, tenant).Scan(&elsewhere); err != nil {
			return internal
		}
		if elsewhere { // the login lives on in its other unit
			_, err = tx.Exec(ctx, `DELETE FROM tenant_users WHERE id = $1 AND tenant_id = $2`, t.member, tenant)
		} else {
			removeUser = true
			_, err = tx.Exec(ctx, `DELETE FROM users WHERE id = $1`, t.user)
		}
		if err != nil {
			return internal
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return internal
	}
	if t.hasLogin {
		s.forgetMember(ctx, tenant, t.member, t.user, t.row.Email, removeUser)
	}
	return nil
}

// forgetMember removes what the access database (SQLite) and the disk hold about a member who is gone.
func (s *Server) forgetMember(ctx context.Context, tenant, member, user uuid.UUID, email string, wholeUser bool) {
	l := s.lite
	m := member.String()
	for _, q := range []string{
		`DELETE FROM user_roles WHERE tenant_user_id = ?`,
		`DELETE FROM user_permission_overrides WHERE tenant_user_id = ?`,
		`DELETE FROM member_number WHERE tenant_user_id = ?`,
		`DELETE FROM member_referral_code WHERE tenant_user_id = ?`,
		`DELETE FROM member_manager WHERE tenant_user_id = ? OR manager_tenant_user_id = ?`,
	} {
		args := []any{m}
		if q == `DELETE FROM member_manager WHERE tenant_user_id = ? OR manager_tenant_user_id = ?` {
			args = append(args, m)
		}
		_, _ = l.db.ExecContext(ctx, q, args...)
	}
	_, _ = l.db.ExecContext(ctx, `UPDATE member_group SET manager_member_id = '' WHERE manager_member_id = ?`, m)
	if !wholeUser {
		return
	}
	u := user.String()
	if k, found, _ := l.KYC(ctx, user); found {
		for _, name := range k.files {
			if name != "" {
				s.deleteFile(ctx, areaKYC, name)
			}
		}
	}
	for _, q := range []string{
		`DELETE FROM kyc_request WHERE user_id = ?`, `DELETE FROM kyc_handoff WHERE user_id = ?`, `DELETE FROM kyc_session WHERE user_id = ?`,
		`DELETE FROM kyc_challenge WHERE user_id = ?`, `DELETE FROM user_profiles WHERE user_id = ?`, `DELETE FROM user_api_keys WHERE user_id = ?`,
		`DELETE FROM oauth_identity WHERE user_id = ?`, `DELETE FROM password_reset WHERE user_id = ?`, `DELETE FROM email_change WHERE user_id = ?`,
		`DELETE FROM user_totp WHERE user_id = ?`, `DELETE FROM kyc_exempt WHERE user_id = ?`, `DELETE FROM user_ui_pref WHERE user_id = ?`, `DELETE FROM user_table_columns WHERE user_id = ?`, `DELETE FROM zalo_bot_link WHERE user_id = ?`, `DELETE FROM zalo_bot_code WHERE user_id = ?`, `DELETE FROM user_recovery WHERE user_id = ?`, `DELETE FROM login_ticket WHERE user_id = ?`,
	} {
		_, _ = l.db.ExecContext(ctx, q, u)
	}
	_, _ = l.db.ExecContext(ctx, `DELETE FROM signup_pending WHERE email = ?`, email)
	s.deleteFile(ctx, areaAvatars, user.String()+".jpg")
}

// setMemberAccess: PUT /publishers/{id}/access {locked} — lock or unlock the login. Locking ends every open
// session, marks the member disabled and keeps all their history.
func (s *Server) setMemberAccess(w http.ResponseWriter, r *http.Request) {
	t, ok := s.memberTargetFor(w, r)
	if !ok {
		return
	}
	var body struct {
		Locked bool `json:"locked"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	if refusal := s.applyMemberLock(r, t, body.Locked); refusal != nil {
		platformhttp.WriteError(w, r, refusal.status, refusal.code, refusal.msg)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]bool{"locked": body.Locked})
}

func (s *Server) applyMemberLock(r *http.Request, t memberTarget, locked bool) *memberRefusal {
	ctx := r.Context()
	tenant, _ := platformhttp.TenantID(ctx)
	if locked && (t.isSelf || t.lastAdmin) {
		return &memberRefusal{http.StatusConflict, "conflict", "you cannot lock your own account or the last admin"}
	}
	internal := &memberRefusal{http.StatusInternalServerError, "internal", "could not update member access"}
	status, publisherStatus, action := "locked", "disabled", "member.lock"
	if !locked {
		status, publisherStatus, action = "active", "pending", "member.unlock"
		if t.hasLogin {
			k, _, err := s.lite.KYC(ctx, t.user)
			if err != nil {
				return internal
			}
			if k.Status == "approved" {
				publisherStatus = "approved"
			}
		}
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return internal
	}
	defer tx.Rollback(ctx)
	if t.hasLogin {
		if _, err := tx.Exec(ctx, `UPDATE users SET status=$1, updated_at=now() WHERE id=$2`, status, t.user); err != nil {
			return internal
		}
		if locked {
			if _, err := tx.Exec(ctx, `UPDATE sessions SET revoked_at=now() WHERE user_id=$1 AND revoked_at IS NULL`, t.user); err != nil {
				return internal
			}
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE publishers SET status=$3, updated_at=now() WHERE id=$1 AND tenant_id=$2`, t.row.ID, tenant, publisherStatus); err != nil {
		return internal
	}
	actor, _ := platformhttp.UserID(ctx)
	if err := s.q.WithTx(tx).InsertTenantAudit(ctx, dbgen.InsertTenantAuditParams{TenantID: tenant, ActorUserID: pgUUID(actor), Action: action, Target: t.row.Email, Metadata: "{}", RequestID: platformhttp.RequestID(ctx)}); err != nil {
		return internal
	}
	if err := tx.Commit(ctx); err != nil {
		return internal
	}
	return nil
}
