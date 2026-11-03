package server

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/3rdvn/affiliate-saas/backend/internal/auth"
	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Sign-up through Google or Microsoft. When a provider vouches for an email that has no account yet, the
// callback parks that identity here for 30 minutes and sends the browser to the sign-up tab. The form shows the
// email (locked) and name, asks for phone and an optional referral code, then creates the account, links the
// provider and signs in. No confirmation email: the provider already proved the address.

const (
	ssoCookie = "hub_sso"
	ssoTTL    = 30 * time.Minute
)

type ssoPending struct {
	Provider string
	Subject  string
	Email    string
	Name     string
}

func (l *liteDB) ensureSSOPending(ctx context.Context) error {
	_, err := l.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS sso_pending (
  token_hash TEXT PRIMARY KEY,
  provider TEXT NOT NULL,
  subject TEXT NOT NULL,
  email TEXT NOT NULL,
  name TEXT NOT NULL,
  expires_at INTEGER NOT NULL
);`)
	return err
}

func (l *liteDB) SaveSSOPending(ctx context.Context, tokenHash string, p ssoPending) error {
	if err := l.ensureSSOPending(ctx); err != nil {
		return err
	}
	now := time.Now()
	_, _ = l.db.ExecContext(ctx, `DELETE FROM sso_pending WHERE expires_at <= ? OR (provider = ? AND subject = ?)`, now.Unix(), p.Provider, p.Subject)
	_, err := l.db.ExecContext(ctx, `INSERT INTO sso_pending(token_hash, provider, subject, email, name, expires_at) VALUES (?,?,?,?,?,?)`,
		tokenHash, p.Provider, p.Subject, p.Email, p.Name, now.Add(ssoTTL).Unix())
	return err
}

func (l *liteDB) SSOPending(ctx context.Context, tokenHash string) (ssoPending, bool, error) {
	if err := l.ensureSSOPending(ctx); err != nil {
		return ssoPending{}, false, err
	}
	var p ssoPending
	err := l.db.QueryRowContext(ctx, `SELECT provider, subject, email, name FROM sso_pending WHERE token_hash = ? AND expires_at > ?`,
		tokenHash, time.Now().Unix()).Scan(&p.Provider, &p.Subject, &p.Email, &p.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return p, false, nil
	}
	return p, err == nil, err
}

func (l *liteDB) DeleteSSOPending(ctx context.Context, tokenHash string) {
	_, _ = l.db.ExecContext(ctx, `DELETE FROM sso_pending WHERE token_hash = ?`, tokenHash)
}

// startSSOSignup parks a verified identity and redirects to the sign-up tab.
func (s *Server) startSSOSignup(w http.ResponseWriter, r *http.Request, p ssoPending) error {
	token, err := newToken()
	if err != nil {
		return err
	}
	if err := s.lite.SaveSSOPending(r.Context(), tokenHex(token), p); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name: ssoCookie, Value: token, Path: "/api/v1/auth/sso", HttpOnly: true,
		Secure: s.cfg.AppEnv == "production", SameSite: http.SameSiteLaxMode, MaxAge: int(ssoTTL.Seconds()),
	})
	http.Redirect(w, r, "/auth/login?tab=signup&sso="+url.QueryEscape(p.Provider), http.StatusFound)
	return nil
}

func (s *Server) ssoPendingFrom(r *http.Request) (string, ssoPending, bool) {
	c, err := r.Cookie(ssoCookie)
	if err != nil || len(c.Value) != 64 {
		return "", ssoPending{}, false
	}
	h := tokenHex(c.Value)
	p, ok, err := s.lite.SSOPending(r.Context(), h)
	if err != nil || !ok {
		return "", ssoPending{}, false
	}
	return h, p, true
}

func clearSSOCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: ssoCookie, Value: "", Path: "/api/v1/auth/sso", MaxAge: -1})
}

func (s *Server) getSSOPending(w http.ResponseWriter, r *http.Request) {
	_, p, ok := s.ssoPendingFrom(r)
	if !ok {
		platformhttp.WriteError(w, r, http.StatusNotFound, "sso_expired", "sign-in with the provider has expired, try again")
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]string{"provider": p.Provider, "email": p.Email, "name": p.Name})
}

func (s *Server) cancelSSOPending(w http.ResponseWriter, r *http.Request) {
	if h, _, ok := s.ssoPendingFrom(r); ok {
		s.lite.DeleteSSOPending(r.Context(), h)
	}
	clearSSOCookie(w)
	platformhttp.WriteData(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) completeSSOSignup(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	cfg, _, open := s.signupOpen(ctx)
	if !open {
		platformhttp.WriteError(w, r, http.StatusForbidden, "signup_disabled", "sign-up is turned off")
		return
	}
	h, p, ok := s.ssoPendingFrom(r)
	if !ok {
		platformhttp.WriteError(w, r, http.StatusNotFound, "sso_expired", "sign-in with the provider has expired, try again")
		return
	}
	var body struct {
		DisplayName  string `json:"display_name"`
		Phone        string `json:"phone"`
		ReferralCode string `json:"referral_code"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	name := strings.Join(strings.Fields(body.DisplayName), " ")
	if name == "" || utf8.RuneCountInString(name) > 100 {
		badRequest(w, r, "name is required (up to 100 characters)")
		return
	}
	phone, ok := normalizePhone(body.Phone)
	if !ok {
		badRequest(w, r, "phone number is invalid")
		return
	}
	tenant, _ := uuid.Parse(cfg.TenantID)
	manager, err := s.resolveReferral(ctx, tenant, body.ReferralCode)
	if errors.Is(err, errReferralUnknown) {
		badRequest(w, r, "referral code not found")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	// Nobody knows this password: the person signs in with the provider, or sets one with "Quên mật khẩu".
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		writeInternal(w, r, err)
		return
	}
	hash, err := auth.HashPassword(hex.EncodeToString(secret[:]))
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	user, err := s.createMemberAccount(ctx, newMember{
		Tenant: tenant, Email: p.Email, Name: name, PasswordHash: hash, Phone: phone, Manager: manager, Source: "member.signup." + p.Provider,
	})
	if errors.Is(err, errAccountExists) {
		s.lite.DeleteSSOPending(ctx, h)
		clearSSOCookie(w)
		platformhttp.WriteError(w, r, http.StatusConflict, "exists", "this email already has an account, sign in instead")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	_ = s.lite.LinkIdentity(ctx, p.Provider, p.Subject, user.ID, p.Email)
	s.lite.DeleteSSOPending(ctx, h)
	clearSSOCookie(w)
	s.notifyManagers(tenant, "mgr_member_signup", map[string]string{"ten": user.DisplayName, "email": user.Email, "link": s.appBase(r) + "/user_manager/members"})
	if _, err := s.startSession(w, r, user, "auth.signup."+p.Provider); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"user": s.publicUser(user)})
}

// emailDomainAllowed reports whether email's domain is in the list (an empty list allows every domain).
func emailDomainAllowed(email string, domains []string) bool {
	if len(domains) == 0 {
		return true
	}
	at := strings.LastIndex(email, "@")
	if at < 0 {
		return false
	}
	d := strings.ToLower(email[at+1:])
	for _, allowed := range domains {
		if d == strings.ToLower(allowed) {
			return true
		}
	}
	return false
}
