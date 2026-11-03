package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Zalo Official Account (owner, 2026-10-30): the unit's OA, connected once by its admin. Cài đặt → Nội dung thông
// báo holds the app's ID and secret key (developers.zalo.me); "Kết nối OA" sends the OA admin to Zalo's permission
// page (OAuth v4 with PKCE), Zalo comes back to /api/v1/zalo/oa/callback with a code, and the server keeps the access
// token (≈25 h) and refresh token (3 months, single use). A loop on Prod renews the access token before it runs out,
// which also gives a new refresh token, so the connection never lapses. UAT never renews: its settings are a copy of
// Prod's and spending the refresh token there would cut Prod off (scripts/uat-refresh drops the setting).
// What the OA sends (messages to followers, ZNS) builds on zaloOAToken.
//
// Dùng chung OA (owner, 2026-10-30: the company website 3rdhubvietnam.tech "xài ké" the same OA for its own
// customers): a website holding the share key asks GET /api/v1/public/zalo-oa/token for the live access token and
// calls Zalo itself. It never gets the refresh token or the app secret, so renewing stays here alone.

const zaloOAKey = "zalo_oa"

var zaloOAAuth = "https://oauth.zaloapp.com/v4/oa"
var zaloOAOpenAPI = "https://openapi.zalo.me"
var zaloOAClient = &http.Client{Timeout: 20 * time.Second}
var zaloOAMu sync.Mutex

type zaloOAConfig struct {
	AppID       string `json:"app_id"`
	Secret      string `json:"secret"`
	OAID        string `json:"oa_id"`
	OAName      string `json:"oa_name"`
	Followers   int    `json:"followers"`
	Access      string `json:"access_token"`
	Refresh     string `json:"refresh_token"`
	Expires     int64  `json:"expires_at"`
	ConnectedAt int64  `json:"connected_at"`
	LastError   string `json:"last_error"`
	ShareHash   string `json:"share_hash"` // key of the website using this OA too
	ShareHint   string `json:"share_hint"`
	ShareAt     int64  `json:"share_at"`
	Verifier    string `json:"verifier"` // PKCE, for the connect in progress
	State       string `json:"state"`
	StateAt     int64  `json:"state_at"`
}

func (s *Server) zaloOAConfig(ctx context.Context) zaloOAConfig {
	var c zaloOAConfig
	if raw, _ := s.lite.TenantSetting(ctx, uuid.Nil, zaloOAKey); raw != "" {
		_ = json.Unmarshal([]byte(raw), &c)
	}
	return c
}

func (s *Server) saveZaloOA(ctx context.Context, c zaloOAConfig) error {
	raw, _ := json.Marshal(c)
	return s.lite.SaveTenantSetting(ctx, uuid.Nil, zaloOAKey, string(raw))
}

// zaloOACallback: the address registered as "Official Account Callback Url" in the Zalo app.
func (s *Server) zaloOACallback(ctx context.Context) string {
	base := "https://app.3rdvn.io.vn"
	if cfg, _ := s.oauthConfig(ctx); cfg.PublicURL != "" {
		base = cfg.PublicURL
	}
	return strings.TrimRight(base, "/") + "/api/v1/zalo/oa/callback"
}

func (s *Server) zaloOAView(ctx context.Context) map[string]any {
	c := s.zaloOAConfig(ctx)
	return map[string]any{
		"app_id": c.AppID, "has_secret": c.Secret != "", "connected": c.Refresh != "",
		"oa_id": c.OAID, "oa_name": c.OAName, "followers": c.Followers,
		"expires_at": c.Expires, "connected_at": c.ConnectedAt, "last_error": c.LastError,
		"callback_url": s.zaloOACallback(ctx), "uat": UATMode,
		"has_share_key": c.ShareHash != "", "share_hint": c.ShareHint, "share_at": c.ShareAt,
		"token_url": strings.TrimSuffix(s.zaloOACallback(ctx), "/zalo/oa/callback") + "/public/zalo-oa/token",
	}
}

// GET /tenant/zalo-oa
func (s *Server) getZaloOA(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	platformhttp.WriteData(w, http.StatusOK, s.zaloOAView(r.Context()))
}

