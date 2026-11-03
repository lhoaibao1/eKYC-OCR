package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// RFC 6238 appendix B: secret "12345678901234567890", T = 59 s → 94287082, so 287082 with six digits.
func TestTOTPVector(t *testing.T) {
	secret := []byte("12345678901234567890")
	if got := totpAt(secret, 59/30); got != "287082" {
		t.Fatalf("code at t=59: %s", got)
	}
	now := time.Unix(59, 0)
	step, ok := matchTOTP(secret, "287082", 0, now)
	if !ok || step != 1 {
		t.Fatalf("match: %d %v", step, ok)
	}
	if _, ok := matchTOTP(secret, "287082", step, now); ok {
		t.Fatal("a step that was already used must not match again")
	}
	if _, ok := matchTOTP(secret, "000000", 0, now); ok {
		t.Fatal("wrong code matched")
	}
	if _, ok := matchTOTP(secret, "287082", 0, time.Unix(59+300, 0)); ok {
		t.Fatal("a code from 5 minutes ago matched")
	}
}

func TestRecoveryCodes(t *testing.T) {
	c := randomRecovery()
	if len(c) != 11 || c[5] != '-' {
		t.Fatalf("shape: %q", c)
	}
	if hashCode(c) != hashCode(" "+c[:5]+c[6:]+" ") {
		t.Fatal("dash and spaces must not matter")
	}
}

