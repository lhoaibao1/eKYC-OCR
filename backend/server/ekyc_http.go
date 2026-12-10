package server

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// The eKYC site (owner, 2026-09-29): identity checks run on their own web (ekyc.3rdvn.io.vn), not inside the app,
// and it cannot be used on its own. Only the app makes a link, and only while the person is required to identify
// themselves. The link works once: opening it trades it for an eKYC session held by that browser tab (30 minutes,
// ended by sending), and the link is dead from then on. Neither opens anything but the person's own eKYC. On a
// computer the link is also shown as a QR code to finish on a phone.
//
// Anti-spoofing: the face check is a challenge the server makes up on the spot — five actions in random order
// (turn left / right, look up / down, blink, smile, open the mouth). A recorded video or a script cannot know
// the order in advance, the steps must be done within minutes of being issued and at a human pace, the challenge
// can be used once. Three photos are kept: turned left, turned right, and straight on.

const (
	handoffTTL   = 30 * time.Minute
	challengeTTL = 3 * time.Minute
	ekycSetting  = "ekyc_url"
	ekycOnKey    = "ekyc_enabled"
)

// ekycEnabled: eKYC can be switched off per unit (owner, 2026-09-29). Off: nobody is sent to the eKYC site;
// people type their identity details into their account instead. On unless switched off.
func (s *Server) ekycEnabled(ctx context.Context, tenant uuid.UUID) bool {
	v, err := s.lite.TenantSetting(ctx, tenant, ekycOnKey)
	return err != nil || v != "0"
}

