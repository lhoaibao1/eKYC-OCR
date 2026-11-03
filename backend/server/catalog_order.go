package server

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Catalog order (owner, 2026-10-10): the admin drags the campaigns into the order members see first (Mặc định).
// A unit setting in SQLite: an ordered list of campaign ids; campaigns not in it come after, newest first. The tags
// and the effect of each card are part of the campaign's content (offer_http.go: highlights, effect).

const campaignOrderSetting = "campaign_order"

func (s *Server) campaignIDList(ctx context.Context, tenant uuid.UUID, key string) []string {
	raw, _ := s.lite.TenantSetting(ctx, tenant, key)
	var ids []string
	_ = json.Unmarshal([]byte(raw), &ids)
	return ids
}

// catalogOrder: campaign id → its place in the admin's order (1-based, 0 = not placed).
func (s *Server) catalogOrder(ctx context.Context, tenant uuid.UUID) map[uuid.UUID]int {
	pos := map[uuid.UUID]int{}
	for i, id := range s.campaignIDList(ctx, tenant, campaignOrderSetting) {
		if u, err := uuid.Parse(id); err == nil {
			pos[u] = i + 1
		}
	}
	return pos
}

// cleanCampaignIDs keeps the unit's own campaign ids, each once.
func (s *Server) cleanCampaignIDs(ctx context.Context, tenant uuid.UUID, in []string) ([]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT id FROM campaigns WHERE tenant_id = $1`, tenant)
	if err != nil {
		return nil, err
	}
	own := map[string]bool{}
	for rows.Next() {
		var id uuid.UUID
		if rows.Scan(&id) == nil {
			own[id.String()] = true
		}
	}
	rows.Close()
	out, seen := []string{}, map[string]bool{}
	for _, raw := range in {
		u, err := uuid.Parse(raw)
		if err != nil || !own[u.String()] || seen[u.String()] {
			continue
		}
		seen[u.String()] = true
		out = append(out, u.String())
	}
	return out, nil
}

// PUT /campaign-order {ids} — campaigns.manage: the catalog's default order.
func (s *Server) putCampaignOrder(w http.ResponseWriter, r *http.Request) {
	s.saveCampaignIDs(w, r, campaignOrderSetting)
}

func (s *Server) saveCampaignIDs(w http.ResponseWriter, r *http.Request, key string) {
	if !s.allow(w, r, "campaigns", "campaigns.manage") {
		return
	}
	var body struct {
		IDs []string `json:"ids"`
	}
	if err := platformhttp.Decode(r, &body); err != nil || len(body.IDs) > 1000 {
		badRequest(w, r, "invalid list")
		return
	}
	ctx := r.Context()
	tenant, _ := platformhttp.TenantID(ctx)
	ids, err := s.cleanCampaignIDs(ctx, tenant, body.IDs)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	raw, _ := json.Marshal(ids)
	if err := s.lite.SaveTenantSetting(ctx, tenant, key, string(raw)); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"ids": ids})
}
