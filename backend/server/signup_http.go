package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/3rdvn/affiliate-saas/backend/internal/auth"
	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Self sign-up with email confirmation.
//
//   - A sign-up only writes a pending row in SQLite (name, password hash, token hash). The user, membership and
//     Publisher role are created when the link in the email is opened AND the sign-up password is entered again.
//     Asking for the password there stops anyone from pre-registering someone else's address with a password
//     they know: the owner of the mailbox cannot activate it, and signing up again replaces the stranger's row.
//   - Responses never say whether an address already has an account; an existing owner gets a notice email.
//   - New members join the tenant of the admin who switched sign-up on, as Publisher.

const (
	signupSettingKey = "signup_config"
	signupTTL        = 24 * time.Hour
	signupResendGap  = 60 * time.Second
	signupMaxTries   = 5
)

type signupConfig struct {
	Enabled   bool   `json:"enabled"`
	TenantID  string `json:"tenant_id"`
	PublicURL string `json:"public_url"`
}

func (s *Server) signupConfig(ctx context.Context) (signupConfig, error) {
	var cfg signupConfig
	raw, err := s.lite.TenantSetting(ctx, uuid.Nil, signupSettingKey)
	if err != nil || raw == "" {
		return cfg, err
	}
	err = json.Unmarshal([]byte(raw), &cfg)
	cfg.PublicURL = uatPublicURL(cfg.PublicURL)
	return cfg, err
}

// signupOpen reports whether the public form may be used; it needs a tenant and working mail settings.
func (s *Server) signupOpen(ctx context.Context) (signupConfig, smtpConfig, bool) {
	cfg, err := s.signupConfig(ctx)
	if err != nil {
		return cfg, smtpConfig{}, false
	}
	mailCfg, err := s.smtpConfig(ctx)
	if err != nil {
		return cfg, mailCfg, false
	}
	_, terr := uuid.Parse(cfg.TenantID)
	return cfg, mailCfg, cfg.Enabled && terr == nil && cfg.PublicURL != "" && mailCfg.ready()
}

// ---- pending sign-ups (SQLite) ----

type pendingSignup struct {
	Email        string
	DisplayName  string
	PasswordHash string
	Phone        string
	Manager      string // tenant_user_id of the member whose referral code was used, or ""
	ExpiresAt    int64
	SentAt       int64
	Tries        int
}

