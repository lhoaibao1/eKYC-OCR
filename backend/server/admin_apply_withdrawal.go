package server

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/google/uuid"
)

// Duyệt rút tiền từ Admin (owner, 2026-12-19: "làm luôn duyệt rút tiền trên Admin đi"): on Admin (SHADOW_PEOPLE_PUSH=on)
// POST /withdrawals/{id}/paid (Đã chuyển) and /reject (Từ chối, with the reason) are queued as op "withdrawal"
// (shadow_hub_withdrawal.go), key = the request. HUB runs its own markWithdrawalPaid / rejectWithdrawal for the actor
// (payments.manage, a request already on a payment order or being sent by the gateway is refused there, the signed
// slip and the notice to the member as on HUB). A request that is no longer pending on HUB answers "đã được xử lý":
// HUB's decision stays. Behind the release item duyet_rut_tien_admin.
const withdrawalCommandFeature = "duyet_rut_tien_admin"

type withdrawalCommand struct {
	Status string `json:"status"` // paid | rejected
	Note   string `json:"note"`
}

func validWithdrawalCommand(cmd adminCommand) bool {
	w := cmd.Withdrawal
	if cmd.Action != "withdrawal" || w == nil {
		return false
	}
	switch w.Status {
	case "paid":
		return true
	case "rejected":
		return strings.TrimSpace(w.Note) != ""
	}
	return false
}

func (s *Server) runWithdrawalCommand(r *http.Request, key uuid.UUID, cmd adminCommand) (int, string, error) {
	w := cmd.Withdrawal
	body, _ := json.Marshal(map[string]string{"note": strings.TrimSpace(w.Note)})
	h := s.markWithdrawalPaid
	if w.Status == "rejected" {
		h = s.rejectWithdrawal
	}
	code, resp := serveAs(r, http.MethodPost, map[string]string{"id": key.String()}, "", body, h)
	if code < 300 {
		return code, "", nil
	}
	return code, errorMessageOf(resp, code), nil
}
