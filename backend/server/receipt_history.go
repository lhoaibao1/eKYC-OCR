package server

import (
	"encoding/json"
	"fmt"
	"net/http"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Lịch sử xử lý of a receipt (Tiền về; owner, 2026-10-31: "sao lại k cho t bấm vào xem chi tiết + lịch sử xử lý"):
// its finance.receipt.* audit rows (ghi nhận, phân bổ thêm, chứng từ), oldest first, with who and the figures.
var receiptStepLabel = map[string]string{
	"finance.receipt.create": "Ghi nhận tiền về", "finance.receipt.allocate": "Phân bổ thêm vào case",
	"finance.receipt.file": "Đính kèm chứng từ",
}

// GET /finance/receipts/{id}/history
func (s *Server) receiptHistory(w http.ResponseWriter, r *http.Request) {
	if !s.financeGate(w, r) {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	rows, err := s.pool.Query(ctx, `SELECT a.created_at, a.action, COALESCE(NULLIF(u.display_name, ''), u.email, ''), a.metadata
FROM audit_logs a LEFT JOIN users u ON u.id = a.actor_user_id
WHERE a.tenant_id = $1 AND a.target = $2 AND a.action LIKE 'finance.receipt.%' ORDER BY a.created_at, a.id`, tenant, id.String())
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer rows.Close()
	out := []orderStep{}
	for rows.Next() {
		var st orderStep
		var meta string
		if err := rows.Scan(&st.At, &st.Action, &st.By, &meta); err != nil {
			writeInternal(w, r, err)
			return
		}
		if st.Label = receiptStepLabel[st.Action]; st.Label == "" {
			continue
		}
		var m map[string]any
		_ = json.Unmarshal([]byte(meta), &m)
		num := func(k string) string {
			if v, ok := m[k].(float64); ok {
				return groupThousands(int64(v)) + " đ"
			}
			return ""
		}
		switch st.Action {
		case "finance.receipt.create":
			st.Detail = num("amount") + " · phân bổ " + num("allocated")
			if ref, _ := m["bank_ref"].(string); ref != "" {
				st.Detail += " · mã TT " + ref
			}
			if b, _ := m["statement"].(string); b != "" {
				st.Detail += " · từ biên bản " + b
			}
		case "finance.receipt.allocate":
			st.Detail = "thêm " + num("allocated")
		case "finance.receipt.file":
			st.Detail = fmt.Sprint(m["name"])
		}
		out = append(out, st)
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}
