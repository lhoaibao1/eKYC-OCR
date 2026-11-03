package server

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Lịch sử xử lý của biên bản đối soát (owner, 2026-10-31: "làm đối soát hoặc lập lệnh chi thì không có lịch sử xử
// lý, người tạo là ai, ai duyệt, tạo khi nào duyệt khi nào"). Nothing new is stored: every step on a statement is
// already in audit_logs (financeAudit, target = statement id) and the month moves are in finance_case_moves; this
// reads them back as one timeline. A statement made before the audit log existed still shows who made it and when.

type historyEvent struct {
	At     time.Time `json:"at"`
	Kind   string    `json:"kind"` // create, refresh, status, edit, unlock, receive, adjust, adjust_delete, move, undo_move
	Title  string    `json:"title"`
	Detail string    `json:"detail"`
	By     string    `json:"by"`
}

var statementStatusText = map[string]string{"draft": "Nháp", "sent": "Đã gửi đối tác", "confirmed": "Đối tác xác nhận", "locked": "Đã chốt"}

// GET /tenant/finance/statements/{id}/history — the statement's steps, newest first.
func (s *Server) statementHistory(w http.ResponseWriter, r *http.Request) {
	if !s.financeGate(w, r) {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	events, err := s.statementTimeline(r.Context(), s.tenantOf(r), id)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if events == nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "không thấy biên bản")
		return
	}
	platformhttp.WriteData(w, http.StatusOK, events)
}

