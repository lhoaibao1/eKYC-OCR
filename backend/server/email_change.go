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
)

// Changing a login's email. Doing it yourself takes the current password and a one-hour link sent to the new
// address: without that, anyone could claim an inbox they don't own, and a Google or Microsoft sign-in with that
// address would then land in their account. An admin changes a member's email directly from the member dialog.

const emailChangeTTL = time.Hour

var errEmailTaken = errors.New("email is already in use")

func (l *liteDB) ensureEmailChange(ctx context.Context) error {
	_, err := l.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS email_change (
  token_hash TEXT PRIMARY KEY,
  user_id TEXT NOT NULL,
  new_email TEXT NOT NULL,
  expires_at INTEGER NOT NULL,
  created_at INTEGER NOT NULL
);`)
	return err
}

// SaveEmailChange keeps only the newest request per user.
func (l *liteDB) SaveEmailChange(ctx context.Context, user uuid.UUID, tokenHash, email string) error {
	if err := l.ensureEmailChange(ctx); err != nil {
		return err
	}
	now := time.Now()
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM email_change WHERE user_id = ? OR expires_at <= ?`, user.String(), now.Unix()); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO email_change(token_hash, user_id, new_email, expires_at, created_at) VALUES (?,?,?,?,?)`,
		tokenHash, user.String(), email, now.Add(emailChangeTTL).Unix(), now.Unix()); err != nil {
		return err
	}
	return tx.Commit()
}

func (l *liteDB) EmailChange(ctx context.Context, tokenHash string) (uuid.UUID, string, bool, error) {
	if err := l.ensureEmailChange(ctx); err != nil {
		return uuid.Nil, "", false, err
	}
	var raw, email string
	err := l.db.QueryRowContext(ctx, `SELECT user_id, new_email FROM email_change WHERE token_hash = ? AND expires_at > ?`, tokenHash, time.Now().Unix()).Scan(&raw, &email)
	if errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, "", false, nil
	}
	if err != nil {
		return uuid.Nil, "", false, err
	}
	id, err := uuid.Parse(raw)
	return id, email, err == nil, err
}

func (l *liteDB) ClearEmailChanges(ctx context.Context, user uuid.UUID) error {
	_, err := l.db.ExecContext(ctx, `DELETE FROM email_change WHERE user_id = ?`, user.String())
	return err
}

// changeUserEmail moves a login, and the member rows that point at it in its units, to a new address.
func (s *Server) changeUserEmail(ctx context.Context, user uuid.UUID, next string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var old string
	if err := tx.QueryRow(ctx, `SELECT email FROM users WHERE id = $1 FOR UPDATE`, user).Scan(&old); err != nil {
		return err
	}
	if old == next {
		return nil
	}
	var taken bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE email = $1 AND id <> $2)
		OR EXISTS (SELECT 1 FROM publishers WHERE email = $1 AND tenant_id IN (SELECT tenant_id FROM tenant_users WHERE user_id = $2))`,
		next, user).Scan(&taken); err != nil {
		return err
	}
	if taken {
		return errEmailTaken
	}
	if _, err := tx.Exec(ctx, `UPDATE users SET email = $1, updated_at = now() WHERE id = $2`, next, user); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE publishers SET email = $1, updated_at = now() WHERE email = $2 AND tenant_id IN (SELECT tenant_id FROM tenant_users WHERE user_id = $3)`,
		next, old, user); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// requestEmailChange: POST /account/email {email, password} sends a confirmation link to the new address.
func (s *Server) requestEmailChange(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid, _ := platformhttp.UserID(ctx)
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	next, ok := validSignupEmail(body.Email)
	if !ok {
		badRequest(w, r, "email is invalid")
		return
	}
	user, err := s.q.GetUserByID(ctx, uid)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if !signupLimiter.allow("email-change:"+uid.String(), 5, 15*time.Minute) {
		tooMany(w, r)
		return
	}
	if user.PasswordHash == "" || auth.VerifyPassword(user.PasswordHash, body.Password) != nil {
		platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "mật khẩu hiện tại không đúng")
		return
	}
	if next == user.Email {
		badRequest(w, r, "this is already your email")
		return
	}
	var taken bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE email = $1)`, next).Scan(&taken); err != nil {
		writeInternal(w, r, err)
		return
	}
	if taken {
		platformhttp.WriteError(w, r, http.StatusConflict, "conflict", "email is already in use")
		return
	}
	public, mailCfg, open := s.resetOpen(ctx)
	if !open {
		platformhttp.WriteError(w, r, http.StatusServiceUnavailable, "mail_disabled", "mail is not set up")
		return
	}
	token, err := newToken()
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := s.lite.SaveEmailChange(ctx, uid, tokenHex(token), next); err != nil {
		writeInternal(w, r, err)
		return
	}
	vars := map[string]string{"thuong_hieu": s.loadAppearance(ctx).ProductName, "ten": user.DisplayName, "email": next, "email_cu": user.Email, "thoi_han": "1 giờ"}
	link := public + "/confirm-email?token=" + url.QueryEscape(token)
	s.sendKind("email_change", mailCfg, renderMail(s.mailTemplates(ctx)["email_change"], s.mailFrame(ctx), next, link, vars))
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"sent": true, "email": next})
}

