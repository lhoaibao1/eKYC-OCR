package server

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"
)

// Nạp hoa hồng trên web từ Admin (owner, 2026-12-19: the dialog answered "Đang chạy song song: thao tác tại HUB" and
// the rows were lost): on Admin (SHADOW_PEOPLE_PUSH=on) POST /payouts/import-rows with ?commit=1 is queued as op
// "payout" (shadow_hub_payout.go) with the rows and the "Cho rút từ ngày". HUB runs its own importPayoutRows for the
// actor (payments.manage is checked there; the same check, the number per row, the notice to each member). Nothing is
// compared first: HUB's own idempotency key per row skips a row recorded already, so the same batch sent twice (a
// retry after a crash) credits once. Behind the release item nap_hoa_hong_admin.
const payoutCommandFeature = "nap_hoa_hong_admin"

type payoutRow struct {
	Code   string `json:"code"`
	Period string `json:"period"`
	Gross  string `json:"gross"`
	Tax    string `json:"tax"`
	Note   string `json:"note"`
}

type payoutCommand struct {
	Rows      []payoutRow `json:"rows"`
	ReleaseAt string      `json:"release_at"`
}

// payoutKey: one op per batch (the same rows and day = the same key, so a double click is one op).
func payoutKey(tenant uuid.UUID, p payoutCommand) uuid.UUID {
	raw, _ := json.Marshal(p)
	sum := sha256.Sum256(append([]byte(tenant.String()+"/payout/"), raw...))
	return uuid.NewSHA1(uuid.NameSpaceOID, sum[:])
}

func validPayoutCommand(cmd adminCommand) bool {
	p := cmd.Payout
	return cmd.Action == "payout" && p != nil && len(p.Rows) > 0 && len(p.Rows) <= 5000
}

func (s *Server) runPayoutCommand(r *http.Request, cmd adminCommand) (int, string, error) {
	p := cmd.Payout
	body, _ := json.Marshal(map[string]any{"rows": p.Rows})
	query := "commit=1"
	if p.ReleaseAt != "" {
		query += "&release_at=" + p.ReleaseAt
	}
	code, resp := serveAs(r, http.MethodPost, nil, query, body, s.importPayoutRows)
	if code >= 300 {
		return code, errorMessageOf(resp, code), nil
	}
	var sum struct {
		OK        int   `json:"ok"`
		Duplicate int   `json:"duplicate"`
		Error     int   `json:"error"`
		Total     int64 `json:"total"`
		Committed bool  `json:"committed"`
		Rows      []struct {
			Code   string `json:"code"`
			Status string `json:"status"`
			Error  string `json:"error"`
		} `json:"rows"`
	}
	var env struct {
		Data json.RawMessage `json:"data"` // WriteData wraps the summary
	}
	if json.Unmarshal(resp, &env) == nil && len(env.Data) > 0 {
		resp = env.Data
	}
	if err := json.Unmarshal(resp, &sum); err != nil {
		return 0, "", fmt.Errorf("HUB trả lời lạ khi nạp hoa hồng: %w", err)
	}
	switch {
	case sum.Committed:
		return http.StatusOK, fmt.Sprintf("HUB nạp %d khoản, %s", sum.OK, vnd(sum.Total)), nil
	case sum.Error == 0 && sum.OK == 0 && sum.Duplicate > 0:
		return http.StatusOK, "HUB đã có các khoản này", nil // the same batch ran before: nothing twice
	}
	var why []string
	for _, row := range sum.Rows {
		if row.Status == "error" && len(why) < 3 {
			why = append(why, strings.TrimSpace(row.Code+" "+row.Error))
		}
	}
	msg := fmt.Sprintf("HUB không nạp: %d dòng lỗi", sum.Error)
	if len(why) > 0 {
		msg += " (" + strings.Join(why, "; ") + ")"
	}
	return http.StatusUnprocessableEntity, msg, nil
}