// PUT /tenant/zalo-oa {app_id, secret} — the secret is write-only; empty keeps the saved one.
func (s *Server) putZaloOA(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	var body struct {
		AppID  string `json:"app_id"`
		Secret string `json:"secret"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	ctx := r.Context()
	zaloOAMu.Lock()
	defer zaloOAMu.Unlock()
	c := s.zaloOAConfig(ctx)
	app := strings.TrimSpace(body.AppID)
	if app == "" || strings.Trim(app, "0123456789") != "" {
		badRequest(w, r, "ID ứng dụng là dãy số trong developers.zalo.me")
		return
	}
	if app != c.AppID { // another app: the old tokens belong to the old one
		c = zaloOAConfig{AppID: app, Secret: c.Secret}
	}
	if v := strings.TrimSpace(body.Secret); v != "" {
		c.Secret = v
	}
	if c.Secret == "" {
		badRequest(w, r, "nhập khóa bí mật của ứng dụng")
		return
	}
	if err := s.saveZaloOA(ctx, c); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, s.zaloOAView(ctx))
}

// POST /tenant/zalo-oa/connect → {url}: Zalo's permission page for the OA admin.
func (s *Server) connectZaloOA(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	if UATMode {
		platformhttp.WriteError(w, r, http.StatusConflict, "uat", "UAT không kết nối OA: Zalo chỉ trả về địa chỉ Prod. Kết nối trên app.3rdvn.io.vn")
		return
	}
	ctx := r.Context()
	zaloOAMu.Lock()
	defer zaloOAMu.Unlock()
	c := s.zaloOAConfig(ctx)
	if c.AppID == "" || c.Secret == "" {
		badRequest(w, r, "lưu ID ứng dụng và khóa bí mật trước")
		return
	}
	var v, st [32]byte
	_, _ = rand.Read(v[:])
	_, _ = rand.Read(st[:])
	c.Verifier = base64.RawURLEncoding.EncodeToString(v[:])
	c.State = hex.EncodeToString(st[:16])
	c.StateAt = time.Now().Unix()
	if err := s.saveZaloOA(ctx, c); err != nil {
		writeInternal(w, r, err)
		return
	}
	challenge := sha256.Sum256([]byte(c.Verifier))
	q := url.Values{
		"app_id":         {c.AppID},
		"redirect_uri":   {s.zaloOACallback(ctx)},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])},
		"state":          {c.State},
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]string{"url": zaloOAAuth + "/permission?" + q.Encode()})
}

// GET /zalo/oa/callback?code&oa_id&state — public: Zalo sends the OA admin's browser here.
func (s *Server) zaloOACallbackHTTP(w http.ResponseWriter, r *http.Request) {
	back := func(result string) {
		http.Redirect(w, r, "/setting/zalo-bot?oa="+url.QueryEscape(result)+"#zalo-oa", http.StatusFound)
	}
	ctx := r.Context()
	q := r.URL.Query()
	zaloOAMu.Lock()
	defer zaloOAMu.Unlock()
	c := s.zaloOAConfig(ctx)
	if c.State == "" || q.Get("state") != c.State || time.Since(time.Unix(c.StateAt, 0)) > 30*time.Minute {
		back("expired")
		return
	}
	code := q.Get("code")
	if code == "" {
		back("denied")
		return
	}
	tok, err := zaloOATokenCall(ctx, c, url.Values{"code": {code}, "app_id": {c.AppID}, "grant_type": {"authorization_code"}, "code_verifier": {c.Verifier}})
	c.Verifier, c.State = "", ""
	if err != nil {
		c.LastError = trim(err.Error(), 200)
		_ = s.saveZaloOA(ctx, c)
		s.log.Warn("zalo oa connect failed", "err", err)
		back("failed")
		return
	}
	c.apply(tok)
	c.OAID = q.Get("oa_id")
	c.ConnectedAt = time.Now().Unix()
	c.LastError = ""
	s.zaloOAInfo(ctx, &c)
	if err := s.saveZaloOA(ctx, c); err != nil {
		back("failed")
		return
	}
	s.log.Info("zalo oa connected", "oa", c.OAID, "name", c.OAName)
	back("ok")
}

type zaloOATok struct {
	Access  string
	Refresh string
	Expires int64
}

func (c *zaloOAConfig) apply(t zaloOATok) {
	c.Access, c.Refresh, c.Expires = t.Access, t.Refresh, t.Expires
}

// zaloOATokenCall: POST /v4/oa/access_token (a code or a refresh token in, a token pair out).
func zaloOATokenCall(ctx context.Context, c zaloOAConfig, form url.Values) (zaloOATok, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, zaloOAAuth+"/access_token", strings.NewReader(form.Encode()))
	if err != nil {
		return zaloOATok{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("secret_key", c.Secret)
	res, err := zaloOAClient.Do(req)
	if err != nil {
		return zaloOATok{}, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<16))
	var out struct {
		Access    string          `json:"access_token"`
		Refresh   string          `json:"refresh_token"`
		ExpiresIn json.RawMessage `json:"expires_in"` // a string or a number
		Error     int             `json:"error"`
		ErrorName string          `json:"error_name"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return zaloOATok{}, fmt.Errorf("zalo oa token: HTTP %d", res.StatusCode)
	}
	if out.Access == "" || out.Refresh == "" {
		return zaloOATok{}, fmt.Errorf("zalo oa token: %s (%d)", out.ErrorName, out.Error)
	}
	secs, _ := strconv.ParseInt(strings.Trim(string(out.ExpiresIn), `"`), 10, 64)
	if secs <= 0 {
		secs = 3600
	}
	return zaloOATok{Access: out.Access, Refresh: out.Refresh, Expires: time.Now().Unix() + secs}, nil
}