// checkEmailChange: GET /auth/email-change?token= tells the confirm page which address the link is for.
func (s *Server) checkEmailChange(w http.ResponseWriter, r *http.Request) {
	_, email, ok, err := s.lite.EmailChange(r.Context(), tokenHex(r.URL.Query().Get("token")))
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if !ok {
		platformhttp.WriteError(w, r, http.StatusGone, "expired", "link is invalid or expired")
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]string{"email": email})
}

// confirmEmailChange: POST /auth/email-change {token}. The link itself proves the inbox; the password was
// checked when the change was asked for.
func (s *Server) confirmEmailChange(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var body struct {
		Token string `json:"token"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	uid, email, ok, err := s.lite.EmailChange(ctx, tokenHex(body.Token))
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if !ok {
		platformhttp.WriteError(w, r, http.StatusGone, "expired", "link is invalid or expired")
		return
	}
	if err := s.changeUserEmail(ctx, uid, email); errors.Is(err, errEmailTaken) {
		platformhttp.WriteError(w, r, http.StatusConflict, "conflict", "email is already in use")
		return
	} else if err != nil {
		writeInternal(w, r, err)
		return
	}
	_ = s.lite.ClearEmailChanges(ctx, uid)
	platformhttp.WriteData(w, http.StatusOK, map[string]string{"email": email})
}

// changeMemberEmail is the admin path from the member dialog. A member without a login only has its row
// changed. Moving a login needs rbac.manage (else a sales admin could take over an admin's account by pointing
// it at their own inbox), and a login shared with another unit is left alone.
func (s *Server) changeMemberEmail(r *http.Request, tenant, publisher uuid.UUID, old, next string) (int, string) {
	ctx := r.Context()
	var user uuid.UUID
	err := s.pool.QueryRow(ctx, `SELECT u.id FROM tenant_users tu JOIN users u ON u.id = tu.user_id WHERE tu.tenant_id = $1 AND u.email = $2`, tenant, old).Scan(&user)
	if err != nil && !isNotFound(err) {
		return http.StatusInternalServerError, "could not read member login"
	}
	if isNotFound(err) {
		var taken bool
		if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM publishers WHERE tenant_id = $1 AND email = $2 AND id <> $3)`, tenant, next, publisher).Scan(&taken); err != nil {
			return http.StatusInternalServerError, "could not change email"
		}
		if taken {
			return http.StatusConflict, "email is already in use"
		}
		if _, err := s.pool.Exec(ctx, `UPDATE publishers SET email = $1, updated_at = now() WHERE id = $2 AND tenant_id = $3`, next, publisher, tenant); err != nil {
			return http.StatusInternalServerError, "could not change email"
		}
		return 0, ""
	}
	if !s.can(r, "rbac.manage") {
		return http.StatusForbidden, "only people who manage permissions can change a login email"
	}
	var elsewhere bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM tenant_users WHERE user_id = $1 AND tenant_id <> $2)`, user, tenant).Scan(&elsewhere); err != nil {
		return http.StatusInternalServerError, "could not check member login"
	}
	if elsewhere {
		return http.StatusConflict, "this login is also used in another unit"
	}
	if err := s.changeUserEmail(ctx, user, next); errors.Is(err, errEmailTaken) {
		return http.StatusConflict, "email is already in use"
	} else if err != nil {
		return http.StatusInternalServerError, "could not change email"
	}
	_ = s.lite.ClearEmailChanges(ctx, user)
	return 0, ""
}
