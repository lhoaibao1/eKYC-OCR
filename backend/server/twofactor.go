package server

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/3rdvn/affiliate-saas/backend/internal/auth"
	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Two-step sign-in (owner, 2026-09-30): an authenticator app (Google Authenticator, Microsoft Authenticator,
// Authy, 1Password …) makes a 6-digit code every 30 seconds (RFC 6238, SHA-1, the format all of them read).
//
// - The secret is stored encrypted (AES-GCM, the same key file as the eKYC photos) in the access database.
// - Signing in with the password on an account that has it on gives no session, only a 5-minute ticket; the
//   session starts when the ticket comes back with a right code. Five wrong codes end the ticket, and five
//   wrong codes on the account lock the second step for 10 minutes.
// - A code works once (its 30-second step is remembered), so a code that was watched over a shoulder is useless.
// - Eight recovery codes, shown once, each usable once, for a lost phone. An admin can also switch 2FA off for
//   someone who lost both.
//
// Sign-in with Google / Microsoft / Zalo does not ask for this code: those providers have their own second step.

const (
	totpPeriod   = 30
	totpDigits   = 6
	ticketTTL    = 5 * time.Minute
	ticketTries  = 5
	lockAfter    = 5
	lockFor      = 10 * time.Minute
	recoveryEach = 8
	totpIssuer   = "3RDHub Vietnam"
)

// twofaMode is the unit's switch (set in Settings → Security): off (default — nothing is asked and nobody is
// offered it), optional (each person may turn it on), admins (admins must have it), all (everyone must have it).
const twofaKey = "twofa_mode"

func (s *Server) twofaMode(ctx context.Context) string {
	v, _ := s.lite.TenantSetting(ctx, uuid.Nil, twofaKey)
	switch v {
	case "optional", "admins", "all":
		return v
	}
	return "off"
}

// twofaRequiredFor: this signed-in member must set 2FA up (mode demands it and they have not).
func (s *Server) twofaRequiredFor(r *http.Request, member, user uuid.UUID) bool {
	switch s.twofaMode(r.Context()) {
	case "all":
	case "admins":
		if s.lite.memberRoleCode(r.Context(), member) != "admin" {
			return false
		}
	default:
		return false
	}
	return !s.lite.totpEnabled(r.Context(), user)
}

// How the account appears in the authenticator app (owner, 2026-10-01): the issuer is the app's name (default:
// the product name), and the account line is the person's name, their staff code, their email, or the app name.
const twofaLabelKey = "twofa_label"

type twofaLabel struct {
	Issuer  string `json:"issuer"`  // "" = the product name
	Account string `json:"account"` // name | code | email | app
}

func (s *Server) twofaLabel(ctx context.Context) twofaLabel {
	l := twofaLabel{Account: "name"}
	if raw, _ := s.lite.TenantSetting(ctx, uuid.Nil, twofaLabelKey); raw != "" {
		_ = json.Unmarshal([]byte(raw), &l)
	}
	switch l.Account {
	case "name", "code", "email", "app":
	default:
		l.Account = "name"
	}
	return l
}

// totpLabel: issuer and account text for this person, as the settings say.
func (s *Server) totpLabel(r *http.Request, user dbgen.User) (issuer, account string) {
	ctx := r.Context()
	l := s.twofaLabel(ctx)
	issuer = strings.TrimSpace(l.Issuer)
	if issuer == "" {
		issuer = s.loadAppearance(ctx).ProductName
	}
	if issuer == "" {
		issuer = totpIssuer
	}
	switch l.Account {
	case "email":
		account = user.Email
	case "app":
		account = issuer
	case "code":
		if member, ok := platformhttp.TenantUserID(ctx); ok {
			_ = s.lite.db.QueryRowContext(ctx, `SELECT rd FROM member_number WHERE tenant_user_id = ?`, member.String()).Scan(&account)
		}
	}
	if account == "" {
		account = user.DisplayName
	}
	if account == "" {
		account = user.Email
	}
	return issuer, account
}

func (s *Server) getTwofaSettings(w http.ResponseWriter, r *http.Request) {
	l := s.twofaLabel(r.Context())
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"mode": s.twofaMode(r.Context()), "issuer": l.Issuer, "account": l.Account, "default_issuer": s.loadAppearance(r.Context()).ProductName})
}