func TestTwoStepSignInAndIdle(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	ctx := context.Background()
	if err := s.lite.ensureFixedRoles(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	var rid string
	_ = s.lite.db.QueryRowContext(ctx, `SELECT id FROM roles WHERE tenant_id = ? AND code = ?`, tenant.String(), "publisher").Scan(&rid)
	var tag [4]byte
	_, _ = rand.Read(tag[:])
	email := "twostep-" + hex.EncodeToString(tag[:]) + "@example.test"
	if _, err := s.createPublisherAccount(ctx, tenant, "Two Step", email, "password-123", uuid.MustParse(rid), "", memberProfile{}); err != nil {
		t.Fatal(err)
	}
	user, err := s.q.GetUserByEmail(ctx, email)
	if err != nil {
		t.Fatal(err)
	}
	post := func(h http.HandlerFunc, body any, asUser bool) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		if asUser {
			req = req.WithContext(platformhttp.WithUser(req.Context(), user.ID))
		}
		rec := httptest.NewRecorder()
		h(rec, req)
		return rec
	}
	data := func(rec *httptest.ResponseRecorder) map[string]any {
		var out struct {
			Data map[string]any `json:"data"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out.Data
	}
	now := func() int64 { return time.Now().Unix() / 30 }

	// Without 2FA a password is enough and a session cookie comes back.
	if rec := post(s.login, loginBody{Email: email, Password: "password-123"}, false); rec.Code != 200 || len(rec.Result().Cookies()) == 0 {
		t.Fatalf("plain sign-in: %d", rec.Code)
	}

	// Off by default: nothing can be set up until the unit switches it on.
	if rec := post(s.setup2FA, nil, true); rec.Code != 409 {
		t.Fatalf("setup while off: %d", rec.Code)
	}
	if err := s.lite.SaveTenantSetting(ctx, uuid.Nil, twofaKey, "optional"); err != nil {
		t.Fatal(err)
	}

	// Set up: a wrong code does not switch it on; the right one does and hands out recovery codes once.
	setup := data(post(s.setup2FA, nil, true))
	secret, err := b32.DecodeString(setup["secret"].(string))
	if err != nil || len(secret) != 20 {
		t.Fatalf("setup secret: %v", err)
	}
	if rec := post(s.enable2FA, map[string]string{"code": "000000"}, true); rec.Code != 401 {
		t.Fatalf("wrong code enabled 2FA: %d", rec.Code)
	}
	rec := post(s.enable2FA, map[string]string{"code": totpAt(secret, now())}, true)
	if rec.Code != 200 {
		t.Fatalf("enable: %d %s", rec.Code, rec.Body.String())
	}
	recovery := data(rec)["recovery_codes"].([]any)
	if len(recovery) != recoveryEach {
		t.Fatalf("recovery codes: %d", len(recovery))
	}

	// Now the password alone gives a ticket, no session.
	rec = post(s.login, loginBody{Email: email, Password: "password-123"}, false)
	out := data(rec)
	if rec.Code != 200 || out["two_factor"] != true || len(rec.Result().Cookies()) != 0 {
		t.Fatalf("expected a ticket without a session: %d %s", rec.Code, rec.Body.String())
	}
	ticket := out["ticket"].(string)
	if rec := post(s.login2FA, map[string]string{"ticket": ticket, "code": "123456"}, false); rec.Code != 401 {
		t.Fatalf("wrong code: %d", rec.Code)
	}
	// The step used to enable is spent; the next one is valid (the window allows one step ahead).
	rec = post(s.login2FA, map[string]string{"ticket": ticket, "code": totpAt(secret, now()+1)}, false)
	if rec.Code != 200 || len(rec.Result().Cookies()) == 0 {
		t.Fatalf("right code: %d %s", rec.Code, rec.Body.String())
	}
	cookie := rec.Result().Cookies()[0]
	if rec := post(s.login2FA, map[string]string{"ticket": ticket, "code": totpAt(secret, now()+1)}, false); rec.Code != 401 {
		t.Fatalf("a ticket must work once: %d", rec.Code)
	}

	// A recovery code signs in once.
	code := recovery[0].(string)
	ticket = data(post(s.login, loginBody{Email: email, Password: "password-123"}, false))["ticket"].(string)
	if rec := post(s.login2FA, map[string]string{"ticket": ticket, "code": code}, false); rec.Code != 200 {
		t.Fatalf("recovery code: %d", rec.Code)
	}
	ticket = data(post(s.login, loginBody{Email: email, Password: "password-123"}, false))["ticket"].(string)
	if rec := post(s.login2FA, map[string]string{"ticket": ticket, "code": code}, false); rec.Code != 401 {
		t.Fatalf("a recovery code must work once: %d", rec.Code)
	}

	// Switching the unit's 2FA off means the password is enough again, even for people who enrolled.
	_ = s.lite.SaveTenantSetting(ctx, uuid.Nil, twofaKey, "off")
	if rec := post(s.login, loginBody{Email: email, Password: "password-123"}, false); data(rec)["two_factor"] == true || len(rec.Result().Cookies()) == 0 {
		t.Fatalf("mode off must not ask for a code: %d", rec.Code)
	}
	_ = s.lite.SaveTenantSetting(ctx, uuid.Nil, twofaKey, "optional")

	// Idle: the session from above works, then goes dead after the idle limit and never comes back.
	call := func() int {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		s.requireSession(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })).ServeHTTP(rec, req)
		return rec.Code
	}
	if c := call(); c != 200 {
		t.Fatalf("fresh session: %d", c)
	}
	_, _ = s.pool.Exec(ctx, `UPDATE sessions SET last_seen_at = now() - interval '2 hours' WHERE token_hash = $1`, hashToken(cookie.Value))
	if c := call(); c != 401 {
		t.Fatalf("idle session still worked: %d", c)
	}
	_, _ = s.pool.Exec(ctx, `UPDATE sessions SET last_seen_at = now() WHERE token_hash = $1`, hashToken(cookie.Value))
	if c := call(); c != 401 {
		t.Fatalf("an ended session came back: %d", c)
	}

	// Turning it off needs the password and a code.
	if rec := post(s.disable2FA, map[string]string{"password": "wrong", "code": totpAt(secret, now()+1)}, true); rec.Code != 400 {
		t.Fatalf("disable with a wrong password: %d", rec.Code)
	}
	rec = post(s.disable2FA, map[string]string{"password": "password-123", "code": recovery[1].(string)}, true)
	if rec.Code != 200 || s.lite.totpEnabled(ctx, user.ID) {
		t.Fatalf("disable: %d", rec.Code)
	}
}
