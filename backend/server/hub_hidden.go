package server

import (
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Campaigns hidden from HUB (owner, 2026-12-02: "Camp Tinvay CPS 2 đổi API và ẩn khỏi HUB … adv B2B những camp dưới
// adv đó chỉ hiện trên b2b k hiện lên Hub nhé"). The Admin stack owns advertisers/projects/campaigns and pushes
// campaigns.hub_hidden here (its advertisers.b2b_only sets it; that column is only carried, HUB does not use it).
//
// A hidden campaign is invisible to everyone who does not hold campaigns.manage: not listed (catalog, search, AI,
// banners, share previews), detail / code lookup 404, no joining, no new links. What already exists keeps working:
// old tracking links still redirect, postbacks and partner sync still record orders, and people still see their own
// orders and money of it in reports and the wallet.

// ensureHubHidden applies migrations/0032 when missing.
func (s *Server) ensureHubHidden(ctx context.Context) {
	for _, q := range []string{
		`ALTER TABLE campaigns ADD COLUMN IF NOT EXISTS hub_hidden boolean NOT NULL DEFAULT false`,
		`ALTER TABLE advertisers ADD COLUMN IF NOT EXISTS b2b_only boolean NOT NULL DEFAULT false`,
	} {
		_, _ = s.pool.Exec(ctx, q)
	}
}

// seesHiddenCampaigns: the person manages campaigns (Admin, Sale Admin, HOD, AM) or is platform staff.
func (s *Server) seesHiddenCampaigns(r *http.Request) bool {
	return platformhttp.PlatformRole(r.Context()) != "" || s.can(r, "campaigns.manage")
}

// hiddenCampaigns: the unit's hidden campaigns — id → upper-case code. Empty when the person may see them all.
func (s *Server) hiddenCampaigns(r *http.Request) map[uuid.UUID]string {
	out := map[uuid.UUID]string{}
	if s.seesHiddenCampaigns(r) {
		return out
	}
	tenant, _ := platformhttp.TenantID(r.Context())
	rows, err := s.pool.Query(r.Context(), `SELECT id, upper(slug) FROM campaigns WHERE tenant_id = $1 AND hub_hidden`, tenant)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var code string
		if rows.Scan(&id, &code) == nil {
			out[id] = code
		}
	}
	return out
}

// campaignHiddenFrom: this campaign is hidden from the signed-in person.
func (s *Server) campaignHiddenFrom(r *http.Request, id uuid.UUID) bool {
	if s.seesHiddenCampaigns(r) {
		return false
	}
	var hidden bool
	_ = s.pool.QueryRow(r.Context(), `SELECT hub_hidden FROM campaigns WHERE id = $1`, id).Scan(&hidden)
	return hidden
}

// hiddenCampaignPath: an app link (/campaigns/CODE or /campaigns/<id>, e.g. a catalog banner) to a hidden campaign.
func hiddenCampaignPath(link string, hidden map[uuid.UUID]string) bool {
	if len(hidden) == 0 {
		return false
	}
	ref, ok := strings.CutPrefix(link, "/campaigns/")
	if !ok {
		return false
	}
	ref, _, _ = strings.Cut(ref, "/")
	ref, _, _ = strings.Cut(ref, "?")
	if id, err := uuid.Parse(ref); err == nil {
		_, found := hidden[id]
		return found
	}
	for _, code := range hidden {
		if code != "" && strings.EqualFold(code, ref) {
			return true
		}
	}
	return false
}
