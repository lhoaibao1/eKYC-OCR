package server

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/3rdvn/affiliate-saas/backend/internal/integration"
)

// assignByMemberCode gives orders that arrived before their member had an account to that member, by the code in
// the project's member field (config file sync.member_sub — FE Credit agent_code "3RDVNRD260147", TinVay sub1 …).
// Owner, 2026-10-03: people moved from the old system must get their earlier leads. Orders that already earned
// or were paid are left alone; an approved order goes back through the order rules so the member's commission is
// recorded. Returns how many orders were assigned.
func (s *Server) assignByMemberCode(ctx context.Context, tenant uuid.UUID) int {
	codes, err := s.memberCodePublishers(ctx, tenant)
	if err != nil || len(codes) == 0 {
		return 0
	}
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT project_id FROM campaigns WHERE tenant_id = $1`, tenant)
	if err != nil {
		return 0
	}
	var projects []uuid.UUID
	for rows.Next() {
		var p uuid.UUID
		if rows.Scan(&p) == nil {
			projects = append(projects, p)
		}
	}
	rows.Close()
	assigned := 0
	for _, project := range projects {
		sync := s.partnerSync(ctx, tenant, project)
		field := sync.MemberSub
		if field == "" {
			continue
		}
		type order struct {
			id, campaign      uuid.UUID
			external, status  string
			sale, payout      int64
			group, metadataJS string
		}
		var todo []order
		rs, err := s.pool.Query(ctx, `SELECT id, campaign_id, external_order_id, status, sale_amount, advertiser_payout, customer_group, metadata
FROM conversions c WHERE tenant_id = $1 AND project_id = $2 AND publisher_id IS NULL AND status <> 'paid'
  AND NOT EXISTS (SELECT 1 FROM earnings e WHERE e.conversion_id = c.id) AND metadata::jsonb #>> ARRAY['params', $3::text] <> ''`, tenant, project, field)
		if err != nil {
			continue
		}
		for rs.Next() {
			var o order
			if rs.Scan(&o.id, &o.campaign, &o.external, &o.status, &o.sale, &o.payout, &o.group, &o.metadataJS) == nil {
				todo = append(todo, o)
			}
		}
		rs.Close()
		for _, o := range todo {
			var meta struct {
				Params map[string]string `json:"params"`
			}
			_ = json.Unmarshal([]byte(o.metadataJS), &meta)
			pub, ok := sync.memberFor(meta.Params[field], codes)
			if !ok {
				continue
			}
			if o.status != "approved" {
				tag, err := s.pool.Exec(ctx, `UPDATE conversions SET publisher_id = $2, updated_at = now() WHERE id = $1 AND publisher_id IS NULL`, o.id, pub)
				if err == nil && tag.RowsAffected() > 0 {
					assigned++
				}
				continue
			}
			// Approved with nobody to pay yet: reopen it and approve it again for the member, in one transaction.
			camp, err := s.campaignRow(ctx, tenant, o.campaign)
			if err != nil {
				continue
			}
			tx, err := s.pool.Begin(ctx)
			if err != nil {
				continue
			}
			payout := o.payout
			if _, err := tx.Exec(ctx, `UPDATE conversions SET status = 'pending' WHERE id = $1 AND publisher_id IS NULL`, o.id); err == nil {
				in := integration.Normalized{ExternalOrderID: o.external, Status: "approved", SaleAmount: o.sale, AdvertiserPayout: &payout, PublisherID: pub.String(), CustomerGroup: o.group}
				if _, err := s.applyOrder(ctx, s.q.WithTx(tx), camp, in); err == nil && tx.Commit(ctx) == nil {
					assigned++
					continue
				}
			}
			_ = tx.Rollback(ctx)
		}
	}
	return assigned
}