func (s *Server) putTwofaSettings(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	var body struct {
		Mode    string  `json:"mode"`
		Issuer  *string `json:"issuer"`
		Account *string `json:"account"`
	}
	if err := platformhttp.Decode(r, &body); err != nil || (body.Mode != "off" && body.Mode != "optional" && body.Mode != "admins" && body.Mode != "all") {
		badRequest(w, r, "mode must be off, optional, admins or all")
		return
	}
	if err := s.lite.SaveTenantSetting(r.Context(), uuid.Nil, twofaKey, body.Mode); err != nil {
		writeInternal(w, r, err)
		return
	}
	if body.Issuer != nil || body.Account != nil {
		l := s.twofaLabel(r.Context())
		if body.Issuer != nil {
			l.Issuer = strings.TrimSpace(*body.Issuer)
		}
		if body.Account != nil {
			l.Account = *body.Account
		}
		if len([]rune(l.Issuer)) > 40 || strings.ContainsAny(l.Issuer, ":\r\n") {
			badRequest(w, r, "tên hiển thị tối đa 40 ký tự, không có dấu hai chấm")
			return
		}
		raw, _ := json.Marshal(l)
		if err := s.lite.SaveTenantSetting(r.Context(), uuid.Nil, twofaLabelKey, string(raw)); err != nil {
			writeInternal(w, r, err)
			return
		}
	}
	s.getTwofaSettings(w, r)
}

var twoFAReady sync.Map // *sql.DB → struct{}

