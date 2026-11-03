package server

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/google/uuid"

	"github.com/3rdvn/affiliate-saas/backend/internal/auth"
	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Passkeys (owner, 2026-11-01: "thêm kiểu passkey như vân tay hoặc khuôn mặt FaceID … giống như app bank sẽ tự nhận
// diện thiết bị"): WebAuthn credentials kept by the device itself — Touch ID on a Mac, Face ID / Touch ID on an
// iPhone, the fingerprint on Android, Windows Hello. A signed-in person turns it on for a device in Tài khoản (password
// asked again, so a borrowed session cannot plant one); afterwards that device signs in with one touch, no email or
// password. The private key never leaves the device; the server keeps the public key (SQLite user_passkey). User
// verification is required, so a passkey sign-in stands for password and 2FA code together.

const (
	passkeyTTL     = 5 * time.Minute
	passkeyPerUser = 10
	passkeyPending = 5000 // open challenges at most, so the public start endpoint cannot fill the table
)

var passkeyReady sync.Map // *sql.DB → struct{}

func (l *liteDB) ensurePasskeys(ctx context.Context) error {
	if _, ok := passkeyReady.Load(l.db); ok {
		return nil
	}
	_, err := l.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS user_passkey (
  id TEXT PRIMARY KEY, user_id TEXT NOT NULL, credential TEXT NOT NULL, name TEXT NOT NULL,
  created_at INTEGER NOT NULL, last_used_at INTEGER NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS user_passkey_user ON user_passkey(user_id);
CREATE TABLE IF NOT EXISTS passkey_challenge (
  token_hash TEXT PRIMARY KEY, user_id TEXT NOT NULL, kind TEXT NOT NULL, session TEXT NOT NULL, expires_at INTEGER NOT NULL);`)
	if err == nil {
		passkeyReady.Store(l.db, struct{}{})
	}
	return err
}

type passkeyUser struct {
	user  dbgen.User
	creds []webauthn.Credential
}

func (u passkeyUser) WebAuthnID() []byte                         { id := u.user.ID; return id[:] }
func (u passkeyUser) WebAuthnName() string                       { return u.user.Email }
func (u passkeyUser) WebAuthnCredentials() []webauthn.Credential { return u.creds }
func (u passkeyUser) WebAuthnDisplayName() string {
	if strings.TrimSpace(u.user.DisplayName) != "" {
		return u.user.DisplayName
	}
	return u.user.Email
}

// passkeyHosts are the sites a passkey may belong to; the Đối soát app always uses its own domain.
var passkeyHosts = map[string]bool{"doisoat.3rdvn.io.vn": true, "app.3rdvn.io.vn": true, "uat-app.3rdvn.io.vn": true, "localhost": true}

func passkeyRP(r *http.Request) (*webauthn.WebAuthn, error) {
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if DoisoatApp {
		host = "doisoat.3rdvn.io.vn"
	}
	if !passkeyHosts[host] {
		return nil, errors.New("passkey không dùng được trên tên miền này")
	}
	origin := "https://" + host
	if host == "localhost" {
		origin = "http://" + r.Host
	}
	return webauthn.New(&webauthn.Config{RPID: host, RPDisplayName: "3RDHub Vietnam", RPOrigins: []string{origin}})
}

type passkeyRow struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Created  int64  `json:"created_at"`
	LastUsed int64  `json:"last_used_at"`
	cred     webauthn.Credential
}

func (l *liteDB) passkeysOf(ctx context.Context, uid uuid.UUID) ([]passkeyRow, error) {
	if err := l.ensurePasskeys(ctx); err != nil {
		return nil, err
	}
	rows, err := l.db.QueryContext(ctx, `SELECT id, name, created_at, last_used_at, credential FROM user_passkey WHERE user_id = ? ORDER BY created_at`, uid.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []passkeyRow
	for rows.Next() {
		var p passkeyRow
		var raw string
		if err := rows.Scan(&p.ID, &p.Name, &p.Created, &p.LastUsed, &raw); err != nil {
			return nil, err
		}
		if json.Unmarshal([]byte(raw), &p.cred) != nil {
			continue
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func credsOf(list []passkeyRow) []webauthn.Credential {
	out := make([]webauthn.Credential, 0, len(list))
	for _, p := range list {
		out = append(out, p.cred)
	}
	return out
}

// saveChallenge keeps the ceremony state server side under a one-time ticket the browser sends back.
func (l *liteDB) savePasskeyChallenge(ctx context.Context, uid uuid.UUID, kind string, session *webauthn.SessionData) (string, error) {
	if err := l.ensurePasskeys(ctx); err != nil {
		return "", err
	}
	now := time.Now().Unix()
	_, _ = l.db.ExecContext(ctx, `DELETE FROM passkey_challenge WHERE expires_at <= ?`, now)
	var open int
	_ = l.db.QueryRowContext(ctx, `SELECT count(*) FROM passkey_challenge`).Scan(&open)
	if open >= passkeyPending {
		return "", errBusy
	}
	raw, err := json.Marshal(session)
	if err != nil {
		return "", err
	}
	token, err := newToken()
	if err != nil {
		return "", err
	}
	user := ""
	if uid != uuid.Nil {
		user = uid.String()
	}
	_, err = l.db.ExecContext(ctx, `INSERT INTO passkey_challenge(token_hash, user_id, kind, session, expires_at) VALUES (?,?,?,?,?)`,
		hex.EncodeToString(hashToken(token)), user, kind, string(raw), time.Now().Add(passkeyTTL).Unix())
	return token, err
}

var errBusy = errors.New("busy")

// takeChallenge spends a ticket: whoever deletes the row owns it, a replay finds nothing.
func (l *liteDB) takePasskeyChallenge(ctx context.Context, token, kind string) (string, webauthn.SessionData, bool) {
	var session webauthn.SessionData
	if token == "" || l.ensurePasskeys(ctx) != nil {
		return "", session, false
	}
	th := hex.EncodeToString(hashToken(token))
	var user, raw string
	err := l.db.QueryRowContext(ctx, `SELECT user_id, session FROM passkey_challenge WHERE token_hash = ? AND kind = ? AND expires_at > ?`, th, kind, time.Now().Unix()).Scan(&user, &raw)
	if err != nil {
		return "", session, false
	}
	res, err := l.db.ExecContext(ctx, `DELETE FROM passkey_challenge WHERE token_hash = ?`, th)
	if affected(res, err) != 1 || json.Unmarshal([]byte(raw), &session) != nil {
		return "", session, false
	}
	return user, session, true
}

// GET /account/passkeys
func (s *Server) listPasskeys(w http.ResponseWriter, r *http.Request) {
	uid, _ := platformhttp.UserID(r.Context())
	list, err := s.lite.passkeysOf(r.Context(), uid)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if list == nil {
		list = []passkeyRow{}
	}
	platformhttp.WriteData(w, http.StatusOK, list)
}

// POST /account/passkeys/start {password} → {ticket, options}
func (s *Server) passkeyRegisterStart(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid, _ := platformhttp.UserID(ctx)
	var body struct {
		Password string `json:"password"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	user, err := s.q.GetUserByID(ctx, uid)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	// Someone who signs in only with Google / Microsoft has no password to repeat (the page hides the field for them,
	// from the same passwordUnknown answer).
	if !s.passwordUnknown(ctx, uid) && auth.VerifyPassword(user.PasswordHash, body.Password) != nil {
		platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "mật khẩu không đúng")
		return
	}
	rp, err := passkeyRP(r)
	if err != nil {
		badRequest(w, r, err.Error())
		return
	}
	list, err := s.lite.passkeysOf(ctx, uid)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if len(list) >= passkeyPerUser {
		badRequest(w, r, "tối đa 10 thiết bị, xóa bớt thiết bị cũ trước")
		return
	}
	// No exclusion list (owner, 2026-11-01: "passkey được phép 2-3 thiết bị … xóa r là k thêm lại đc nữa"): Apple and
	// Google sync passkeys between a person's devices, so the iPhone already holds the Mac's key and would refuse as
	// "already registered". Each device simply adds its own; the list in Cài đặt shows and removes them.
	pu := passkeyUser{user: user, creds: credsOf(list)}
	creation, session, err := rp.BeginRegistration(pu,
		webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{
			AuthenticatorAttachment: protocol.Platform, // the device's own Face ID / Touch ID / fingerprint
			RequireResidentKey:      protocol.ResidentKeyRequired(),
			ResidentKey:             protocol.ResidentKeyRequirementRequired,
			UserVerification:        protocol.VerificationRequired,
		}),
		webauthn.WithConveyancePreference(protocol.PreferNoAttestation),
	)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	ticket, err := s.lite.savePasskeyChallenge(ctx, uid, "register", session)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"ticket": ticket, "options": creation})
}

