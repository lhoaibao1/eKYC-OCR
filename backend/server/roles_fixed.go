package server

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"sort"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// The product has a fixed set of roles (fixedRoles). They are created per tenant, cannot be renamed, added or deleted;
// an Admin can only change which permissions (and which data scope) each non-Admin role gets. Roles live
// in SQLite with the rest of the access data; Admin always holds every permission.

type fixedRole struct {
	Code  string
	Name  string
	Scope string
	Perms []string
}

var fixedRoles = []fixedRole{
	{Code: "admin", Name: "Admin", Scope: "TENANT"},
	{Code: "sale_admin", Name: "Sale Admin", Scope: "TENANT", Perms: []string{
		"advertisers.read", "advertisers.manage", "projects.read", "projects.manage", "campaigns.read", "campaigns.manage",
		"publishers.read", "publishers.manage", "tracking.manage", "postback.manage", "integrations.manage",
		"clicks.read", "conversions.read", "leads.read", "reports.read", "finance.read", "members.read", "notifications.read",
		"fe_leads.read",
	}},
	{Code: "hod", Name: "HOD", Scope: "DEPARTMENT", Perms: []string{
		"advertisers.read", "projects.read", "campaigns.read", "campaigns.manage", "publishers.read", "publishers.manage",
		"tracking.manage", "clicks.read", "conversions.read", "leads.read", "reports.read", "members.read", "notifications.read",
		"commission.split",
		"fe_leads.read",
	}},
	{Code: "am", Name: "AM", Scope: "TEAM", Perms: []string{
		"advertisers.read", "projects.read", "campaigns.read", "campaigns.manage", "publishers.read", "publishers.manage",
		"tracking.manage", "clicks.read", "conversions.read", "leads.read", "reports.read", "notifications.read",
		"commission.split",
		"fe_leads.read",
	}},
	{Code: "team_lead", Name: "TeamLead", Scope: "TEAM", Perms: []string{
		"campaigns.read", "publishers.read", "publishers.manage", "tracking.manage", "clicks.read", "conversions.read",
		"leads.read", "reports.read", "members.read", "notifications.read", "commission.split",
		"fe_leads.read",
	}},
	{Code: "publisher", Name: "Publisher", Scope: "SELF", Perms: []string{
		"campaigns.read", "tracking.manage", "clicks.read", "conversions.read", "reports.read", "notifications.read",
		"fe_leads.read",
	}},
	{Code: "dsa", Name: "DSA", Scope: "SELF", Perms: []string{
		"campaigns.read", "publishers.read", "tracking.manage", "clicks.read", "conversions.read", "leads.read",
		"reports.read", "notifications.read",
		"fe_leads.read",
	}},
	{Code: "tsa", Name: "TSA", Scope: "SELF", Perms: []string{
		"campaigns.read", "publishers.read", "conversions.read", "leads.read", "reports.read", "notifications.read",
		"fe_leads.read",
	}},
	// An outside system that works as a member and pulls its orders from HUB (owner, 2026-10-19): only this role
	// gets Tích hợp API — API keys, postbacks, the API document (partner_api.go). Its own orders by default.
	{Code: "partner", Name: "Partner", Scope: "SELF", Perms: []string{
		"campaigns.read", "tracking.manage", "clicks.read", "conversions.read", "reports.read", "notifications.read",
	}},
	// A partner company's own staff (owner, 2026-10-03): their advertiser's projects only (advertiser_role.go).
	// Reading and lost-order tickets by default; lead processing only when an admin adds leads.read / leads.manage.
	{Code: "advertiser", Name: "Advertiser", Scope: "ADVERTISER", Perms: []string{
		"advertisers.read", "projects.read", "campaigns.read", "clicks.read", "conversions.read", "reports.read",
		"notifications.read", "lost_orders.manage",
	}},
}

