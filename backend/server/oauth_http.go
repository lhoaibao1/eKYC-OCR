package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Sign-in with Google and Microsoft (OpenID Connect, authorization code + PKCE).
//
// Rules:
//   - It never creates users. A provider account opens an existing, active user only.
//   - A provider account is matched by its stable subject once it is linked. The first time, it is matched by
//     email only when the provider vouches for that email: Google's email_verified, or a Microsoft personal
//     account, or an account in the one Microsoft organisation the admin configured. Anything else has to be
//     linked from the account page after a password sign-in.
//   - Client IDs and secrets live in SQLite (install-wide setting), never in .env, and the secret is write-only.

const (
	oauthSettingKey  = "oauth_config"
	oauthStateCookie = "hub_oauth"
	msConsumerTenant = "9188040d-6c67-4c5b-b112-36a304b66dad"
)

var (
	msTenantPattern = regexp.MustCompile(`^(common|organizations|consumers|[0-9a-fA-F-]{36}|[a-z0-9.-]+\.[a-z]{2,})$`)
	oauthHTTP       = &http.Client{Timeout: 15 * time.Second}
)

type oauthProviderConfig struct {
	Enabled      bool   `json:"enabled"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret,omitempty"`
	Tenant       string `json:"tenant,omitempty"` // Microsoft only
	Verify       string `json:"verify,omitempty"` // Zalo only: the domain-verification code (zalo_verifier<code>.html)
	// AllowedDomains limits sign-in to these email domains (empty = any). Used to keep Microsoft to staff.
	AllowedDomains []string `json:"allowed_domains,omitempty"`
}

type oauthConfig struct {
	PublicURL string              `json:"public_url"`
	Google    oauthProviderConfig `json:"google"`
	Microsoft oauthProviderConfig `json:"microsoft"`
	Zalo      oauthProviderConfig `json:"zalo"` // ClientID = Zalo App ID, ClientSecret = its secret key
}

func (c oauthConfig) provider(name string) (oauthProviderConfig, bool) {
	switch name {
	case "google":
		return c.Google, true
	case "microsoft":
		p := c.Microsoft
		if p.Tenant == "" {
			p.Tenant = "common"
		}
		return p, true
	case "zalo":
		return c.Zalo, true
	}
	return oauthProviderConfig{}, false
}

func (c oauthConfig) ready(name string) bool {
	p, ok := c.provider(name)
	return ok && p.Enabled && p.ClientID != "" && p.ClientSecret != "" && c.PublicURL != ""
}

func (c oauthConfig) redirectURI(name string) string {
	return strings.TrimRight(c.PublicURL, "/") + "/api/v1/auth/oauth/" + name + "/callback"
}

func (s *Server) oauthConfig(ctx context.Context) (oauthConfig, error) {
	var cfg oauthConfig
	raw, err := s.lite.TenantSetting(ctx, uuid.Nil, oauthSettingKey)
	if err != nil || raw == "" {
		return cfg, err
	}
	err = json.Unmarshal([]byte(raw), &cfg)
	cfg.PublicURL = uatPublicURL(cfg.PublicURL)
	return cfg, err
}

// ---- public: which buttons the login page shows ----

func (s *Server) oauthProviders(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.oauthConfig(r.Context())
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]bool{
		"google":    cfg.ready("google"),
		"microsoft": cfg.ready("microsoft"),
		"zalo":      cfg.ready("zalo"),
	})
}

// ---- admin settings ----

type oauthProviderView struct {
	Enabled     bool     `json:"enabled"`
	ClientID    string   `json:"client_id"`
	HasSecret   bool     `json:"has_secret"`
	Tenant      string   `json:"tenant,omitempty"`
	Verify      string   `json:"verify,omitempty"`
	Domains     []string `json:"allowed_domains"`
	RedirectURI string   `json:"redirect_uri"`
	Ready       bool     `json:"ready"`
}

