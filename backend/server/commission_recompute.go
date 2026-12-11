package server

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/3rdvn/affiliate-saas/backend/internal/commission"
	"github.com/3rdvn/affiliate-saas/backend/internal/integration"
)

// Prices apply to every approved order, whenever it was made or approved (owner, 2026-10-07: "tất cả đơn… miễn là
// đơn được duyệt"; the prices set on Khoán hoa hồng were not followed because the orders were approved earlier).
// When a price or split changes, the campaign's approved orders that are not paid out yet are worked out again:
// the member's commission and each manager's share are set to what the prices give now. Orders already paid
// (an earning settled into a payout) keep what was paid. Every change is written to the ledger as an adjustment.

// recomputeCampaign returns how many orders changed. "Đã giải ngân" (status paid) is the loan at the partner, not the
// member's commission paid out: those orders follow the prices too (owner, 2026-11-01: "đã set hoa hồng mà đối soát
// nhận giá cũ"); only a commission already settled to the member stays as paid.
// recomputeCampaign returns how many orders changed.
func (s *Server) recomputeCampaign(ctx context.Context, tenant, campaign uuid.UUID) (int, error) {
	camp, err := s.campaignRow(ctx, tenant, campaign)
	if err != nil {
		return 0, err
	}
	spec, err := commission.Parse(camp.Commission)
	if err != nil {
		return 0, err
	}
	rows, err := s.pool.Query(ctx, `SELECT c.id, c.publisher_id, c.sale_amount, c.advertiser_payout, c.customer_group, c.metadata, coalesce(p.group_code, '')
FROM conversions c JOIN publishers p ON p.id = c.publisher_id
WHERE c.tenant_id = $1 AND c.campaign_id = $2 AND c.status IN ('approved', 'paid') AND c.publisher_id IS NOT NULL
  AND NOT EXISTS (SELECT 1 FROM earnings e WHERE e.conversion_id = c.id AND e.status = 'settled')`, tenant, campaign)
	if err != nil {
		return 0, err
	}
	type order struct {
		id, pub        uuid.UUID
		sale, payout   int64
		customer, meta string
		group          string
	}
	var orders []order
	for rows.Next() {
		var o order
		if err := rows.Scan(&o.id, &o.pub, &o.sale, &o.payout, &o.customer, &o.meta, &o.group); err != nil {
			rows.Close()
			return 0, err
		}
		orders = append(orders, o)
	}
	rows.Close()
	changed := 0
	// Orders not approved yet carry no earnings, only the commission they would bring: it follows the prices too
	// (owner, 2026-10-10: the price was changed, a member's pending order still showed the old amount).
	if n, err := s.repriceOpenOrders(ctx, tenant, camp.ProjectID, campaign, spec); err != nil {
		return changed, err
	} else {
		changed += n
	}
	for _, o := range orders {
		ok, err := s.repriceOrder(ctx, tenant, campaign, camp.ProjectID, spec, o.id)
		if err != nil {
			return changed, err
		}
		if ok {
			changed++
		}
	}
	return changed, nil
}

// repriceOpenOrders sets the member commission of a campaign's pending / held orders from today's prices.
func (s *Server) repriceOpenOrders(ctx context.Context, tenant, project, campaign uuid.UUID, spec commission.Spec) (int, error) {
	return s.repriceOpen(ctx, tenant, project, campaign, spec, uuid.Nil)
}

