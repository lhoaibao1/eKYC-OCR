package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var intakeStatuses = map[string]struct{}{
	"Chờ duyệt": {}, "Đã duyệt": {}, "Hủy": {}, "Hoàn thành": {},
}

var lostLabels = map[string]string{
	"received":      "3RD tiếp nhận",
	"adv_confirmed": "ADV xác nhận",
	"recorded":      "Ghi nhận thành công",
	"rejected":      "Đã từ chối",
}

var lostOrder = []string{"received", "adv_confirmed", "recorded"}

func maskOpsPhone(phone string, full bool) string {
	s := strings.TrimSpace(phone)
	if s == "" || full {
		return s
	}
	if len(s) < 6 {
		return "****"
	}
	return s[:3] + "****" + s[len(s)-2:]
}

func (s *Server) listLostOrders(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "lost_orders.manage") && !s.allow(w, r, "leads", "leads.read") {
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	full := s.can(r, "settings.manage")
	// Tickets belong to whoever filed them: narrower scopes see the tickets of the members in reach only
	// (tickets filed before this was recorded have no owner and stay unit-wide). An Advertiser sees the tickets
	// of their own campaigns (tickets name the campaign).
	scope := s.dataScope(r)
	members := make([]uuid.UUID, 0, len(scope.Members))
	for m := range scope.Members {
		members = append(members, m)
	}
	names := s.scopeCampaignNames(r.Context(), tenantID, scope)
	// The member who filed the ticket (their member record): the report file carries their sales line (useLineExport).
	// Who filed it and every step with who / when (owner, 2026-11-05: "báo mất đơn đéo biết của ai luôn … đéo bấm xem
	// được chi tiết"): the list shows the reporter, a tap opens the ticket with its Lịch sử xử lý.
	rows, err := s.pool.Query(r.Context(), `SELECT t.id, t.code, t.order_code, t.customer_phone, t.campaign_name, t.occurred_at, t.sale_amount, t.description, t.status, t.status_label, t.created_at,
  (SELECT p.id FROM tenant_users tu JOIN users u ON u.id = tu.user_id JOIN publishers p ON p.email = u.email AND p.tenant_id = t.tenant_id WHERE tu.id = t.created_by_member LIMIT 1),
  t.created_by_member, COALESCE(t.history, '[]'::jsonb)::text, t.updated_at
FROM lost_order_tickets t WHERE t.tenant_id=$1 AND ($2 OR t.created_by_member = ANY($3) OR lower(trim(t.campaign_name)) = ANY($4)) ORDER BY t.created_at DESC LIMIT 500`, tenantID, scope.All, members, names)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer rows.Close()
	people, _ := s.memberNames(r.Context(), tenantID)
	codes := s.memberCodes(r.Context(), tenantID)
	out := make([]map[string]any, 0)
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		var code, order, phone, camp, occurred, desc, status, label, historyJSON string
		var amount int64
		var created, updated time.Time
		var pub, by pgtype.UUID
		if err := rows.Scan(&id, &code, &order, &phone, &camp, &occurred, &amount, &desc, &status, &label, &created, &pub, &by, &historyJSON, &updated); err != nil {
			writeInternal(w, r, err)
			return
		}
		var reporter memberName
		var reporterCode string
		if by.Valid {
			reporter, reporterCode = people[uuid.UUID(by.Bytes)], codes[uuid.UUID(by.Bytes)]
		}
		history := []map[string]any{}
		_ = json.Unmarshal([]byte(historyJSON), &history)
		// Steps written before 2026-11-05 carry no who / when; the first one is the filing itself.
		if len(history) > 0 && history[0]["status"] == "received" && history[0]["by"] == nil {
			history[0]["by"], history[0]["at"] = reporter.Name, created.UTC()
		}
		row := map[string]any{
			"id": id, "code": code, "order_code": order, "customer_phone": maskOpsPhone(phone, full || scope.Advertiser),
			"campaign_name": camp, "occurred_at": occurred, "sale_amount": amount, "description": desc,
			"status": status, "status_label": label, "created_at": created.UTC(), "updated_at": updated.UTC(), "publisher_id": uuidText(pub),
			"reporter_name": reporter.Name, "reporter_code": reporterCode, "history": history,
		}
		if full {
			row["reporter_email"] = reporter.Email
		}
		out = append(out, row)
		ids = append(ids, id)
	}
	rows.Close()
	files := s.lostTicketFiles(r.Context(), ids)
	for i, id := range ids {
		list := files[id]
		if list == nil {
			list = []uuid.UUID{}
		}
		out[i]["files"] = list
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) createLostOrder(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "leads", "leads.read") {
		return
	}
	var body struct {
		OrderCode    string `json:"order_code"`
		Phone        string `json:"customer_phone"`
		CampaignName string `json:"campaign_name"`
		OccurredAt   string `json:"occurred_at"`
		SaleAmount   int64  `json:"sale_amount"`
		Description  string `json:"description"`
	}
	if err := platformhttp.Decode(r, &body); err != nil || strings.TrimSpace(body.OrderCode) == "" {
		badRequest(w, r, "order_code is required")
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	member, _ := platformhttp.TenantUserID(r.Context())
	code := "MDH-" + strings.ToUpper(uuid.NewString()[:8])
	var id uuid.UUID
	err := s.pool.QueryRow(r.Context(), `INSERT INTO lost_order_tickets
(tenant_id, code, order_code, customer_phone, campaign_name, occurred_at, sale_amount, description, status, status_label, history, created_by_member)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'received',$9,jsonb_build_array(jsonb_build_object('status','received','label',$9::text,'note','Phiếu được gửi lên hệ thống','by',$10::text,'at',now())),$11) RETURNING id`,
		tenantID, code, strings.TrimSpace(body.OrderCode), strings.TrimSpace(body.Phone), strings.TrimSpace(body.CampaignName),
		strings.TrimSpace(body.OccurredAt), body.SaleAmount, strings.TrimSpace(body.Description), lostLabels["received"],
		s.memberDisplay(r.Context(), member), pgUUID(member),
	).Scan(&id)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	s.notifyManagers(tenantID, "mgr_lost_order", map[string]string{"ma_phieu": code, "ma_don": strings.TrimSpace(body.OrderCode), "chien_dich": strings.TrimSpace(body.CampaignName), "link": s.appBase(r) + "/report/lost-orders"})
	platformhttp.WriteData(w, http.StatusCreated, map[string]any{"id": id, "code": code, "status": "received"})
}