func (l *liteDB) ensure2FA(ctx context.Context) error {
	if _, ok := twoFAReady.Load(l.db); ok {
		return nil
	}
	_, err := l.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS user_totp (
  user_id TEXT PRIMARY KEY, secret BLOB NOT NULL, enabled INTEGER NOT NULL DEFAULT 0,
  last_step INTEGER NOT NULL DEFAULT 0, fail_count INTEGER NOT NULL DEFAULT 0, locked_until INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS user_recovery (
  user_id TEXT NOT NULL, code_hash TEXT NOT NULL, used INTEGER NOT NULL DEFAULT 0, PRIMARY KEY (user_id, code_hash));
CREATE TABLE IF NOT EXISTS login_ticket (
  token_hash TEXT PRIMARY KEY, user_id TEXT NOT NULL, attempts INTEGER NOT NULL DEFAULT 0, expires_at INTEGER NOT NULL);`)
	if err == nil {
		twoFAReady.Store(l.db, struct{}{})
	}
	return err
}

// ---- TOTP (RFC 6238) ----

func totpAt(secret []byte, step int64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	mac := hmac.New(sha1.New, secret)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	n := (binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff) % 1000000
	return fmt.Sprintf("%0*d", totpDigits, n)
}

// matchTOTP accepts the current step and one either side (a slow clock), never a step at or before lastStep.
func matchTOTP(secret []byte, code string, lastStep int64, now time.Time) (int64, bool) {
	if len(code) != totpDigits {
		return 0, false
	}
	cur := now.Unix() / totpPeriod
	for _, d := range []int64{0, -1, 1} {
		step := cur + d
		if step > lastStep && subtle.ConstantTimeCompare([]byte(totpAt(secret, step)), []byte(code)) == 1 {
			return step, true
		}
	}
	return 0, false
}

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

func otpauthURI(secret []byte, issuer, account, image string) string {
	label := url.PathEscape(strings.ReplaceAll(issuer, ":", " ") + ":" + strings.ReplaceAll(account, ":", " "))
	uri := "otpauth://totp/" + label + "?secret=" + b32.EncodeToString(secret) +
		"&issuer=" + url.QueryEscape(issuer) + "&algorithm=SHA1&digits=6&period=30"
	if image != "" { // apps that show logos (FreeOTP, 2FAS, Aegis…) use it; others ignore it
		uri += "&image=" + url.QueryEscape(image)
	}
	return uri
}

func cleanCode(code string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.ReplaceAll(code, "-", "")), ""))
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// ---- storage ----

func (s *Server) sealSecret(secret []byte) ([]byte, error) {
	aead, err := s.kycAEAD()
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return aead.Seal(nonce, nonce, secret, nil), nil
}

func (s *Server) openSecret(blob []byte) ([]byte, error) {
	aead, err := s.kycAEAD()
	if err != nil {
		return nil, err
	}
	if len(blob) < aead.NonceSize() {
		return nil, errors.New("secret is damaged")
	}
	return aead.Open(nil, blob[:aead.NonceSize()], blob[aead.NonceSize():], nil)
}

type totpRow struct {
	secret  []byte
	enabled bool
	last    int64
	locked  int64
}

func (s *Server) loadTOTP(ctx context.Context, uid uuid.UUID) (totpRow, bool) {
	var row totpRow
	var blob []byte
	var on int
	if s.lite.ensure2FA(ctx) != nil {
		return row, false
	}
	err := s.lite.db.QueryRowContext(ctx, `SELECT secret, enabled, last_step, locked_until FROM user_totp WHERE user_id = ?`, uid.String()).Scan(&blob, &on, &row.last, &row.locked)
	if err != nil {
		return row, false
	}
	secret, err := s.openSecret(blob)
	if err != nil {
		return row, false
	}
	row.secret, row.enabled = secret, on == 1
	return row, true
}

func (l *liteDB) totpEnabled(ctx context.Context, uid uuid.UUID) bool {
	if l.ensure2FA(ctx) != nil {
		return false
	}
	var on int
	if l.db.QueryRowContext(ctx, `SELECT enabled FROM user_totp WHERE user_id = ?`, uid.String()).Scan(&on) != nil {
		return false
	}
	return on == 1
}

func (l *liteDB) clear2FA(ctx context.Context, uid uuid.UUID) error {
	if err := l.ensure2FA(ctx); err != nil {
		return err
	}
	for _, q := range []string{`DELETE FROM user_totp WHERE user_id = ?`, `DELETE FROM user_recovery WHERE user_id = ?`, `DELETE FROM login_ticket WHERE user_id = ?`} {
		if _, err := l.db.ExecContext(ctx, q, uid.String()); err != nil {
			return err
		}
	}
	return nil
}

func randomRecovery() string {
	const alphabet = "abcdefghjkmnpqrstuvwxyz23456789" // no look-alikes
	var b [10]byte
	_, _ = rand.Read(b[:])
	out := make([]byte, 0, 11)
	for i, c := range b {
		if i == 5 {
			out = append(out, '-')
		}
		out = append(out, alphabet[int(c)%len(alphabet)])
	}
	return string(out)
}

func hashCode(code string) string {
	sum := sha256.Sum256([]byte(cleanCode(code)))
	return hex.EncodeToString(sum[:])
}

func (l *liteDB) replaceRecovery(ctx context.Context, uid uuid.UUID) ([]string, error) {
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM user_recovery WHERE user_id = ?`, uid.String()); err != nil {
		return nil, err
	}
	codes := make([]string, 0, recoveryEach)
	for len(codes) < recoveryEach {
		code := randomRecovery()
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO user_recovery(user_id, code_hash) VALUES (?,?)`, uid.String(), hashCode(code)); err != nil {
			return nil, err
		}
		codes = append(codes, code)
	}
	return codes, tx.Commit()
}

// checkSecondFactor verifies an authenticator code or a recovery code for a signed-up account, counting misses.
func (s *Server) checkSecondFactor(ctx context.Context, uid uuid.UUID, code string) (ok, locked bool) {
	row, found := s.loadTOTP(ctx, uid)
	if !found || !row.enabled {
		return false, false
	}
	now := time.Now()
	if row.locked > now.Unix() {
		return false, true
	}
	code = cleanCode(code)
	good := false
	if isDigits(code) && len(code) == totpDigits {
		if step, hit := matchTOTP(row.secret, code, row.last, now); hit {
			// Claim the step atomically so the same code cannot be used twice, even at the same moment.
			res, err := s.lite.db.ExecContext(ctx, `UPDATE user_totp SET last_step = ?, fail_count = 0 WHERE user_id = ? AND last_step < ?`, step, uid.String(), step)
			if err == nil {
				if n, _ := res.RowsAffected(); n == 1 {
					good = true
				}
			}
		}
	} else if len(code) == 10 {
		res, err := s.lite.db.ExecContext(ctx, `UPDATE user_recovery SET used = 1 WHERE user_id = ? AND code_hash = ? AND used = 0`, uid.String(), hashCode(code))
		if n := affected(res, err); n == 1 {
			good = true
			_, _ = s.lite.db.ExecContext(ctx, `UPDATE user_totp SET fail_count = 0 WHERE user_id = ?`, uid.String())
		}
	}
	if good {
		return true, false
	}
	_, _ = s.lite.db.ExecContext(ctx, `UPDATE user_totp SET fail_count = fail_count + 1 WHERE user_id = ?`, uid.String())
	_, _ = s.lite.db.ExecContext(ctx, `UPDATE user_totp SET locked_until = ?, fail_count = 0 WHERE user_id = ? AND fail_count >= ?`, now.Add(lockFor).Unix(), uid.String(), lockAfter)
	return false, false
}

// ---- sign-in ticket ----

func (l *liteDB) newLoginTicket(ctx context.Context, uid uuid.UUID) (string, error) {
	if err := l.ensure2FA(ctx); err != nil {
		return "", err
	}
	token, err := newToken()
	if err != nil {
		return "", err
	}
	_, _ = l.db.ExecContext(ctx, `DELETE FROM login_ticket WHERE expires_at <= ?`, time.Now().Unix())
	_, err = l.db.ExecContext(ctx, `INSERT INTO login_ticket(token_hash, user_id, expires_at) VALUES (?,?,?)`,
		hex.EncodeToString(hashToken(token)), uid.String(), time.Now().Add(ticketTTL).Unix())
	return token, err
}

func (s *Server) login2FA(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Ticket string `json:"ticket"`
		Code   string `json:"code"`
	}
	if err := platformhttp.Decode(r, &body); err != nil || body.Ticket == "" {
		badRequest(w, r, "invalid json")
		return
	}
	ctx := r.Context()
	expired := func() {
		platformhttp.WriteError(w, r, http.StatusUnauthorized, "ticket_expired", "phiên xác thực đã hết hạn, hãy đăng nhập lại")
	}
	if s.lite.ensure2FA(ctx) != nil {
		writeInternal(w, r, errors.New("2fa storage"))
		return
	}
	th := hex.EncodeToString(hashToken(body.Ticket))
	var rawUID string
	var tries int
	err := s.lite.db.QueryRowContext(ctx, `SELECT user_id, attempts FROM login_ticket WHERE token_hash = ? AND expires_at > ?`, th, time.Now().Unix()).Scan(&rawUID, &tries)
	uid, perr := uuid.Parse(rawUID)
	if errors.Is(err, sql.ErrNoRows) || err != nil || perr != nil || tries >= ticketTries {
		_, _ = s.lite.db.ExecContext(ctx, `DELETE FROM login_ticket WHERE token_hash = ?`, th)
		expired()
		return
	}
	user, err := s.q.GetUserByID(ctx, uid)
	if err != nil || user.Status != "active" {
		expired()
		return
	}
	ok, locked := s.checkSecondFactor(ctx, uid, body.Code)
	if locked {
		platformhttp.WriteError(w, r, http.StatusTooManyRequests, "too_many", "nhập sai quá nhiều lần, thử lại sau 10 phút")
		return
	}
	if !ok {
		_, _ = s.lite.db.ExecContext(ctx, `UPDATE login_ticket SET attempts = attempts + 1 WHERE token_hash = ?`, th)
		s.logAccess(r, uid, "login_failed", "2fa", "")
		platformhttp.WriteError(w, r, http.StatusUnauthorized, "bad_code", "mã không đúng")
		return
	}
	// The ticket is spent by whoever deletes it: a second request with the same ticket finds nothing.
	res, err := s.lite.db.ExecContext(ctx, `DELETE FROM login_ticket WHERE token_hash = ?`, th)
	if affected(res, err) != 1 {
		expired()
		return
	}
	s.finishLogin(w, r, user)
}

// ---- the person's own settings ----

func (s *Server) get2FA(w http.ResponseWriter, r *http.Request) {
	uid, _ := platformhttp.UserID(r.Context())
	on := s.lite.totpEnabled(r.Context(), uid)
	left := 0
	if on {
		_ = s.lite.db.QueryRowContext(r.Context(), `SELECT count(*) FROM user_recovery WHERE user_id = ? AND used = 0`, uid.String()).Scan(&left)
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"enabled": on, "recovery_left": left, "mode": s.twofaMode(r.Context())})
}

func (s *Server) setup2FA(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if s.twofaMode(ctx) == "off" {
		platformhttp.WriteError(w, r, http.StatusConflict, "twofa_off", "xác thực 2 lớp chưa được bật trong Bảo mật đăng nhập")
		return
	}
	uid, _ := platformhttp.UserID(ctx)
	if s.lite.totpEnabled(ctx, uid) {
		platformhttp.WriteError(w, r, http.StatusConflict, "already_on", "xác thực 2 lớp đã bật")
		return
	}
	user, err := s.q.GetUserByID(ctx, uid)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	secret := make([]byte, 20)
	if _, err := rand.Read(secret); err != nil {
		writeInternal(w, r, err)
		return
	}
	blob, err := s.sealSecret(secret)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := s.lite.ensure2FA(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	if _, err := s.lite.db.ExecContext(ctx, `INSERT INTO user_totp(user_id, secret, enabled, created_at) VALUES (?,?,0,?)
ON CONFLICT(user_id) DO UPDATE SET secret = excluded.secret, enabled = 0, last_step = 0, fail_count = 0, locked_until = 0, created_at = excluded.created_at`,
		uid.String(), blob, time.Now().Unix()); err != nil {
		writeInternal(w, r, err)
		return
	}
	issuer, account := s.totpLabel(r, user)
	look := s.loadAppearance(ctx)
	image := look.SidebarMark
	if image == "" {
		image = look.FaviconURL
	}
	if strings.HasPrefix(image, "/") {
		image = s.appBase(r) + image
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"secret": b32.EncodeToString(secret), "uri": otpauthURI(secret, issuer, account, image), "issuer": issuer, "account": account})
}

func (s *Server) enable2FA(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid, _ := platformhttp.UserID(ctx)
	var body struct {
		Code string `json:"code"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	row, found := s.loadTOTP(ctx, uid)
	if !found || row.enabled {
		badRequest(w, r, "hãy bấm bật xác thực 2 lớp trước")
		return
	}
	step, ok := matchTOTP(row.secret, cleanCode(body.Code), 0, time.Now())
	if !ok {
		platformhttp.WriteError(w, r, http.StatusUnauthorized, "bad_code", "mã không đúng — kiểm tra đồng hồ điện thoại rồi thử mã mới")
		return
	}
	if _, err := s.lite.db.ExecContext(ctx, `UPDATE user_totp SET enabled = 1, last_step = ? WHERE user_id = ?`, step, uid.String()); err != nil {
		writeInternal(w, r, err)
		return
	}
	codes, err := s.lite.replaceRecovery(ctx, uid)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	s.logAccess(r, uid, "2fa_on", "", "")
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"enabled": true, "recovery_codes": codes})
}

