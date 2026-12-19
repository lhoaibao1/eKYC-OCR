package server

import (
	"crypto/subtle"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// EKYCApp: this process is the eKYC module on its own (HUB_ROLE=ekyc, owner, 2026-12-19: "riêng 1 cái module eKYC").
// Same code as HUB, but it only answers the eKYC site's own paths; every other path is 404. Nothing else is
// reachable, no jobs run, nothing goes out. Meant for a UAT copy with test data.
var EKYCApp = os.Getenv("HUB_ROLE") == "ekyc"

// ekycAppPaths: what the eKYC site itself calls (ekyc_http.go) plus the look it shows.
var ekycAppPaths = []string{
	"/api/v1/ekyc/", "/api/v1/features", "/api/v1/brand", "/api/v1/brand-assets/", "/api/v1/appearance",
	"/api/v1/legal/", "/api/v1/share-meta", "/api/v1/ref/",
}

func ekycOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if p == "/healthz" || p == "/readyz" {
			next.ServeHTTP(w, r)
			return
		}
		for _, a := range ekycAppPaths {
			if p == strings.TrimSuffix(a, "/") || strings.HasPrefix(p, a) {
				next.ServeHTTP(w, r)
				return
			}
		}
		http.NotFound(w, r)
	})
}

// ekycTest guards the test endpoints: off unless HUB_EKYC_TEST_TOKEN is set, and only for the one test person
// named by HUB_EKYC_TEST_USER. Never on Prod (the role must be ekyc).
func (s *Server) ekycTest(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		want := os.Getenv("HUB_EKYC_TEST_TOKEN")
		got := r.Header.Get("X-Test-Token")
		if !EKYCApp || want == "" || subtle.ConstantTimeCompare([]byte(want), []byte(got)) != 1 {
			http.NotFound(w, r)
			return
		}
		next(w, r)
	}
}

func (s *Server) ekycTestUser(w http.ResponseWriter, r *http.Request) (user, tenant, member uuid.UUID, ok bool) {
	user, err := uuid.Parse(os.Getenv("HUB_EKYC_TEST_USER"))
	if err != nil {
		platformhttp.WriteError(w, r, http.StatusConflict, "no_test_user", "HUB_EKYC_TEST_USER is not set")
		return
	}
	if err := s.pool.QueryRow(r.Context(), `SELECT tenant_id, id FROM tenant_users WHERE user_id = $1 ORDER BY created_at LIMIT 1`, user).Scan(&tenant, &member); err != nil {
		platformhttp.WriteError(w, r, http.StatusConflict, "no_test_user", "the test person has no unit")
		return
	}
	return user, tenant, member, true
}

// ekycTestLink: POST /ekyc/test/link {"phone":bool} — a fresh one-time eKYC link for the test person.
func (s *Server) ekycTestLink(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, tenant, member, ok := s.ekycTestUser(w, r)
	if !ok {
		return
	}
	var opts struct {
		Phone bool `json:"phone"`
	}
	_ = platformhttp.Decode(r, &opts)
	kind := ""
	if opts.Phone {
		kind = "phone"
	}
	if err := s.lite.ensureEKYC(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	token, err := newLinkToken()
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	now := time.Now()
	_, _ = s.lite.db.ExecContext(ctx, `DELETE FROM kyc_handoff WHERE expires_at < ? OR user_id = ?`, now.Unix(), user.String())
	if _, err := s.lite.db.ExecContext(ctx, `INSERT INTO kyc_handoff(token_hash, user_id, tenant_id, member_id, expires_at, created_at, kind) VALUES (?,?,?,?,?,?,?)`,
		tokenHex(token), user.String(), tenant.String(), member.String(), now.Add(handoffTTL).Unix(), now.Unix(), kind); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"url": s.ekycLink(r, token), "expires_at": now.Add(handoffTTL)})
}

// ekycTestResults: GET /ekyc/test/results — where the test person's eKYC stands (no photos).
func (s *Server) ekycTestResults(w http.ResponseWriter, r *http.Request) {
	user, _, _, ok := s.ekycTestUser(w, r)
	if !ok {
		return
	}
	k, found, err := s.lite.KYC(r.Context(), user)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if !found {
		platformhttp.WriteData(w, http.StatusOK, map[string]any{"status": "none"})
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{
		"status": k.Status, "full_name": k.FullName, "id_number": k.IDNumber, "date_of_birth": k.DateOfBirth,
		"from_qr": k.FromQR, "submitted_at": k.SubmittedAt, "liveness": k.Liveness, "device": k.Device,
	})
}

// ekycTestReset: POST /ekyc/test/reset — forget the test person's eKYC so it can be tried again.
func (s *Server) ekycTestReset(w http.ResponseWriter, r *http.Request) {
	user, _, _, ok := s.ekycTestUser(w, r)
	if !ok {
		return
	}
	if err := s.lite.ensureKYC(r.Context()); err != nil {
		writeInternal(w, r, err)
		return
	}
	_, _ = s.lite.db.ExecContext(r.Context(), `DELETE FROM kyc_request WHERE user_id = ?`, user.String())
	_, _ = s.lite.db.ExecContext(r.Context(), `DELETE FROM kyc_handoff WHERE user_id = ?`, user.String())
	_, _ = s.lite.db.ExecContext(r.Context(), `DELETE FROM kyc_session WHERE user_id = ?`, user.String())
	platformhttp.WriteData(w, http.StatusOK, map[string]string{"status": "none"})
}