func (l *liteDB) ensureEKYC(ctx context.Context) error {
	_, err := l.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS kyc_handoff (
  token_hash TEXT PRIMARY KEY,
  user_id TEXT NOT NULL,
  tenant_id TEXT NOT NULL,
  member_id TEXT NOT NULL,
  expires_at INTEGER NOT NULL,
  created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS kyc_session (
  token_hash TEXT PRIMARY KEY,
  user_id TEXT NOT NULL,
  tenant_id TEXT NOT NULL,
  member_id TEXT NOT NULL,
  expires_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS kyc_challenge (
  id TEXT PRIMARY KEY,
  user_id TEXT NOT NULL,
  steps TEXT NOT NULL,
  expires_at INTEGER NOT NULL,
  used INTEGER NOT NULL DEFAULT 0
);`)
	if err != nil {
		return err
	}
	// "phone": a link made to be finished on a phone (shown as a QR code), and the session it becomes.
	for _, c := range [][2]string{{"kyc_handoff", "kind"}, {"kyc_session", "via"}, {"kyc_session", "progress"}} {
		var n int
		if err := l.db.QueryRowContext(ctx, `SELECT count(*) FROM pragma_table_info('`+c[0]+`') WHERE name = ?`, c[1]).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			if _, err := l.db.ExecContext(ctx, `ALTER TABLE `+c[0]+` ADD COLUMN `+c[1]+` TEXT NOT NULL DEFAULT ''`); err != nil {
				return err
			}
		}
	}
	return nil
}

type kycChallenge struct {
	ID    string   `json:"id"`
	Steps []string `json:"steps"`
}

// newChallenge: five actions in random order — always a turn to the left and one to the right (those two are
// photographed, with the straight-on portrait at the end), plus three others drawn from looking up / down,
// blinking, smiling and opening the mouth. Never the same action twice in a row.
func newChallenge() []string {
	pick := func(n int) int {
		v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
		if err != nil {
			return 0
		}
		return int(v.Int64())
	}
	others := []string{"up", "down", "blink", "smile", "mouth"}
	for {
		steps := []string{"left", "right"}
		for len(steps) < 5 {
			steps = append(steps, others[pick(len(others))])
		}
		for i := len(steps) - 1; i > 0; i-- { // shuffle
			j := pick(i + 1)
			steps[i], steps[j] = steps[j], steps[i]
		}
		ok := true
		for i := 1; i < len(steps); i++ {
			ok = ok && steps[i] != steps[i-1]
		}
		if ok {
			return steps
		}
	}
}

// photographed: the challenge steps whose photo is kept.
func photographed(action string) bool { return action == "left" || action == "right" }

// takeChallenge returns the challenge if it belongs to the person, is unused and fresh, and marks it used.
func (l *liteDB) takeChallenge(ctx context.Context, user uuid.UUID, id string) (kycChallenge, bool) {
	if l.ensureEKYC(ctx) != nil || id == "" {
		return kycChallenge{}, false
	}
	res, err := l.db.ExecContext(ctx, `UPDATE kyc_challenge SET used = 1 WHERE id = ? AND user_id = ? AND used = 0 AND expires_at > ?`, id, user.String(), time.Now().Unix())
	if err != nil {
		return kycChallenge{}, false
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return kycChallenge{}, false
	}
	var raw string
	if l.db.QueryRowContext(ctx, `SELECT steps FROM kyc_challenge WHERE id = ?`, id).Scan(&raw) != nil {
		return kycChallenge{}, false
	}
	c := kycChallenge{ID: id}
	return c, json.Unmarshal([]byte(raw), &c.Steps) == nil && len(c.Steps) > 0
}

// ekycBase is where the eKYC site lives: the saved address, else the app's own /ekyc.
func (s *Server) ekycBase(r *http.Request) string {
	if v, err := s.lite.TenantSetting(r.Context(), uuid.Nil, ekycSetting); err == nil && v != "" {
		return v
	}
	return s.appBase(r) + "/ekyc"
}

func (s *Server) appBase(r *http.Request) string {
	if cfg, err := s.signupConfig(r.Context()); err == nil && cfg.PublicURL != "" {
		return cfg.PublicURL
	}
	if o, err := s.oauthConfig(r.Context()); err == nil && o.PublicURL != "" {
		return o.PublicURL
	}
	return "https://" + r.Host
}

// kycHandoff: POST /account/kyc/handoff — a one-time link to the eKYC site for the signed-in person.
func (s *Server) kycHandoff(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid, _ := platformhttp.UserID(ctx)
	tenant, _ := platformhttp.TenantID(ctx)
	member, _ := platformhttp.TenantUserID(ctx)
	if !s.kycRequired(r) {
		platformhttp.WriteError(w, r, http.StatusConflict, "kyc_not_required", "identity verification is not required now")
		return
	}
	if !signupLimiter.allow("kyc-handoff:"+uid.String(), 20, time.Hour) {
		tooMany(w, r)
		return
	}
	if err := s.lite.ensureEKYC(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	var opts struct {
		Phone bool `json:"phone"`
	}
	_ = platformhttp.Decode(r, &opts) // no body: a link for this device
	kind := ""
	if opts.Phone {
		kind = "phone"
	}
	token, err := newLinkToken()
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	now := time.Now()
	// One live link per person: a new one replaces the old.
	_, _ = s.lite.db.ExecContext(ctx, `DELETE FROM kyc_handoff WHERE expires_at < ? OR user_id = ?`, now.Unix(), uid.String())
	if _, err := s.lite.db.ExecContext(ctx, `INSERT INTO kyc_handoff(token_hash, user_id, tenant_id, member_id, expires_at, created_at, kind) VALUES (?,?,?,?,?,?,?)`,
		tokenHex(token), uid.String(), tenant.String(), member.String(), now.Add(handoffTTL).Unix(), now.Unix(), kind); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.idLog(ctx, tenant, uid, "ekyc.link_sent", uid, map[string]any{"phone": opts.Phone}) // identity_log.go
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"url": s.ekycLink(r, token), "expires_at": now.Add(handoffTTL)})
}

func (s *Server) ekycLink(r *http.Request, token string) string {
	base := s.ekycBase(r)
	if !strings.HasSuffix(base, "/ekyc") {
		base += "/ekyc"
	}
	return base + "?token=" + token
}

// ekycPhoneLink: POST /ekyc/phone-link — from the eKYC site on a computer, a fresh one-time link for the same
// person to finish on a phone (shown as a QR code). It replaces any earlier link.
func (s *Server) ekycPhoneLink(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid, _ := platformhttp.UserID(ctx)
	tenant, _ := platformhttp.TenantID(ctx)
	member, _ := platformhttp.TenantUserID(ctx)
	if !signupLimiter.allow("kyc-handoff:"+uid.String(), 20, time.Hour) {
		tooMany(w, r)
		return
	}
	token, err := newLinkToken()
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	now := time.Now()
	_, _ = s.lite.db.ExecContext(ctx, `DELETE FROM kyc_handoff WHERE expires_at < ? OR user_id = ?`, now.Unix(), uid.String())
	if _, err := s.lite.db.ExecContext(ctx, `INSERT INTO kyc_handoff(token_hash, user_id, tenant_id, member_id, expires_at, created_at, kind) VALUES (?,?,?,?,?,?,'phone')`,
		tokenHex(token), uid.String(), tenant.String(), member.String(), now.Add(handoffTTL).Unix(), now.Unix()); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.idLog(ctx, tenant, uid, "ekyc.link_sent", uid, map[string]any{"phone": true, "from": "ekyc"})
	platformhttp.WriteData(w, http.StatusOK, map[string]string{"url": s.ekycLink(r, token)})
}

// ekycOpen: POST /ekyc/open {token} — trades the one-time link for an eKYC session. The link is used up here.
func (s *Server) ekycOpen(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !signupLimiter.allow("kyc-open:"+platformhttp.ClientIP(r), 30, 10*time.Minute) {
		tooMany(w, r)
		return
	}
	var body struct {
		Token string `json:"token"`
	}
	if err := platformhttp.Decode(r, &body); err != nil || body.Token == "" || s.lite.ensureEKYC(ctx) != nil {
		platformhttp.WriteError(w, r, http.StatusUnauthorized, "kyc_link", "open eKYC from your account")
		return
	}
	tx, err := s.lite.db.BeginTx(ctx, nil)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer tx.Rollback()
	var user, tenant, member, kind string
	err = tx.QueryRowContext(ctx, `SELECT user_id, tenant_id, member_id, kind FROM kyc_handoff WHERE token_hash = ? AND expires_at > ?`, tokenHex(body.Token), time.Now().Unix()).Scan(&user, &tenant, &member, &kind)
	if err != nil {
		platformhttp.WriteError(w, r, http.StatusUnauthorized, "kyc_link_used", "this eKYC link was already used or has expired")
		return
	}
	session, err := newToken()
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM kyc_handoff WHERE token_hash = ?`, tokenHex(body.Token)); err != nil {
		writeInternal(w, r, err)
		return
	}
	_, _ = tx.ExecContext(ctx, `DELETE FROM kyc_session WHERE expires_at < ?`, time.Now().Unix()) // a computer's session stays while the phone opens its own
	if _, err := tx.ExecContext(ctx, `INSERT INTO kyc_session(token_hash, user_id, tenant_id, member_id, expires_at, via) VALUES (?,?,?,?,?,?)`,
		tokenHex(session), user, tenant, member, time.Now().Add(handoffTTL).Unix(), kind); err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := tx.Commit(); err != nil {
		writeInternal(w, r, err)
		return
	}
	if tid, err := uuid.Parse(tenant); err == nil {
		uid, _ := uuid.Parse(user)
		s.idLog(ctx, tid, uid, "ekyc.opened", uid, map[string]any{"via": kind, "device": deviceOf(r.UserAgent())})
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]string{"session": session})
}

