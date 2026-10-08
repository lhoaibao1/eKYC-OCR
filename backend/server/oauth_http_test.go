package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type fakeTokenEndpoint struct{ claims map[string]any }

func (f fakeTokenEndpoint) RoundTrip(r *http.Request) (*http.Response, error) {
	payload, _ := json.Marshal(f.claims)
	token := "e30." + base64.RawURLEncoding.EncodeToString(payload) + ".sig"
	body, _ := json.Marshal(map[string]string{"id_token": token})
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(body))), Header: http.Header{}, Request: r}, nil
}

func withTokenEndpoint(t *testing.T, claims map[string]any) {
	t.Helper()
	old := oauthHTTP
	oauthHTTP = &http.Client{Transport: fakeTokenEndpoint{claims}}
	t.Cleanup(func() { oauthHTTP = old })
}

func TestOAuthExchangeChecksClaims(t *testing.T) {
	s := &Server{}
	st := oauthState{Nonce: "n1", Verifier: "v"}
	google := oauthProviderConfig{ClientID: "cid", ClientSecret: "sec"}
	exp := time.Now().Add(time.Hour).Unix()
	base := func() map[string]any {
		return map[string]any{"iss": "https://accounts.google.com", "aud": "cid", "sub": "123", "exp": exp, "nonce": "n1", "email": "a@b.c", "email_verified": true}
	}
	cases := []struct {
		name   string
		edit   func(map[string]any)
		wantOK bool
	}{
		{"valid", func(map[string]any) {}, true},
		{"wrong audience", func(c map[string]any) { c["aud"] = "other" }, false},
		{"audience list", func(c map[string]any) { c["aud"] = []string{"x", "cid"} }, true},
		{"wrong nonce", func(c map[string]any) { c["nonce"] = "n2" }, false},
		{"expired", func(c map[string]any) { c["exp"] = time.Now().Add(-time.Hour).Unix() }, false},
		{"wrong issuer", func(c map[string]any) { c["iss"] = "https://evil.example" }, false},
		{"no subject", func(c map[string]any) { c["sub"] = "" }, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := base()
			tc.edit(c)
			withTokenEndpoint(t, c)
			_, err := s.oauthExchange(context.Background(), "google", google, "https://x/cb", "code", st)
			if (err == nil) != tc.wantOK {
				t.Fatalf("err = %v, want ok=%v", err, tc.wantOK)
			}
		})
	}
}

func TestOAuthMicrosoftIssuerAndTenant(t *testing.T) {
	s := &Server{}
	st := oauthState{Nonce: "n1", Verifier: "v"}
	org := "11111111-2222-3333-4444-555555555555"
	exp := time.Now().Add(time.Hour).Unix()
	claims := map[string]any{"iss": "https://login.microsoftonline.com/" + org + "/v2.0", "tid": org, "aud": "cid", "sub": "s", "oid": "o", "exp": exp, "nonce": "n1"}
	withTokenEndpoint(t, claims)
	if _, err := s.oauthExchange(context.Background(), "microsoft", oauthProviderConfig{ClientID: "cid", Tenant: "common"}, "cb", "code", st); err != nil {
		t.Fatalf("common tenant: %v", err)
	}
	other := oauthProviderConfig{ClientID: "cid", Tenant: "99999999-2222-3333-4444-555555555555"}
	if _, err := s.oauthExchange(context.Background(), "microsoft", other, "cb", "code", st); err == nil {
		t.Fatal("a token from another organisation must be refused")
	}
	claims["iss"] = "https://login.microsoftonline.com/someone-else/v2.0"
	withTokenEndpoint(t, claims)
	if _, err := s.oauthExchange(context.Background(), "microsoft", oauthProviderConfig{ClientID: "cid", Tenant: "common"}, "cb", "code", st); err == nil {
		t.Fatal("issuer must match tid")
	}
}