// repriceOpen: repriceOpenOrders for the whole campaign (only = uuid.Nil) or for one order.
func (s *Server) repriceOpen(ctx context.Context, tenant, project, campaign uuid.UUID, spec commission.Spec, only uuid.UUID) (int, error) {
	// Repricing is not a change of the order: Ngày cập nhật (updated_at) stays (owner, 2026-10-23).
	// With no booked commission (auto earnings off) approved orders carry only this number too, so they follow the
	// prices the same way (owner, 2026-10-23: Tổng quan showed the campaign's default 3 % for FE, not Khoán hoa hồng).
	statuses := []string{"pending", "hold"}
	if !s.autoEarnings(ctx, tenant) {
		statuses = append(statuses, "approved")
	}
	rows, err := s.pool.Query(ctx, `SELECT c.id, c.publisher_id, c.sale_amount, c.advertiser_payout, c.publisher_commission, c.network_revenue, c.customer_group, c.metadata, coalesce(p.group_code, '')
FROM conversions c JOIN publishers p ON p.id = c.publisher_id
WHERE c.tenant_id = $1 AND c.campaign_id = $2 AND c.status = ANY($3) AND c.publisher_id IS NOT NULL
  AND ($4 = '00000000-0000-0000-0000-000000000000'::uuid OR c.id = $4)
  AND NOT EXISTS (SELECT 1 FROM earnings e WHERE e.conversion_id = c.id AND e.status = 'settled')`, tenant, campaign, statuses, only)
	if err != nil {
		return 0, err
	}
	type open struct {
		id, pub             uuid.UUID
		sale, payout, own   int64
		network             int64
		customer, meta, grp string
	}
	var list []open
	for rows.Next() {
		var o open
		if err := rows.Scan(&o.id, &o.pub, &o.sale, &o.payout, &o.own, &o.network, &o.customer, &o.meta, &o.grp); err != nil {
			rows.Close()
			return 0, err
		}
		list = append(list, o)
	}
	rows.Close()
	changed := 0
	for _, o := range list {
		own := campaignOwnDefault(spec, o.sale, o.grp, o.customer)
		mine, shares := s.orderSplit(ctx, tenant, campaign, o.pub, o.sale, s.orderLevel(ctx, tenant, project, campaign, metadataParams(o.meta)))
		if mine != nil {
			own = *mine
		}
		network := o.payout - own
		for _, sh := range shares {
			network -= sh.Amount
		}
		if own == o.own && network == o.network {
			continue
		}
		tag, err := s.pool.Exec(ctx, `UPDATE conversions SET publisher_commission = $2, network_revenue = $3 WHERE id = $1 AND status = ANY($4)`, o.id, own, network, statuses)
		if err != nil {
			return changed, err
		}
		changed += int(tag.RowsAffected())
	}
	return changed, nil
}

