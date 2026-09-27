package server

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/internal/platform/http"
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
		"license":     nil,
		"modules":     map[string]bool{},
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
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, map[string]any{
			"id": row.ID, "email": row.Email, "display_name": row.DisplayName, "status": row.Status,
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
		if _, err := q.GetRole(r.Context(), dbgen.GetRoleParams{ID: *body.RoleID, TenantID: tenantID}); err != nil {
			badRequest(w, r, "unknown role")
			return
		}
		if err := q.AssignUserRole(r.Context(), dbgen.AssignUserRoleParams{TenantUserID: member.ID, RoleID: *body.RoleID}); err != nil {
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

type roleBody struct {
	Name        string   `json:"name"`
	Scope       string   `json:"scope"`
	Permissions []string `json:"permissions"`
}

func (s *Server) createRole(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "rbac.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	var body roleBody
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	if body.Name == "" || !validScope(body.Scope) {
		badRequest(w, r, "name and scope are required")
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
	role, err := q.CreateRole(r.Context(), dbgen.CreateRoleParams{TenantID: tenantID, Name: body.Name, Scope: body.Scope, Protected: false})
	if err != nil {
		if conflict(err) {
			platformhttp.WriteError(w, r, http.StatusConflict, "conflict", "role name exists")
			return
		}
		writeInternal(w, r, err)
		return
	}
	for _, key := range body.Permissions {
		if err := q.AddRolePermission(r.Context(), dbgen.AddRolePermissionParams{RoleID: role.ID, PermissionKey: key}); err != nil {
			badRequest(w, r, "unknown permission "+key)
			return
		}
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusCreated, map[string]any{"id": role.ID, "name": role.Name, "scope": role.Scope})
}

func (s *Server) listRoles(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "rbac.manage") && !s.can(r, "members.read") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	roles, err := s.q.ListRoles(r.Context(), tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(roles))
	for _, role := range roles {
		out = append(out, map[string]any{"id": role.ID, "name": role.Name, "scope": role.Scope, "protected": role.Protected})
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

type setRolesBody struct {
	RoleIDs []uuid.UUID `json:"role_ids"`
}

func (s *Server) setMemberRoles(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "rbac.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	memberID, err := uuid.Parse(chi.URLParam(r, "memberID"))
	if err != nil {
		badRequest(w, r, "invalid member id")
		return
	}
	var body setRolesBody
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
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
	if _, err := q.GetMember(r.Context(), dbgen.GetMemberParams{ID: memberID, TenantID: tenantID}); err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "member not found")
		return
	}
	keepsProtected := false
	for _, id := range body.RoleIDs {
		role, err := q.GetRole(r.Context(), dbgen.GetRoleParams{ID: id, TenantID: tenantID})
		if err != nil {
			badRequest(w, r, "unknown role")
			return
		}
		if role.Protected {
			keepsProtected = true
		}
	}
	hasProtected, err := q.MemberHasProtectedRole(r.Context(), memberID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	protectedCount, err := q.CountProtectedAssignments(r.Context(), tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if hasProtected > 0 && !keepsProtected && protectedCount <= 1 {
		platformhttp.WriteError(w, r, http.StatusUnprocessableEntity, "last_admin", "cannot remove the last protected admin")
		return
	}
	if err := q.ClearUserRoles(r.Context(), memberID); err != nil {
		writeInternal(w, r, err)
		return
	}
	for _, id := range body.RoleIDs {
		if err := q.AssignUserRole(r.Context(), dbgen.AssignUserRoleParams{TenantUserID: memberID, RoleID: id}); err != nil {
			writeInternal(w, r, err)
			return
		}
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"id": memberID})
}

type overrideBody struct {
	Permission string `json:"permission"`
	Effect     string `json:"effect"`
}

func (s *Server) setOverride(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "rbac.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	memberID, err := uuid.Parse(chi.URLParam(r, "memberID"))
	if err != nil {
		badRequest(w, r, "invalid member id")
		return
	}
	var body overrideBody
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	if body.Effect != "allow" && body.Effect != "deny" {
		badRequest(w, r, "effect must be allow or deny")
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	if _, err := s.q.GetMember(r.Context(), dbgen.GetMemberParams{ID: memberID, TenantID: tenantID}); err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "member not found")
		return
	}
	if err := s.q.UpsertOverride(r.Context(), dbgen.UpsertOverrideParams{
		TenantUserID: memberID, PermissionKey: body.Permission, Effect: body.Effect,
	}); err != nil {
		badRequest(w, r, "unknown permission")
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"id": memberID, "permission": body.Permission, "effect": body.Effect})
}

func validScope(s string) bool {
	switch s {
	case "SELF", "TEAM", "LINE", "DEPARTMENT", "TENANT", "ALL":
		return true
	default:
		return false
	}
}