func TestOAuthEmailTrust(t *testing.T) {
	org := "11111111-2222-3333-4444-555555555555"
	cases := []struct {
		name   string
		prov   string
		claims oauthClaims
		cfg    oauthProviderConfig
		want   bool
	}{
		{"google verified", "google", oauthClaims{EmailVerified: true}, oauthProviderConfig{}, true},
		{"google verified string", "google", oauthClaims{EmailVerified: "true"}, oauthProviderConfig{}, true},
		{"google unverified", "google", oauthClaims{EmailVerified: false}, oauthProviderConfig{}, false},
		{"microsoft personal", "microsoft", oauthClaims{Tid: msConsumerTenant}, oauthProviderConfig{Tenant: "common"}, true},
		{"microsoft any org on common", "microsoft", oauthClaims{Tid: org}, oauthProviderConfig{Tenant: "common"}, false},
		{"microsoft configured org", "microsoft", oauthClaims{Tid: org}, oauthProviderConfig{Tenant: org}, true},
	}
	for _, tc := range cases {
		if got := oauthEmailTrusted(tc.prov, tc.claims, tc.cfg); got != tc.want {
			t.Errorf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
}

func TestCleanPublicURL(t *testing.T) {
	good := map[string]string{"https://app.3rdvn.io.vn": "https://app.3rdvn.io.vn", "https://app.3rdvn.io.vn/": "https://app.3rdvn.io.vn", "http://127.0.0.1:3412": "http://127.0.0.1:3412"}
	for in, want := range good {
		if got, err := cleanPublicURL(in); err != nil || got != want {
			t.Errorf("%q: got %q %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "http://app.example.com", "https://a.b/path", "https://u@a.b", "javascript:alert(1)"} {
		if _, err := cleanPublicURL(bad); err == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
}

// fakeZalo answers the Zalo token endpoint (checking the secret_key header and PKCE verifier) and the Graph
// profile endpoint (checking the access_token header).
type fakeZalo struct{ t *testing.T }

func (f fakeZalo) RoundTrip(r *http.Request) (*http.Response, error) {
	reply := func(v any) (*http.Response, error) {
		body, _ := json.Marshal(v)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(body))), Header: http.Header{}, Request: r}, nil
	}
	switch {
	case strings.HasPrefix(r.URL.String(), zaloTokenURL):
		_ = r.ParseForm()
		if r.Header.Get("secret_key") != "zsecret" || r.PostForm.Get("app_id") != "zapp" || r.PostForm.Get("code_verifier") != "ver" || r.PostForm.Get("code") != "good" {
			return reply(map[string]any{"error": -14002, "error_name": "Invalid request"})
		}
		return reply(map[string]any{"access_token": "at-1", "expires_in": "3600"})
	case strings.HasPrefix(r.URL.String(), "https://graph.zalo.me/"):
		if r.Header.Get("access_token") != "at-1" {
			return reply(map[string]any{"error": 452, "message": "invalid token"})
		}
		return reply(map[string]any{"id": "8412345678901", "name": "Bảo Zalo", "error": 0, "message": "Success"})
	}
	f.t.Fatalf("unexpected request %s", r.URL)
	return nil, nil
}

func TestZaloExchange(t *testing.T) {
	old := oauthHTTP
	oauthHTTP = &http.Client{Transport: fakeZalo{t}}
	t.Cleanup(func() { oauthHTTP = old })
	p := oauthProviderConfig{ClientID: "zapp", ClientSecret: "zsecret"}
	st := oauthState{Verifier: "ver", State: "st"}
	claims, err := zaloExchange(context.Background(), p, "good", st)
	if err != nil || claims.Sub != "8412345678901" || claims.Name != "Bảo Zalo" || claims.Email != "" {
		t.Fatalf("claims %+v err %v", claims, err)
	}
	if _, err := zaloExchange(context.Background(), p, "bad", st); err == nil {
		t.Fatal("a refused code must fail")
	}
	if _, err := zaloExchange(context.Background(), oauthProviderConfig{ClientID: "zapp", ClientSecret: "wrong"}, "good", st); err == nil {
		t.Fatal("a wrong secret must fail")
	}
	link := zaloAuthorize(p, "https://app.test/api/v1/auth/oauth/zalo/callback", st)
	for _, want := range []string{"app_id=zapp", "code_challenge=", "state=st", "redirect_uri=https%3A%2F%2Fapp.test%2Fapi%2Fv1%2Fauth%2Foauth%2Fzalo%2Fcallback"} {
		if !strings.Contains(link, want) {
			t.Fatalf("authorize url %s lacks %s", link, want)
		}
	}
}
