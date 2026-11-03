package server

import (
	"net/http"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// GET /approvals-summary — how many things wait for this person, per kind they may act on (owner, 2026-10-09,
// phone screen "Việc cần duyệt"). A kind the person cannot act on is left out, not shown as 0.
func (s *Server) approvalsSummary(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tenant, _ := platformhttp.TenantID(ctx)
	scope := s.dataScope(r)
	out := map[string]int{}
	if s.can(r, "publishers.manage") && scope.All {
		if s.lite.ensureKYC(ctx) == nil {
			var n int
			_ = s.lite.db.QueryRowContext(ctx, `SELECT count(*) FROM kyc_request WHERE tenant_id = ? AND status = 'pending'`, tenant.String()).Scan(&n)
			out["kyc"] = n
		}
	}
	if s.can(r, "payments.manage") && scope.All {
		var n int
		_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM withdrawals WHERE tenant_id = $1 AND status = 'pending'`, tenant).Scan(&n)
		out["withdrawals"] = n
	}
	if s.can(r, "campaigns.manage") && scope.All {
		var n int
		_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM campaign_memberships WHERE tenant_id = $1 AND status = 'pending'`, tenant).Scan(&n)
		out["joins"] = n
	}
	if s.can(r, "settings.manage") || s.can(r, "lost_orders.manage") {
		var n int
		_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM lost_order_tickets WHERE tenant_id = $1 AND status IN ('received', 'adv_confirmed')`, tenant).Scan(&n)
		out["lost_orders"] = n
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}
