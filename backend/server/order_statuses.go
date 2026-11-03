package server

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Order statuses of the unit (owner, 2026-10-01): the business steps it tracks (Chờ chọn khoản vay, Chờ giải ngân,
// Đã giải ngân…), each counted as one of the five money states (pending / hold / approved / rejected / cancelled)
// that drive commission. Partner status maps may point at either; the order keeps the business step for reports
// (metadata.params._biz_status) and the money state in its status column.

type orderStatus struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Base  string `json:"base"` // pending | hold | approved | rejected | cancelled
	Color string `json:"color"`
}

const orderStatusSetting = "order_statuses"

var baseStatuses = map[string]bool{"pending": true, "hold": true, "approved": true, "rejected": true, "cancelled": true}

func defaultOrderStatuses() []orderStatus {
	return []orderStatus{
		{Key: "cho_xu_ly", Label: "Chờ xử lý", Base: "pending", Color: "blue"},
		{Key: "cho_chon_khoan_vay", Label: "Chờ chọn khoản vay", Base: "pending", Color: "blue"},
		{Key: "cho_giai_ngan", Label: "Chờ giải ngân", Base: "pending", Color: "amber"},
		{Key: "da_duyet", Label: "Đã duyệt", Base: "hold", Color: "teal"},
		{Key: "da_giai_ngan", Label: "Đã giải ngân", Base: "hold", Color: "green"},
		{Key: "tu_choi", Label: "Từ chối", Base: "rejected", Color: "red"},
		{Key: "cancel", Label: "Cancel", Base: "cancelled", Color: "gray"},
	}
}

var statusKeyRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)

func (s *Server) orderStatuses(ctx context.Context, tenant uuid.UUID) []orderStatus {
	raw, _ := s.lite.TenantSetting(ctx, tenant, orderStatusSetting)
	var out []orderStatus
	if raw == "" || json.Unmarshal([]byte(raw), &out) != nil || len(out) == 0 {
		return defaultOrderStatuses()
	}
	return out
}

// statusBases: business key → money state, for every unit status (base keys map to themselves).
func (s *Server) statusBases(ctx context.Context, tenant uuid.UUID) map[string]string {
	out := map[string]string{}
	for k := range baseStatuses {
		out[k] = k
	}
	for _, st := range s.orderStatuses(ctx, tenant) {
		out[st.Key] = st.Base
	}
	return out
}

// GET /tenant/order-statuses — everyone (reports need the labels).
func (s *Server) getOrderStatuses(w http.ResponseWriter, r *http.Request) {
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"statuses": s.orderStatuses(r.Context(), s.tenantOf(r)), "defaults": defaultOrderStatuses()})
}

// PUT /tenant/order-statuses {statuses} — settings.manage.
func (s *Server) putOrderStatuses(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	var body struct {
		Statuses []orderStatus `json:"statuses"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	seen := map[string]bool{}
	clean := make([]orderStatus, 0, len(body.Statuses))
	for _, st := range body.Statuses {
		st.Key = strings.ToLower(strings.TrimSpace(st.Key))
		st.Label = strings.TrimSpace(st.Label)
		if st.Key == "" && st.Label == "" {
			continue
		}
		if !statusKeyRe.MatchString(st.Key) || baseStatuses[st.Key] {
			badRequest(w, r, "Mã trạng thái chỉ gồm chữ thường không dấu, số, gạch dưới: "+st.Key)
			return
		}
		if seen[st.Key] {
			badRequest(w, r, "Trùng mã trạng thái: "+st.Key)
			return
		}
		if st.Label == "" || utf8.RuneCountInString(st.Label) > 60 {
			badRequest(w, r, "Tên trạng thái phải có và tối đa 60 ký tự")
			return
		}
		if !baseStatuses[st.Base] {
			badRequest(w, r, "Chọn cách tính tiền cho "+st.Label)
			return
		}
		seen[st.Key] = true
		clean = append(clean, st)
	}
	if len(clean) == 0 || len(clean) > 50 {
		badRequest(w, r, "Cần 1–50 trạng thái")
		return
	}
	b, _ := json.Marshal(clean)
	if err := s.lite.SaveTenantSetting(r.Context(), s.tenantOf(r), orderStatusSetting, string(b)); err != nil {
		writeInternal(w, r, err)
		return
	}
	applyCtx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	result, err := s.applyStoredTenantStatuses(applyCtx, s.tenantOf(r))
	if err != nil {
		result.Failed++
		result.detail(err.Error())
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"statuses": clean, "defaults": defaultOrderStatuses(), "application": result})
}

// splitStatusMap turns a partner map whose values may be business keys into the money map Normalize needs, and the
// business key per partner value.
func splitStatusMap(m map[string]string, bases map[string]string) (money map[string]string, biz map[string]string) {
	money, biz = map[string]string{}, map[string]string{}
	for k, v := range m {
		// "cancel" / "canceled" mean the base "cancelled" (owner, 2026-10-11: FE leads mapped INELIGIBLE → "cancel"
		// were refused as an unknown status and never reached the report).
		if _, ok := bases[v]; !ok && (strings.EqualFold(v, "cancel") || strings.EqualFold(v, "canceled")) {
			v = "cancelled"
		}
		if b, ok := bases[v]; ok {
			money[k] = b
			if !baseStatuses[v] {
				biz[strings.ToLower(k)] = v
			}
		} else {
			money[k] = v
		}
	}
	return money, biz
}
