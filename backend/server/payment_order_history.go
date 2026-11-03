package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Lịch sử xử lý of a payment order (owner, 2026-10-31: "Lệnh chi vẫn chưa có Lịch sử xử lý như Đối soát"): every
// step already goes to the audit log under the order's code (finance.order.*: lập, trình duyệt, duyệt / từ chối,
// hủy, xuất file Techcombank, chứng từ, đã chi), read back here oldest first with who did it and what they wrote.

type orderStep struct {
	At     time.Time `json:"at"`
	Action string    `json:"action"`
	Label  string    `json:"label"`
	By     string    `json:"by"`
	Detail string    `json:"detail"`
}

var orderStepLabel = map[string]string{
	"finance.order.create": "Lập lệnh chi", "finance.order.submit": "Trình duyệt", "finance.order.approve": "Duyệt chi",
	"finance.order.reject": "Từ chối", "finance.order.cancel": "Hủy lệnh", "finance.order.paid": "Đã chi",
	"finance.order.bankfile": "Xuất file Techcombank", "finance.order.file": "Đính kèm chứng từ",
}

// GET /finance/orders/{id}/history
func (s *Server) paymentOrderHistory(w http.ResponseWriter, r *http.Request) {
	if _, _, _, ok := s.orderGate(w, r); !ok {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	var code string
	if err := s.pool.QueryRow(ctx, `SELECT code FROM payment_orders WHERE tenant_id = $1 AND id = $2`, tenant, id).Scan(&code); err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "không thấy lệnh chi")
		return
	}
	rows, err := s.pool.Query(ctx, `SELECT a.created_at, a.action, COALESCE(NULLIF(u.display_name, ''), u.email, ''), a.metadata
FROM audit_logs a LEFT JOIN users u ON u.id = a.actor_user_id
WHERE a.tenant_id = $1 AND a.target = $2 AND a.action LIKE 'finance.order.%' AND a.action <> 'finance.order.settings' ORDER BY a.created_at, a.id`, tenant, code)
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
		st.Label = orderStepLabel[st.Action]
		if st.Label == "" {
			continue
		}
		var m map[string]any
		_ = json.Unmarshal([]byte(meta), &m)
		st.Detail = orderStepDetail(st.Action, m)
		out = append(out, st)
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

func orderStepDetail(action string, m map[string]any) string {
	str := func(k string) string {
		if v, ok := m[k]; ok && v != nil {
			return fmt.Sprint(v)
		}
		return ""
	}
	switch action {
	case "finance.order.create":
		if n := str("requests"); n != "" {
			return n + " yêu cầu rút tiền"
		}
	case "finance.order.paid":
		d := "Mã tham chiếu NH " + str("bank_ref")
		if p := str("paid"); p != "" {
			d += " · " + p + " khoản đã chi"
		}
		if k := str("skipped"); k != "" && k != "0" {
			d += " · " + k + " khoản bỏ qua"
		}
		return d
	case "finance.order.bankfile":
		d := str("lines") + " dòng"
		if k := str("missing_codes"); k != "" && k != "0" {
			d += " · " + k + " dòng thiếu mã ngân hàng"
		}
		return d
	case "finance.order.file":
		return str("name")
	}
	return str("note")
}