func (l *liteDB) ensureRoleCode(ctx context.Context) error {
	var has int
	if err := l.db.QueryRowContext(ctx, `SELECT count(*) FROM pragma_table_info('roles') WHERE name = 'code'`).Scan(&has); err != nil {
		return err
	}
	if has == 0 {
		if _, err := l.db.ExecContext(ctx, `ALTER TABLE roles ADD COLUMN code TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	return nil
}

// ensureFixedRoles brings one tenant to the fixed roles. It is idempotent and safe to run on every start:
//   - the protected admin role becomes "Admin" (its members keep it) and always gets every permission;
//   - missing roles are created with their default permissions (existing ones keep what an Admin set);
//   - any other role is removed; its members move to the fixed role whose name it mentions (e.g. a
//     "Publisher desk" role → Publisher), otherwise they are left without a role for an Admin to assign.
func (l *liteDB) ensureFixedRoles(ctx context.Context, tenant uuid.UUID) error {
	if err := l.ensureRoleCode(ctx); err != nil {
		return err
	}
	if err := l.ensureExtraPermissions(ctx); err != nil {
		return err
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	t := tenant.String()
	ids := map[string]string{}
	for _, fr := range fixedRoles {
		var id string
		err := tx.QueryRowContext(ctx, `SELECT id FROM roles WHERE tenant_id = ? AND code = ?`, t, fr.Code).Scan(&id)
		if err == sql.ErrNoRows && fr.Code == "admin" {
			err = tx.QueryRowContext(ctx, `SELECT id FROM roles WHERE tenant_id = ? AND protected = 1 AND code = '' ORDER BY name LIMIT 1`, t).Scan(&id)
		}
		if err == sql.ErrNoRows {
			// A leftover custom role may already use the name; free it before creating the fixed one.
			if _, err := tx.ExecContext(ctx, `UPDATE roles SET name = name || ' (cũ)' WHERE tenant_id = ? AND name = ? AND code = ''`, t, fr.Name); err != nil {
				return err
			}
			id = uuid.NewString()
			if _, err := tx.ExecContext(ctx, `INSERT INTO roles(id, tenant_id, name, scope, protected, code) VALUES (?,?,?,?,0,?)`, id, t, fr.Name, fr.Scope, fr.Code); err != nil {
				return err
			}
			for _, key := range fr.Perms {
				if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO role_permissions(role_id, permission_key) SELECT ?, key FROM permissions WHERE key = ?`, id, key); err != nil {
					return err
				}
			}
		} else if err != nil {
			return err
		}
		if fr.Code == "admin" {
			if _, err := tx.ExecContext(ctx, `UPDATE roles SET code = 'admin', name = 'Admin', scope = 'TENANT', protected = 1 WHERE id = ?`, id); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO role_permissions(role_id, permission_key) SELECT ?, key FROM permissions`, id); err != nil {
				return err
			}
		}
		ids[fr.Code] = id
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, name FROM roles WHERE tenant_id = ? AND code = ''`, t)
	if err != nil {
		return err
	}
	type extra struct{ id, name string }
	var extras []extra
	for rows.Next() {
		var e extra
		if err := rows.Scan(&e.id, &e.name); err != nil {
			rows.Close()
			return err
		}
		extras = append(extras, e)
	}
	rows.Close()
	for _, e := range extras {
		lower := strings.ToLower(e.name)
		target := ""
		for _, fr := range fixedRoles[1:] {
			if strings.Contains(lower, strings.ToLower(fr.Name)) || strings.Contains(lower, strings.ReplaceAll(fr.Code, "_", " ")) {
				target = ids[fr.Code]
				break
			}
		}
		if target != "" {
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO user_roles(tenant_user_id, role_id) SELECT tenant_user_id, ? FROM user_roles WHERE role_id = ?`, target, e.id); err != nil {
				return err
			}
		}
		for _, q := range []string{`DELETE FROM user_roles WHERE role_id = ?`, `DELETE FROM role_permissions WHERE role_id = ?`, `DELETE FROM roles WHERE id = ?`} {
			if _, err := tx.ExecContext(ctx, q, e.id); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// ensureTenantRoles runs ensureFixedRoles for every tenant, once at start-up.
func ensureTenantRoles(ctx context.Context, l *liteDB, pool *pgxpool.Pool) error {
	rows, err := pool.Query(ctx, `SELECT id FROM tenants`)
	if err != nil {
		return err
	}
	var tenants []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		tenants = append(tenants, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, t := range tenants {
		if err := l.ensureFixedRoles(ctx, t); err != nil {
			return err
		}
	}
	return nil
}

type roleView struct {
	ID          string   `json:"id"`
	Code        string   `json:"code"`
	Name        string   `json:"name"`
	Scope       string   `json:"scope"`
	Locked      bool     `json:"locked"`
	Members     int      `json:"members"`
	Permissions []string `json:"permissions"`
}

func (l *liteDB) RoleViews(ctx context.Context, tenant uuid.UUID) ([]roleView, error) {
	if err := l.ensureFixedRoles(ctx, tenant); err != nil {
		return nil, err
	}
	out := make([]roleView, 0, len(fixedRoles))
	for _, fr := range fixedRoles {
		v := roleView{Code: fr.Code, Name: fr.Name, Locked: fr.Code == "admin", Permissions: []string{}}
		if err := l.db.QueryRowContext(ctx, `SELECT id, scope, (SELECT count(*) FROM user_roles WHERE role_id = roles.id) FROM roles WHERE tenant_id = ? AND code = ?`, tenant.String(), fr.Code).
			Scan(&v.ID, &v.Scope, &v.Members); err != nil {
			return nil, err
		}
		rows, err := l.db.QueryContext(ctx, `SELECT permission_key FROM role_permissions WHERE role_id = ?`, v.ID)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var k string
			if err := rows.Scan(&k); err != nil {
				rows.Close()
				return nil, err
			}
			v.Permissions = append(v.Permissions, k)
		}
		rows.Close()
		sort.Strings(v.Permissions)
		out = append(out, v)
	}
	return out, nil
}

func (s *Server) tenantOf(r *http.Request) uuid.UUID {
	id, _ := platformhttp.TenantID(r.Context())
	return id
}

func (s *Server) listRoles(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "rbac.manage") && !s.can(r, "members.read") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	out, err := s.lite.RoleViews(r.Context(), s.tenantOf(r))
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

type rolePermsBody struct {
	Scope       string   `json:"scope"`
	Permissions []string `json:"permissions"`
}

// putRolePermissions replaces what one non-Admin role may do.
func (s *Server) putRolePermissions(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "rbac.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	var body rolePermsBody
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	if !validScope(body.Scope) {
		badRequest(w, r, "invalid scope")
		return
	}
	tenant := s.tenantOf(r)
	// The Advertiser scope belongs to the role Advertiser only, and that role keeps it.
	var roleCode string
	_ = s.lite.db.QueryRowContext(r.Context(), `SELECT code FROM roles WHERE id = ? AND tenant_id = ?`, chi.URLParam(r, "roleID"), tenant.String()).Scan(&roleCode)
	if (roleCode == "advertiser") != (body.Scope == "ADVERTISER") {
		badRequest(w, r, "Phạm vi “theo nhà Advertiser” chỉ dùng cho role Advertiser, và role Advertiser luôn dùng phạm vi này")
		return
	}
	ctx := r.Context()
	if err := s.lite.ensureFixedRoles(ctx, tenant); err != nil {
		writeInternal(w, r, err)
		return
	}
	var code string
	id := chi.URLParam(r, "roleID")
	if err := s.lite.db.QueryRowContext(ctx, `SELECT code FROM roles WHERE id = ? AND tenant_id = ?`, id, tenant.String()).Scan(&code); err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "role not found")
		return
	}
	if code == "admin" {
		badRequest(w, r, "Admin always has every permission")
		return
	}
	known, err := s.lite.PermissionKeys(ctx)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	valid := map[string]bool{}
	for _, k := range known {
		valid[k] = true
	}
	for _, k := range body.Permissions {
		if !valid[k] || hiddenPermission(k) {
			badRequest(w, r, "unknown permission "+k)
			return
		}
	}
	tx, err := s.lite.db.BeginTx(ctx, nil)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE roles SET scope = ? WHERE id = ?`, body.Scope, id); err != nil {
		writeInternal(w, r, err)
		return
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM role_permissions WHERE role_id = ?`, id); err != nil {
		writeInternal(w, r, err)
		return
	}
	for _, k := range body.Permissions {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO role_permissions(role_id, permission_key) VALUES (?,?)`, id, k); err != nil {
			writeInternal(w, r, err)
			return
		}
	}
	if err := tx.Commit(); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.listRoles(w, r)
}