func (l *liteDB) ensureSignup(ctx context.Context) error {
	_, err := l.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS signup_pending (
  email TEXT PRIMARY KEY,
  display_name TEXT NOT NULL,
  password_hash TEXT NOT NULL,
  token_hash TEXT NOT NULL UNIQUE,
  expires_at INTEGER NOT NULL,
  sent_at INTEGER NOT NULL,
  tries INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);`)
	if err != nil {
		return err
	}
	for _, col := range []string{"phone", "manager"} { // added after the first release of this table
		if _, err := l.db.ExecContext(ctx, `ALTER TABLE signup_pending ADD COLUMN `+col+` TEXT NOT NULL DEFAULT ''`); err != nil && !strings.Contains(err.Error(), "duplicate column") {
			return err
		}
	}
	return nil
}

func (l *liteDB) pendingBy(ctx context.Context, column, value string) (pendingSignup, bool, error) {
	if err := l.ensureSignup(ctx); err != nil {
		return pendingSignup{}, false, err
	}
	var p pendingSignup
	err := l.db.QueryRowContext(ctx, `SELECT email, display_name, password_hash, phone, manager, expires_at, sent_at, tries FROM signup_pending WHERE `+column+` = ? AND expires_at > ?`,
		value, time.Now().Unix()).Scan(&p.Email, &p.DisplayName, &p.PasswordHash, &p.Phone, &p.Manager, &p.ExpiresAt, &p.SentAt, &p.Tries)
	if errors.Is(err, sql.ErrNoRows) {
		return p, false, nil
	}
	return p, err == nil, err
}

func (l *liteDB) PendingByEmail(ctx context.Context, email string) (pendingSignup, bool, error) {
	return l.pendingBy(ctx, "email", email)
}

func (l *liteDB) PendingByToken(ctx context.Context, tokenHash string) (pendingSignup, bool, error) {
	return l.pendingBy(ctx, "token_hash", tokenHash)
}

func (l *liteDB) SavePending(ctx context.Context, p pendingSignup, tokenHash string) error {
	if err := l.ensureSignup(ctx); err != nil {
		return err
	}
	now := time.Now().Unix()
	_, _ = l.db.ExecContext(ctx, `DELETE FROM signup_pending WHERE expires_at <= ?`, now)
	_, err := l.db.ExecContext(ctx, `
INSERT INTO signup_pending(email, display_name, password_hash, phone, manager, token_hash, expires_at, sent_at, tries, created_at) VALUES (?,?,?,?,?,?,?,?,0,?)
ON CONFLICT(email) DO UPDATE SET display_name = excluded.display_name, password_hash = excluded.password_hash, phone = excluded.phone,
  manager = excluded.manager, token_hash = excluded.token_hash, expires_at = excluded.expires_at, sent_at = excluded.sent_at, tries = 0`,
		p.Email, p.DisplayName, p.PasswordHash, p.Phone, p.Manager, tokenHash, p.ExpiresAt, now, now)
	return err
}

func (l *liteDB) RenewPendingToken(ctx context.Context, email, tokenHash string) error {
	now := time.Now().Unix()
	_, err := l.db.ExecContext(ctx, `UPDATE signup_pending SET token_hash = ?, sent_at = ?, expires_at = ?, tries = 0 WHERE email = ?`,
		tokenHash, now, time.Now().Add(signupTTL).Unix(), email)
	return err
}

func (l *liteDB) BumpPendingTries(ctx context.Context, email string) (int, error) {
	var tries int
	err := l.db.QueryRowContext(ctx, `UPDATE signup_pending SET tries = tries + 1 WHERE email = ? RETURNING tries`, email).Scan(&tries)
	return tries, err
}

func (l *liteDB) DeletePending(ctx context.Context, email string) error {
	_, err := l.db.ExecContext(ctx, `DELETE FROM signup_pending WHERE email = ?`, email)
	return err
}

// ---- a tiny in-memory rate limiter (one process, so this is enough) ----

type windowLimiter struct {
	mu   sync.Mutex
	hits map[string][]time.Time
}

var signupLimiter = &windowLimiter{hits: map[string][]time.Time{}}

func (l *windowLimiter) allow(key string, max int, window time.Duration) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	cut := time.Now().Add(-window)
	kept := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if t.After(cut) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= max {
		l.hits[key] = kept
		return false
	}
	l.hits[key] = append(kept, time.Now())
	if len(l.hits) > 10000 {
		// Review 2026-11-02: dropping every key let anyone flood new keys to wipe the OTP/login limits of others.
		// Forget only keys idle for an hour; reset all only if that is still not enough.
		old := time.Now().Add(-time.Hour)
		for k, v := range l.hits {
			if len(v) == 0 || v[len(v)-1].Before(old) {
				delete(l.hits, k)
			}
		}
		if len(l.hits) > 50000 {
			l.hits = map[string][]time.Time{}
		}
	}
	return true
}

func tooMany(w http.ResponseWriter, r *http.Request) {
	platformhttp.WriteError(w, r, http.StatusTooManyRequests, "rate_limited", "too many attempts, try again later")
}

// ---- public endpoints ----

func (s *Server) signupStatus(w http.ResponseWriter, r *http.Request) {
	_, _, open := s.signupOpen(r.Context())
	platformhttp.WriteData(w, http.StatusOK, map[string]bool{"enabled": open})
}

func validSignupEmail(raw string) (string, bool) {
	email := platformhttp.NormalizeEmail(raw)
	if len(email) < 3 || len(email) > 254 || strings.ContainsAny(email, " \r\n<>\"") {
		return "", false
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email || !strings.Contains(email[strings.LastIndex(email, "@")+1:], ".") {
		return "", false
	}
	return email, true
}

func (s *Server) signup(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	cfg, mailCfg, open := s.signupOpen(ctx)
	if !open {
		platformhttp.WriteError(w, r, http.StatusForbidden, "signup_disabled", "sign-up is turned off")
		return
	}
	var body struct {
		Email        string `json:"email"`
		Password     string `json:"password"`
		DisplayName  string `json:"display_name"`
		Phone        string `json:"phone"`
		ReferralCode string `json:"referral_code"`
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
	name := strings.Join(strings.Fields(body.DisplayName), " ")
	if name == "" || utf8.RuneCountInString(name) > 100 {
		badRequest(w, r, "name is required (up to 100 characters)")
		return
	}
	if len(body.Password) < 8 || len(body.Password) > 200 {
		badRequest(w, r, "password must be 8 to 200 characters")
		return
	}
	phone, ok := normalizePhone(body.Phone)
	if !ok {
		badRequest(w, r, "phone number is invalid")
		return
	}
	tenantForRef, _ := uuid.Parse(cfg.TenantID)
	manager, err := s.resolveReferral(ctx, tenantForRef, body.ReferralCode) // optional; a TeamLead's or AM's code (any member's with Mời CTV on)
	if errors.Is(err, errReferralUnknown) {
		badRequest(w, r, "referral code not found")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if !signupLimiter.allow("ip:"+platformhttp.ClientIP(r), 10, time.Hour) || !signupLimiter.allow("mail:"+email, 3, 10*time.Minute) {
		tooMany(w, r)
		return
	}
	// Hash on every path so the reply time does not reveal whether the address is taken.
	hash, err := auth.HashPassword(body.Password)
	if err != nil {
		badRequest(w, r, err.Error())
		return
	}
	brand := s.loadAppearance(ctx).ProductName
	if _, err := s.q.GetUserByEmail(ctx, email); err == nil {
		vars := map[string]string{"thuong_hieu": brand, "ten": "", "email": email, "thoi_han": ""}
		s.sendKind("exists", mailCfg, renderMail(s.mailTemplates(ctx)["exists"], s.mailFrame(ctx), email, cfg.PublicURL+"/auth/login", vars))
		platformhttp.WriteData(w, http.StatusAccepted, map[string]bool{"ok": true})
		return
	} else if !isNotFound(err) {
		writeInternal(w, r, err)
		return
	}
	token, err := newToken()
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	p := pendingSignup{Email: email, DisplayName: name, PasswordHash: hash, Phone: phone, Manager: manager, ExpiresAt: time.Now().Add(signupTTL).Unix()}
	if err := s.lite.SavePending(ctx, p, tokenHex(token)); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.sendVerification(mailCfg, cfg, brand, email, name, token)
	platformhttp.WriteData(w, http.StatusAccepted, map[string]bool{"ok": true})
}

func (s *Server) resendSignup(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	cfg, mailCfg, open := s.signupOpen(ctx)
	if !open {
		platformhttp.WriteError(w, r, http.StatusForbidden, "signup_disabled", "sign-up is turned off")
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
	if !signupLimiter.allow("ip:"+platformhttp.ClientIP(r), 10, time.Hour) {
		tooMany(w, r)
		return
	}
	p, found, err := s.lite.PendingByEmail(ctx, email)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if found && time.Since(time.Unix(p.SentAt, 0)) >= signupResendGap {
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
	}
	platformhttp.WriteData(w, http.StatusAccepted, map[string]bool{"ok": true})
}

// checkSignupToken lets the confirm page show which address it is activating.
func (s *Server) checkSignupToken(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if len(token) != 64 {
		platformhttp.WriteError(w, r, http.StatusNotFound, "invalid_token", "link is invalid or expired")
		return
	}
	p, found, err := s.lite.PendingByToken(r.Context(), tokenHex(token))
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if !found {
		platformhttp.WriteError(w, r, http.StatusNotFound, "invalid_token", "link is invalid or expired")
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]string{"email": p.Email, "display_name": p.DisplayName})
}

func (s *Server) confirmSignup(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	cfg, _, open := s.signupOpen(ctx)
	if !open {
		platformhttp.WriteError(w, r, http.StatusForbidden, "signup_disabled", "sign-up is turned off")
		return
	}
	var body struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	if !signupLimiter.allow("confirm:"+platformhttp.ClientIP(r), 30, time.Hour) {
		tooMany(w, r)
		return
	}
	p, found, err := s.lite.PendingByToken(ctx, tokenHex(body.Token))
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if len(body.Token) != 64 || !found {
		platformhttp.WriteError(w, r, http.StatusNotFound, "invalid_token", "link is invalid or expired")
		return
	}
	if auth.VerifyPassword(p.PasswordHash, body.Password) != nil {
		tries, _ := s.lite.BumpPendingTries(ctx, p.Email)
		if tries >= signupMaxTries {
			_ = s.lite.DeletePending(ctx, p.Email)
			platformhttp.WriteError(w, r, http.StatusNotFound, "invalid_token", "too many wrong passwords, sign up again")
			return
		}
		platformhttp.WriteError(w, r, http.StatusUnauthorized, "wrong_password", "password does not match the one chosen at sign-up")
		return
	}
	tenantID, _ := uuid.Parse(cfg.TenantID)
	user, err := s.createMemberAccount(ctx, newMember{
		Tenant: tenantID, Email: p.Email, Name: p.DisplayName, PasswordHash: p.PasswordHash, Phone: p.Phone, Manager: p.Manager, Source: "member.signup",
	})
	if errors.Is(err, errAccountExists) {
		_ = s.lite.DeletePending(ctx, p.Email)
		platformhttp.WriteError(w, r, http.StatusConflict, "exists", "this email already has an account, sign in instead")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	_ = s.lite.DeletePending(ctx, p.Email)
	s.notifyManagers(tenantID, "mgr_member_signup", map[string]string{"ten": user.DisplayName, "email": user.Email, "link": s.appBase(r) + "/user_manager/members"})
	if _, err := s.startSession(w, r, user, "auth.signup"); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"user": s.publicUser(user)})
}

func tokenHex(token string) string {
	sum := hashToken(token)
	const digits = "0123456789abcdef"
	out := make([]byte, len(sum)*2)
	for i, b := range sum {
		out[i*2], out[i*2+1] = digits[b>>4], digits[b&15]
	}
	return string(out)
}

func (s *Server) sendVerification(mailCfg smtpConfig, cfg signupConfig, brand, email, name, token string) {
	link := cfg.PublicURL + "/verify-email?token=" + url.QueryEscape(token)
	vars := map[string]string{"thuong_hieu": brand, "ten": name, "email": email, "thoi_han": "24 giờ"}
	s.sendKind("verify", mailCfg, renderMail(s.mailTemplates(context.Background())["verify"], s.mailFrame(context.Background()), email, link, vars))
}

// sendAsync sends after the reply so every sign-up answer takes the same time; failures are logged.
func (s *Server) sendAsync(cfg smtpConfig, msg mailMessage) {
	// Counted with the notifications, so a short-lived command (bin/api admin-apply asking members to sign, owner,
	// 2026-12-10) waits for its mail before exiting (WaitNotifications).
	s.notifyWG.Add(1)
	goSafe("signup_http:443", func() {
		defer s.notifyWG.Done()
		if err := sendMail(context.Background(), cfg, msg); err != nil {
			s.log.Warn("mail send failed", "to_domain", msg.To[strings.LastIndex(msg.To, "@")+1:], "err", err)
		}
	})
}

// ---- admin settings ----

type signupSettingsView struct {
	Enabled     bool   `json:"enabled"`
	ThisTenant  bool   `json:"this_tenant"`
	PublicURL   string `json:"public_url"`
	Ready       bool   `json:"ready"`
	SMTPHost    string `json:"smtp_host"`
	SMTPPort    int    `json:"smtp_port"`
	Security    string `json:"smtp_security"`
	Username    string `json:"smtp_username"`
	HasPassword bool   `json:"smtp_has_password"`
	FromEmail   string `json:"from_email"`
	FromName    string `json:"from_name"`
}

func (s *Server) signupSettingsView(ctx context.Context, tenant uuid.UUID) (signupSettingsView, error) {
	cfg, err := s.signupConfig(ctx)
	if err != nil {
		return signupSettingsView{}, err
	}
	m, err := s.smtpConfig(ctx)
	if err != nil {
		return signupSettingsView{}, err
	}
	_, _, open := s.signupOpen(ctx)
	return signupSettingsView{
		Enabled: cfg.Enabled, ThisTenant: cfg.TenantID == "" || cfg.TenantID == tenant.String(), PublicURL: cfg.PublicURL, Ready: open,
		SMTPHost: m.Host, SMTPPort: m.Port, Security: m.Security, Username: m.Username, HasPassword: m.Password != "",
		FromEmail: m.FromEmail, FromName: m.FromName,
	}, nil
}

func (s *Server) getSignupSettings(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	view, err := s.signupSettingsView(r.Context(), s.tenantOf(r))
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, view)
}

func (s *Server) putSignupSettings(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	var body struct {
		Enabled   bool    `json:"enabled"`
		PublicURL string  `json:"public_url"`
		Host      *string `json:"smtp_host"` // nil: the mail sender is managed on Settings → Gửi mail, keep it
		Port      int     `json:"smtp_port"`
		Security  string  `json:"smtp_security"`
		Username  string  `json:"smtp_username"`
		Password  *string `json:"smtp_password"` // nil keeps the stored one
		FromEmail string  `json:"from_email"`
		FromName  string  `json:"from_name"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	ctx := r.Context()
	public, err := cleanPublicURL(body.PublicURL)
	if err != nil {
		badRequest(w, r, err.Error())
		return
	}
	m, err := s.smtpConfig(ctx)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if body.Host != nil { // nil: the sender is managed on Settings → Gửi mail
		m.Host = strings.TrimSpace(*body.Host)
		m.Port = body.Port
		m.Security = body.Security
		m.Username = strings.TrimSpace(body.Username)
		m.FromEmail = platformhttp.NormalizeEmail(body.FromEmail)
		m.FromName = strings.TrimSpace(body.FromName)
		if body.Password != nil {
			m.Password = strings.ReplaceAll(*body.Password, " ", "") // Gmail shows app passwords in groups of four
		}
		switch {
		case m.Host != "" && (strings.ContainsAny(m.Host, " /:@\r\n") || len(m.Host) > 253):
			badRequest(w, r, "smtp host is invalid")
			return
		case m.Port < 0 || m.Port > 65535:
			badRequest(w, r, "smtp port is invalid")
			return
		case m.Security != "starttls" && m.Security != "tls" && m.Security != "none":
			badRequest(w, r, "smtp security must be starttls, tls or none")
			return
		case m.Security == "none" && m.Host != "" && m.Host != "127.0.0.1" && m.Host != "localhost":
			badRequest(w, r, "unencrypted smtp is only allowed to localhost")
			return
		case headerSafe(m.FromName, m.Username) != nil || utf8.RuneCountInString(m.FromName) > 80 || len(m.Password) > 400:
			badRequest(w, r, "sender name, username or password is invalid")
			return
		}
		if m.FromEmail != "" {
			if _, ok := validSignupEmail(m.FromEmail); !ok {
				badRequest(w, r, "sender email is invalid")
				return
			}
		}
		rawMail, _ := json.Marshal(m)
		if err := s.lite.SaveTenantSetting(ctx, uuid.Nil, smtpSettingKey, string(rawMail)); err != nil {
			writeInternal(w, r, err)
			return
		}
	}
	cfg := signupConfig{Enabled: body.Enabled, TenantID: s.tenantOf(r).String(), PublicURL: public}
	rawCfg, _ := json.Marshal(cfg)
	if err := s.lite.SaveTenantSetting(ctx, uuid.Nil, signupSettingKey, string(rawCfg)); err != nil {
		writeInternal(w, r, err)
		return
	}
	uid, _ := platformhttp.UserID(ctx)
	_ = s.q.InsertPlatformAudit(ctx, dbgen.InsertPlatformAuditParams{
		ActorUserID: pgUUID(uid), Action: "auth.signup_settings", Target: "signup",
		Metadata: `{"enabled":` + map[bool]string{true: "true", false: "false"}[cfg.Enabled] + `}`, RequestID: platformhttp.RequestID(ctx),
	})
	s.getSignupSettings(w, r)
}

