package server

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Tìm kiếm của app Đối soát (owner, 2026-11-14: "Tìm mã gì cũng được, tìm đúng mã thì mới hiện ra thông tin rồi bấm
// chi tiết như hệ thống quản lý Loan của ngân hàng"): one code, matched whole (not "contains") against the order
// code, the case id, the sale's employee code and every value the partner sent with the order (click id, SĐT, CCCD,
// var2/var3…), plus hand-edited lead fields. Phone numbers also match as 0… / 84… . The case opens from the result
// and is edited there (Sửa case).

const reconcileSearchMax = 100

// GET /reconcile/search?q=
func (s *Server) reconcileSearch(w http.ResponseWriter, r *http.Request) {
	if !s.featureGate(w, r, "doi_soat") || !s.allow(w, r, "finance", "reconcile.read") {
		return
	}
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	if utf8.RuneCountInString(q) < 3 || utf8.RuneCountInString(q) > 120 {
		badRequest(w, r, "nhập mã cần tìm (3–120 ký tự)")
		return
	}
	keys := []string{q}
	digits := strings.TrimPrefix(strings.ReplaceAll(strings.ReplaceAll(q, " ", ""), ".", ""), "+")
	if allDigits(digits) {
		switch {
		case strings.HasPrefix(digits, "84") && len(digits) >= 11:
			keys = append(keys, digits, "0"+digits[2:])
		case strings.HasPrefix(digits, "0") && len(digits) >= 10:
			keys = append(keys, digits, "84"+digits[1:])
		}
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	scope := s.dataScope(r)
	// The sale's employee code (RD…) lives in SQLite.
	pubs := []uuid.UUID{}
	for id, code := range s.publisherCodes(ctx, tenant) {
		if code != "" && strings.ToLower(code) == q {
			pubs = append(pubs, id)
		}
	}
	rows, err := s.pool.Query(ctx, reconcileConvSelect+`
WHERE c.tenant_id = $1 AND (
  lower(COALESCE(c.external_order_id, '')) = ANY($2) OR c.id::text = ANY($2) OR c.publisher_id = ANY($3)
  OR EXISTS (SELECT 1 FROM jsonb_each_text(CASE WHEN jsonb_typeof(c.metadata::jsonb -> 'params') = 'object' THEN c.metadata::jsonb -> 'params' ELSE '{}'::jsonb END) e
             WHERE lower(btrim(e.value)) = ANY($2) AND e.key NOT IN ('_biz_status', 'manual_by', 'manual_note', 'sync_source')))
ORDER BY c.created_at DESC, c.id
LIMIT `+strconv.Itoa(reconcileSearchMax+1), tenant, keys, pubs)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	var list []reconcileConvRow
	for rows.Next() {
		var c reconcileConvRow
		if err := c.scan(rows); err != nil {
			rows.Close()
			writeInternal(w, r, err)
			return
		}
		if scope.Order(c.pub, c.project) {
			list = append(list, c)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		writeInternal(w, r, err)
		return
	}
	more := len(list) > reconcileSearchMax
	if more {
		list = list[:reconcileSearchMax]
	}
	fields := s.leadFields(ctx, tenant)
	// Tìm theo (by): order = mã đơn / mã case, phone, id_number = CCCD, staff = mã nhân viên; empty = any code.
	// Matched on the real values; below the whole unit the answer keeps the lead fields masked.
	raw := s.reconcileConvItems(ctx, tenant, true, fields, list)
	shown := raw
	if !scope.All {
		shown = s.reconcileConvItems(ctx, tenant, false, fields, list)
	}
	s.attachCaseLine(ctx, tenant, list, shown)
	by := r.URL.Query().Get("by")
	want := map[string]bool{}
	for _, k := range keys {
		want[k] = true
	}
	kept := make([]map[string]any, 0, len(raw))
	for i, it := range raw {
		lead, _ := it["lead"].(map[string]string)
		code, _ := it["sale_code"].(string)
		ok := true
		switch by {
		case "order":
			ok = want[strings.ToLower(list[i].order)] || want[list[i].id.String()]
		case "phone":
			ok = want[strings.ToLower(strings.ReplaceAll(lead["customer_phone"], " ", ""))]
		case "id_number":
			ok = want[strings.ToLower(strings.TrimSpace(lead["id_number"]))]
		case "staff":
			ok = code != "" && want[strings.ToLower(code)]
		}
		if ok {
			kept = append(kept, shown[i])
		}
	}
	cols := make([]map[string]string, 0, len(fields))
	for _, f := range fields {
		cols = append(cols, map[string]string{"key": f.Key, "label": f.Label})
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"items": kept, "more": more, "fields": cols, "can_edit": s.canManualCase(r)})
}

func allDigits(v string) bool {
	if v == "" {
		return false
	}
	for _, r := range v {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// attachCaseLine adds who manages the sale and who earns what on each case (owner, 2026-11-16: "Không biết quản lý là
// ai luôn"; a VPBank ETB order paid the manager the whole rate and the member 0 because only NTB was split down):
// "line" = the managers above the sale, nearest first, with their role; "level" = the order's commission level
// (ETB / NTB…); "split" = what the member and each manager earn on the order at today's prices.
func (s *Server) attachCaseLine(ctx context.Context, tenant uuid.UUID, list []reconcileConvRow, items []map[string]any) {
	managers, _ := s.lite.Managers(ctx, tenant)
	names, _ := s.memberNames(ctx, tenant)
	roleNames := map[string]string{}
	for _, r := range fixedRoles {
		roleNames[r.Code] = r.Name
	}
	roleOf := func(m uuid.UUID) string { return roleNames[s.lite.memberRoleCode(ctx, m)] }
	type person struct {
		Name   string `json:"name"`
		Role   string `json:"role"`
		Amount *int64 `json:"amount,omitempty"`
	}
	for i, c := range list {
		if i >= len(items) || !c.pub.Valid {
			continue
		}
		pub := uuid.UUID(c.pub.Bytes)
		member := s.publisherMember(ctx, tenant, pub)
		line := []person{}
		if member != uuid.Nil {
			for _, m := range splitLine(managers, member)[1:] {
				line = append(line, person{Name: names[m].Name, Role: roleOf(m)})
			}
		}
		items[i]["line"] = line
		level := s.orderLevel(ctx, tenant, c.project, c.campaign, metadataParams(c.meta))
		items[i]["level"] = level
		if c.status != "approved" && c.status != "paid" {
			continue
		}
		own, shares := s.orderSplit(ctx, tenant, c.campaign, pub, c.amount, level)
		mine := c.pubComm
		if own != nil {
			mine = *own
		}
		split := []person{{Name: c.sale, Role: roleOf(member), Amount: &mine}}
		for _, sh := range shares {
			amount := sh.Amount
			m := s.publisherMember(ctx, tenant, sh.Publisher)
			split = append(split, person{Name: names[m].Name, Role: roleOf(m), Amount: &amount})
		}
		items[i]["split"] = split
	}
}