// confirmSecond asks for the password and a current code before something that weakens the account.
func (s *Server) confirmSecond(w http.ResponseWriter, r *http.Request) (dbgen.User, bool) {
	ctx := r.Context()
	uid, _ := platformhttp.UserID(ctx)
	var body struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return dbgen.User{}, false
	}
	user, err := s.q.GetUserByID(ctx, uid)
	if err != nil {
		writeInternal(w, r, err)
		return user, false
	}
	if auth.VerifyPassword(user.PasswordHash, body.Password) != nil {
		platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "mật khẩu không đúng")
		return user, false
	}
	ok, locked := s.checkSecondFactor(ctx, uid, body.Code)
	if locked {
		platformhttp.WriteError(w, r, http.StatusTooManyRequests, "too_many", "nhập sai quá nhiều lần, thử lại sau 10 phút")
		return user, false
	}
	if !ok {
		platformhttp.WriteError(w, r, http.StatusUnauthorized, "bad_code", "mã không đúng")
		return user, false
	}
	return user, true
}

func (s *Server) disable2FA(w http.ResponseWriter, r *http.Request) {
	user, ok := s.confirmSecond(w, r)
	if !ok {
		return
	}
	if err := s.lite.clear2FA(r.Context(), user.ID); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.logAccess(r, user.ID, "2fa_off", "", "")
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"enabled": false})
}

