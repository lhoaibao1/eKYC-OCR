package server

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/google/uuid"

	"github.com/3rdvn/affiliate-saas/backend/internal/auth"
	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Forgotten password by email: a one-hour, single-use link. Asking never reveals whether an address has an
// account. Setting the new password signs out every other session of that user.

const resetTTL = time.Hour

func (l *liteDB) ensureReset(ctx context.Context) error {
	_, err := l.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS password_reset (
  token_hash TEXT PRIMARY KEY,
  user_id TEXT NOT NULL,
  expires_at INTEGER NOT NULL,
  created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS password_reset_user ON password_reset(user_id);`)
	return err
}

// SaveReset replaces any earlier link for the user, so only the newest email works.
func (l *liteDB) SaveReset(ctx context.Context, user uuid.UUID, tokenHash string, ttl time.Duration) error {
	if err := l.ensureReset(ctx); err != nil {
		return err
	}
	now := time.Now()
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM password_reset WHERE user_id = ? OR expires_at <= ?`, user.String(), now.Unix()); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO password_reset(token_hash, user_id, expires_at, created_at) VALUES (?,?,?,?)`,
		tokenHash, user.String(), now.Add(ttl).Unix(), now.Unix()); err != nil {
		return err
	}
	return tx.Commit()
}

func (l *liteDB) ResetUser(ctx context.Context, tokenHash string) (uuid.UUID, bool, error) {
	if err := l.ensureReset(ctx); err != nil {
		return uuid.Nil, false, err
	}
	var raw string
	err := l.db.QueryRowContext(ctx, `SELECT user_id FROM password_reset WHERE token_hash = ? AND expires_at > ?`, tokenHash, time.Now().Unix()).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, false, nil
	}
	if err != nil {
		return uuid.Nil, false, err
	}
	id, err := uuid.Parse(raw)
	return id, err == nil, err
}

func (l *liteDB) ClearResets(ctx context.Context, user uuid.UUID) error {
	_, err := l.db.ExecContext(ctx, `DELETE FROM password_reset WHERE user_id = ?`, user.String())
	return err
}

// resetOpen: the form works whenever mail can be sent and the public address is known.
func (s *Server) resetOpen(ctx context.Context) (string, smtpConfig, bool) {
	mailCfg, err := s.smtpConfig(ctx)
	if err != nil || !mailCfg.ready() {
		return "", mailCfg, false
	}
	public := ""
	if cfg, err := s.signupConfig(ctx); err == nil {
		public = cfg.PublicURL
	}
	if public == "" {
		if o, err := s.oauthConfig(ctx); err == nil {
			public = o.PublicURL
		}
	}
	return public, mailCfg, public != ""
}

func (s *Server) passwordResetStatus(w http.ResponseWriter, r *http.Request) {
	_, _, open := s.resetOpen(r.Context())
	platformhttp.WriteData(w, http.StatusOK, map[string]bool{"enabled": open})
}

func (s *Server) forgotPassword(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	public, mailCfg, open := s.resetOpen(ctx)
	if !open {
		platformhttp.WriteError(w, r, http.StatusForbidden, "reset_disabled", "password reset by email is not set up")
		return
	}
	var body struct {
		Email string `json:"email"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	email, ok := validSignupEmail(body.Email)
	if !ok {
		badRequest(w, r, "email is invalid")
		return
	}
	if !signupLimiter.allow("reset-ip:"+platformhttp.ClientIP(r), 10, time.Hour) || !signupLimiter.allow("reset:"+email, 3, 15*time.Minute) {
		tooMany(w, r)
		return
	}
	user, err := s.q.GetUserByEmail(ctx, email)
	if err == nil && user.Status == "active" {
		token, err := newToken()
		if err != nil {
			writeInternal(w, r, err)
			return
		}
		if err := s.lite.SaveReset(ctx, user.ID, tokenHex(token), resetTTL); err != nil {
			writeInternal(w, r, err)
			return
		}
		brand := s.loadAppearance(ctx).ProductName
		name := user.DisplayName
		if name == "" {
			name = email
		}
		vars := map[string]string{"thuong_hieu": brand, "ten": name, "email": email, "thoi_han": "1 giờ"}
		link := public + "/reset-password?token=" + url.QueryEscape(token)
		s.sendKind("reset", mailCfg, renderMail(s.mailTemplates(ctx)["reset"], s.mailFrame(ctx), email, link, vars))
	} else if err != nil && !isNotFound(err) {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusAccepted, map[string]bool{"ok": true})
}

func (s *Server) checkResetToken(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	uid, found, err := s.lite.ResetUser(r.Context(), tokenHex(token))
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if len(token) != 64 || !found {
		platformhttp.WriteError(w, r, http.StatusNotFound, "invalid_token", "link is invalid or expired")
		return
	}
	user, err := s.q.GetUserByID(r.Context(), uid)
	if err != nil || user.Status != "active" {
		platformhttp.WriteError(w, r, http.StatusNotFound, "invalid_token", "link is invalid or expired")
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]string{"email": user.Email})
}