// ekycAuth lets the eKYC site act for the person holding an eKYC session (X-KYC-Token), for the eKYC endpoints
// only.
func (s *Server) ekycAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimSpace(r.Header.Get("X-KYC-Token"))
		if token == "" || s.lite.ensureEKYC(r.Context()) != nil {
			platformhttp.WriteError(w, r, http.StatusUnauthorized, "kyc_link", "open eKYC from your account again")
			return
		}
		var user, tenant, member string
		err := s.lite.db.QueryRowContext(r.Context(), `SELECT user_id, tenant_id, member_id FROM kyc_session WHERE token_hash = ? AND expires_at > ?`, tokenHex(token), time.Now().Unix()).Scan(&user, &tenant, &member)
		if errors.Is(err, sql.ErrNoRows) || err != nil {
			platformhttp.WriteError(w, r, http.StatusUnauthorized, "kyc_link", "this eKYC session has ended, open it from your account again")
			return
		}
		uid, e1 := uuid.Parse(user)
		tid, e2 := uuid.Parse(tenant)
		mid, e3 := uuid.Parse(member)
		if e1 != nil || e2 != nil || e3 != nil {
			platformhttp.WriteError(w, r, http.StatusUnauthorized, "kyc_link", "open eKYC from your account again")
			return
		}
		ctx := platformhttp.WithTenant(platformhttp.WithUser(r.Context(), uid), tid, mid)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// endEKYCSession closes the session once the identity has been sent.
