package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// The eKYC module answers only the eKYC site's paths; everything else is 404.
func TestEKYCOnlyPaths(t *testing.T) {
	h := ekycOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }))
	for path, want := range map[string]int{
		"/healthz": 200, "/api/v1/ekyc/open": 200, "/api/v1/ekyc/test/link": 200, "/api/v1/features": 200,
		"/api/v1/auth/login": 404, "/api/v1/tenant/kyc": 404, "/api/v1/tenant/wallet": 404, "/api/partner/v1/orders": 404,
		"/api/v1/ekycx": 404, "/internal/doisoat/v1/x": 404,
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != want {
			t.Errorf("%s: %d, want %d", path, rec.Code, want)
		}
	}
}

// The test endpoints are shut unless the module runs as eKYC and the token matches.
func TestEKYCTestGuard(t *testing.T) {
	s := &Server{}
	ok := false
	h := s.ekycTest(func(w http.ResponseWriter, r *http.Request) { ok = true })
	t.Setenv("HUB_EKYC_TEST_TOKEN", "tok")
	for _, c := range []struct {
		app   bool
		token string
		want  bool
	}{{false, "tok", false}, {true, "", false}, {true, "bad", false}, {true, "tok", true}} {
		EKYCApp, ok = c.app, false
		req := httptest.NewRequest("POST", "/", nil)
		req.Header.Set("X-Test-Token", c.token)
		h(httptest.NewRecorder(), req)
		if ok != c.want {
			t.Errorf("app=%v token=%q: opened=%v, want %v", c.app, c.token, ok, c.want)
		}
	}
	EKYCApp = false
}