func (s *Server) oauthSettingsView(cfg oauthConfig) map[string]any {
	view := func(name string) oauthProviderView {
		p, _ := cfg.provider(name)
		v := oauthProviderView{Enabled: p.Enabled, ClientID: p.ClientID, HasSecret: p.ClientSecret != "", Domains: p.AllowedDomains, RedirectURI: cfg.redirectURI(name), Ready: cfg.ready(name)}
		if v.Domains == nil {
			v.Domains = []string{}
		}
		if name == "microsoft" {
			v.Tenant = p.Tenant
		}
		if name == "zalo" {
			v.Verify = p.Verify
		}
		return v
	}
	return map[string]any{"public_url": cfg.PublicURL, "google": view("google"), "microsoft": view("microsoft"), "zalo": view("zalo")}
}

func (s *Server) getOAuthSettings(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	cfg, err := s.oauthConfig(r.Context())
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, s.oauthSettingsView(cfg))
}

type oauthProviderPatch struct {
	Enabled      bool      `json:"enabled"`
	ClientID     string    `json:"client_id"`
	ClientSecret *string   `json:"client_secret"` // nil keeps the stored one, "" clears it
	Tenant       string    `json:"tenant"`
	Domains      *[]string `json:"allowed_domains"` // nil keeps the stored list
	Verify       *string   `json:"verify"`          // Zalo only; nil keeps the stored code
}

func (s *Server) putOAuthSettings(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	var body struct {
		PublicURL string              `json:"public_url"`
		Google    oauthProviderPatch  `json:"google"`
		Microsoft oauthProviderPatch  `json:"microsoft"`
		Zalo      *oauthProviderPatch `json:"zalo"` // nil leaves Zalo as it is (older settings pages)
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	cfg, err := s.oauthConfig(r.Context())
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	public, err := cleanPublicURL(body.PublicURL)
	if err != nil {
		badRequest(w, r, err.Error())
		return
	}
	cfg.PublicURL = public
	apply := func(dst *oauthProviderConfig, p oauthProviderPatch) error {
		dst.Enabled = p.Enabled
		dst.ClientID = strings.TrimSpace(p.ClientID)
		if len(dst.ClientID) > 200 {
			return errors.New("client id is too long")
		}
		if p.Domains != nil {
			dst.AllowedDomains = nil
			for _, d := range *p.Domains {
				d = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(d), "@"))
				if d == "" {
					continue
				}
				if len(d) > 253 || !strings.Contains(d, ".") || strings.ContainsAny(d, " /@:") {
					return errors.New("allowed domain is invalid")
				}
				dst.AllowedDomains = append(dst.AllowedDomains, d)
			}
		}
		if len(dst.AllowedDomains) > 10 {
			return errors.New("at most 10 allowed domains")
		}
		if p.ClientSecret != nil {
			dst.ClientSecret = strings.TrimSpace(*p.ClientSecret)
			if len(dst.ClientSecret) > 400 {
				return errors.New("client secret is too long")
			}
		}
		return nil
	}
	if err := apply(&cfg.Google, body.Google); err != nil {
		badRequest(w, r, err.Error())
		return
	}
	if err := apply(&cfg.Microsoft, body.Microsoft); err != nil {
		badRequest(w, r, err.Error())
		return
	}
	if body.Zalo != nil {
		if err := apply(&cfg.Zalo, *body.Zalo); err != nil {
			badRequest(w, r, err.Error())
			return
		}
		cfg.Zalo.AllowedDomains = nil // Zalo has no email to filter on
		if v := body.Zalo.Verify; v != nil {
			code := strings.TrimSpace(*v)
			code = strings.TrimSuffix(strings.TrimPrefix(code, "zalo_verifier"), ".html")
			if code != "" && !zaloVerifyPattern.MatchString(code) {
				badRequest(w, r, "zalo verification code is invalid")
				return
			}
			cfg.Zalo.Verify = code
		}
	}
	tenant := strings.TrimSpace(body.Microsoft.Tenant)
	if tenant == "" {
		tenant = "common"
	}
	if !msTenantPattern.MatchString(tenant) {
		badRequest(w, r, "microsoft tenant must be common, organizations, consumers, a tenant id or a domain")
		return
	}
	cfg.Microsoft.Tenant = tenant
	raw, _ := json.Marshal(cfg)
	if err := s.lite.SaveTenantSetting(r.Context(), uuid.Nil, oauthSettingKey, string(raw)); err != nil {
		writeInternal(w, r, err)
		return
	}
	uid, _ := platformhttp.UserID(r.Context())
	_ = s.q.InsertPlatformAudit(r.Context(), dbgen.InsertPlatformAuditParams{
		ActorUserID: pgUUID(uid), Action: "auth.oauth_settings", Target: "oauth",
		Metadata: fmt.Sprintf(`{"google":%t,"microsoft":%t,"zalo":%t}`, cfg.Google.Enabled, cfg.Microsoft.Enabled, cfg.Zalo.Enabled), RequestID: platformhttp.RequestID(r.Context()),
	})
	platformhttp.WriteData(w, http.StatusOK, s.oauthSettingsView(cfg))
}

func cleanPublicURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("public url must look like https://app.example.com")
	}
	local := u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost"
	if u.Scheme != "https" && !(u.Scheme == "http" && local) {
		return "", errors.New("public url must use https")
	}
	return u.Scheme + "://" + u.Host, nil
}

// ---- the flow ----

type oauthEndpoints struct {
	authorize, token string
}

func oauthEndpointsFor(name string, p oauthProviderConfig) oauthEndpoints {
	if name == "google" {
		return oauthEndpoints{"https://accounts.google.com/o/oauth2/v2/auth", "https://oauth2.googleapis.com/token"}
	}
	base := "https://login.microsoftonline.com/" + url.PathEscape(p.Tenant) + "/oauth2/v2.0/"
	return oauthEndpoints{base + "authorize", base + "token"}
}

type oauthState struct {
	Provider string `json:"p"`
	State    string `json:"s"`
	Nonce    string `json:"n"`
	Verifier string `json:"v"`
	Link     string `json:"l,omitempty"` // user id when linking from the account page
	Mini     string `json:"m,omitempty"` // the Zalo Mini App's hand-off code (oauth_mini.go)
	Exp      int64  `json:"e"`
}

func randomURLToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// sessionUser reads the session cookie outside requireSession (the start route is public).
func (s *Server) sessionUser(r *http.Request) (dbgen.User, bool) {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil || cookie.Value == "" {
		return dbgen.User{}, false
	}
	sess, err := s.q.GetActiveSession(r.Context(), hashToken(cookie.Value))
	if err != nil {
		return dbgen.User{}, false
	}
	user, err := s.q.GetUserByID(r.Context(), sess.UserID)
	if err != nil || user.Status != "active" {
		return dbgen.User{}, false
	}
	return user, true
}

func (s *Server) oauthStart(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "provider")
	cfg, err := s.oauthConfig(r.Context())
	if err != nil || !cfg.ready(name) {
		http.Redirect(w, r, "/auth/login?oauth_error=disabled", http.StatusFound)
		return
	}
	p, _ := cfg.provider(name)
	st := oauthState{Provider: name, Exp: time.Now().Add(10 * time.Minute).Unix()}
	if code := r.URL.Query().Get("mini"); code != "" {
		if !miniCodeOK(code) {
			http.Error(w, "bad code", http.StatusBadRequest)
			return
		}
		st.Mini = code
	}
	if r.URL.Query().Get("link") == "1" {
		user, ok := s.sessionUser(r)
		if !ok {
			http.Redirect(w, r, "/auth/login", http.StatusFound)
			return
		}
		st.Link = user.ID.String()
	}
	for _, dst := range []*string{&st.State, &st.Nonce, &st.Verifier} {
		if *dst, err = randomURLToken(32); err != nil {
			writeInternal(w, r, err)
			return
		}
	}
	raw, _ := json.Marshal(st)
	http.SetCookie(w, &http.Cookie{
		Name: oauthStateCookie, Value: base64.RawURLEncoding.EncodeToString(raw), Path: "/api/v1/auth/oauth",
		HttpOnly: true, Secure: s.cfg.AppEnv == "production", SameSite: http.SameSiteLaxMode, MaxAge: 600,
	})
	if name == "zalo" {
		http.Redirect(w, r, zaloAuthorize(p, cfg.redirectURI(name), st), http.StatusFound)
		return
	}
	challenge := sha256.Sum256([]byte(st.Verifier))
	q := url.Values{
		"client_id":             {p.ClientID},
		"redirect_uri":          {cfg.redirectURI(name)},
		"response_type":         {"code"},
		"scope":                 {"openid email profile"},
		"state":                 {st.State},
		"nonce":                 {st.Nonce},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(challenge[:])},
		"code_challenge_method": {"S256"},
		"prompt":                {"select_account"},
	}
	http.Redirect(w, r, oauthEndpointsFor(name, p).authorize+"?"+q.Encode(), http.StatusFound)
}

