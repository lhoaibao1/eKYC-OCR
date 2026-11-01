package server

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/3rdvn/affiliate-saas/backend/internal/commission"
	"github.com/3rdvn/affiliate-saas/backend/internal/integration"
)

// Resale: bin/api resale — an operator command for when a project's value field changes in its config file
// (owner, 2026-10-09: FE Credit's order value is offer_amt, not cash_amt; Topup keeps topup_amt). Every order of the
// project still open (pending / hold / approved, nothing of it paid out) takes the value the config's field gives
// from its stored partner fields, the partner payout and the member's commission follow the campaign price, and
// approved orders are repriced (earnings and ledger adjustments). Orders with a paid-out part are listed, not changed.

type ResaleRow struct {
	Order    string
	Status   string
	From, To int64
	Skipped  string
}

func (s *Server) ResaleProject(ctx context.Context, project uuid.UUID, dry bool) ([]ResaleRow, error) {
	var tenant uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT tenant_id FROM projects WHERE id = $1`, project).Scan(&tenant); err != nil {
		return nil, fmt.Errorf("project %s: %w", project, err)
	}
	f := s.projectConfigOK(ctx, tenant, project)
	if f == nil || f.Postback == nil || f.Postback.Fields["sale_amount"] == "" {
		return nil, errors.New("the project's config file names no sale_amount field")
	}
	field := f.Postback.Fields["sale_amount"]
	rows, err := s.pool.Query(ctx, `SELECT c.id, c.campaign_id, c.external_order_id, c.status, c.sale_amount, c.metadata, c.customer_group, coalesce(p.group_code, ''), ca.commission,
  EXISTS (SELECT 1 FROM earnings e WHERE e.conversion_id = c.id AND e.status = 'settled')
FROM conversions c JOIN campaigns ca ON ca.id = c.campaign_id LEFT JOIN publishers p ON p.id = c.publisher_id
WHERE c.tenant_id = $1 AND c.project_id = $2 AND c.status IN ('pending', 'hold', 'approved') ORDER BY c.created_at`, tenant, project)
	if err != nil {
		return nil, err
	}
	type order struct {
		id, campaign                       uuid.UUID
		ext, status, meta, customer, group string
		comm                               string
		sale                               int64
		settled                            bool
	}
	var orders []order
	for rows.Next() {
		var o order
		if err := rows.Scan(&o.id, &o.campaign, &o.ext, &o.status, &o.sale, &o.meta, &o.customer, &o.group, &o.comm, &o.settled); err != nil {
			rows.Close()
			return nil, err
		}
		orders = append(orders, o)
	}
	rows.Close()
	var out []ResaleRow
	reprice := map[uuid.UUID]bool{}
	for _, o := range orders {
		sale, err := integration.SaleAmount(metadataParams(o.meta), field)
		if err != nil || sale <= 0 || sale == o.sale {
			continue
		}
		row := ResaleRow{Order: o.ext, Status: o.status, From: o.sale, To: sale}
		if o.settled {
			row.Skipped = "đã chi một phần hoa hồng"
			out = append(out, row)
			continue
		}
		spec, err := commission.Parse(o.comm)
		if err != nil {
			row.Skipped = "giá chiến dịch lỗi: " + err.Error()
			out = append(out, row)
			continue
		}
		calc, err := commission.Calculate(spec, sale, o.group, o.customer)
		if err != nil {
			row.Skipped = "không tính được hoa hồng: " + err.Error()
			out = append(out, row)
			continue
		}
		out = append(out, row)
		if dry {
			continue
		}
		if _, err := s.pool.Exec(ctx, `UPDATE conversions SET sale_amount = $2, advertiser_payout = $3, publisher_commission = $4, network_revenue = $3::bigint - $4::bigint, updated_at = now()
WHERE id = $1 AND status IN ('pending', 'hold', 'approved') AND NOT EXISTS (SELECT 1 FROM earnings e WHERE e.conversion_id = $1 AND e.status = 'settled')`, o.id, sale, calc.AdvertiserPayout, calc.PublisherCommission); err != nil {
			return out, err
		}
		if o.status == "approved" {
			reprice[o.campaign] = true
		}
	}
	for c := range reprice {
		if _, err := s.recomputeCampaign(ctx, tenant, c); err != nil {
			return out, err
		}
	}
	return out, nil
}