// POST /account/passkeys {ticket, name, credential}
func (s *Server) passkeyRegisterFinish(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid, _ := platformhttp.UserID(ctx)
	var body struct {
		Ticket     string          `json:"ticket"`
		Name       string          `json:"name"`
		Credential json.RawMessage `json:"credential"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	owner, session, ok := s.lite.takePasskeyChallenge(ctx, body.Ticket, "register")
	if !ok || owner != uid.String() {
		platformhttp.WriteError(w, r, http.StatusUnauthorized, "ticket_expired", "hết thời gian, bấm bật lại")
		return
	}
	rp, err := passkeyRP(r)
	if err != nil {
		badRequest(w, r, err.Error())
		return
	}
	user, err := s.q.GetUserByID(ctx, uid)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	list, err := s.lite.passkeysOf(ctx, uid)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	parsed, err := protocol.ParseCredentialCreationResponseBytes(body.Credential)
	if err != nil {
		badRequest(w, r, "thiết bị trả về dữ liệu không hợp lệ")
		return
	}
	cred, err := rp.CreateCredential(passkeyUser{user: user, creds: credsOf(list)}, session, parsed)
	if err != nil {
		s.log.Warn("passkey register", "user", uid, "err", err)
		badRequest(w, r, "không xác thực được thiết bị, thử lại")
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" || utf8.RuneCountInString(name) > 60 {
		name = "Thiết bị"
	}
	raw, err := json.Marshal(cred)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	id := base64.RawURLEncoding.EncodeToString(cred.ID)
	res, err := s.lite.db.ExecContext(ctx, `INSERT INTO user_passkey(id, user_id, credential, name, created_at) VALUES (?,?,?,?,?)
ON CONFLICT(id) DO UPDATE SET credential = excluded.credential, name = excluded.name, created_at = excluded.created_at WHERE user_passkey.user_id = excluded.user_id`,
		id, uid.String(), string(raw), name, time.Now().Unix())
	if affected(res, err) != 1 {
		if err == nil {
			err = errors.New("passkey id belongs to another account")
		}
		writeInternal(w, r, err)
		return
	}
	_ = s.q.InsertPlatformAudit(ctx, dbgen.InsertPlatformAuditParams{ActorUserID: pgUUID(uid), Action: "auth.passkey.add", Target: user.Email,
		Metadata: `{"device":` + jsonString(name) + `}`, RequestID: platformhttp.RequestID(ctx)})
	platformhttp.WriteData(w, http.StatusCreated, map[string]any{"id": id, "name": name})
}

// DELETE /account/passkeys/{id}
func (s *Server) deletePasskey(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid, _ := platformhttp.UserID(ctx)
	if err := s.lite.ensurePasskeys(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	res, err := s.lite.db.ExecContext(ctx, `DELETE FROM user_passkey WHERE id = ? AND user_id = ?`, chi.URLParam(r, "id"), uid.String())
	if affected(res, err) != 1 {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "không thấy thiết bị")
		return
	}
	_ = s.q.InsertPlatformAudit(ctx, dbgen.InsertPlatformAuditParams{ActorUserID: pgUUID(uid), Action: "auth.passkey.remove", Target: chi.URLParam(r, "id"),
		Metadata: "{}", RequestID: platformhttp.RequestID(ctx)})
	w.WriteHeader(http.StatusNoContent)
}

// POST /auth/passkey/start → {ticket, options}: no email asked, the device offers the passkeys it holds for this site.
func (s *Server) passkeyLoginStart(w http.ResponseWriter, r *http.Request) {
	rp, err := passkeyRP(r)
	if err != nil {
		badRequest(w, r, err.Error())
		return
	}
	assertion, session, err := rp.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	ticket, err := s.lite.savePasskeyChallenge(r.Context(), uuid.Nil, "login", session)
	if errors.Is(err, errBusy) {
		platformhttp.WriteError(w, r, http.StatusTooManyRequests, "too_many", "hệ thống đang bận, thử lại sau")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"ticket": ticket, "options": assertion})
}

// POST /auth/passkey/finish {ticket, credential} → same answer as a password sign-in.
func (s *Server) passkeyLoginFinish(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var body struct {
		Ticket     string          `json:"ticket"`
		Credential json.RawMessage `json:"credential"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	failed := func() {
		platformhttp.WriteError(w, r, http.StatusUnauthorized, "passkey_failed", "không đăng nhập được bằng thiết bị này, hãy dùng mật khẩu")
	}
	_, session, ok := s.lite.takePasskeyChallenge(ctx, body.Ticket, "login")
	if !ok {
		platformhttp.WriteError(w, r, http.StatusUnauthorized, "ticket_expired", "hết thời gian, thử lại")
		return
	}
	rp, err := passkeyRP(r)
	if err != nil {
		badRequest(w, r, err.Error())
		return
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(body.Credential)
	if err != nil {
		failed()
		return
	}
	var found dbgen.User
	handler := func(_, userHandle []byte) (webauthn.User, error) {
		uid, err := uuid.FromBytes(userHandle)
		if err != nil {
			return nil, err
		}
		user, err := s.q.GetUserByID(ctx, uid)
		if err != nil {
			return nil, err
		}
		list, err := s.lite.passkeysOf(ctx, uid)
		if err != nil {
			return nil, err
		}
		found = user
		return passkeyUser{user: user, creds: credsOf(list)}, nil
	}
	_, cred, err := rp.ValidatePasskeyLogin(handler, session, parsed)
	if err != nil || cred == nil || cred.Authenticator.CloneWarning {
		if found.ID != uuid.Nil {
			s.logAccess(r, found.ID, "login_failed", "passkey", "")
		}
		s.log.Info("passkey login refused", "err", err)
		failed()
		return
	}
	if found.Status != "active" {
		failed()
		return
	}
	if raw, err := json.Marshal(cred); err == nil { // keep the sign counter current
		_, _ = s.lite.db.ExecContext(ctx, `UPDATE user_passkey SET credential = ?, last_used_at = ? WHERE id = ? AND user_id = ?`,
			string(raw), time.Now().Unix(), base64.RawURLEncoding.EncodeToString(cred.ID), found.ID.String())
	}
	s.finishLoginAs(w, r, found, "auth.passkey")
}

// POST /auth/passkey/known {id} → {known}: whether the passkey this browser remembers still exists here (owner,
// 2026-11-01: a Mac popped the "scan this QR with your phone" sheet because it remembered a key it does not hold).
// Passkey ids are random 16+ byte values, so answering yes / no tells nothing to someone guessing.
func (s *Server) passkeyKnown(w http.ResponseWriter, r *http.Request) {
	// Review 2026-11-02: open to anyone, so it must not be a free way to test which passkey ids exist.
	if !signupLimiter.allow("passkey-known:"+platformhttp.ClientIP(r), 60, 10*time.Minute) {
		tooMany(w, r)
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	if err := platformhttp.Decode(r, &body); err != nil || body.ID == "" || len(body.ID) > 512 {
		badRequest(w, r, "invalid json")
		return
	}
	if err := s.lite.ensurePasskeys(r.Context()); err != nil {
		writeInternal(w, r, err)
		return
	}
	var n int
	_ = s.lite.db.QueryRowContext(r.Context(), `SELECT count(*) FROM user_passkey WHERE id = ?`, body.ID).Scan(&n)
	platformhttp.WriteData(w, http.StatusOK, map[string]bool{"known": n > 0})
}

func jsonString(v string) string {
	b, _ := json.Marshal(v)
	return string(b)
}
