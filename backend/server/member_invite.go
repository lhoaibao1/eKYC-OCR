package server

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Link mời CTV (owner, 2026-10-28: "thêm 1 kiểu đường link chia sẻ CTV … tự động sinh ra token/mã để map về đúng
// nhánh đó không bị nhầm"). Every TeamLead / AM has one random invite code; whoever signs up through their link —
// by email or Google / Microsoft — is put under them. It works wherever a referral code is accepted
// (MemberByReferral), so nobody has to type an employee code. "Tạo link mới" retires the old code.
// SQLite member_invite, next to member_manager.

// inviteAlphabet leaves out 0/O and 1/I/L, so a code read aloud or copied by hand stays right.
const inviteAlphabet = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"

func (l *liteDB) ensureInvite(ctx context.Context) error {
	_, err := l.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS member_invite (
  token TEXT PRIMARY KEY,
  tenant_id TEXT NOT NULL,
  tenant_user_id TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  retired_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS member_invite_by_member ON member_invite(tenant_user_id, retired_at);`)
	return err
}

func newInviteToken() (string, error) {
	b := make([]byte, 10)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	out := make([]byte, len(b))
	for i, v := range b {
		out[i] = inviteAlphabet[int(v)%len(inviteAlphabet)]
	}
	return "CTV" + string(out), nil
}

// InviteToken: the member's live invite code, made the first time (or after a rotate).
func (l *liteDB) InviteToken(ctx context.Context, tenant, member uuid.UUID, rotate bool) (string, error) {
	if err := l.ensureInvite(ctx); err != nil {
		return "", err
	}
	now := time.Now().Unix()
	if rotate {
		if _, err := l.db.ExecContext(ctx, `UPDATE member_invite SET retired_at = ? WHERE tenant_user_id = ? AND retired_at = 0`, now, member.String()); err != nil {
			return "", err
		}
	} else {
		var token string
		err := l.db.QueryRowContext(ctx, `SELECT token FROM member_invite WHERE tenant_user_id = ? AND retired_at = 0 ORDER BY created_at DESC LIMIT 1`, member.String()).Scan(&token)
		if err == nil {
			return token, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
	}
	for range 5 {
		token, err := newInviteToken()
		if err != nil {
			return "", err
		}
		if _, err := l.db.ExecContext(ctx, `INSERT INTO member_invite(token, tenant_id, tenant_user_id, created_at) VALUES (?,?,?,?)`, token, tenant.String(), member.String(), now); err == nil {
			return token, nil
		}
	}
	return "", errors.New("could not make an invite code")
}

// memberByInvite: the member behind a live invite code, if they still hold one of roles.
func (l *liteDB) memberByInvite(ctx context.Context, tenant uuid.UUID, token string, roles []string) (uuid.UUID, bool, error) {
	if err := l.ensureInvite(ctx); err != nil {
		return uuid.Nil, false, err
	}
	in, roleArgs := rolesIn(roles)
	var raw string
	err := l.db.QueryRowContext(ctx, `
SELECT i.tenant_user_id FROM member_invite i
WHERE i.tenant_id = ? AND i.token = ? AND i.retired_at = 0 AND EXISTS (
  SELECT 1 FROM user_roles ur JOIN roles r ON r.id = ur.role_id
  WHERE ur.tenant_user_id = i.tenant_user_id AND r.code IN (`+in+`))`, append([]any{tenant.String(), token}, roleArgs...)...).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, false, nil
	}
	if err != nil {
		return uuid.Nil, false, err
	}
	id, err := uuid.Parse(raw)
	return id, err == nil, err
}

// POST /account/referral/invite — a new invite code for the signed-in member who may invite (TeamLead / AM, or any
// member role with Mời CTV on); the old link stops working.
func (s *Server) rotateMyInvite(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tenant := s.tenantOf(r)
	uid, _ := platformhttp.UserID(ctx)
	var member uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT id FROM tenant_users WHERE tenant_id = $1 AND user_id = $2`, tenant, uid).Scan(&member); err != nil {
		writeInternal(w, r, err)
		return
	}
	if !s.lite.canRefer(ctx, member, s.referralRoles(ctx)) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "this role has no invite link")
		return
	}
	if _, err := s.lite.InviteToken(ctx, tenant, member, true); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.myReferral(w, r)
}