func (s *Server) resetPassword(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var body struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	if !signupLimiter.allow("reset-confirm:"+platformhttp.ClientIP(r), 30, time.Hour) {
		tooMany(w, r)
		return
	}
	uid, found, err := s.lite.ResetUser(ctx, tokenHex(body.Token))
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if len(body.Token) != 64 || !found {
		platformhttp.WriteError(w, r, http.StatusNotFound, "invalid_token", "link is invalid or expired")
		return
	}
	if len(body.Password) > 200 {
		badRequest(w, r, "password must be 8 to 200 characters")
		return
	}
	hash, err := auth.HashPassword(body.Password)
	if err != nil {
		badRequest(w, r, "password must be 8 to 200 characters")
		return
	}
	user, err := s.q.GetUserByID(ctx, uid)
	if err != nil || user.Status != "active" {
		platformhttp.WriteError(w, r, http.StatusNotFound, "invalid_token", "link is invalid or expired")
		return
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `UPDATE users SET password_hash = $1, updated_at = now() WHERE id = $2`, hash, uid); err != nil {
		writeInternal(w, r, err)
		return
	}
	if _, err := tx.Exec(ctx, `UPDATE sessions SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL`, uid); err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	_ = s.lite.ClearResets(ctx, uid)
	_ = s.q.InsertPlatformAudit(ctx, dbgen.InsertPlatformAuditParams{
		ActorUserID: pgUUID(uid), Action: "auth.password_reset", Target: user.Email, Metadata: "{}", RequestID: platformhttp.RequestID(ctx),
	})
	if _, err := s.startSession(w, r, user, "auth.login.reset"); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"user": s.publicUser(user)})
}

const inviteTTL = 72 * time.Hour

// sendInvite mails a new member a link to choose their password (the reset page, valid 72 hours).
func (s *Server) sendInvite(ctx context.Context, user uuid.UUID, email, name string) error {
	public, mailCfg, open := s.resetOpen(ctx)
	if !open {
		return errors.New("mail is not set up")
	}
	token, err := newToken()
	if err != nil {
		return err
	}
	if err := s.lite.SaveReset(ctx, user, tokenHex(token), inviteTTL); err != nil {
		return err
	}
	vars := map[string]string{"thuong_hieu": s.loadAppearance(ctx).ProductName, "ten": name, "email": email, "thoi_han": "72 giờ"}
	link := public + "/reset-password?token=" + url.QueryEscape(token)
	s.sendKind("invite", mailCfg, renderMail(s.mailTemplates(ctx)["invite"], s.mailFrame(ctx), email, link, vars))
	return nil
}

// adminResetTTL: how long a reset link made by an Admin works (owner, 2026-10-28).
const adminResetTTL = 30 * time.Minute

// adminResetLink: POST /publishers/{id}/reset-link — a single-use, 30-minute link for a member who forgot their
// password and can no longer open their email (owner, 2026-10-28: "user mà quên mk với mail k dô được … bay acc
// luôn à"). Admin only: they check who is asking first, then send the link (e.g. by Zalo); the member picks the new
// password, so the Admin never knows it. Any earlier reset link stops working; 2FA still applies at sign-in.
func (s *Server) adminResetLink(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "members.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "Chỉ Admin tạo được link đặt lại mật khẩu")
		return
	}
	t, ok := s.memberTargetFor(w, r)
	if !ok {
		return
	}
	if !t.hasLogin {
		platformhttp.WriteError(w, r, http.StatusConflict, "no_login", "thành viên này chưa có tài khoản đăng nhập")
		return
	}
	if t.isSelf {
		platformhttp.WriteError(w, r, http.StatusConflict, "self", "đổi mật khẩu của chính bạn ở Tài khoản → Mật khẩu")
		return
	}
	ctx := r.Context()
	token, err := newToken()
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := s.lite.SaveReset(ctx, t.user, tokenHex(token), adminResetTTL); err != nil {
		writeInternal(w, r, err)
		return
	}
	expires := time.Now().Add(adminResetTTL)
	tenant, _ := platformhttp.TenantID(ctx)
	actor, _ := platformhttp.UserID(ctx)
	_ = s.q.InsertTenantAudit(ctx, dbgen.InsertTenantAuditParams{
		TenantID: tenant, ActorUserID: pgUUID(actor), Action: "member.reset_link", Target: t.row.Email,
		Metadata: "{}", RequestID: platformhttp.RequestID(ctx),
	})
	platformhttp.WriteData(w, http.StatusOK, map[string]any{
		"link":       s.appBase(r) + "/reset-password?token=" + url.QueryEscape(token),
		"expires_at": expires.UTC().Format(time.RFC3339),
		"email":      t.row.Email,
	})
}