func (s *Server) endEKYCSession(r *http.Request) {
	if token := strings.TrimSpace(r.Header.Get("X-KYC-Token")); token != "" {
		_, _ = s.lite.db.ExecContext(r.Context(), `DELETE FROM kyc_session WHERE token_hash = ?`, tokenHex(token))
	}
}

// ekycMe: GET /ekyc/me — who the link is for, where their eKYC stands, and where to go back to.
func (s *Server) ekycMe(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid, _ := platformhttp.UserID(ctx)
	// The page polls this while waiting for a phone (every 2–20 s). A page that goes wrong must not be able to swamp
	// the API on this shared server: 90 asks a minute per person is plenty.
	if !signupLimiter.allow("kyc-me:"+uid.String(), 90, time.Minute) {
		tooMany(w, r)
		return
	}
	user, err := s.q.GetUserByID(ctx, uid)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	k, _, err := s.lite.KYC(ctx, uid)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	look := s.loadAppearance(ctx)
	// A phone has opened the QR link and is working on it: this computer must wait, and shows where the phone is.
	phone, step := s.lite.phoneState(ctx, uid.String())
	platformhttp.WriteData(w, http.StatusOK, map[string]any{
		"phone_active": phone, "phone_step": step,
		"name": user.DisplayName, "email": user.Email, "status": k.Status, "note": k.Note,
		"brand": look.ProductName, "return_url": s.appBase(r) + "/account/identity?done=1",
		"consent_needed": s.needConsent(ctx, uid, consentBiometric), // the unticked box before sending (consent.go)
	})
}

// ekycChallenge: POST /ekyc/challenge — a fresh random face check.
func (s *Server) ekycChallenge(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid, _ := platformhttp.UserID(ctx)
	if !signupLimiter.allow("kyc-challenge:"+uid.String(), 30, time.Hour) {
		tooMany(w, r)
		return
	}
	c := kycChallenge{ID: uuid.NewString(), Steps: newChallenge()}
	raw, _ := json.Marshal(c.Steps)
	if _, err := s.lite.db.ExecContext(ctx, `INSERT INTO kyc_challenge(id, user_id, steps, expires_at) VALUES (?,?,?,?)`,
		c.ID, uid.String(), string(raw), time.Now().Add(challengeTTL).Unix()); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"id": c.ID, "steps": c.Steps, "seconds": int(challengeTTL / time.Second)})
}

// ekycSettings: GET/PUT /ekyc-settings {enabled, url} — eKYC on or off for the unit, and where the site lives.
func (s *Server) getEKYCSettings(w http.ResponseWriter, r *http.Request) {
	v, _ := s.lite.TenantSetting(r.Context(), uuid.Nil, ekycSetting)
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"url": v, "effective": s.ekycBase(r), "enabled": s.ekycEnabled(r.Context(), s.tenantOf(r))})
}

