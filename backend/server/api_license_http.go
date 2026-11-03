package server

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/3rdvn/affiliate-saas/backend/internal/api_license"
	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	"github.com/3rdvn/affiliate-saas/backend/internal/usage"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

type apiLicenseBody struct {
	TenantID           uuid.UUID `json:"tenant_id"`
	Name               string    `json:"name"`
	Scopes             []string  `json:"scopes"`
	Modules            []string  `json:"modules"`
	RateLimitPerMinute int32     `json:"rate_limit_per_minute"`
	QuotaPerDay        int32     `json:"quota_per_day"`
	ExpiresAt          *string   `json:"expires_at"`
	IPAllowlist        []string  `json:"ip_allowlist"`
	Status             string    `json:"status"`
}

func (s *Server) createAPILicense(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "api_licenses.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	if !s.moduleAllowed(w, r, "api") {
		return
	}
	var body apiLicenseBody
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	if len(body.Scopes) == 0 || len(body.Modules) == 0 || body.RateLimitPerMinute < 0 || body.QuotaPerDay < 0 {
		badRequest(w, r, "scopes, modules, and non-negative limits are required")
		return
	}
	if body.IPAllowlist == nil {
		body.IPAllowlist = []string{}
	}
	var exp *time.Time
	if body.ExpiresAt != nil && *body.ExpiresAt != "" {
		t, err := time.Parse(time.RFC3339, *body.ExpiresAt)
		if err != nil {
			badRequest(w, r, "expires_at must be RFC3339")
			return
		}
		exp = &t
	}
	clientID, secret, err := api_license.NewCredentials()
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	row, err := s.q.CreateAPILicense(r.Context(), dbgen.CreateAPILicenseParams{
		TenantID: tenantID, ClientID: clientID, SecretHash: api_license.HashSecret(s.cfg.APILicenseSecret, secret),
		Name: strings.TrimSpace(body.Name), Scopes: body.Scopes, Modules: body.Modules,
		RateLimitPerMinute: body.RateLimitPerMinute, QuotaPerDay: body.QuotaPerDay,
		ExpiresAt: pgTimePtr(exp), IpAllowlist: body.IPAllowlist,
	})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusCreated, map[string]any{
		"id": row.ID, "client_id": row.ClientID, "secret": secret,
		"scopes": row.Scopes, "modules": row.Modules,
	})
}

func (s *Server) listAPILicenses(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "api_licenses.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	rows, err := s.q.ListAPILicenses(r.Context(), tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, map[string]any{
			"id": row.ID, "client_id": row.ClientID, "name": row.Name, "status": row.Status,
			"scopes": row.Scopes, "modules": row.Modules,
			"rate_limit_per_minute": row.RateLimitPerMinute, "quota_per_day": row.QuotaPerDay,
		})
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) revokeAPILicense(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "api_licenses.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		badRequest(w, r, "invalid id")
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	n, err := s.q.RevokeAPILicense(r.Context(), dbgen.RevokeAPILicenseParams{ID: id, TenantID: tenantID})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if n == 0 {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "api license not found")
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"id": id, "status": "revoked"})
}

func (s *Server) moduleAllowed(w http.ResponseWriter, r *http.Request, module string) bool {
	tenantID, _ := platformhttp.TenantID(r.Context())
	lic, err := s.q.GetCurrentLicense(r.Context(), tenantID)
	if err != nil || !lic.StartsAt.Valid {
		platformhttp.WriteError(w, r, http.StatusForbidden, "license_blocked", "no license")
		return false
	}
	res, err := s.evaluateLicense(r, lic)
	if err != nil {
		writeInternal(w, r, err)
		return false
	}
	if !res.Allows(module) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "license_blocked", "module is not licensed")
		return false
	}
	return true
}

func (s *Server) openPing(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := s.consumeAPI(w, r, "api.ping", "api")
	if !ok {
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"ok": true, "tenant_id": tenantID})
}

