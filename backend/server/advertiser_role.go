package server

import (
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Role Advertiser (owner, 2026-10-03): a person from a partner company. When the user is created with this role,
// the admin picks the advertiser (nhà Advertiser) they belong to; they then see only that advertiser's projects
// and what is recorded on them (data scope ADVERTISER), confirm or reject lost-order tickets of those projects
// ("ADV xác nhận"), and process leads only when an admin gives them the permission. They cannot reach the rest of
// the system: the role starts with read permissions only, and every project / campaign / advertiser address
// outside their own is refused whatever permission is added later.

// Permissions added with the role. Admin gets them automatically (it holds every permission).
var extraPermissionKeys = []string{
	"reconcile.read", "reconcile.assign", // Xem Đối soát: approved leads and commission payment state, within the caller's scope
	"leads.manage",       // Xử lý lead: set a lead's status (unit order statuses)
	"lost_orders.manage", // Xử lý báo mất đơn: ADV xác nhận / từ chối
	"commission.pricing", // Khoán hoa hồng: each person's price per campaign (owner, 2026-10-07)
	"commission.split",   // Chia hoa hồng: pass part of one's own rate to the people directly under
	"wallet.withdraw",    // Rút tiền: see one's own balance (from the owner's file) and withdraw it (owner, 2026-10-08)
	"doisoat.access",     // Vào App Đối soát: sign in to the separate Đối soát app; Admin only (owner, 2026-11-03)
	"fe_leads.read",      // Lead FE Credit: the deeplink partners' leads, own / own branch only (owner, 2026-10-09)
}

// Roles that get a permission the first time it appears (an admin can untick it on Phân quyền afterwards).
var extraPermissionDefaults = map[string][]string{
	"commission.split": {"hod", "am", "team_lead"},
	"wallet.withdraw":  {"hod", "am", "team_lead", "publisher", "dsa", "tsa", "sale_admin"},
	"fe_leads.read":    {"hod", "am", "team_lead", "publisher", "dsa", "tsa", "sale_admin"},
}

func (l *liteDB) ensureExtraPermissions(ctx context.Context) error {
	for _, k := range extraPermissionKeys {
		res, err := l.db.ExecContext(ctx, `INSERT OR IGNORE INTO permissions(key) VALUES (?)`, k)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			continue
		}
		for _, code := range extraPermissionDefaults[k] {
			if _, err := l.db.ExecContext(ctx, `INSERT OR IGNORE INTO role_permissions(role_id, permission_key) SELECT id, ? FROM roles WHERE code = ?`, k, code); err != nil {
				return err
			}
		}
	}
	return nil
}

func (l *liteDB) ensureMemberAdvertiser(ctx context.Context) error {
	_, err := l.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS member_advertiser (
	tenant_id TEXT NOT NULL,
	publisher_id TEXT NOT NULL,
	advertiser_id TEXT NOT NULL,
	PRIMARY KEY (tenant_id, publisher_id)
)`)
	return err
}

// memberAdvertiser: the advertiser a member record (publishers.id) belongs to, or "".
func (l *liteDB) memberAdvertiser(ctx context.Context, tenant, publisher uuid.UUID) string {
	if l.ensureMemberAdvertiser(ctx) != nil {
		return ""
	}
	var id string
	_ = l.db.QueryRowContext(ctx, `SELECT advertiser_id FROM member_advertiser WHERE tenant_id = ? AND publisher_id = ?`, tenant.String(), publisher.String()).Scan(&id)
	return id
}

// setMemberAdvertiser links a member record to an advertiser; "" removes the link.
func (l *liteDB) setMemberAdvertiser(ctx context.Context, tenant, publisher uuid.UUID, advertiser string) error {
	if err := l.ensureMemberAdvertiser(ctx); err != nil {
		return err
	}
	if advertiser == "" {
		_, err := l.db.ExecContext(ctx, `DELETE FROM member_advertiser WHERE tenant_id = ? AND publisher_id = ?`, tenant.String(), publisher.String())
		return err
	}
	_, err := l.db.ExecContext(ctx, `INSERT INTO member_advertiser(tenant_id, publisher_id, advertiser_id) VALUES (?,?,?)
ON CONFLICT(tenant_id, publisher_id) DO UPDATE SET advertiser_id = excluded.advertiser_id`, tenant.String(), publisher.String(), advertiser)
	return err
}

// checkMemberAdvertiser: for the role Advertiser the advertiser must be chosen and exist; other roles have none.
func (s *Server) checkMemberAdvertiser(ctx context.Context, tenant uuid.UUID, roleCode, advertiser string) (string, string) {
	advertiser = strings.TrimSpace(advertiser)
	if roleCode != "advertiser" {
		return "", ""
	}
	id, err := uuid.Parse(advertiser)
	if err != nil {
		return "", "Chọn nhà Advertiser cho người dùng role Advertiser"
	}
	if _, err := s.q.GetAdvertiser(ctx, dbgen.GetAdvertiserParams{ID: id, TenantID: tenant}); err != nil {
		return "", "Không có nhà Advertiser này"
	}
	return id.String(), ""
}

// advertiserGuard refuses, for people in the Advertiser scope, any address of an advertiser, project or campaign
// that is not theirs, and creating advertisers — whatever permissions an admin adds to the role later.
func (s *Server) advertiserGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		at := -1
		for i, p := range parts {
			if p == "advertisers" || p == "projects" || p == "campaigns" {
				at = i
				break
			}
		}
		if at < 0 {
			next.ServeHTTP(w, r)
			return
		}
		if !s.inAdvertiserScope(r) {
			next.ServeHTTP(w, r)
			return
		}
		scope := s.dataScope(r)
		if !scope.Advertiser {
			next.ServeHTTP(w, r)
			return
		}
		kind := parts[at]
		if len(parts) == at+1 {
			if kind == "advertisers" && r.Method != http.MethodGet {
				platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "advertiser accounts cannot add advertisers")
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		ref := parts[at+1]
		var id uuid.UUID
		var err error
		if kind == "campaigns" && ref == "code" && len(parts) > at+2 {
			err = s.pool.QueryRow(r.Context(), `SELECT id FROM campaigns WHERE tenant_id = $1 AND upper(slug) = $2`, s.tenantOf(r), campaignCode(parts[at+2])).Scan(&id)
		} else {
			id, err = uuid.Parse(ref)
		}
		ok := err == nil && map[string]bool{
			"advertisers": scope.Advertisers[id], "projects": scope.Projects[id], "campaigns": scope.Campaigns[id],
		}[kind]
		if !ok {
			platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "not found")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// inAdvertiserScope: a cheap check (roles only) before working out the whole scope.
func (s *Server) inAdvertiserScope(r *http.Request) bool {
	if platformhttp.PlatformRole(r.Context()) != "" {
		return false
	}
	member, ok := platformhttp.TenantUserID(r.Context())
	if !ok {
		return false
	}
	scopes, err := s.lite.Scopes(r.Context(), member)
	if err != nil {
		return false
	}
	for _, sc := range scopes {
		if sc == "ADVERTISER" {
			return true
		}
	}
	return false
}
