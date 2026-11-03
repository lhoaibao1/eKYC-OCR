package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Per-member permission overrides and the tenant's sidebar layout. Both are access/content data, so they
// live in SQLite next to the roles.

// ---- per-member overrides ------------------------------------------------------------------------

func (l *liteDB) OverrideMap(ctx context.Context, member uuid.UUID) (map[string]string, error) {
	out := map[string]string{}
	list, err := l.Overrides(ctx, member)
	if err != nil {
		return nil, err
	}
	for _, o := range list {
		out[o.PermissionKey] = o.Effect
	}
	return out, nil
}

func (l *liteDB) ReplaceOverrides(ctx context.Context, member uuid.UUID, next map[string]string) error {
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM user_permission_overrides WHERE tenant_user_id = ?`, member.String()); err != nil {
		return err
	}
	for key, effect := range next {
		if _, err := tx.ExecContext(ctx, `INSERT INTO user_permission_overrides(tenant_user_id, permission_key, effect) VALUES (?,?,?)`, member.String(), key, effect); err != nil {
			return err
		}
	}
	return tx.Commit()
}

type overridesBody struct {
	Overrides map[string]string `json:"overrides"`
}

// putMemberOverrides replaces a member's allow/deny list. A key left out follows the member's role.
// Admins are never overridden: they always hold every permission.
func (s *Server) putMemberOverrides(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "rbac.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	memberID, err := uuid.Parse(chi.URLParam(r, "memberID"))
	if err != nil {
		badRequest(w, r, "invalid member id")
		return
	}
	var body overridesBody
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	tenant := s.tenantOf(r)
	ctx := r.Context()
	if _, err := s.q.GetMember(ctx, dbgen.GetMemberParams{ID: memberID, TenantID: tenant}); err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "member not found")
		return
	}
	admin, err := s.lite.MemberProtected(ctx, memberID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if admin > 0 && len(body.Overrides) > 0 {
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
		valid[k] = !hiddenPermission(k)
	}
	for key, effect := range body.Overrides {
		if !valid[key] {
			badRequest(w, r, "unknown permission "+key)
			return
		}
		if effect != "allow" && effect != "deny" {
			badRequest(w, r, "effect must be allow or deny")
			return
		}
	}
	if err := s.lite.ReplaceOverrides(ctx, memberID, body.Overrides); err != nil {
		writeInternal(w, r, err)
		return
	}
	out, err := s.lite.OverrideMap(ctx, memberID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"id": memberID, "overrides": out})
}

// ---- sidebar layout ------------------------------------------------------------------------------

// A menu is an ordered list of entries: a single page ("link") or a folder that holds pages.
type navChild struct {
	Path string `json:"path"`
	Icon string `json:"icon,omitempty"`
}

type navEntry struct {
	Type  string     `json:"type"` // "link" or "folder"
	Path  string     `json:"path,omitempty"`
	Label string     `json:"label,omitempty"`
	Icon  string     `json:"icon,omitempty"`
	Items []navChild `json:"items,omitempty"`
}

var (
	navPathRE = regexp.MustCompile(`^/app(/[a-z0-9-]+)+$`)
	navIconRE = regexp.MustCompile(`^[a-z][a-z0-9-]{0,29}$`)
)

func cleanNavEntries(in []navEntry) ([]navEntry, error) {
	if len(in) > 40 {
		return nil, errString("at most 40 menu entries")
	}
	seen := map[string]bool{}
	page := func(path, icon string) (navChild, error) {
		if !navPathRE.MatchString(path) || len(path) > 80 || seen[path] {
			return navChild{}, errString("invalid or repeated menu entry " + path)
		}
		if icon != "" && !navIconRE.MatchString(icon) {
			return navChild{}, errString("invalid icon")
		}
		seen[path] = true
		return navChild{Path: path, Icon: icon}, nil
	}
	out := make([]navEntry, 0, len(in))
	for _, e := range in {
		switch e.Type {
		case "link":
			c, err := page(e.Path, e.Icon)
			if err != nil {
				return nil, err
			}
			out = append(out, navEntry{Type: "link", Path: c.Path, Icon: c.Icon})
		case "folder":
			label := strings.Join(strings.Fields(e.Label), " ")
			if label == "" || utf8.RuneCountInString(label) > 40 {
				return nil, errString("each folder needs a name of at most 40 characters")
			}
			if e.Icon != "" && !navIconRE.MatchString(e.Icon) {
				return nil, errString("invalid icon")
			}
			if len(e.Items) > 30 {
				return nil, errString("at most 30 pages per folder")
			}
			f := navEntry{Type: "folder", Label: label, Icon: e.Icon, Items: []navChild{}}
			for _, it := range e.Items {
				c, err := page(it.Path, it.Icon)
				if err != nil {
					return nil, err
				}
				f.Items = append(f.Items, c)
			}
			out = append(out, f)
		default:
			return nil, errString("entry type must be link or folder")
		}
	}
	return out, nil
}

func (l *liteDB) ensureTenantSetting(ctx context.Context) error {
	_, err := l.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS tenant_setting (
  tenant_id TEXT NOT NULL,
  key TEXT NOT NULL,
  value TEXT NOT NULL,
  PRIMARY KEY (tenant_id, key)
);`)
	return err
}

func (l *liteDB) TenantSetting(ctx context.Context, tenant uuid.UUID, key string) (string, error) {
	if err := l.ensureTenantSetting(ctx); err != nil {
		return "", err
	}
	var v string
	err := l.db.QueryRowContext(ctx, `SELECT value FROM tenant_setting WHERE tenant_id = ? AND key = ?`, tenant.String(), key).Scan(&v)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return v, err
}

func (l *liteDB) SaveTenantSetting(ctx context.Context, tenant uuid.UUID, key, value string) error {
	if err := l.ensureTenantSetting(ctx); err != nil {
		return err
	}
	if value == "" {
		_, err := l.db.ExecContext(ctx, `DELETE FROM tenant_setting WHERE tenant_id = ? AND key = ?`, tenant.String(), key)
		return err
	}
	_, err := l.db.ExecContext(ctx, `INSERT INTO tenant_setting(tenant_id, key, value) VALUES (?,?,?) ON CONFLICT(tenant_id, key) DO UPDATE SET value = excluded.value`, tenant.String(), key, value)
	return err
}

// getNavLayout returns {"entries": [...]} or null when the tenant uses the built-in menu.
func (s *Server) getNavLayout(w http.ResponseWriter, r *http.Request) {
	raw, err := s.lite.TenantSetting(r.Context(), s.tenantOf(r), "nav_menu")
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if raw == "" {
		platformhttp.WriteData(w, http.StatusOK, nil)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]json.RawMessage{"entries": json.RawMessage(raw)})
}

// putNavLayout stores the menu. An empty list resets to the built-in menu. Which entries a person sees is
// still decided by their permissions and the license, not by this layout.
func (s *Server) putNavLayout(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	var body struct {
		Entries []navEntry `json:"entries"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	clean, err := cleanNavEntries(body.Entries)
	if err != nil {
		badRequest(w, r, err.Error())
		return
	}
	value := ""
	if len(clean) > 0 {
		raw, _ := json.Marshal(clean)
		value = string(raw)
	}
	ctx := r.Context()
	if err := s.lite.SaveTenantSetting(ctx, s.tenantOf(r), "nav_menu", value); err != nil {
		writeInternal(w, r, err)
		return
	}
	_ = s.lite.SaveTenantSetting(ctx, s.tenantOf(r), "nav_layout", "") // the first, groups-only format
	s.getNavLayout(w, r)
}
