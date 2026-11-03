package server

import (
	"net/http"
	"strings"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// POST /publishers/{id}/resend-mail — Gửi lại email (owner, 2026-10-07: admins had no way to send it again). What
// is sent depends on where the person is:
//   - sign-up not confirmed yet: the confirmation link again;
//   - an account that has never signed in: the welcome mail with a new first password;
//   - an account already used: a link to set a new password (their current one is not touched).
func (s *Server) resendMemberMail(w http.ResponseWriter, r *http.Request) {
	t, ok := s.memberTargetFor(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	email := strings.ToLower(strings.TrimSpace(t.row.Email))
	kind := ""
	switch {
	case !t.hasLogin:
		cfg, mailCfg, open := s.signupOpen(ctx)
		p, found, err := s.lite.PendingByEmail(ctx, email)
		if err != nil {
			writeInternal(w, r, err)
			return
		}
		if !found || !open {
			platformhttp.WriteError(w, r, http.StatusConflict, "no_login", "thành viên này chưa có tài khoản và không có đăng ký nào đang chờ xác nhận")
			return
		}
		token, err := newToken()
		if err != nil {
			writeInternal(w, r, err)
			return
		}
		if err := s.lite.RenewPendingToken(ctx, email, tokenHex(token)); err != nil {
			writeInternal(w, r, err)
			return
		}
		s.sendVerification(mailCfg, cfg, s.loadAppearance(ctx).ProductName, email, p.DisplayName, token)
		kind = "verify"
	default:
		var used int
		_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM sessions WHERE user_id = $1`, t.user).Scan(&used)
		if used == 0 {
			var slug string
			if err := s.pool.QueryRow(ctx, `SELECT slug FROM tenants WHERE id = $1`, t.row.TenantID).Scan(&slug); err != nil {
				writeInternal(w, r, err)
				return
			}
			if err := s.WelcomeMember(ctx, slug, email); err != nil {
				platformhttp.WriteError(w, r, http.StatusBadGateway, "mail", "không gửi được email: "+err.Error())
				return
			}
			kind = "welcome"
		} else {
			if err := s.sendInvite(ctx, t.user, email, t.row.Name); err != nil {
				platformhttp.WriteError(w, r, http.StatusBadGateway, "mail", "không gửi được email: "+err.Error())
				return
			}
			kind = "set_password"
		}
	}
	actor, _ := platformhttp.UserID(ctx)
	_ = s.q.InsertTenantAudit(ctx, dbgen.InsertTenantAuditParams{
		TenantID: t.row.TenantID, ActorUserID: pgUUID(actor), Action: "member.resend_mail", Target: email,
		Metadata: `{"kind":"` + kind + `"}`, RequestID: platformhttp.RequestID(ctx),
	})
	platformhttp.WriteData(w, http.StatusOK, map[string]string{"sent": kind, "email": email})
}