func (s *Server) newRecoveryCodes(w http.ResponseWriter, r *http.Request) {
	user, ok := s.confirmSecond(w, r)
	if !ok {
		return
	}
	codes, err := s.lite.replaceRecovery(r.Context(), user.ID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"recovery_codes": codes})
}

// reset2FAFor: POST /publishers/{id}/2fa/reset — an admin switches 2FA off for a member who lost their phone
// and recovery codes, and signs that member out everywhere. The member sets it up again themselves.
func (s *Server) reset2FAFor(w http.ResponseWriter, r *http.Request) {
	t, ok := s.memberTargetFor(w, r)
	if !ok {
		return
	}
	if !t.hasLogin {
		platformhttp.WriteError(w, r, http.StatusConflict, "no_login", "thành viên này chưa có tài khoản đăng nhập")
		return
	}
	if t.isSelf {
		platformhttp.WriteError(w, r, http.StatusConflict, "self", "hãy tự tắt trong Bảo mật đăng nhập")
		return
	}
	ctx := r.Context()
	if err := s.lite.clear2FA(ctx, t.user); err != nil {
		writeInternal(w, r, err)
		return
	}
	_, _ = s.pool.Exec(ctx, `UPDATE sessions SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL`, t.user)
	tenant, _ := platformhttp.TenantID(ctx)
	actor, _ := platformhttp.UserID(ctx)
	_ = s.q.InsertTenantAudit(ctx, dbgen.InsertTenantAuditParams{
		TenantID: tenant, ActorUserID: pgUUID(actor), Action: "member.2fa_reset", Target: t.row.Email,
		Metadata: "{}", RequestID: platformhttp.RequestID(ctx),
	})
	platformhttp.WriteData(w, http.StatusOK, map[string]bool{"reset": true})
}

func affected(res sql.Result, err error) int64 {
	if err != nil || res == nil {
		return 0
	}
	n, _ := res.RowsAffected()
	return n
}
