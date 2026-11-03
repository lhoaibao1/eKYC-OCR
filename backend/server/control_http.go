package server

import (
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/3rdvn/affiliate-saas/backend/internal/licensing"
	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

var slugRE = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,38}[a-z0-9])?$`)
var planCodeRE = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,40}$`)

func (s *Server) listModules(w http.ResponseWriter, r *http.Request) {
	if !s.requireAction(w, r, "modules.read") {
		return
	}
	mods, err := s.q.ListModules(r.Context())
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	deps, err := s.q.ListModuleDeps(r.Context())
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	by := map[string][]string{}
	for _, d := range deps {
		by[d.ModuleKey] = append(by[d.ModuleKey], d.DependsOn)
	}
	out := make([]map[string]any, 0, len(mods))
	for _, m := range mods {
		depends := by[m.Key]
		if depends == nil {
			depends = []string{}
		}
		out = append(out, map[string]any{"key": m.Key, "name": m.Name, "description": m.Description, "depends_on": depends})
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

type planBody struct {
	Code    string           `json:"code"`
	Name    string           `json:"name"`
	Modules []string         `json:"modules"`
	Quotas  map[string]int64 `json:"quotas"`
}

func (s *Server) createPlan(w http.ResponseWriter, r *http.Request) {
	if !s.requireAction(w, r, "plans.write") {
		return
	}
	var body planBody
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	body.Code = strings.ToLower(strings.TrimSpace(body.Code))
	body.Name = strings.TrimSpace(body.Name)
	if !planCodeRE.MatchString(body.Code) || body.Name == "" || len(body.Modules) == 0 {
		badRequest(w, r, "code, name, and at least one module are required")
		return
	}
	tx, err := s.pool.Begin(r.Context())
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	q := s.q.WithTx(tx)
	plan, err := q.CreatePlan(r.Context(), dbgen.CreatePlanParams{Code: body.Code, Name: body.Name})
	if err != nil {
		if conflict(err) {
			platformhttp.WriteError(w, r, http.StatusConflict, "conflict", "plan code already exists")
			return
		}
		writeInternal(w, r, err)
		return
	}
	for _, m := range body.Modules {
		if err := q.AddPlanModule(r.Context(), dbgen.AddPlanModuleParams{PlanID: plan.ID, ModuleKey: m}); err != nil {
			badRequest(w, r, "unknown module "+m)
			return
		}
	}
	for metric, limit := range body.Quotas {
		if metric == "" || limit < 0 {
			badRequest(w, r, "invalid quota")
			return
		}
		if err := q.AddPlanQuota(r.Context(), dbgen.AddPlanQuotaParams{PlanID: plan.ID, Metric: metric, LimitValue: limit}); err != nil {
			writeInternal(w, r, err)
			return
		}
	}
	actor, _ := platformhttp.UserID(r.Context())
	if err := q.InsertPlatformAudit(r.Context(), dbgen.InsertPlatformAuditParams{
		ActorUserID: pgUUID(actor), Action: "plan.create", Target: plan.Code, Metadata: "{}",
		RequestID: platformhttp.RequestID(r.Context()),
	}); err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusCreated, map[string]any{"id": plan.ID, "code": plan.Code, "name": plan.Name})
}

func (s *Server) listPlans(w http.ResponseWriter, r *http.Request) {
	if !s.requireAction(w, r, "plans.read") {
		return
	}
	plans, err := s.q.ListPlans(r.Context())
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(plans))
	for _, p := range plans {
		mods, err := s.q.ListPlanModules(r.Context(), p.ID)
		if err != nil {
			writeInternal(w, r, err)
			return
		}
		quotas, err := s.q.ListPlanQuotas(r.Context(), p.ID)
		if err != nil {
			writeInternal(w, r, err)
			return
		}
		qm := map[string]int64{}
		for _, q := range quotas {
			qm[q.Metric] = q.LimitValue
		}
		if mods == nil {
			mods = []string{}
		}
		out = append(out, map[string]any{"id": p.ID, "code": p.Code, "name": p.Name, "status": p.Status, "modules": mods, "quotas": qm})
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

type tenantBody struct {
	Name          string  `json:"name"`
	Slug          string  `json:"slug"`
	OwnerEmail    string  `json:"owner_email"`
	OwnerPassword string  `json:"owner_password"`
	OwnerName     string  `json:"owner_name"`
	PlanCode      string  `json:"plan_code"`
	LicenseStatus string  `json:"license_status"`
	ExpiresAt     *string `json:"expires_at"`
	BrandName     string  `json:"brand_name"`
}

func (s *Server) createTenant(w http.ResponseWriter, r *http.Request) {
	if !s.requireAction(w, r, "tenants.write") {
		return
	}
	var body tenantBody
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	body.Slug = strings.ToLower(strings.TrimSpace(body.Slug))
	body.Name = strings.TrimSpace(body.Name)
	body.OwnerEmail = platformhttp.NormalizeEmail(body.OwnerEmail)
	if !slugRE.MatchString(body.Slug) || body.Name == "" || !strings.Contains(body.OwnerEmail, "@") {
		badRequest(w, r, "name, slug, and owner email are required")
		return
	}
	if body.LicenseStatus == "" {
		body.LicenseStatus = licensing.StatusTrial
	}
	if !validLicenseStatus(body.LicenseStatus) {
		badRequest(w, r, "invalid license status")
		return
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
	tx, err := s.pool.Begin(r.Context())
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	q := s.q.WithTx(tx)
	user, err := lookupUser(r.Context(), q, body.OwnerEmail)
	if isNotFound(err) {
		user, err = insertUser(r.Context(), q, body.OwnerEmail, body.OwnerPassword, body.OwnerName)
	}
	if err != nil {
		if strings.Contains(err.Error(), "password") {
			badRequest(w, r, err.Error())
			return
		}
		writeInternal(w, r, err)
		return
	}
	tenant, err := q.CreateTenant(r.Context(), dbgen.CreateTenantParams{Slug: body.Slug, Name: body.Name})
	if err != nil {
		if conflict(err) {
			platformhttp.WriteError(w, r, http.StatusConflict, "conflict", "slug already exists")
			return
		}
		writeInternal(w, r, err)
		return
	}
	if err := q.UpsertBranding(r.Context(), dbgen.UpsertBrandingParams{TenantID: tenant.ID, BrandName: strings.TrimSpace(body.BrandName)}); err != nil {
		writeInternal(w, r, err)
		return
	}
	member, err := q.CreateTenantUser(r.Context(), dbgen.CreateTenantUserParams{TenantID: tenant.ID, UserID: user.ID, Status: "active"})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	role, err := q.CreateRole(r.Context(), dbgen.CreateRoleParams{TenantID: tenant.ID, Name: "Tenant Admin", Scope: "TENANT", Protected: true})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	keys, err := q.ListPermissionKeys(r.Context())
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	for _, key := range keys {
		if err := q.AddRolePermission(r.Context(), dbgen.AddRolePermissionParams{RoleID: role.ID, PermissionKey: key}); err != nil {
			writeInternal(w, r, err)
			return
		}
	}
	if err := q.AssignUserRole(r.Context(), dbgen.AssignUserRoleParams{TenantUserID: member.ID, RoleID: role.ID}); err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := s.lite.CreateRole(r.Context(), role.ID, tenant.ID, role.Name, role.Scope, role.Protected, keys); err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := s.lite.AssignRole(r.Context(), member.ID, role.ID); err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := s.lite.ensureFixedRoles(r.Context(), tenant.ID); err != nil {
		writeInternal(w, r, err)
		return
	}
	var licenseID uuid.UUID
	if body.PlanCode != "" {
		licenseID, err = s.issueLicense(r, q, tenant.ID, body.PlanCode, body.LicenseStatus, time.Now().UTC(), exp, nil, nil)
		if err != nil {
			if isNotFound(err) {
				badRequest(w, r, "unknown plan")
				return
			}
			writeInternal(w, r, err)
			return
		}
	}
	actor, _ := platformhttp.UserID(r.Context())
	if err := q.InsertPlatformAudit(r.Context(), dbgen.InsertPlatformAuditParams{
		ActorUserID: pgUUID(actor), Action: "tenant.create", Target: tenant.Slug, Metadata: "{}",
		RequestID: platformhttp.RequestID(r.Context()),
	}); err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusCreated, map[string]any{
		"id": tenant.ID, "slug": tenant.Slug, "name": tenant.Name, "license_id": licenseID,
	})
}

func (s *Server) listTenants(w http.ResponseWriter, r *http.Request) {
	if !s.requireAction(w, r, "tenants.read") {
		return
	}
	rows, err := s.q.ListTenants(r.Context())
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, t := range rows {
		item := map[string]any{"id": t.ID, "slug": t.Slug, "name": t.Name, "status": t.Status}
		if lic, err := s.q.GetCurrentLicense(r.Context(), t.ID); err == nil {
			res, _ := s.evaluateLicense(r, lic)
			item["license"] = map[string]any{
				"id": lic.ID, "status": lic.Status, "effective_status": res.EffectiveStatus,
				"plan_code": lic.PlanCode, "expires_at": timePtr(lic.ExpiresAt),
			}
		}
		out = append(out, item)
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

type licenseBody struct {
	TenantID        uuid.UUID `json:"tenant_id"`
	PlanCode        string    `json:"plan_code"`
	Status          string    `json:"status"`
	StartsAt        *string   `json:"starts_at"`
	ExpiresAt       *string   `json:"expires_at"`
	DisabledModules []string  `json:"disabled_modules"`
	EnabledModules  []string  `json:"enabled_modules"`
}

func (s *Server) createLicense(w http.ResponseWriter, r *http.Request) {
	if !s.requireAction(w, r, "licenses.write") {
		return
	}
	var body licenseBody
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	if body.TenantID == uuid.Nil || strings.TrimSpace(body.PlanCode) == "" || !validLicenseStatus(body.Status) {
		badRequest(w, r, "tenant_id, plan_code, and status are required")
		return
	}
	start := time.Now().UTC()
	if body.StartsAt != nil && *body.StartsAt != "" {
		t, err := time.Parse(time.RFC3339, *body.StartsAt)
		if err != nil {
			badRequest(w, r, "starts_at must be RFC3339")
			return
		}
		start = t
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
	if _, err := s.q.GetTenant(r.Context(), body.TenantID); err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "tenant not found")
		return
	}
	tx, err := s.pool.Begin(r.Context())
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	q := s.q.WithTx(tx)
	id, err := s.issueLicense(r, q, body.TenantID, body.PlanCode, body.Status, start, exp, body.DisabledModules, body.EnabledModules)
	if err != nil {
		if isNotFound(err) {
			badRequest(w, r, "unknown plan")
			return
		}
		writeInternal(w, r, err)
		return
	}
	actor, _ := platformhttp.UserID(r.Context())
	if err := q.InsertPlatformAudit(r.Context(), dbgen.InsertPlatformAuditParams{
		ActorUserID: pgUUID(actor), Action: "license.create", Target: id.String(), Metadata: "{}",
		RequestID: platformhttp.RequestID(r.Context()),
	}); err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusCreated, map[string]any{"id": id})
}

func (s *Server) issueLicense(r *http.Request, q *dbgen.Queries, tenantID uuid.UUID, planCode, status string, start time.Time, exp *time.Time, disabled, enabled []string) (uuid.UUID, error) {
	plan, err := q.GetPlanByCode(r.Context(), strings.ToLower(strings.TrimSpace(planCode)))
	if err != nil {
		return uuid.Nil, err
	}
	if err := q.CancelOpenLicenses(r.Context(), tenantID); err != nil {
		return uuid.Nil, err
	}
	lic, err := q.CreateLicense(r.Context(), dbgen.CreateLicenseParams{
		TenantID: tenantID, PlanID: plan.ID, Status: status, StartsAt: pgTime(start), ExpiresAt: pgTimePtr(exp),
	})
	if err != nil {
		return uuid.Nil, err
	}
	if err := q.CreateSubscription(r.Context(), dbgen.CreateSubscriptionParams{
		TenantID: tenantID, PlanID: plan.ID, LicenseID: lic.ID, Status: status,
		CurrentPeriodStart: pgTime(start), CurrentPeriodEnd: pgTimePtr(exp),
	}); err != nil {
		return uuid.Nil, err
	}
	for _, m := range disabled {
		if err := q.UpsertLicenseModule(r.Context(), dbgen.UpsertLicenseModuleParams{LicenseID: lic.ID, ModuleKey: m, Enabled: false}); err != nil {
			return uuid.Nil, err
		}
	}
	for _, m := range enabled {
		if err := q.UpsertLicenseModule(r.Context(), dbgen.UpsertLicenseModuleParams{LicenseID: lic.ID, ModuleKey: m, Enabled: true}); err != nil {
			return uuid.Nil, err
		}
	}
	return lic.ID, nil
}

func (s *Server) listControlAPILicenses(w http.ResponseWriter, r *http.Request) {
	if !s.requireAction(w, r, "licenses.read") {
		return
	}
	rows, err := s.q.ListAllAPILicenses(r.Context())
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, map[string]any{
			"id": row.ID, "tenant_id": row.TenantID, "client_id": row.ClientID, "name": row.Name,
			"status": row.Status, "scopes": row.Scopes, "modules": row.Modules,
			"rate_limit_per_minute": row.RateLimitPerMinute, "quota_per_day": row.QuotaPerDay,
			"ip_allowlist": row.IpAllowlist, "expires_at": timePtr(row.ExpiresAt),
		})
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) listUsage(w http.ResponseWriter, r *http.Request) {
	if !s.requireAction(w, r, "usage.read") {
		return
	}
	tenantID, err := uuid.Parse(r.URL.Query().Get("tenant_id"))
	if err != nil {
		badRequest(w, r, "tenant_id is required")
		return
	}
	from, to, err := parseWindow(r.URL.Query().Get("from"), r.URL.Query().Get("to"))
	if err != nil {
		badRequest(w, r, "from and to must be YYYY-MM-DD or RFC3339")
		return
	}
	rows, err := s.q.ListUsage(r.Context(), dbgen.ListUsageParams{
		TenantID: tenantID, WindowStart: pgTime(from), WindowStart_2: pgTime(to),
	})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, map[string]any{"metric": row.Metric, "window_start": row.WindowStart.Time.UTC(), "count": row.Count})
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) listAudit(w http.ResponseWriter, r *http.Request) {
	if !s.requireAction(w, r, "audit.read") {
		return
	}
	rows, err := s.q.ListPlatformAudit(r.Context(), 100)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, map[string]any{
			"id": row.ID, "actor_user_id": uuidText(row.ActorUserID), "action": row.Action, "target": row.Target,
			"metadata": row.Metadata, "request_id": row.RequestID, "created_at": row.CreatedAt.Time.UTC(),
		})
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

func parseWindow(fromRaw, toRaw string) (time.Time, time.Time, error) {
	from, err := parseTime(fromRaw, false)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	to, err := parseTime(toRaw, true)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	if !to.After(from) {
		return time.Time{}, time.Time{}, errInvalidWindow
	}
	return from, to, nil
}

var errInvalidWindow = errString("invalid window")

type errString string

func (e errString) Error() string { return string(e) }

func parseTime(raw string, exclusiveDate bool) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, errInvalidWindow
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.UTC(), nil
	}
	t, err := time.Parse("2006-01-02", raw)
	if err != nil {
		return time.Time{}, err
	}
	t = t.UTC()
	if exclusiveDate {
		t = t.Add(24 * time.Hour)
	}
	return t, nil
}

func validLicenseStatus(s string) bool {
	switch s {
	case licensing.StatusTrial, licensing.StatusActive, licensing.StatusSuspended, licensing.StatusExpired, licensing.StatusCancelled:
		return true
	default:
		return false
	}
}
