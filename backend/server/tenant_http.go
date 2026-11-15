package server

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

func (s *Server) requireTenant(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uid, _ := platformhttp.UserID(r.Context())
		rows, err := s.q.ListMembershipsByUser(r.Context(), uid)
		if err != nil {
			writeInternal(w, r, err)
			return
		}
		active := make([]dbgen.ListMembershipsByUserRow, 0, len(rows))
		suspended := false
		for _, row := range rows {
			if row.Status == "active" && row.TenantStatus == "suspended" {
				suspended = true
			}
			if row.Status == "active" && row.TenantStatus == "active" {
				active = append(active, row)
			}
		}
		if len(active) == 0 && suspended {
			platformhttp.WriteError(w, r, http.StatusForbidden, "tenant_suspended", "tenant is suspended")
			return
		}
		raw := strings.TrimSpace(r.Header.Get("X-Tenant-ID"))
		var chosen *dbgen.ListMembershipsByUserRow
		if raw != "" {
			id, err := uuid.Parse(raw)
			if err != nil {
				badRequest(w, r, "X-Tenant-ID must be a UUID")
				return
			}
			for i := range active {
				if active[i].TenantID == id {
					chosen = &active[i]
					break
				}
			}
			if chosen == nil {
				platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "not a member of this tenant")
				return
			}
		} else if len(active) == 1 {
			chosen = &active[0]
		} else {
			badRequest(w, r, "tenant_required")
			return
		}
		ctx := platformhttp.WithTenant(r.Context(), chosen.TenantID, chosen.ID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *Server) tenantContext(w http.ResponseWriter, r *http.Request) {
	tenantID, _ := platformhttp.TenantID(r.Context())
	tenant, err := s.q.GetTenant(r.Context(), tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	decisions, scope, err := s.authz(r)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	perms := map[string]string{}
	for key, d := range decisions {
		if d.Allowed {
			perms[key] = d.Scope
		}
	}
	payload := map[string]any{
		"tenant":      map[string]any{"id": tenant.ID, "slug": tenant.Slug, "name": tenant.Name, "status": tenant.Status},
		"permissions": perms,
		"scope":       scope,
		"can_refer":   false,
		"license":     nil,
		"modules":     map[string]bool{},
	}
	if member, ok := platformhttp.TenantUserID(r.Context()); ok {
		payload["can_refer"] = s.lite.canRefer(r.Context(), member, s.referralRoles(r.Context()))
		var roleName string // shown under the person's name in the top bar
		_ = s.lite.db.QueryRowContext(r.Context(), `SELECT r.name FROM user_roles ur JOIN roles r ON r.id = ur.role_id WHERE ur.tenant_user_id = ? LIMIT 1`, member.String()).Scan(&roleName)
		if platformhttp.PlatformRole(r.Context()) == "owner" && roleName == "" {
			roleName = "Chủ hệ thống"
		}
		payload["role_name"] = roleName
		payload["role_code"] = s.lite.memberRoleCode(r.Context(), member)
		payload["me"] = s.memberLine(r.Context(), tenantID, member)
		payload["consent_required"] = s.consentRequired(r)
		payload["kyc_required"] = s.kycRequired(r)
		payload["ekyc_enabled"] = s.ekycEnabled(r.Context(), tenantID)
		payload["twofa_mode"] = s.twofaMode(r.Context())
		if uid, ok := platformhttp.UserID(r.Context()); ok {
			payload["twofa_required"] = s.twofaRequiredFor(r, member, uid)
		}
		payload["identity_required"] = s.identityRequired(r)
		payload["payment_required"] = !payload["kyc_required"].(bool) && !payload["identity_required"].(bool) && s.paymentRequired(r)
	}
	if lic, err := s.q.GetCurrentLicense(r.Context(), tenantID); err == nil {
		res, err := s.evaluateLicense(r, lic)
		if err != nil {
			writeInternal(w, r, err)
			return
		}
		payload["license"] = map[string]any{
			"id": lic.ID, "status": lic.Status, "effective_status": res.EffectiveStatus,
			"plan_code": lic.PlanCode, "expires_at": timePtr(lic.ExpiresAt),
		}
		payload["modules"] = res.Modules
	}
	payload["branding"] = s.brandingOrEmpty(r, tenantID)
	platformhttp.WriteData(w, http.StatusOK, payload)
}

func (s *Server) tenantAuthz(w http.ResponseWriter, r *http.Request) {
	decisions, scope, err := s.authz(r)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	perms := map[string]any{}
	for key, d := range decisions {
		perms[key] = map[string]any{"allowed": d.Allowed, "scope": d.Scope}
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"permissions": perms, "scope": scope})
}

