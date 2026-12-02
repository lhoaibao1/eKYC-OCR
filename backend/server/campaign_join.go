package server

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Joining a campaign (owner, 2026-09-30): a member registers for a campaign before making links for it.
// An "open" campaign accepts at once; an "approval" one waits for an admin on the campaign page.

// selfPublisher is the signed-in person's own member record in this unit.
func (s *Server) selfPublisher(ctx context.Context) (uuid.UUID, bool) {
	uid, ok := platformhttp.UserID(ctx)
	tenant, ok2 := platformhttp.TenantID(ctx)
	if !ok || !ok2 {
		return uuid.Nil, false
	}
	var id uuid.UUID
	err := s.pool.QueryRow(ctx, `SELECT p.id FROM publishers p JOIN users u ON lower(u.email) = lower(p.email) WHERE p.tenant_id = $1 AND u.id = $2`, tenant, uid).Scan(&id)
	return id, err == nil
}

// campaignJoin: GET /campaigns/{id}/join → my status on this campaign; POST registers me for it.
// campaignOpen: the campaign takes members and new links — active, started and not ended (owner, 2026-10-07: a
// paused campaign still let people register).
func campaignOpen(camp dbgen.GetCampaignRow, now time.Time) bool {
	return camp.Status == "active" && !(camp.StartsAt.Valid && now.Before(camp.StartsAt.Time)) && !(camp.EndsAt.Valid && !now.Before(camp.EndsAt.Time))
}

func (s *Server) campaignJoin(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "campaigns", "campaigns.read") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx := r.Context()
	tenant, _ := platformhttp.TenantID(ctx)
	camp, err := s.q.GetCampaign(ctx, dbgen.GetCampaignParams{ID: id, TenantID: tenant})
	if isNotFound(err) || (err == nil && s.campaignHiddenFrom(r, id)) { // hidden from HUB: no joining (owner, 2026-12-02)
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "campaign not found")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	pub, found := s.selfPublisher(ctx)
	status := ""
	if found {
		if m, err := s.q.GetMembershipPair(ctx, dbgen.GetMembershipPairParams{TenantID: tenant, CampaignID: id, PublisherID: pub}); err == nil {
			status = m.Status
		}
	}
	if r.Method == http.MethodPost {
		if !found {
			platformhttp.WriteError(w, r, http.StatusConflict, "no_publisher", "tài khoản này chưa có hồ sơ thành viên để tham gia chiến dịch")
			return
		}
		switch status {
		case "approved", "pending":
			// already registered
		case "rejected", "disabled":
			platformhttp.WriteError(w, r, http.StatusConflict, "refused", "bạn không được tham gia chiến dịch này, liên hệ quản trị viên")
			return
		default:
			if !campaignOpen(camp, time.Now()) {
				platformhttp.WriteError(w, r, http.StatusConflict, "closed", "chiến dịch đang tạm dừng hoặc đã hết hạn, chưa nhận đăng ký")
				return
			}
			next := "pending"
			if camp.Eligibility == "open" {
				next = "approved"
			}
			if _, err := s.q.UpsertMembership(ctx, dbgen.UpsertMembershipParams{TenantID: tenant, CampaignID: id, PublisherID: pub, Status: next}); err != nil {
				writeInternal(w, r, err)
				return
			}
			status = next
			if next == "pending" {
				_, name := s.userOfPublisher(ctx, tenant, pub)
				s.notifyManagers(tenant, "mgr_join_pending", map[string]string{"ten": name, "chien_dich": s.campaignLabel(ctx, tenant, id), "link": s.appBase(r) + "/campaigns/" + id.String()})
			}
		}
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"status": status, "eligibility": camp.Eligibility, "has_publisher": found, "open": campaignOpen(camp, time.Now())})
}

// joinedCampaigns: GET /campaigns-joined → ids of the campaigns the signed-in person may make links for.
func (s *Server) joinedCampaigns(w http.ResponseWriter, r *http.Request) {
	ids := []uuid.UUID{}
	ctx := r.Context()
	tenant, _ := platformhttp.TenantID(ctx)
	if pub, ok := s.selfPublisher(ctx); ok {
		rows, err := s.pool.Query(ctx, `SELECT campaign_id FROM campaign_memberships WHERE tenant_id = $1 AND publisher_id = $2 AND status = 'approved'`, tenant, pub)
		if err != nil {
			writeInternal(w, r, err)
			return
		}
		defer rows.Close()
		hidden := s.hiddenCampaigns(r) // no new links on campaigns hidden from HUB (owner, 2026-12-02)
		for rows.Next() {
			var id uuid.UUID
			if rows.Scan(&id) == nil {
				if _, h := hidden[id]; !h {
					ids = append(ids, id)
				}
			}
		}
	}
	platformhttp.WriteData(w, http.StatusOK, ids)
}

// GET /campaigns-membership — my registration status on every campaign I registered for ({campaign id: status}),
// for the phone campaign list (owner, 2026-10-09): "Tạo link" when approved, "Chờ duyệt" while pending.
func (s *Server) myMemberships(w http.ResponseWriter, r *http.Request) {
	out := map[string]string{}
	ctx := r.Context()
	tenant, _ := platformhttp.TenantID(ctx)
	if pub, ok := s.selfPublisher(ctx); ok {
		rows, err := s.pool.Query(ctx, `SELECT campaign_id::text, status FROM campaign_memberships WHERE tenant_id = $1 AND publisher_id = $2`, tenant, pub)
		if err != nil {
			writeInternal(w, r, err)
			return
		}
		defer rows.Close()
		hidden := s.hiddenCampaigns(r) // campaigns hidden from HUB (owner, 2026-12-02)
		for rows.Next() {
			var id, st string
			if rows.Scan(&id, &st) == nil {
				if u, err := uuid.Parse(id); err == nil {
					if _, h := hidden[u]; h {
						continue
					}
				}
				out[id] = st
			}
		}
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}