type oauthClaims struct {
	Iss           string          `json:"iss"`
	Sub           string          `json:"sub"`
	Aud           json.RawMessage `json:"aud"`
	Exp           int64           `json:"exp"`
	Nonce         string          `json:"nonce"`
	Email         string          `json:"email"`
	EmailVerified any             `json:"email_verified"`
	Name          string          `json:"name"`
	Tid           string          `json:"tid"`
	Oid           string          `json:"oid"`
	Preferred     string          `json:"preferred_username"`
}

func (c oauthClaims) hasAudience(clientID string) bool {
	var one string
	if json.Unmarshal(c.Aud, &one) == nil {
		return one == clientID
	}
	var many []string
	if json.Unmarshal(c.Aud, &many) == nil {
		for _, a := range many {
			if a == clientID {
				return true
			}
		}
	}
	return false
}

func (s *Server) oauthCallback(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "provider")
	var st oauthState
	fail := func(code string) {
		http.SetCookie(w, &http.Cookie{Name: oauthStateCookie, Value: "", Path: "/api/v1/auth/oauth", MaxAge: -1})
		if st.Mini != "" {
			miniHandoff.put(st.Mini, miniResult{Error: code})
			writeMiniDone(w, false)
			return
		}
		http.Redirect(w, r, "/auth/login?oauth_error="+url.QueryEscape(code), http.StatusFound)
	}
	cookie, err := r.Cookie(oauthStateCookie)
	if err != nil {
		fail("state")
		return
	}
	rawState, err := base64.RawURLEncoding.DecodeString(cookie.Value)
	if err != nil || json.Unmarshal(rawState, &st) != nil || st.Provider != name || time.Now().Unix() > st.Exp ||
		subtle.ConstantTimeCompare([]byte(st.State), []byte(r.URL.Query().Get("state"))) != 1 {
		fail("state")
		return
	}
	linkDone := func(code string) { // a link attempt returns to the account page, not the login page
		http.SetCookie(w, &http.Cookie{Name: oauthStateCookie, Value: "", Path: "/api/v1/auth/oauth", MaxAge: -1})
		http.Redirect(w, r, "/account/sign-in?oauth="+url.QueryEscape(code), http.StatusFound)
	}
	if e := r.URL.Query().Get("error"); e != "" {
		if st.Link != "" {
			linkDone("cancelled")
		} else {
			fail("cancelled")
		}
		return
	}
	cfg, err := s.oauthConfig(r.Context())
	if err != nil || !cfg.ready(name) {
		fail("disabled")
		return
	}
	p, _ := cfg.provider(name)
	var claims oauthClaims
	if name == "zalo" {
		claims, err = zaloExchange(r.Context(), p, r.URL.Query().Get("code"), st)
	} else {
		claims, err = s.oauthExchange(r.Context(), name, p, cfg.redirectURI(name), r.URL.Query().Get("code"), st)
	}
	if err != nil {
		s.log.Warn("oauth exchange failed", "provider", name, "err", err)
		fail("exchange")
		return
	}
	subject := claims.Sub
	if name == "microsoft" && claims.Oid != "" && claims.Tid != "" {
		subject = claims.Tid + ":" + claims.Oid // stable across apps, unlike the pairwise sub
	}
	email := platformhttp.NormalizeEmail(claims.Email)
	if email == "" && name == "microsoft" && strings.Contains(claims.Preferred, "@") {
		email = platformhttp.NormalizeEmail(claims.Preferred)
	}
	ctx := r.Context()
	if !emailDomainAllowed(email, p.AllowedDomains) {
		if st.Link != "" {
			linkDone("domain")
		} else {
			fail("domain")
		}
		return
	}

	if st.Link != "" {
		uid, err := uuid.Parse(st.Link)
		current, ok := s.sessionUser(r)
		if err != nil || !ok || current.ID != uid {
			fail("state")
			return
		}
		if err := s.lite.LinkIdentity(ctx, name, subject, uid, email); err != nil {
			if errors.Is(err, errIdentityTaken) {
				linkDone("taken")
				return
			}
			writeInternal(w, r, err)
			return
		}
		linkDone("linked")
		return
	}

	userID, found, err := s.lite.IdentityUser(ctx, name, subject)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	var user dbgen.User
	if found {
		user, err = s.q.GetUserByID(ctx, userID)
	} else {
		if email == "" || !oauthEmailTrusted(name, claims, p) {
			fail("not_linked")
			return
		}
		user, err = s.q.GetUserByEmail(ctx, email)
		if err == nil && user.Status == "active" {
			_ = s.lite.LinkIdentity(ctx, name, subject, user.ID, email)
		}
		if isNotFound(err) {
			// A verified address with no account: continue to sign-up with it, if sign-up is open (on the web: the
			// mini app sends people there to finish).
			if _, _, open := s.signupOpen(ctx); !open || st.Mini != "" {
				fail("no_account")
				return
			}
			http.SetCookie(w, &http.Cookie{Name: oauthStateCookie, Value: "", Path: "/api/v1/auth/oauth", MaxAge: -1})
			displayName := strings.TrimSpace(claims.Name)
			if err := s.startSSOSignup(w, r, ssoPending{Provider: name, Subject: subject, Email: email, Name: displayName}); err != nil {
				writeInternal(w, r, err)
			}
			return
		}
	}
	if err != nil || user.Status != "active" {
		fail("no_account")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: oauthStateCookie, Value: "", Path: "/api/v1/auth/oauth", MaxAge: -1})
	token, err := s.startSession(w, r, user, "auth.login."+name)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if st.Mini != "" {
		miniHandoff.put(st.Mini, miniResult{Token: token})
		writeMiniDone(w, true)
		return
	}
	http.Redirect(w, r, "/dashboard", http.StatusFound)
}