// zaloOAInfo fills the OA's name, id and follower count (GET /v2.0/oa/getoa); best effort.
func (s *Server) zaloOAInfo(ctx context.Context, c *zaloOAConfig) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, zaloOAOpenAPI+"/v2.0/oa/getoa", nil)
	if err != nil {
		return
	}
	req.Header.Set("access_token", c.Access)
	res, err := zaloOAClient.Do(req)
	if err != nil {
		return
	}
	defer res.Body.Close()
	var out struct {
		Error int `json:"error"`
		Data  struct {
			OAID      string `json:"oa_id"`
			Name      string `json:"name"`
			Followers int    `json:"num_follower"`
		} `json:"data"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&out) == nil && out.Error == 0 {
		if out.Data.OAID != "" {
			c.OAID = out.Data.OAID
		}
		c.OAName, c.Followers = out.Data.Name, out.Data.Followers
	}
}

// zaloOARenew trades the refresh token for a new pair. Callers hold zaloOAMu.
func (s *Server) zaloOARenew(ctx context.Context, c *zaloOAConfig) error {
	if UATMode {
		return errors.New("UAT không gia hạn token OA")
	}
	tok, err := zaloOATokenCall(ctx, *c, url.Values{"refresh_token": {c.Refresh}, "app_id": {c.AppID}, "grant_type": {"refresh_token"}})
	if err != nil {
		c.LastError = trim(err.Error(), 200)
		_ = s.saveZaloOA(ctx, *c)
		return err
	}
	c.apply(tok)
	c.LastError = ""
	s.zaloOAInfo(ctx, c)
	return s.saveZaloOA(ctx, *c)
}

// zaloOAToken: a live access token for calls to the OA API, renewed when it has under an hour left.
func (s *Server) zaloOAToken(ctx context.Context) (string, error) {
	zaloOAMu.Lock()
	defer zaloOAMu.Unlock()
	c := s.zaloOAConfig(ctx)
	if c.Refresh == "" {
		return "", errors.New("chưa kết nối Zalo OA")
	}
	if time.Until(time.Unix(c.Expires, 0)) < time.Hour {
		if err := s.zaloOARenew(ctx, &c); err != nil {
			return "", err
		}
	}
	return c.Access, nil
}

// RunZaloOARenewLoop (Prod only) keeps the connection alive: the access token is renewed before it runs out even
// when nothing is sent, so the refresh token never ages past its 3 months.
func (s *Server) RunZaloOARenewLoop(ctx context.Context) {
	tick := time.NewTicker(10 * time.Minute)
	defer tick.Stop()
	for {
		if _, err := s.zaloOAToken(ctx); err != nil && !strings.Contains(err.Error(), "chưa kết nối") {
			s.log.Warn("zalo oa renew failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// POST /tenant/zalo-oa/check — renew if needed and read the OA's details again.
func (s *Server) checkZaloOA(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	ctx := r.Context()
	if _, err := s.zaloOAToken(ctx); err != nil {
		platformhttp.WriteError(w, r, http.StatusBadGateway, "zalo_oa", "OA chưa dùng được: "+trim(err.Error(), 200))
		return
	}
	zaloOAMu.Lock()
	c := s.zaloOAConfig(ctx)
	s.zaloOAInfo(ctx, &c)
	_ = s.saveZaloOA(ctx, c)
	zaloOAMu.Unlock()
	platformhttp.WriteData(w, http.StatusOK, s.zaloOAView(ctx))
}

// DELETE /tenant/zalo-oa/connection — forget the tokens (the app ID and secret stay).
func (s *Server) disconnectZaloOA(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	ctx := r.Context()
	zaloOAMu.Lock()
	c := s.zaloOAConfig(ctx)
	c = zaloOAConfig{AppID: c.AppID, Secret: c.Secret, ShareHash: c.ShareHash, ShareHint: c.ShareHint, ShareAt: c.ShareAt}
	err := s.saveZaloOA(ctx, c)
	zaloOAMu.Unlock()
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, s.zaloOAView(ctx))
}

// ---- dùng chung OA ----

var zaloOAShareLimiter = &windowLimiter{hits: map[string][]time.Time{}}

// GET /public/zalo-oa/token (Authorization: Token <share key>) → {access_token, expires_at, oa_id}. The token has at
// least an hour left (zaloOAToken renews before that); cache it until expires_at and ask again after.
func (s *Server) sharedZaloOAToken(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	h := strings.TrimSpace(r.Header.Get("Authorization"))
	key := ""
	for _, scheme := range []string{"Token ", "Bearer "} {
		if strings.HasPrefix(h, scheme) {
			key = strings.TrimSpace(h[len(scheme):])
		}
	}
	c := s.zaloOAConfig(ctx)
	if key == "" || c.ShareHash == "" || subtle.ConstantTimeCompare([]byte(hashAPIKey(key)), []byte(c.ShareHash)) != 1 {
		writeJSON(w, http.StatusUnauthorized, apiError("unauthorized", "Authorization: Token <key> is missing or invalid"))
		return
	}
	if !zaloOAShareLimiter.allow("share", 60, time.Minute) {
		writeJSON(w, http.StatusTooManyRequests, apiError("rate_limited", "cache the token until expires_at"))
		return
	}
	token, err := s.zaloOAToken(ctx)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, apiError("oa_unavailable", err.Error()))
		return
	}
	c = s.zaloOAConfig(ctx)
	writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{
		"access_token": token, "expires_at": time.Unix(c.Expires, 0).UTC().Format(time.RFC3339), "oa_id": c.OAID,
	}})
}

// POST /tenant/zalo-oa/share-key — a new key for the website, shown once; the old one stops working.
func (s *Server) rotateZaloOAShareKey(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	ctx := r.Context()
	key, err := newAPIKey()
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	zaloOAMu.Lock()
	c := s.zaloOAConfig(ctx)
	c.ShareHash, c.ShareHint, c.ShareAt = hashAPIKey(key), key[len(key)-4:], time.Now().Unix()
	err = s.saveZaloOA(ctx, c)
	zaloOAMu.Unlock()
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := s.zaloOAView(ctx)
	out["share_key"] = key
	platformhttp.WriteData(w, http.StatusOK, out)
}

// DELETE /tenant/zalo-oa/share-key — the website loses access.
func (s *Server) revokeZaloOAShareKey(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	ctx := r.Context()
	zaloOAMu.Lock()
	c := s.zaloOAConfig(ctx)
	c.ShareHash, c.ShareHint, c.ShareAt = "", "", 0
	err := s.saveZaloOA(ctx, c)
	zaloOAMu.Unlock()
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, s.zaloOAView(ctx))
}
