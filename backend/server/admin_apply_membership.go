package server

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
)

// Publisher tham gia chiến dịch từ Admin (owner, 2026-12-13: the page showed "Làm việc này tại HUB" when approving
// someone): on Admin (SHADOW_PEOPLE_PUSH=on) PUT /campaigns/{id}/memberships — approve, refuse, lock, add someone —
// is queued as op "membership" (shadow_hub_membership.go) with `before` = the person's status in the campaign as
// Admin saw it. HUB runs its own upsertMembership for the actor when its status still equals `before` (its right
// check, the join_approved / join_rejected notice to the person happen as on HUB); already at the wanted status →
// applied; otherwise conflict "HUB đã đổi khác: giữ HUB". Behind the release item tham_gia_admin.
const membershipCommandFeature = "tham_gia_admin"

type membershipCommand struct {
	Campaign  uuid.UUID `json:"campaign"`
	Publisher uuid.UUID `json:"publisher"`
	Status    string    `json:"status"`
}

type membershipState struct {
	Status string `json:"status"` // "none" = no row yet
}

// membershipKey: one op per (campaign, person), so several people in one go (Duyệt tất cả) are separate ops.
func membershipKey(m membershipCommand) uuid.UUID {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(m.Campaign.String()+"/"+m.Publisher.String()))
}

func validMembershipCommand(cmd adminCommand) bool {
	m := cmd.Member
	if cmd.Action != "membership" || m == nil || m.Campaign == uuid.Nil || m.Publisher == uuid.Nil {
		return false
	}
	switch m.Status {
	case "invited", "pending", "approved", "rejected", "disabled":
		return true
	}
	return false
}

func (s *Server) membershipStateOf(ctx context.Context, tenant uuid.UUID, m *membershipCommand) (json.RawMessage, error) {
	st := membershipState{Status: "none"}
	var cur string
	err := s.pool.QueryRow(ctx, `SELECT status FROM campaign_memberships WHERE tenant_id=$1 AND campaign_id=$2 AND publisher_id=$3`,
		tenant, m.Campaign, m.Publisher).Scan(&cur)
	if err == nil {
		st.Status = cur
	} else if !isNotFound(err) {
		return nil, err
	}
	return json.Marshal(st)
}

func (s *Server) runMembershipCommand(r *http.Request, cmd adminCommand) (int, string, error) {
	m := cmd.Member
	body, _ := json.Marshal(map[string]any{"publisher_id": m.Publisher, "status": m.Status})
	code, resp := serveAs(r, http.MethodPut, map[string]string{"id": m.Campaign.String()}, "", body, s.upsertMembership)
	if code < 300 {
		return code, "", nil
	}
	return code, errorMessageOf(resp, code), nil
}