func (s *Server) putEKYCSettings(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	var body struct {
		URL     string `json:"url"`
		Enabled *bool  `json:"enabled"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	before, _ := s.lite.TenantSetting(r.Context(), uuid.Nil, ekycSetting)
	wasOn := s.ekycEnabled(r.Context(), s.tenantOf(r))
	if body.Enabled != nil {
		on := "1"
		if !*body.Enabled {
			on = "0"
		}
		if err := s.lite.SaveTenantSetting(r.Context(), s.tenantOf(r), ekycOnKey, on); err != nil {
			writeInternal(w, r, err)
			return
		}
	}
	url := strings.TrimRight(strings.TrimSpace(body.URL), "/")
	if url != "" {
		clean, err := cleanPublicURL(url)
		if err != nil {
			badRequest(w, r, "address must be https://…")
			return
		}
		url = clean
	}
	if err := s.lite.SaveTenantSetting(r.Context(), uuid.Nil, ekycSetting, url); err != nil {
		writeInternal(w, r, err)
		return
	}
	if on := s.ekycEnabled(r.Context(), s.tenantOf(r)); before != url || on != wasOn {
		s.idLog(r.Context(), s.tenantOf(r), uuid.Nil, "ekyc.settings_changed", uuid.Nil, map[string]any{"enabled": on, "url": url}) // identity_log.go
	}
	s.getEKYCSettings(w, r)
}

// newLinkToken: 128 random bits as 22 URL-safe characters. The one-time eKYC link is short so its QR code stays
// sparse and quick for a phone camera to read; it is only stored hashed, lives 30 minutes and works once.
func newLinkToken() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

// revokeEKYC ends every open eKYC link and session of a person, except the session whose token is keep.
func (l *liteDB) revokeEKYC(ctx context.Context, user, keep string) {
	if l.ensureEKYC(ctx) != nil {
		return
	}
	_, _ = l.db.ExecContext(ctx, `DELETE FROM kyc_handoff WHERE user_id = ?`, user)
	_, _ = l.db.ExecContext(ctx, `DELETE FROM kyc_session WHERE user_id = ? AND token_hash <> ?`, user, keep)
}

// ekycPhoneCancel: POST /ekyc/phone-link/cancel — from the computer: stop waiting for the phone and carry on here.
// The QR link dies, and so does a phone session that was already open.
func (s *Server) ekycPhoneCancel(w http.ResponseWriter, r *http.Request) {
	uid, _ := platformhttp.UserID(r.Context())
	s.lite.revokeEKYC(r.Context(), uid.String(), tokenHex(strings.TrimSpace(r.Header.Get("X-KYC-Token"))))
	platformhttp.WriteData(w, http.StatusOK, map[string]bool{"ok": true})
}

// kycHandoffCancel: POST /account/kyc/handoff/cancel — the same from the app, where the QR code was shown.
func (s *Server) kycHandoffCancel(w http.ResponseWriter, r *http.Request) {
	uid, _ := platformhttp.UserID(r.Context())
	s.lite.revokeEKYC(r.Context(), uid.String(), "")
	platformhttp.WriteData(w, http.StatusOK, map[string]bool{"ok": true})
}

// phoneState: is a phone working on this person's eKYC (it opened the QR link), and at which step.
func (l *liteDB) phoneState(ctx context.Context, user string) (bool, string) {
	if l.ensureEKYC(ctx) != nil {
		return false, ""
	}
	var step string
	err := l.db.QueryRowContext(ctx, `SELECT progress FROM kyc_session WHERE user_id = ? AND via = 'phone' AND expires_at > ? ORDER BY rowid DESC LIMIT 1`, user, time.Now().Unix()).Scan(&step)
	return err == nil, step
}

var ekycSteps = map[string]bool{"start": true, "front": true, "back": true, "info": true, "face": true, "sending": true}

// ekycProgress: POST /ekyc/progress {step} — the eKYC page says which step it is on, so a computer waiting for a
// phone can show it.
func (s *Server) ekycProgress(w http.ResponseWriter, r *http.Request) {
	step := strings.TrimSpace(r.FormValue("step"))
	if !ekycSteps[step] {
		badRequest(w, r, "unknown step")
		return
	}
	_, _ = s.lite.db.ExecContext(r.Context(), `UPDATE kyc_session SET progress = ? WHERE token_hash = ?`, step, tokenHex(strings.TrimSpace(r.Header.Get("X-KYC-Token"))))
	w.WriteHeader(http.StatusNoContent)
}
