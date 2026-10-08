package server

import (
	"context"
	"net/http"
	"strings"
	"time"

	platformhttp "github.com/3rdvn/affiliate-saas/internal/platform/http"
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

func (s *Server) listUPL(w http.ResponseWriter, r *http.Request) {
	s.listIntake(w, r, "upl_records")
}

func (s *Server) listTKTT(w http.ResponseWriter, r *http.Request) {
	s.listIntake(w, r, "tktt_records")
}

func (s *Server) listIntake(w http.ResponseWriter, r *http.Request, table string) {
	if table != "upl_records" && table != "tktt_records" {
		badRequest(w, r, "invalid intake")
		return
	}
	if !s.allow(w, r, "leads", "leads.read") || !s.tenantWide(w, r) {
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	full := s.can(r, "settings.manage")
	rows, err := s.pool.Query(r.Context(), `SELECT id, dossier_code, campaign_name, full_name, cccd, phone, amount, employee_code, employee_name, occurred_at, status, created_at FROM `+table+` WHERE tenant_id = $1 ORDER BY created_at DESC LIMIT 500`, tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer rows.Close()
	out := make([]map[string]any, 0)
	for rows.Next() {
		var id uuid.UUID
		var dossier, camp, name, cccd, phone, emp, empName, status string
		var amount int64
		var occurred *time.Time
		var created time.Time
		if err := rows.Scan(&id, &dossier, &camp, &name, &cccd, &phone, &amount, &emp, &empName, &occurred, &status, &created); err != nil {
			writeInternal(w, r, err)
			return
		}
		item := map[string]any{
			"id": id, "dossier_code": dossier, "campaign_name": camp, "full_name": name,
			"cccd": cccd, "phone": maskOpsPhone(phone, full), "amount": amount,
			"employee_code": emp, "employee_name": empName, "status": status, "created_at": created.UTC(),
		}
		if occurred != nil {
			item["occurred_at"] = occurred.UTC()
		}
		out = append(out, item)
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

type intakeBody struct {
	DossierCode  string `json:"dossier_code"`
	CampaignName string `json:"campaign_name"`
	FullName     string `json:"full_name"`
	CCCD         string `json:"cccd"`
	Phone        string `json:"phone"`
	Amount       int64  `json:"amount"`
	EmployeeCode string `json:"employee_code"`
	EmployeeName string `json:"employee_name"`
	Status       string `json:"status"`
}

func (s *Server) createUPL(w http.ResponseWriter, r *http.Request) {
	s.createIntake(w, r, "upl_records")
}

func (s *Server) createTKTT(w http.ResponseWriter, r *http.Request) {
	s.createIntake(w, r, "tktt_records")
}

func (s *Server) createIntake(w http.ResponseWriter, r *http.Request, table string) {
	if !s.allow(w, r, "leads", "settings.manage") {
		return
	}
	var body intakeBody
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	if strings.TrimSpace(body.FullName) == "" && strings.TrimSpace(body.DossierCode) == "" {
		badRequest(w, r, "dossier_code or full_name is required")
		return
	}
	status := strings.TrimSpace(body.Status)
	if status == "" {
		status = "Chờ duyệt"
	}
	if _, ok := intakeStatuses[status]; !ok {
		badRequest(w, r, "invalid status")
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	var id uuid.UUID
	err := s.pool.QueryRow(r.Context(), `INSERT INTO `+table+` (tenant_id, dossier_code, campaign_name, full_name, cccd, phone, amount, employee_code, employee_name, status)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id`,
		tenantID, strings.TrimSpace(body.DossierCode), strings.TrimSpace(body.CampaignName), strings.TrimSpace(body.FullName),
		strings.TrimSpace(body.CCCD), strings.TrimSpace(body.Phone), body.Amount,
		strings.ToUpper(strings.TrimSpace(body.EmployeeCode)), strings.TrimSpace(body.EmployeeName), status,
	).Scan(&id)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusCreated, map[string]any{"id": id, "status": status})
}

func (s *Server) patchUPL(w http.ResponseWriter, r *http.Request) {
	s.patchIntakeStatus(w, r, "upl_records")
}

func (s *Server) patchTKTT(w http.ResponseWriter, r *http.Request) {
	s.patchIntakeStatus(w, r, "tktt_records")
}

func (s *Server) patchIntakeStatus(w http.ResponseWriter, r *http.Request, table string) {
	if !s.allow(w, r, "leads", "settings.manage") {
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		badRequest(w, r, "invalid id")
		return
	}
	var body struct {
		Status string `json:"status"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	if _, ok := intakeStatuses[body.Status]; !ok {
		badRequest(w, r, "invalid status")
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	tag, err := s.pool.Exec(r.Context(), `UPDATE `+table+` SET status=$3, updated_at=now() WHERE tenant_id=$1 AND id=$2`, tenantID, id, body.Status)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "not found")
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"id": id, "status": body.Status})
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
	rows, err := s.pool.Query(r.Context(), `SELECT id, code, order_code, customer_phone, campaign_name, occurred_at, sale_amount, description, status, status_label, created_at
FROM lost_order_tickets WHERE tenant_id=$1 AND ($2 OR created_by_member = ANY($3) OR lower(trim(campaign_name)) = ANY($4)) ORDER BY created_at DESC LIMIT 500`, tenantID, scope.All, members, names)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer rows.Close()
	out := make([]map[string]any, 0)
	for rows.Next() {
		var id uuid.UUID
		var code, order, phone, camp, occurred, desc, status, label string
		var amount int64
		var created time.Time
		if err := rows.Scan(&id, &code, &order, &phone, &camp, &occurred, &amount, &desc, &status, &label, &created); err != nil {
			writeInternal(w, r, err)
			return
		}
		out = append(out, map[string]any{
			"id": id, "code": code, "order_code": order, "customer_phone": maskOpsPhone(phone, full || scope.Advertiser),
			"campaign_name": camp, "occurred_at": occurred, "sale_amount": amount, "description": desc,
			"status": status, "status_label": label, "created_at": created.UTC(),
		})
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
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'received',$9,$10::jsonb,$11) RETURNING id`,
		tenantID, code, strings.TrimSpace(body.OrderCode), strings.TrimSpace(body.Phone), strings.TrimSpace(body.CampaignName),
		strings.TrimSpace(body.OccurredAt), body.SaleAmount, strings.TrimSpace(body.Description), lostLabels["received"],
		`[{"status":"received","label":"3RD tiếp nhận","note":"Ticket được gửi lên hệ thống"}]`, pgUUID(member),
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
history = history || jsonb_build_array(jsonb_build_object('status',$3::text,'label',$4::text,'note',$5::text))
WHERE tenant_id=$1 AND id=$2`, tenantID, id, body.Status, lostLabels[body.Status], strings.TrimSpace(body.Note))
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