func (s *Server) advanceLostOrder(w http.ResponseWriter, r *http.Request) {
	// Admins move a ticket through every step. Someone with "Xử lý báo mất đơn" (role Advertiser) gives the
	// advertiser's answer only — ADV xác nhận or Từ chối — on tickets of their own campaigns.
	full := s.can(r, "settings.manage")
	if !full && !s.can(r, "lost_orders.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		badRequest(w, r, "invalid id")
		return
	}
	var body struct {
		Status string `json:"status"`
		Note   string `json:"note"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	if _, ok := lostLabels[body.Status]; !ok || body.Status == "received" {
		badRequest(w, r, "invalid status")
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	actor, _ := platformhttp.TenantUserID(r.Context())
	var current, campaignName string
	var owner pgtype.UUID
	err = s.pool.QueryRow(r.Context(), `SELECT status, campaign_name, created_by_member FROM lost_order_tickets WHERE tenant_id=$1 AND id=$2`, tenantID, id).Scan(&current, &campaignName, &owner)
	if err == pgx.ErrNoRows {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "not found")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if !full {
		scope := s.dataScope(r)
		inReach := scope.All || (owner.Valid && scope.Members[uuid.UUID(owner.Bytes)])
		for _, n := range s.scopeCampaignNames(r.Context(), tenantID, scope) {
			inReach = inReach || n == strings.ToLower(strings.TrimSpace(campaignName))
		}
		if !inReach {
			platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "not found")
			return
		}
		if current != "received" || (body.Status != "adv_confirmed" && body.Status != "rejected") {
			badRequest(w, r, "Chỉ xác nhận hoặc từ chối phiếu đang ở bước 3RD tiếp nhận")
			return
		}
	}
	if body.Status == "rejected" {
		if current == "recorded" || current == "rejected" {
			badRequest(w, r, "invalid status")
			return
		}
	} else {
		cur, next := indexOf(lostOrder, current), indexOf(lostOrder, body.Status)
		if cur < 0 || next != cur+1 {
			badRequest(w, r, "invalid status")
			return
		}
	}
	tag, err := s.pool.Exec(r.Context(), `UPDATE lost_order_tickets
SET status=$3::text, status_label=$4::text, updated_at=now(),
history = history || jsonb_build_array(jsonb_build_object('status',$3::text,'label',$4::text,'note',$5::text,'by',$6::text,'at',now()))
WHERE tenant_id=$1 AND id=$2`, tenantID, id, body.Status, lostLabels[body.Status], strings.TrimSpace(body.Note), s.memberDisplay(r.Context(), actor))
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "not found")
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"id": id, "status": body.Status, "status_label": lostLabels[body.Status]})
}

// memberDisplay: a member's name (or email) for the "who" of a ticket step.
func (s *Server) memberDisplay(ctx context.Context, member uuid.UUID) string {
	var name, email string
	_ = s.pool.QueryRow(ctx, `SELECT u.display_name, u.email FROM tenant_users tu JOIN users u ON u.id = tu.user_id WHERE tu.id = $1`, member).Scan(&name, &email)
	if name == "" {
		return email
	}
	return name
}

func indexOf(list []string, v string) int {
	for i, x := range list {
		if x == v {
			return i
		}
	}
	return -1
}

// scopeCampaignNames: lower-case names of the campaigns an Advertiser reaches (lost-order tickets name the
// campaign, not its id). Empty for every other scope.
func (s *Server) scopeCampaignNames(ctx context.Context, tenant uuid.UUID, scope dataScope) []string {
	names := []string{}
	if !scope.Advertiser || len(scope.Campaigns) == 0 {
		return names
	}
	ids := make([]uuid.UUID, 0, len(scope.Campaigns))
	for id := range scope.Campaigns {
		ids = append(ids, id)
	}
	rows, err := s.pool.Query(ctx, `SELECT name FROM campaigns WHERE tenant_id = $1 AND id = ANY($2)`, tenant, ids)
	if err != nil {
		return names
	}
	defer rows.Close()
	for rows.Next() {
		var n string
		if rows.Scan(&n) == nil {
			names = append(names, strings.ToLower(strings.TrimSpace(n)))
		}
	}
	for _, id := range ids { // the name shown on the offer page may differ from the stored one
		if c, err := s.lite.Content(ctx, id); err == nil && c.Name != "" {
			names = append(names, strings.ToLower(strings.TrimSpace(c.Name)))
		}
	}
	return names
}