func (s *Server) consumeAPI(w http.ResponseWriter, r *http.Request, scope, module string) (uuid.UUID, bool) {
	lic, ok := s.authenticateInstallation(w, r)
	if !ok {
		return uuid.Nil, false
	}
	if !contains(lic.Scopes, scope) || !contains(lic.Modules, module) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing api scope or module")
		return uuid.Nil, false
	}
	tenantLic, err := s.q.GetCurrentLicense(r.Context(), lic.TenantID)
	if err != nil {
		platformhttp.WriteError(w, r, http.StatusForbidden, "license_blocked", "tenant license missing")
		return uuid.Nil, false
	}
	res, err := s.evaluateLicense(r, tenantLic)
	if err != nil {
		writeInternal(w, r, err)
		return uuid.Nil, false
	}
	if !res.Allows(module) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "license_blocked", "module is not licensed")
		return uuid.Nil, false
	}
	now := time.Now()
	tx, err := s.pool.Begin(r.Context())
	if err != nil {
		writeInternal(w, r, err)
		return uuid.Nil, false
	}
	defer tx.Rollback(r.Context())
	q := s.q.WithTx(tx)
	if _, err := q.AddUsageCapped(r.Context(), dbgen.AddUsageCappedParams{
		TenantID: lic.TenantID, Metric: "api_rate:" + lic.ClientID, WindowStart: pgTime(usage.Minute(now)),
		Amount: 1, LimitValue: int64(lic.RateLimitPerMinute),
	}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			platformhttp.WriteError(w, r, http.StatusTooManyRequests, "rate_limited", "rate limit exceeded")
			return uuid.Nil, false
		}
		writeInternal(w, r, err)
		return uuid.Nil, false
	}
	planLimit, err := q.GetPlanQuotaForLicense(r.Context(), dbgen.GetPlanQuotaForLicenseParams{ID: tenantLic.ID, Metric: "api_requests"})
	if err == nil {
		if _, err := q.AddUsageCapped(r.Context(), dbgen.AddUsageCappedParams{
			TenantID: lic.TenantID, Metric: "api_requests", WindowStart: pgTime(usage.Day(now)),
			Amount: 1, LimitValue: planLimit,
		}); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				platformhttp.WriteError(w, r, http.StatusTooManyRequests, "quota_exceeded", "plan quota exceeded")
				return uuid.Nil, false
			}
			writeInternal(w, r, err)
			return uuid.Nil, false
		}
	} else if errors.Is(err, pgx.ErrNoRows) {
		if _, err := q.AddUsage(r.Context(), dbgen.AddUsageParams{
			TenantID: lic.TenantID, Metric: "api_requests", WindowStart: pgTime(usage.Day(now)), Amount: 1,
		}); err != nil {
			writeInternal(w, r, err)
			return uuid.Nil, false
		}
	} else {
		writeInternal(w, r, err)
		return uuid.Nil, false
	}
	if _, err := q.AddUsageCapped(r.Context(), dbgen.AddUsageCappedParams{
		TenantID: lic.TenantID, Metric: "api_quota:" + lic.ClientID, WindowStart: pgTime(usage.Day(now)),
		Amount: 1, LimitValue: int64(lic.QuotaPerDay),
	}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			platformhttp.WriteError(w, r, http.StatusTooManyRequests, "quota_exceeded", "api license quota exceeded")
			return uuid.Nil, false
		}
		writeInternal(w, r, err)
		return uuid.Nil, false
	}
	if err := q.InsertAPILicenseAudit(r.Context(), dbgen.InsertAPILicenseAuditParams{
		ApiLicenseID: lic.ID, TenantID: lic.TenantID, Action: "open." + scope,
		RequestID: platformhttp.RequestID(r.Context()), Ip: platformhttp.ClientIP(r),
	}); err != nil {
		writeInternal(w, r, err)
		return uuid.Nil, false
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeInternal(w, r, err)
		return uuid.Nil, false
	}
	return lic.TenantID, true
}

func (s *Server) authenticateInstallation(w http.ResponseWriter, r *http.Request) (dbgen.ApiLicense, bool) {
	raw := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	clientID, secret, err := api_license.SplitBearer(strings.TrimSpace(raw))
	if err != nil {
		platformhttp.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "invalid api credentials")
		return dbgen.ApiLicense{}, false
	}
	lic, err := s.q.GetAPILicenseByClientID(r.Context(), clientID)
	if err != nil || !api_license.SecretEqual(s.cfg.APILicenseSecret, secret, lic.SecretHash) {
		platformhttp.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "invalid api credentials")
		return dbgen.ApiLicense{}, false
	}
	if lic.Status != "active" || (lic.ExpiresAt.Valid && !lic.ExpiresAt.Time.After(time.Now())) {
		platformhttp.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "api license is not active")
		return dbgen.ApiLicense{}, false
	}
	if !api_license.IPAllowed(lic.IpAllowlist, platformhttp.ClientIP(r)) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "ip is not allowed")
		return dbgen.ApiLicense{}, false
	}
	return lic, true
}

func contains(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}
