package server

import (
	"context"
	"crypto/subtle"
	"html"
	"regexp"

	"github.com/go-chi/chi/v5"

	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// Zalo sign-in (Zalo OAuth v4 with PKCE). Zalo is not OpenID Connect: there is no ID token, the code is traded
// for an access token (app secret in the secret_key header) and the profile comes from the Graph API.
// A web login gives the Zalo user id and name only — no email and no phone number (the phone needs a Zalo
// Mini App and the user's consent there). So a Zalo account signs in only once it has been linked from
// Account → Đăng nhập liên kết; it never creates or matches an account by itself.

var zaloVerifyPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{6,80}$`)

// zaloSiteVerify serves Zalo's domain-verification page (GET /auth/oauth/zalo/site-verify/{code}); the web app
// forwards /zalo_verifier<code>.html here. Only the code saved in settings answers.
func (s *Server) zaloSiteVerify(w http.ResponseWriter, r *http.Request) {
	code := chi.URLParam(r, "code")
	cfg, err := s.oauthConfig(r.Context())
	if err != nil || cfg.Zalo.Verify == "" || subtle.ConstantTimeCompare([]byte(code), []byte(cfg.Zalo.Verify)) != 1 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<html><head><meta property="zalo-platform-site-verification" content="%s" /></head><body>There Is No Limit To What You Can Accomplish Using Zalo!</body></html>`, html.EscapeString(code))
}

var (
	zaloAuthorizeURL = "https://oauth.zaloapp.com/v4/permission"
	zaloTokenURL     = "https://oauth.zaloapp.com/v4/access_token"
	zaloProfileURL   = "https://graph.zalo.me/v2.0/me?fields=id,name"
)

func zaloAuthorize(p oauthProviderConfig, redirect string, st oauthState) string {
	challenge := sha256.Sum256([]byte(st.Verifier))
	q := url.Values{
		"app_id":         {p.ClientID},
		"redirect_uri":   {redirect},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])},
		"state":          {st.State},
	}
	return zaloAuthorizeURL + "?" + q.Encode()
}

func zaloExchange(ctx context.Context, p oauthProviderConfig, code string, st oauthState) (oauthClaims, error) {
	var claims oauthClaims
	if code == "" {
		return claims, errors.New("missing code")
	}
	form := url.Values{"code": {code}, "app_id": {p.ClientID}, "grant_type": {"authorization_code"}, "code_verifier": {st.Verifier}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, zaloTokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return claims, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("secret_key", p.ClientSecret)
	var tok struct {
		AccessToken string `json:"access_token"`
		Error       any    `json:"error"`
		ErrorName   string `json:"error_name"`
		Description string `json:"error_description"`
	}
	if err := zaloJSON(req, &tok); err != nil {
		return claims, err
	}
	if tok.AccessToken == "" {
		return claims, fmt.Errorf("zalo token: %v %s %s", tok.Error, tok.ErrorName, trim(tok.Description, 200))
	}
	req, err = http.NewRequestWithContext(ctx, http.MethodGet, zaloProfileURL, nil)
	if err != nil {
		return claims, err
	}
	req.Header.Set("access_token", tok.AccessToken)
	var me struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Error   int    `json:"error"`
		Message string `json:"message"`
	}
	if err := zaloJSON(req, &me); err != nil {
		return claims, err
	}
	if me.Error != 0 || me.ID == "" {
		return claims, fmt.Errorf("zalo profile: %d %s", me.Error, trim(me.Message, 200))
	}
	claims.Sub, claims.Name = me.ID, me.Name
	return claims, nil
}

func zaloJSON(req *http.Request, out any) error {
	req.Header.Set("Accept", "application/json")
	res, err := oauthHTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("zalo %d: %s", res.StatusCode, trim(string(body), 300))
	}
	return json.Unmarshal(body, out)
}