func (s *Server) testSignupMail(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	var body struct {
		To string `json:"to"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	to, ok := validSignupEmail(body.To)
	if !ok {
		badRequest(w, r, "email is invalid")
		return
	}
	if !signupLimiter.allow("test:"+s.tenantOf(r).String(), 10, 10*time.Minute) {
		tooMany(w, r)
		return
	}
	m, err := s.smtpConfig(r.Context())
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	brand := s.loadAppearance(r.Context()).ProductName
	test := mailTemplate{Subject: "Thư thử từ {{thuong_hieu}}", Heading: "Gửi mail đã chạy", Body: "Cấu hình SMTP hoạt động. Thư xác nhận đăng ký và đặt lại mật khẩu sẽ được gửi bằng cấu hình này.", Footer: "Thư thử từ trang Cài đặt."}
	err = sendMail(r.Context(), m, renderMail(test, s.mailFrame(r.Context()), to, "", map[string]string{"thuong_hieu": brand}))
	if err != nil {
		// Admin-only, so the SMTP server's own words are the most useful thing to show.
		platformhttp.WriteError(w, r, http.StatusBadGateway, "smtp_failed", trim(err.Error(), 300))
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]bool{"ok": true})
}

// normalizePhone accepts Vietnamese numbers written as 09x…, +849x… or 849x…, with spaces, dots or dashes,
// and returns the 0-prefixed form.
func normalizePhone(raw string) (string, bool) {
	p := strings.NewReplacer(" ", "", ".", "", "-", "", "(", "", ")", "").Replace(strings.TrimSpace(raw))
	switch {
	case strings.HasPrefix(p, "+84"):
		p = "0" + p[3:]
	case strings.HasPrefix(p, "84") && len(p) == 11:
		p = "0" + p[2:]
	}
	if len(p) != 10 || p[0] != '0' || p[1] == '0' {
		return "", false
	}
	for _, c := range p {
		if c < '0' || c > '9' {
			return "", false
		}
	}
	return p, true
}

var errAccountExists = errors.New("account exists")

type newMember struct {
	Tenant       uuid.UUID
	Email        string
	Name         string
	PasswordHash string
	Phone        string
	Manager      string    // tenant_user_id of the referrer (self sign-up) or of the chosen manager (member.create), or ""
	Source       string    // audit action
	RoleID       uuid.UUID // uuid.Nil means Publisher
	Profile      *accountProfile
}

// createMemberAccount makes the user, their membership, a referral code, the Publisher role, the manager link
// and the phone on their profile. Shared by email sign-up and Google/Microsoft sign-up.
func (s *Server) createMemberAccount(ctx context.Context, m newMember) (dbgen.User, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return dbgen.User{}, err
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)
	if _, err := q.GetUserByEmail(ctx, m.Email); err == nil {
		return dbgen.User{}, errAccountExists
	}
	if m.Profile == nil && m.Phone != "" {
		m.Profile = &accountProfile{Phone: m.Phone}
	}
	user, err := q.CreateUser(ctx, dbgen.CreateUserParams{Email: m.Email, PasswordHash: m.PasswordHash, DisplayName: m.Name, Status: "active"})
	if err != nil {
		return dbgen.User{}, err
	}
	member, err := q.CreateTenantUser(ctx, dbgen.CreateTenantUserParams{TenantID: m.Tenant, UserID: user.ID, Status: "active"})
	if err != nil {
		return dbgen.User{}, err
	}
	if err := q.InsertTenantAudit(ctx, dbgen.InsertTenantAuditParams{
		TenantID: m.Tenant, ActorUserID: pgUUID(user.ID), Action: m.Source, Target: member.ID.String(),
		Metadata: "{}", RequestID: platformhttp.RequestID(ctx),
	}); err != nil {
		return dbgen.User{}, err
	}
	// Someone who signs up by themselves (email, Google, Microsoft) also gets a member record, pending, so the
	// admins see them under Thành viên and can approve them. Admin-created members already have one.
	var publisher uuid.UUID
	if m.Source != "member.create" {
		err := tx.QueryRow(ctx, `INSERT INTO publishers (tenant_id, name, email, status) VALUES ($1, $2, $3, 'pending')
			ON CONFLICT (tenant_id, email) DO UPDATE SET updated_at = now() RETURNING id`, m.Tenant, m.Name, m.Email).Scan(&publisher)
		if err != nil {
			return dbgen.User{}, err
		}
	}
	// Who invited them (owner, 2026-11-07: Mời CTV), in the same transaction as the account, kept apart from
	// who manages them: a self sign-up's Manager is the referrer.
	referrer, refErr := uuid.Parse(m.Manager)
	selfSignup := m.Source != "member.create"
	if selfSignup && refErr == nil && referrer != member.ID {
		if _, err := tx.Exec(ctx, `INSERT INTO member_referrals (tenant_id, invitee_member_id, referrer_member_id, source) VALUES ($1, $2, $3, $4)
			ON CONFLICT (invitee_member_id) DO NOTHING`, m.Tenant, member.ID, referrer, m.Source); err != nil {
			return dbgen.User{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return dbgen.User{}, err
	}
	if publisher != uuid.Nil && m.Phone != "" {
		_ = s.saveMemberProfile(ctx, publisher, memberProfile{Phone: m.Phone})
	}
	// Review 2026-11-02: the member is committed in Postgres; these steps are SQLite. A busy file is retried, and a
	// failure is logged as lite_drift (before: dropped with `_ =`, leaving a member with no role and nobody told).
	// RunLiteReconcileLoop (reconcile_lite.go) lists members that still end up without a role.
	lite := func(step string, fn func() error) {
		if err := retryLite(ctx, fn); err != nil {
			slog.Error("lite_drift", "step", step, "tenant", m.Tenant, "member", member.ID, "err", err.Error())
		}
	}
	lite("referral_code", func() error { _, err := s.lite.ReferralCode(ctx, m.Tenant, member.ID); return err }) // newcomers can invite others right away
	if refErr == nil {
		mgr := referrer
		if selfSignup { // a TeamLead / AM referrer manages them; a Publisher's manager does; a HOD's: nobody yet
			mgr = s.managerForInvitee(ctx, referrer)
		}
		if mgr != uuid.Nil {
			lite("manager", func() error { return s.lite.SetManager(ctx, m.Tenant, member.ID, mgr, "referral") })
		}
	}
	if m.Profile != nil {
		p := *m.Profile
		p.DisplayName = m.Name
		lite("account", func() error { return s.lite.SaveAccount(ctx, user.ID, p) })
	}
	if m.RoleID != uuid.Nil {
		lite("role", func() error { return s.lite.AssignRole(ctx, member.ID, m.RoleID) })
	} else {
		lite("role", func() error {
			if err := s.lite.ensureFixedRoles(ctx, m.Tenant); err != nil {
				return err
			}
			var roleID string
			if err := s.lite.db.QueryRowContext(ctx, `SELECT id FROM roles WHERE tenant_id = ? AND code = 'publisher'`, m.Tenant.String()).Scan(&roleID); err != nil {
				return err
			}
			rid, err := uuid.Parse(roleID)
			if err != nil {
				return err
			}
			return s.lite.AssignRole(ctx, member.ID, rid)
		})
	}
	return user, nil
}

// resolveReferral turns an optional code into the referrer's tenant_user_id ("" when no code was given).
func (s *Server) resolveReferral(ctx context.Context, tenant uuid.UUID, raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", nil
	}
	code := normalizeReferral(raw)
	if code == "" {
		return "", errReferralUnknown
	}
	member, found, err := s.lite.MemberByReferral(ctx, tenant, code, s.referralRoles(ctx))
	if err != nil {
		return "", err
	}
	if !found {
		return "", errReferralUnknown
	}
	return member.String(), nil
}

var errReferralUnknown = errors.New("referral code not found")
