package server

import (
	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	"github.com/google/uuid"
	"net/http"
)

type advertiserTotal struct{ Orders, Sale, Payout int64 }

// Totals come from all orders in the viewer's scope, independently of the recent-order list limit.
func (s *Server) advertiserTotals(r *http.Request) (map[uuid.UUID]advertiserTotal, error) {
	out := map[uuid.UUID]advertiserTotal{}
	if !s.can(r, "conversions.read") {
		return out, nil
	}
	tenant, _ := platformhttp.TenantID(r.Context())
	scope := s.dataScope(r)
	pubs := make([]uuid.UUID, 0, len(scope.Publishers))
	for id := range scope.Publishers {
		pubs = append(pubs, id)
	}
	projects := make([]uuid.UUID, 0, len(scope.Projects))
	for id := range scope.Projects {
		projects = append(projects, id)
	}
	// Doanh số = the value of approved orders only — Đã duyệt and Đã giải ngân (owner, 2026-10-23: "doanh số là lấy
	// duyệt và giải ngân"); some partners send the registered amount on every order, refused ones too.
	rows, err := s.pool.Query(r.Context(), `SELECT p.advertiser_id,count(*),
  COALESCE(sum(v.sale_amount) FILTER (WHERE v.status IN ('approved','paid') OR (v.metadata ~ '^\s*\{' AND v.metadata::jsonb #>> '{params,_biz_status}' IN ('da_duyet','da_giai_ngan'))),0)::bigint,
  COALESCE(sum(v.advertiser_payout) FILTER (WHERE v.status IN ('approved','paid') OR (v.metadata ~ '^\s*\{' AND v.metadata::jsonb #>> '{params,_biz_status}' IN ('da_duyet','da_giai_ngan'))),0)::bigint FROM conversions v JOIN projects p ON p.id=v.project_id AND p.tenant_id=v.tenant_id WHERE v.tenant_id=$1 AND ($2 OR v.publisher_id=ANY($3) OR v.project_id=ANY($4)) GROUP BY p.advertiser_id`, tenant, scope.All, pubs, projects)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var total advertiserTotal
		if err := rows.Scan(&id, &total.Orders, &total.Sale, &total.Payout); err != nil {
			return nil, err
		}
		out[id] = total
	}
	return out, rows.Err()
}
func addAdvertiserTotal(row map[string]any, t advertiserTotal) {
	row["orders"], row["sale_amount"], row["advertiser_payout"] = t.Orders, t.Sale, t.Payout
}