func (s *Server) moduleProbe(w http.ResponseWriter, r *http.Request) {
	module := chi.URLParam(r, "module")
	tenantID, _ := platformhttp.TenantID(r.Context())
	lic, err := s.q.GetCurrentLicense(r.Context(), tenantID)
	if err != nil {
		platformhttp.WriteError(w, r, http.StatusForbidden, "license_blocked", "no license")
		return
	}
	res, err := s.evaluateLicense(r, lic)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if !res.Allows(module) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "license_blocked", "module is not licensed")
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"module": module, "effective_status": res.EffectiveStatus})
}

func (s *Server) listMembers(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "members.read") && !s.can(r, "members.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	rows, err := s.q.ListMembers(r.Context(), tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	managers, err := s.lite.Managers(r.Context(), tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	codes, err := s.lite.CodesByMember(r.Context(), tenantID)
	numbers, _ := s.lite.MemberNumbers(r.Context(), tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	names := map[uuid.UUID]string{}
	for _, row := range rows {
		names[row.ID] = row.DisplayName
		if names[row.ID] == "" {
			names[row.ID] = row.Email
		}
	}
	scope := s.dataScope(r)
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		if !scope.Member(row.ID) {
			continue
		}
		var manager any
		if mgr, ok := managers[row.ID]; ok {
			manager = map[string]any{"id": mgr, "name": names[mgr]}
		}
		roles, roleErr := s.lite.MemberRoleIDs(r.Context(), row.ID)
		if roleErr != nil {
			roles = []string{}
		}
		overrides, ovErr := s.lite.OverrideMap(r.Context(), row.ID)
		if ovErr != nil {
			overrides = map[string]string{}
		}
		out = append(out, map[string]any{
			"id": row.ID, "email": row.Email, "display_name": row.DisplayName, "status": row.Status, "roles": roles, "overrides": overrides, "manager": manager, "code": codes[row.ID], "uid": numbers[row.ID].UID, "avatar_url": s.avatarURL(row.UserID),
		})
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

type memberBody struct {
	Email       string     `json:"email"`
	Password    string     `json:"password"`
	DisplayName string     `json:"display_name"`
	RoleID      *uuid.UUID `json:"role_id"`
}

func (s *Server) createMember(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "members.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	var body memberBody
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	body.Email = platformhttp.NormalizeEmail(body.Email)
	if !strings.Contains(body.Email, "@") {
		badRequest(w, r, "email is required")
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	tx, err := s.pool.Begin(r.Context())
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	q := s.q.WithTx(tx)
	user, err := lookupUser(r.Context(), q, body.Email)
	if isNotFound(err) {
		user, err = insertUser(r.Context(), q, body.Email, body.Password, body.DisplayName)
	}
	if err != nil {
		if strings.Contains(err.Error(), "password") {
			badRequest(w, r, err.Error())
			return
		}
		writeInternal(w, r, err)
		return
	}
	member, err := q.CreateTenantUser(r.Context(), dbgen.CreateTenantUserParams{TenantID: tenantID, UserID: user.ID, Status: "active"})
	if err != nil {
		if conflict(err) {
			platformhttp.WriteError(w, r, http.StatusConflict, "conflict", "already a member")
			return
		}
		writeInternal(w, r, err)
		return
	}
	if body.RoleID != nil {
		if _, err := s.lite.GetRole(r.Context(), *body.RoleID, tenantID); err != nil {
			badRequest(w, r, "unknown role")
			return
		}
		if err := s.lite.AssignRole(r.Context(), member.ID, *body.RoleID); err != nil {
			writeInternal(w, r, err)
			return
		}
	}
	actor, _ := platformhttp.UserID(r.Context())
	if err := q.InsertTenantAudit(r.Context(), dbgen.InsertTenantAuditParams{
		TenantID: tenantID, ActorUserID: pgUUID(actor), Action: "member.create", Target: member.ID.String(),
		Metadata: "{}", RequestID: platformhttp.RequestID(r.Context()),
	}); err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusCreated, map[string]any{"id": member.ID, "email": user.Email})
}

type setRolesBody struct {
	RoleIDs []uuid.UUID `json:"role_ids"`
}

func validScope(s string) bool {
	switch s {
	case "SELF", "TEAM", "LINE", "DEPARTMENT", "TENANT", "ALL", "ADVERTISER":
		return true
	default:
		return false
	}
}