// Permissions that belong to the licensing side and are never offered to customers.
func hiddenPermission(key string) bool {
	return key == "api_licenses.manage" || key == "usage.read"
}

// setMemberRoles gives a member exactly one of the fixed roles (or none). The last Admin cannot lose it.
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
	if err := platformhttp.Decode(r, &body); err != nil || len(body.RoleIDs) > 1 {
		badRequest(w, r, "choose at most one role")
		return
	}
	tenant := s.tenantOf(r)
	ctx := r.Context()
	if _, err := s.q.GetMember(ctx, dbgen.GetMemberParams{ID: memberID, TenantID: tenant}); err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "member not found")
		return
	}
	if refusal := s.replaceMemberRoles(ctx, tenant, memberID, body.RoleIDs); refusal != nil {
		if refusal.status == http.StatusInternalServerError {
			writeInternal(w, r, errors.New(refusal.msg))
			return
		}
		platformhttp.WriteError(w, r, refusal.status, refusal.code, refusal.msg)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"id": memberID})
}

// replaceMemberRoles gives a member exactly these roles (the last Admin keeps theirs); setMemberRoles and Admin's
// changes applied on HUB (admin_apply.go) share it.
func (s *Server) replaceMemberRoles(ctx context.Context, tenant, memberID uuid.UUID, roleIDs []uuid.UUID) *memberRefusal {
	keepsAdmin := false
	for _, id := range roleIDs {
		role, err := s.lite.GetRole(ctx, id, tenant)
		if errors.Is(err, sql.ErrNoRows) {
			return &memberRefusal{http.StatusBadRequest, "validation", "unknown role"}
		}
		if err != nil {
			return &memberRefusal{http.StatusInternalServerError, "internal", err.Error()}
		}
		keepsAdmin = keepsAdmin || role.Protected
	}
	isAdmin, err := s.lite.MemberProtected(ctx, memberID)
	if err != nil {
		return &memberRefusal{http.StatusInternalServerError, "internal", err.Error()}
	}
	admins, err := s.lite.ProtectedCount(ctx, tenant)
	if err != nil {
		return &memberRefusal{http.StatusInternalServerError, "internal", err.Error()}
	}
	if isAdmin > 0 && !keepsAdmin && admins <= 1 {
		return &memberRefusal{http.StatusUnprocessableEntity, "last_admin", "cannot remove the last Admin"}
	}
	if err := s.lite.ReplaceRoles(ctx, memberID, roleIDs); err != nil {
		return &memberRefusal{http.StatusInternalServerError, "internal", err.Error()}
	}
	if keepsAdmin { // an Admin has every permission, so old per-member denies must not linger
		if err := s.lite.ReplaceOverrides(ctx, memberID, nil); err != nil {
			return &memberRefusal{http.StatusInternalServerError, "internal", err.Error()}
		}
	}
	return nil
}