func oauthEmailTrusted(name string, c oauthClaims, p oauthProviderConfig) bool {
	switch name {
	case "google":
		return c.EmailVerified == true || c.EmailVerified == "true"
	case "microsoft":
		if c.Tid == msConsumerTenant {
			return true // personal Microsoft accounts: Microsoft owns the address check
		}
		_, err := uuid.Parse(p.Tenant)
		return err == nil && strings.EqualFold(c.Tid, p.Tenant) // the one organisation the admin trusts
	}
	return false
}

// oauthExchange trades the code for tokens and checks the ID token claims. The token comes straight from the
// provider's token endpoint over TLS with our client secret, which OpenID Connect accepts in place of a
// signature check (Core 1.0, 3.1.3.7).
func (s *Server) oauthExchange(ctx context.Context, name string, p oauthProviderConfig, redirect, code string, st oauthState) (oauthClaims, error) {
	var claims oauthClaims
	if code == "" {
		return claims, errors.New("missing code")
	}
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {redirect},
		"client_id":     {p.ClientID},
		"client_secret": {p.ClientSecret},
		"code_verifier": {st.Verifier},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, oauthEndpointsFor(name, p).token, strings.NewReader(form.Encode()))
	if err != nil {
		return claims, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	res, err := oauthHTTP.Do(req)
	if err != nil {
		return claims, err
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode != http.StatusOK {
		return claims, fmt.Errorf("token endpoint %d: %s", res.StatusCode, trim(string(body), 300))
	}
	var tok struct {
		IDToken string `json:"id_token"`
	}
	if err := json.Unmarshal(body, &tok); err != nil || tok.IDToken == "" {
		return claims, errors.New("no id_token")
	}
	parts := strings.Split(tok.IDToken, ".")
	if len(parts) != 3 {
		return claims, errors.New("malformed id_token")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || json.Unmarshal(payload, &claims) != nil {
		return claims, errors.New("unreadable id_token")
	}
	if !claims.hasAudience(p.ClientID) {
		return claims, errors.New("audience mismatch")
	}
	if time.Now().Unix() > claims.Exp+60 {
		return claims, errors.New("id_token expired")
	}
	if subtle.ConstantTimeCompare([]byte(claims.Nonce), []byte(st.Nonce)) != 1 {
		return claims, errors.New("nonce mismatch")
	}
	switch name {
	case "google":
		if claims.Iss != "https://accounts.google.com" && claims.Iss != "accounts.google.com" {
			return claims, errors.New("issuer mismatch")
		}
	case "microsoft":
		if claims.Tid == "" || claims.Iss != "https://login.microsoftonline.com/"+claims.Tid+"/v2.0" {
			return claims, errors.New("issuer mismatch")
		}
		if _, err := uuid.Parse(p.Tenant); err == nil && !strings.EqualFold(claims.Tid, p.Tenant) {
			return claims, errors.New("wrong organisation")
		}
	}
	if claims.Sub == "" {
		return claims, errors.New("no subject")
	}
	return claims, nil
}

// ---- linked identities (account page) ----

func (s *Server) listOwnIdentities(w http.ResponseWriter, r *http.Request) {
	uid, _ := platformhttp.UserID(r.Context())
	rows, err := s.lite.UserIdentities(r.Context(), uid)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	cfg, _ := s.oauthConfig(r.Context())
	platformhttp.WriteData(w, http.StatusOK, map[string]any{
		"identities": rows,
		"providers":  map[string]bool{"google": cfg.ready("google"), "microsoft": cfg.ready("microsoft"), "zalo": cfg.ready("zalo")},
	})
}

func (s *Server) unlinkOwnIdentity(w http.ResponseWriter, r *http.Request) {
	uid, _ := platformhttp.UserID(r.Context())
	name := chi.URLParam(r, "provider")
	if name != "google" && name != "microsoft" && name != "zalo" {
		badRequest(w, r, "unknown provider")
		return
	}
	if err := s.lite.UnlinkIdentity(r.Context(), uid, name); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.listOwnIdentities(w, r)
}

// startSession is the shared tail of every successful sign-in.
func (s *Server) startSession(w http.ResponseWriter, r *http.Request, user dbgen.User, action string) (string, error) {
	token, err := newToken()
	if err != nil {
		return "", err
	}
	exp := time.Now().Add(s.sessionPolicy(r.Context()).Max)
	if _, err := s.q.CreateSession(r.Context(), dbgen.CreateSessionParams{
		UserID: user.ID, TokenHash: hashToken(token), ExpiresAt: pgTime(exp),
		UserAgent: trim(r.UserAgent(), 300), Ip: platformhttp.ClientIP(r),
	}); err != nil {
		return "", err
	}
	s.setSessionCookie(w, token, exp)
	s.logAccess(r, user.ID, "login", signInMethod(action), "")
	_ = s.q.InsertPlatformAudit(r.Context(), dbgen.InsertPlatformAuditParams{
		ActorUserID: pgUUID(user.ID), Action: action, Target: user.Email,
		Metadata: "{}", RequestID: platformhttp.RequestID(r.Context()),
	})
	return token, nil
}