// statementTimeline returns nil (not an empty slice) when the statement does not exist in the tenant.
func (s *Server) statementTimeline(ctx context.Context, tenant, id uuid.UUID) ([]historyEvent, error) {
	var adv uuid.UUID
	var period string
	var createdBy *uuid.UUID
	var createdAt time.Time
	if err := s.pool.QueryRow(ctx, `SELECT advertiser_id, period, created_by, created_at FROM finance_statements WHERE tenant_id = $1 AND id = $2`, tenant, id).
		Scan(&adv, &period, &createdBy, &createdAt); err != nil {
		return nil, nil
	}
	names := map[uuid.UUID]string{}
	rows, err := s.pool.Query(ctx, `SELECT u.id, COALESCE(NULLIF(u.display_name, ''), u.email) FROM users u JOIN tenant_users tu ON tu.user_id = u.id WHERE tu.tenant_id = $1`, tenant)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var uid uuid.UUID
		var n string
		if rows.Scan(&uid, &n) == nil {
			names[uid] = n
		}
	}
	rows.Close()
	who := func(u *uuid.UUID) string {
		if u == nil {
			return ""
		}
		return names[*u]
	}

	events := []historyEvent{}
	hasCreate := false
	arows, err := s.pool.Query(ctx, `SELECT created_at, actor_user_id, action, metadata FROM audit_logs
WHERE tenant_id = $1 AND target = $2 AND action LIKE 'finance.statement.%' ORDER BY created_at, id`, tenant, id.String())
	if err != nil {
		return nil, err
	}
	for arows.Next() {
		var at time.Time
		var actor *uuid.UUID
		var action, raw string
		if arows.Scan(&at, &actor, &action, &raw) != nil {
			continue
		}
		meta := map[string]any{}
		_ = json.Unmarshal([]byte(raw), &meta)
		ev := historyEvent{At: at, By: who(actor)}
		switch action {
		case "finance.statement.create":
			hasCreate = true
			ev.Kind, ev.Title = "create", "Tạo biên bản"
			ev.Detail = metaCases(meta)
		case "finance.statement.refresh":
			ev.Kind, ev.Title = "refresh", "Cập nhật lại case từ nguồn"
			ev.Detail = metaCases(meta)
		case "finance.statement.update":
			from, _ := meta["from"].(string)
			to, _ := meta["to"].(string)
			if from != to && to != "" {
				ev.Kind, ev.Title = "status", "Chuyển trạng thái: "+statementStatusText[from]+" → "+statementStatusText[to]
			} else {
				ev.Kind, ev.Title = "edit", "Lưu thông tin biên bản"
			}
			ev.Detail = updateDetail(meta)
		case "finance.statement.unlock":
			ev.Kind, ev.Title = "unlock", "Mở chốt biên bản"
			ev.Detail, _ = meta["reason"].(string)
		case "finance.statement.receive":
			ev.Kind, ev.Title = "receive", "Ghi nhận tiền về"
			ev.Detail = joinDetail(metaMoney(meta, "amount"), metaText(meta, "bank_ref", "Mã GD "))
		case "finance.statement.adjust":
			ev.Kind, ev.Title = "adjust", "Thêm dòng điều chỉnh"
			ev.Detail = joinDetail(metaSigned(meta, "amount"), metaText(meta, "order", "Đơn "), metaText(meta, "note", ""))
		case "finance.statement.adjust.delete":
			ev.Kind, ev.Title = "adjust_delete", "Xóa dòng điều chỉnh"
		default:
			continue
		}
		events = append(events, ev)
	}
	arows.Close()
	if !hasCreate {
		events = append(events, historyEvent{At: createdAt, Kind: "create", Title: "Tạo biên bản", By: who(createdBy)})
	}

	mrows, err := s.pool.Query(ctx, `SELECT COALESCE(c.external_order_id, ''), m.from_period, m.to_period, m.note, m.created_by, m.created_at, m.undone_by, m.undone_at
FROM finance_case_moves m JOIN conversions c ON c.id = m.conversion_id
WHERE m.tenant_id = $1 AND m.advertiser_id = $2 AND (m.from_period = $3 OR m.to_period = $3)`, tenant, adv, period)
	if err != nil {
		return nil, err
	}
	defer mrows.Close()
	for mrows.Next() {
		var order, from, to, note string
		var by, undoBy *uuid.UUID
		var at time.Time
		var undoAt *time.Time
		if mrows.Scan(&order, &from, &to, &note, &by, &at, &undoBy, &undoAt) != nil {
			continue
		}
		events = append(events, historyEvent{At: at, Kind: "move", By: who(by), Title: "Chuyển kỳ case " + order + ": " + from + " → " + to, Detail: note})
		if undoAt != nil {
			events = append(events, historyEvent{At: *undoAt, Kind: "undo_move", By: who(undoBy), Title: "Hoàn tác chuyển kỳ case " + order, Detail: "Về kỳ " + from})
		}
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].At.After(events[j].At) })
	return events, nil
}

func metaCases(m map[string]any) string {
	if n, ok := m["cases"].(float64); ok {
		return strconv.Itoa(int(n)) + " case"
	}
	return ""
}

func metaMoney(m map[string]any, k string) string {
	if n, ok := m[k].(float64); ok {
		return "Số tiền " + groupThousands(int64(n)) + " đ"
	}
	return ""
}

func metaSigned(m map[string]any, k string) string {
	if n, ok := m[k].(float64); ok {
		p := ""
		if n > 0 {
			p = "+"
		}
		return p + groupThousands(int64(n)) + " đ"
	}
	return ""
}

func metaText(m map[string]any, k, prefix string) string {
	if v, _ := m[k].(string); strings.TrimSpace(v) != "" {
		return prefix + v
	}
	return ""
}

func updateDetail(m map[string]any) string {
	parts := []string{}
	if n, ok := m["partner_amount"].(float64); ok {
		parts = append(parts, "Số đối tác xác nhận "+groupThousands(int64(n))+" đ")
	}
	if n, ok := m["invoice_amount"].(float64); ok {
		parts = append(parts, "Tiền hóa đơn "+groupThousands(int64(n))+" đ")
	}
	if v := metaText(m, "invoice_no", "Hóa đơn "); v != "" {
		parts = append(parts, v)
	}
	return strings.Join(parts, " · ")
}

func joinDetail(parts ...string) string {
	out := []string{}
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, " · ")
}