// repriceOrder works one approved order out again from today's prices, splits and payout plan.
func (s *Server) repriceOrder(ctx context.Context, tenant, campaign, project uuid.UUID, spec commission.Spec, conv uuid.UUID) (bool, error) {
	if !s.autoEarnings(ctx, tenant) {
		// No booked commission (Prod pays by Excel): the order carries only its commission number, which still has to
		// follow a new order value or price (owner, 2026-11-16: VPBank UPL value typed in Đối soát, commission stayed 0).
		n, err := s.repriceOpen(ctx, tenant, project, campaign, spec, conv)
		return n > 0, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	var pub uuid.UUID
	var sale, payout int64
	var customer, meta, group string
	var approved *time.Time
	if err := tx.QueryRow(ctx, `SELECT c.publisher_id, c.sale_amount, c.advertiser_payout, c.customer_group, c.metadata, coalesce(p.group_code, ''), c.approved_at
FROM conversions c JOIN publishers p ON p.id = c.publisher_id WHERE c.id = $1 AND c.status IN ('approved', 'paid') FOR UPDATE OF c`, conv).Scan(&pub, &sale, &payout, &customer, &meta, &group, &approved); err != nil {
		return false, nil
	}
	at := time.Now()
	if approved != nil {
		at = *approved
	}
	want := s.orderEarnings(ctx, tenant, conv, campaign, project, pub, sale, campaignOwnDefault(spec, sale, group, customer), metadataParams(meta), at)
	ok, err := syncEarnings(ctx, tx, tenant, conv, pub, payout, want, false)
	if err != nil || !ok {
		return false, err
	}
	return true, tx.Commit(ctx)
}

// recomputeAfterPricing reprices the campaigns a pricing change touched, in the background so the page answers at
// once; the live stream then refreshes the reports.
func (s *Server) recomputeAfterPricing(tenant uuid.UUID, campaigns []uuid.UUID) {
	pricingRecompute.Add(1) // admin-apply waits for it (admin_apply_pricing.go; owner, 2026-12-11)
	goSafe("commission_recompute:164", func() {
		defer pricingRecompute.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		seen := map[uuid.UUID]bool{}
		for _, c := range campaigns {
			if seen[c] {
				continue
			}
			seen[c] = true
			if n, err := s.recomputeCampaign(ctx, tenant, c); err != nil {
				slog.Warn("reprice", "campaign", c, "err", err.Error())
			} else if n > 0 {
				slog.Info("reprice", "campaign", c, "orders", n)
			}
		}
	})
}

// RunPricingCatchUp, at start-up: every campaign with prices or splits is repriced, and approved orders get the
// partner's approval time — so what was set before this code existed applies too.
func (s *Server) RunPricingCatchUp(ctx context.Context) {
	if s.lite.ensureSplit(ctx) != nil {
		return
	}
	rows, err := s.lite.db.QueryContext(ctx, `SELECT DISTINCT tenant_id, campaign_id FROM member_price UNION SELECT DISTINCT tenant_id, campaign_id FROM member_rate`)
	if err != nil {
		return
	}
	type pair struct{ tenant, campaign uuid.UUID }
	var todo []pair
	tenants := map[uuid.UUID]bool{}
	for rows.Next() {
		var t, c string
		if rows.Scan(&t, &c) == nil {
			tu, e1 := uuid.Parse(t)
			cu, e2 := uuid.Parse(c)
			if e1 == nil && e2 == nil {
				todo = append(todo, pair{tu, cu})
				tenants[tu] = true
			}
		}
	}
	rows.Close()
	tr, err := s.pool.Query(ctx, `SELECT id FROM tenants`)
	if err == nil {
		for tr.Next() {
			var t uuid.UUID
			if tr.Scan(&t) == nil {
				tenants[t] = true
			}
		}
		tr.Close()
	}
	// Every campaign with approved, unpaid orders: their earnings get parts and due dates (earning_plan.go).
	if cr, err := s.pool.Query(ctx, `SELECT DISTINCT tenant_id, campaign_id FROM conversions WHERE status IN ('approved', 'paid') AND publisher_id IS NOT NULL`); err == nil {
		for cr.Next() {
			var p pair
			if cr.Scan(&p.tenant, &p.campaign) == nil {
				todo = append(todo, p)
			}
		}
		cr.Close()
	}
	for t := range tenants {
		if n := s.stampPartnerApproval(ctx, t, uuid.Nil); n > 0 {
			slog.Info("partner approval time", "tenant", t, "orders", n)
		}
		for _, c := range s.fillMissingSales(ctx, t) {
			todo = append(todo, pair{t, c})
		}
	}
	done := map[pair]bool{}
	for _, p := range todo {
		if done[p] {
			continue
		}
		done[p] = true
		if n, err := s.recomputeCampaign(ctx, p.tenant, p.campaign); err != nil {
			slog.Warn("reprice", "campaign", p.campaign, "err", err.Error())
		} else if n > 0 {
			slog.Info("reprice", "campaign", p.campaign, "orders", n)
		}
	}
}

// fillZeroSales: fillMissingSales, then the touched campaigns are repriced (member prices, splits, earning parts).
func (s *Server) fillZeroSales(ctx context.Context, tenant uuid.UUID) {
	for _, c := range s.fillMissingSales(ctx, tenant) {
		if n, err := s.recomputeCampaign(ctx, tenant, c); err != nil {
			slog.Warn("reprice", "campaign", c, "err", err.Error())
		} else {
			slog.Info("zero-value orders filled", "campaign", c, "orders", n)
		}
	}
}

// fillMissingSales gives orders still at value 0 the value their stored partner fields carry, when the project's
// config names the value field (FE Credit "topup_amt|offer_amt", owner 2026-10-07 / 2026-10-09 — the leads came in before it was
// set). The partner payout follows the campaign price; orders already paid are left alone. Returns the campaigns
// touched, to be repriced.
func (s *Server) fillMissingSales(ctx context.Context, tenant uuid.UUID) []uuid.UUID {
	rows, err := s.pool.Query(ctx, `SELECT c.id, c.campaign_id, c.project_id, c.metadata, c.customer_group, coalesce(p.group_code, ''), ca.commission
FROM conversions c JOIN campaigns ca ON ca.id = c.campaign_id LEFT JOIN publishers p ON p.id = c.publisher_id
WHERE c.tenant_id = $1 AND c.sale_amount = 0 AND c.status IN ('pending', 'hold', 'approved')
  AND NOT EXISTS (SELECT 1 FROM earnings e WHERE e.conversion_id = c.id AND e.status <> 'payable')`, tenant)
	if err != nil {
		return nil
	}
	type fix struct {
		id, campaign      uuid.UUID
		sale, payout, own int64
	}
	var todo []fix
	fields := map[uuid.UUID]string{}
	for rows.Next() {
		var id, camp, project uuid.UUID
		var meta, customer, group, comm string
		if rows.Scan(&id, &camp, &project, &meta, &customer, &group, &comm) != nil {
			continue
		}
		field, seen := fields[project]
		if !seen {
			if f := s.projectConfigOK(ctx, tenant, project); f != nil && f.Postback != nil {
				field = f.Postback.Fields["sale_amount"]
			}
			fields[project] = field
		}
		if field == "" {
			continue
		}
		sale, err := integration.SaleAmount(metadataParams(meta), field)
		if err != nil || sale <= 0 {
			continue
		}
		spec, err := commission.Parse(comm)
		if err != nil {
			continue
		}
		calc, err := commission.Calculate(spec, sale, group, customer)
		if err != nil {
			continue
		}
		todo = append(todo, fix{id, camp, sale, calc.AdvertiserPayout, calc.PublisherCommission})
	}
	rows.Close()
	var camps []uuid.UUID
	seen := map[uuid.UUID]bool{}
	done := 0
	for _, f := range todo {
		if _, err := s.pool.Exec(ctx, `UPDATE conversions SET sale_amount = $2, advertiser_payout = $3, publisher_commission = $4, network_revenue = $3::bigint - $4::bigint, updated_at = now() WHERE id = $1 AND sale_amount = 0`, f.id, f.sale, f.payout, f.own); err != nil {
			slog.Warn("fill sale", "err", err.Error())
			continue
		}
		done++
		if !seen[f.campaign] {
			seen[f.campaign] = true
			camps = append(camps, f.campaign)
		}
	}
	if done > 0 {
		slog.Info("filled order values", "tenant", tenant, "orders", done)
	}
	return camps
}

// RunCommissionFollowLoop: orders approved or changed lately take today's prices and splits within minutes (with
// auto earnings off nothing else reprices an order once it is approved), every 5 minutes.
func (s *Server) RunCommissionFollowLoop(ctx context.Context) {
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		rows, err := s.pool.Query(ctx, `SELECT DISTINCT tenant_id, campaign_id FROM conversions WHERE updated_at > now() - interval '15 minutes' AND publisher_id IS NOT NULL`)
		if err != nil {
			continue
		}
		type pair struct{ tenant, campaign uuid.UUID }
		var todo []pair
		for rows.Next() {
			var p pair
			if rows.Scan(&p.tenant, &p.campaign) == nil {
				todo = append(todo, p)
			}
		}
		rows.Close()
		for _, p := range todo {
			if n, err := s.recomputeCampaign(ctx, p.tenant, p.campaign); err != nil {
				slog.Warn("commission follow", "campaign", p.campaign, "err", err.Error())
			} else if n > 0 {
				slog.Info("commission follow", "campaign", p.campaign, "orders", n)
			}
		}
	}
}
