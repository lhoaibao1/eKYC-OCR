package server

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Zalo messages about orders (owner, 2026-10-08: "zalobot éo thèm báo đơn mới … đơn hàng hay lead & deeplink cũng
// đéo báo"). Orders reach the HUB by postback, by the partner syncs (ACCESSTRADE, JSON APIs, FE deeplink) and by
// assignment; only the postback used to send a message. This loop looks at the orders themselves every few seconds
// and remembers what it last told (conversion_notices), so every path is covered and nothing is told twice:
//
//	new order (pending / hold / approved)  → the member: "Có đơn hàng mới" / "Đơn được duyệt"; managers: "Đơn mới"
//	becomes approved                        → the member: "Đơn được duyệt"
//	becomes rejected / cancelled            → the member: "Đơn bị hủy / từ chối"
//	any other status change (the unit's own → the member: "Đơn đổi trạng thái" (old → new, in the unit's words)
//	statuses, e.g. Chờ xử lý → Chờ giải ngân)
//	assigned to a member later              → the member, as if new
//
// Orders that arrive already rejected (most FE leads) are not announced. Manager messages go only to people whose data
// scope holds the order — a Publisher never hears about someone else's order.

const orderNotifyEvery = 20 * time.Second

// bizSQL: the unit's own status of an order (metadata params._biz_status), ” when it has none.
const bizSQL = `CASE WHEN c.metadata ~ '^\s*\{' THEN coalesce(c.metadata::jsonb #>> '{params,_biz_status}', '') ELSE '' END`

func (s *Server) ensureOrderNotices(ctx context.Context) error {
	if _, err := s.pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS conversion_notices (
  conversion_id uuid PRIMARY KEY REFERENCES conversions(id) ON DELETE CASCADE,
  tenant_id uuid NOT NULL,
  status text NOT NULL,
  publisher_id uuid,
  noticed_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		return err
	}
	// The unit's own status, remembered too (2026-10-26). Orders already told get theirs filled in now, so turning
	// this on announces nothing old.
	if _, err := s.pool.Exec(ctx, `ALTER TABLE conversion_notices ADD COLUMN IF NOT EXISTS biz text`); err != nil {
		return err
	}
	_, err := s.pool.Exec(ctx, `UPDATE conversion_notices n SET biz = `+bizSQL+` FROM conversions c WHERE c.id = n.conversion_id AND n.biz IS NULL`)
	return err
}

func (s *Server) RunOrderNotifyLoop(ctx context.Context) {
	if err := s.ensureOrderNotices(ctx); err != nil {
		slog.Warn("order notices", "err", err.Error())
		return
	}
	t := time.NewTicker(orderNotifyEvery)
	defer t.Stop()
	for {
		rows, err := s.pool.Query(ctx, `SELECT id FROM tenants`)
		if err == nil {
			var tenants []uuid.UUID
			for rows.Next() {
				var id uuid.UUID
				if rows.Scan(&id) == nil {
					tenants = append(tenants, id)
				}
			}
			rows.Close()
			for _, tenant := range tenants {
				if n, err := s.noticeOrders(ctx, tenant); err != nil {
					slog.Warn("order notices", "err", err.Error())
				} else if n > 0 {
					slog.Info("order notices", "tenant", tenant.String(), "orders", n)
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

type orderChange struct {
	id, campaign, project uuid.UUID
	publisher             pgtype.UUID
	status, order         string
	commission            int64
	known                 bool
	prevStatus            string
	prevPublisher         pgtype.UUID
	biz, prevBiz          string
}

// noticeOrders tells what changed since the last look; it returns how many orders it looked at.
func (s *Server) noticeOrders(ctx context.Context, tenant uuid.UUID) (int, error) {
	// First run for a unit: everything already there counts as told (no flood of old orders).
	var seeded bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM conversion_notices WHERE tenant_id = $1)`, tenant).Scan(&seeded); err != nil {
		return 0, err
	}
	if !seeded {
		_, err := s.pool.Exec(ctx, `INSERT INTO conversion_notices (conversion_id, tenant_id, status, publisher_id, biz)
SELECT c.id, c.tenant_id, c.status, c.publisher_id, `+bizSQL+` FROM conversions c WHERE c.tenant_id = $1 ON CONFLICT DO NOTHING`, tenant)
		return 0, err
	}
	rows, err := s.pool.Query(ctx, `SELECT c.id, c.campaign_id, c.project_id, c.publisher_id, c.status, c.external_order_id, c.publisher_commission,
  n.conversion_id IS NOT NULL, coalesce(n.status, ''), n.publisher_id, `+bizSQL+`, coalesce(n.biz, '')
FROM conversions c LEFT JOIN conversion_notices n ON n.conversion_id = c.id
WHERE c.tenant_id = $1 AND (n.conversion_id IS NULL OR n.status <> c.status OR n.publisher_id IS DISTINCT FROM c.publisher_id
  OR coalesce(n.biz, '') <> `+bizSQL+`)
ORDER BY c.created_at LIMIT 300`, tenant)
	if err != nil {
		return 0, err
	}
	var changes []orderChange
	for rows.Next() {
		var c orderChange
		if err := rows.Scan(&c.id, &c.campaign, &c.project, &c.publisher, &c.status, &c.order, &c.commission, &c.known, &c.prevStatus, &c.prevPublisher, &c.biz, &c.prevBiz); err != nil {
			rows.Close()
			return 0, err
		}
		changes = append(changes, c)
	}
	rows.Close()
	if len(changes) == 0 {
		return 0, nil
	}
	base := s.publicBase(ctx)
	managers := s.orderManagers(ctx, tenant)
	labels := s.orderStatusLabels(ctx, tenant)
	for _, c := range changes {
		s.tellOrder(ctx, tenant, c, base, managers, labels)
		if _, err := s.pool.Exec(ctx, `INSERT INTO conversion_notices (conversion_id, tenant_id, status, publisher_id, biz) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (conversion_id) DO UPDATE SET status = excluded.status, publisher_id = excluded.publisher_id, biz = excluded.biz, noticed_at = now()`, c.id, tenant, c.status, c.publisher, c.biz); err != nil {
			return 0, err
		}
	}
	return len(changes), nil
}

// orderEvents: what to tell about one change — the member's event ("" for none) and whether managers hear of it.
func orderEvents(c orderChange) (member string, managers bool) {
	open := c.status == "pending" || c.status == "hold"
	approved := c.status == "approved" || c.status == "paid"
	ended := c.status == "rejected" || c.status == "cancelled"
	wasApproved := c.prevStatus == "approved" || c.prevStatus == "paid"
	newForMember := c.publisher.Valid && (!c.known || !c.prevPublisher.Valid || c.prevPublisher != c.publisher)
	if c.publisher.Valid {
		switch {
		case newForMember && open:
			member = "order_new"
		case approved && (newForMember || !wasApproved):
			member = "order_approved"
		case ended && c.known && !newForMember && c.prevStatus != c.status:
			member = "order_cancelled"
		case c.known && !newForMember && (c.prevStatus != c.status || c.prevBiz != c.biz):
			member = "order_status"
		}
	}
	return member, !c.known && (open || approved)
}

// orderStatusLabels: the unit's status keys → their names, plus the plain money states.
func (s *Server) orderStatusLabels(ctx context.Context, tenant uuid.UUID) map[string]string {
	out := map[string]string{"pending": "Chờ duyệt", "hold": "Tạm giữ", "approved": "Đã duyệt", "paid": "Đã thanh toán", "rejected": "Từ chối", "cancelled": "Đã hủy"}
	for _, st := range s.orderStatuses(ctx, tenant) {
		out[st.Key] = st.Label
	}
	return out
}

func statusName(labels map[string]string, biz, base string) string {
	if biz != "" && labels[biz] != "" {
		return labels[biz]
	}
	if labels[base] != "" {
		return labels[base]
	}
	return base
}

func (s *Server) tellOrder(ctx context.Context, tenant uuid.UUID, c orderChange, base string, managers []orderManager, labels map[string]string) {
	memberKey, toManagers := orderEvents(c)
	from, to := statusName(labels, c.prevBiz, c.prevStatus), statusName(labels, c.biz, c.status)
	if memberKey == "order_status" && from == to {
		memberKey = "" // nothing a person would see as a change
	}
	if memberKey == "" && !toManagers {
		return
	}
	name := "Chưa gán thành viên"
	user := uuid.Nil
	if c.publisher.Valid {
		var n string
		user, n = s.userOfPublisher(ctx, tenant, uuid.UUID(c.publisher.Bytes))
		if n != "" {
			name = n
		}
	}
	vars := func() map[string]string {
		return map[string]string{"chien_dich": s.campaignLabel(ctx, tenant, c.campaign), "ma_don": c.order, "hoa_hong": vnd(c.commission), "ten": name, "link": base + "/report/orders",
			"trang_thai_cu": from, "trang_thai_moi": to}
	}
	if memberKey != "" && user != uuid.Nil {
		s.notifyUsers(tenant, memberKey, []uuid.UUID{user}, vars())
	}
	if toManagers {
		var to []uuid.UUID
		for _, m := range managers {
			if m.user == user && memberKey != "" {
				continue // told already as the order's member
			}
			if m.scope.Order(c.publisher, c.project) {
				to = append(to, m.user)
			}
		}
		if len(to) > 0 {
			s.notifyUsers(tenant, "mgr_order_new", to, vars())
		}
	}
}

type orderManager struct {
	user  uuid.UUID
	scope dataScope
}

// orderManagers: the people holding the roles chosen for "Đơn mới (cho quản lý)", each with their data scope.
func (s *Server) orderManagers(ctx context.Context, tenant uuid.UUID) []orderManager {
	rule, ok := s.notifyRules(ctx, tenant)["mgr_order_new"]
	if !ok || !rule.Enabled || len(rule.Roles) == 0 {
		return nil
	}
	marks, args := "", []any{tenant.String()}
	for i, c := range rule.Roles {
		if i > 0 {
			marks += ","
		}
		marks += "?"
		args = append(args, c)
	}
	rows, err := s.lite.db.QueryContext(ctx, `SELECT DISTINCT ur.tenant_user_id FROM user_roles ur JOIN roles r ON r.id = ur.role_id WHERE r.tenant_id = ? AND r.code IN (`+marks+`)`, args...)
	if err != nil {
		return nil
	}
	var members []uuid.UUID
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			if m, err := uuid.Parse(id); err == nil {
				members = append(members, m)
			}
		}
	}
	rows.Close()
	var out []orderManager
	for _, m := range members {
		var user uuid.UUID
		if s.pool.QueryRow(ctx, `SELECT user_id FROM tenant_users WHERE id = $1 AND tenant_id = $2`, m, tenant).Scan(&user) != nil {
			continue
		}
		// The scope this person sees in the app, worked out as if they had made a request.
		req, _ := http.NewRequestWithContext(platformhttp.WithTenant(platformhttp.WithUser(ctx, user), tenant, m), http.MethodGet, "/", nil)
		out = append(out, orderManager{user: user, scope: s.dataScope(req)})
	}
	return out
}

// publicBase: the app's address for links in messages (no request at hand).
func (s *Server) publicBase(ctx context.Context) string {
	if cfg, err := s.signupConfig(ctx); err == nil && cfg.PublicURL != "" {
		return cfg.PublicURL
	}
	if o, err := s.oauthConfig(ctx); err == nil && o.PublicURL != "" {
		return o.PublicURL
	}
	return "https://app.3rdvn.io.vn"
}
