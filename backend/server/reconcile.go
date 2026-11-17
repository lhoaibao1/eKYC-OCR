package server

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Đối soát (owner, 2026-10-30: "modules đó dùng để hiển thị … màn hình như PowerBI", on its own address
// doisoat.3rdvn.io.vn): a read-only view of every approved / disbursed order of all projects in the chosen approval
// months — whether the partner has paid us (status "paid") and how much of the commission has gone out (earnings:
// settled / payable due / payable later / reversed). Nothing is changed here; paying and settling stay where they
// are (orders, Thanh toán).
//
// Each person sees the orders in their data scope and only their own money on them: a member their commission, a
// TeamLead / AM their share, never someone else's. Only the whole-unit view (Admin) gets what partners pay and what
// everyone is owed.

// GET /tenant/reconcile?from=2026-09&to=2026-10 (approval months, both included; default the last three).
func (s *Server) getReconcile(w http.ResponseWriter, r *http.Request) {
	if data := s.reconciliationData(w, r); data != nil {
		platformhttp.WriteData(w, http.StatusOK, data)
	}
}

// Shared authoritative data for the on-screen report and its dedicated workbook.
func (s *Server) reconciliationData(w http.ResponseWriter, r *http.Request) map[string]any {
	if !s.featureGate(w, r, "doi_soat") {
		return nil
	}
	if !s.allow(w, r, "finance", "reconcile.read") {
		return nil
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	month := func(v string, def time.Time) time.Time {
		if t, err := time.ParseInLocation("2006-01", v, vnZone); err == nil {
			return t
		}
		return def
	}
	now := time.Now().In(vnZone)
	this := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, vnZone)
	from := month(r.URL.Query().Get("from"), this.AddDate(0, -2, 0))
	to := month(r.URL.Query().Get("to"), this).AddDate(0, 1, 0)
	allTime := r.URL.Query().Get("period") == "all"
	if !allTime && (!to.After(from) || (to.Year()-from.Year())*12+int(to.Month()-from.Month()) > 12) {
		badRequest(w, r, "khoảng tháng không hợp lệ (tối đa 12 tháng)")
		return nil
	}
	scope := s.dataScope(r)
	admin := scope.All
	self, _ := s.selfPublisher(ctx)
	role := "admin"
	if !admin {
		role = "member"
		if me, ok := platformhttp.TenantUserID(ctx); ok {
			switch s.lite.memberRoleCode(ctx, me) {
			case "am", "hod":
				role = "am"
			case "team_lead":
				role = "tl"
			}
		}
	}
	today := now.Format("2006-01-02")
	s.ensureFinance(ctx)
	// The project catalog is independent of approved rows and date/cross filters. Zero-lead projects stay visible.
	catalog, err := s.pool.Query(ctx, `SELECT p.id,p.name,p.status,COALESCE(a.name,'') FROM projects p LEFT JOIN advertisers a ON a.id=p.advertiser_id AND a.tenant_id=p.tenant_id WHERE p.tenant_id=$1 ORDER BY p.name,p.id`, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return nil
	}
	projects := make([]map[string]any, 0)
	for catalog.Next() {
		var id uuid.UUID
		var name, status, partner string
		if err := catalog.Scan(&id, &name, &status, &partner); err != nil {
			catalog.Close()
			writeInternal(w, r, err)
			return nil
		}
		if scope.Project(id) {
			projects = append(projects, map[string]any{"id": id, "name": name, "status": status, "partner": partner, "approved_count": 0})
		}
	}
	err = catalog.Err()
	catalog.Close()
	if err != nil {
		writeInternal(w, r, err)
		return nil
	}
	campaignRows, err := s.pool.Query(ctx, `SELECT cp.id,cp.project_id,upper(cp.slug),cp.name FROM campaigns cp WHERE cp.tenant_id=$1 ORDER BY cp.slug,cp.id`, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return nil
	}
	campaigns := make([]map[string]any, 0)
	for campaignRows.Next() {
		var id, project uuid.UUID
		var code, name string
		if err := campaignRows.Scan(&id, &project, &code, &name); err != nil {
			campaignRows.Close()
			writeInternal(w, r, err)
			return nil
		}
		if scope.Campaign(id) && scope.Project(project) {
			campaigns = append(campaigns, map[string]any{"id": id, "project_id": project, "code": code, "name": name, "approved_count": 0})
		}
	}
	err = campaignRows.Err()
	campaignRows.Close()
	if err != nil {
		writeInternal(w, r, err)
		return nil
	}
	configuredStatuses := s.orderStatuses(ctx, tenant)
	statusLabels := map[string]orderStatus{}
	for _, status := range configuredStatuses {
		statusLabels[status.Key] = status
	}
	byOrderDate := s.orderDateProjects(ctx, tenant)
	rows, err := s.pool.Query(ctx, `
SELECT c.id,pr.id,pr.name, COALESCE(c.external_order_id, ''), upper(cp.slug), cp.name, COALESCE(a.name, ''), pr.advertiser_id, CASE WHEN c.project_id=ANY($8::uuid[]) THEN c.created_at ELSE COALESCE(c.approved_at,c.created_at) END, c.approved_at,
  COALESCE(c.sale_amount, 0), c.status,c.metadata, COALESCE(c.advertiser_payout, 0), c.publisher_id, COALESCE(p.name, ''),
  COALESCE(sum(e.amount) FILTER (WHERE e.status <> 'reversed' AND ($4 OR e.publisher_id = $5)), 0)::bigint,
  COALESCE(sum(e.amount) FILTER (WHERE e.status = 'settled' AND ($4 OR e.publisher_id = $5)), 0)::bigint,
  COALESCE(sum(e.amount) FILTER (WHERE e.status = 'payable' AND (e.due_on IS NULL OR e.due_on <= $6::date) AND ($4 OR e.publisher_id = $5)), 0)::bigint,
  COALESCE(sum(e.amount) FILTER (WHERE e.status = 'payable' AND e.due_on > $6::date AND ($4 OR e.publisher_id = $5)), 0)::bigint,
  (SELECT COALESCE(sum(pp.amount), 0) FROM partner_payments pp WHERE pp.conversion_id = c.id)::bigint,
  cp.id, COALESCE(c.publisher_commission, 0)
FROM conversions c
JOIN campaigns cp ON cp.id = c.campaign_id AND cp.tenant_id = c.tenant_id
JOIN projects pr ON pr.id = c.project_id AND pr.tenant_id = c.tenant_id
LEFT JOIN advertisers a ON a.id = pr.advertiser_id
LEFT JOIN publishers p ON p.id = c.publisher_id
LEFT JOIN earnings e ON e.conversion_id = c.id
WHERE c.tenant_id = $1 AND c.status IN ('approved', 'paid')
  AND ($7 OR (CASE WHEN c.project_id=ANY($8::uuid[]) THEN c.created_at ELSE COALESCE(c.approved_at,c.created_at) END >= $2 AND CASE WHEN c.project_id=ANY($8::uuid[]) THEN c.created_at ELSE COALESCE(c.approved_at,c.created_at) END < $3))
GROUP BY c.id,pr.id,pr.name, cp.id, cp.slug, cp.name, a.name, pr.advertiser_id, p.name
ORDER BY CASE WHEN c.project_id=ANY($8::uuid[]) THEN c.created_at ELSE COALESCE(c.approved_at,c.created_at) END DESC`, tenant, from, to, admin, self, today, allTime, byOrderDate)
	if err != nil {
		writeInternal(w, r, err)
		return nil
	}
	defer rows.Close()
	type row struct {
		id, project                                               uuid.UUID
		order, code, name, projectName, partner, status, metadata string
		partnerID                                                 *uuid.UUID
		at                                                        time.Time
		disbursed                                                 *time.Time // Ngày giải ngân (owner, 2026-10-31)
		sale, owed                                                int64
		pub                                                       *uuid.UUID
		pubName                                                   string
		total, settled, ready, later                              int64
		got                                                       int64
		campaign                                                  uuid.UUID
		pubComm                                                   int64
	}
	var list []row
	for rows.Next() {
		var x row
		if err := rows.Scan(&x.id, &x.project, &x.projectName, &x.order, &x.code, &x.name, &x.partner, &x.partnerID, &x.at, &x.disbursed, &x.sale, &x.status, &x.metadata, &x.owed, &x.pub, &x.pubName,
			&x.total, &x.settled, &x.ready, &x.later, &x.got, &x.campaign, &x.pubComm); err != nil {
			writeInternal(w, r, err)
			return nil
		}
		if !admin && !scope.Projects[x.project] && (x.pub == nil || !scope.Publisher(*x.pub)) {
			continue
		}
		list = append(list, x)
	}
	if err := rows.Err(); err != nil {
		writeInternal(w, r, err)
		return nil
	}
	line := s.reconcileLines(ctx, tenant)
	var bonus func(project, campaign, pub uuid.UUID, sale, pubComm int64, meta string) map[string]any
	if admin {
		bonus = s.reconcileBonus(ctx, tenant)
	}
	out := make([]map[string]any, 0, len(list))
	for _, x := range list {
		got, state := partnerState(x.status, x.owed, x.got)
		biz := metadataParams(x.metadata)["_biz_status"]
		label, color := "Đã duyệt", "green"
		if configured, ok := statusLabels[biz]; ok {
			label, color = configured.Label, configured.Color
		}
		item := map[string]any{
			"id": x.id, "project_id": x.project, "project_name": x.projectName, "sale_id": x.pub, "order": x.order, "campaign_code": x.code, "campaign_name": x.name, "partner": x.partner, "partner_id": x.partnerID,
			"approved_at": x.at, "disbursed_at": x.disbursed, "month": x.at.In(vnZone).Format("2006-01"), "sale_amount": x.sale,
			"status": x.status, "biz_status": biz, "status_label": label, "status_color": color, "partner_paid": state == "paid", "partner_state": state, "sale_name": x.pubName,
			"mine_total": x.total, "mine_paid": x.settled, "mine_ready": x.ready, "mine_later": x.later,
			"mine_unpaid": max(x.total-x.settled, 0), "commission_state": reconcileCommissionState(x.total, x.settled),
		}
		if x.pub != nil {
			l := line[*x.pub]
			item["tl_name"], item["am_name"] = l.tl, l.am
		}
		if admin {
			item["partner_owed"], item["partner_got"], item["partner_left"] = x.owed, got, max(x.owed-got, 0)
			if x.pub != nil {
				for k, v := range bonus(x.project, x.campaign, *x.pub, x.sale, x.pubComm, x.metadata) {
					item[k] = v
				}
			}
		}
		out = append(out, item)
	}
	counts := map[uuid.UUID]int{}
	for i, x := range list {
		counts[x.project]++
		if allTime && (i == 0 || x.at.Before(from)) {
			from = x.at
		}
	}
	campaignCounts := map[string]int{}
	for _, x := range list {
		campaignCounts[x.code]++
	}
	for _, c := range campaigns {
		c["approved_count"] = campaignCounts[c["code"].(string)]
	}
	for _, p := range projects {
		p["approved_count"] = counts[p["id"].(uuid.UUID)]
	}
	period := "months"
	if allTime {
		period = "all"
	}
	canMake, canApprove, _ := s.financeRights(r)
	return map[string]any{
		"can_make_orders": canMake, "can_approve_orders": canApprove, "role": role, "from": from.Format("2006-01"), "to": to.AddDate(0, -1, 0).Format("2006-01"), "rows": out,
		"can_manage": s.canRecordPartnerPay(r), "can_assign": s.canAssignReconcile(r), "projects": projects, "campaigns": campaigns, "order_statuses": configuredStatuses, "period": period, "generated_at": now,
	}
}

type reconcileLine struct{ tl, am string }

// reconcileBonus: an order's whole commission by who gets it — the sale (Pub) and each manager above (TeamLead, AM,
// HOD) — from the campaign's table and the Khoán / Chia prices, as the case record shows it (owner, 2026-11-16:
// "đối soát bonus lấy đủ bonus của pub và TL/AM … xuất report xuống cũng có luôn mấy cột đó"). Admin only: members
// see only their own money. Roles and member records are looked up once per report.
func (s *Server) reconcileBonus(ctx context.Context, tenant uuid.UUID) func(project, campaign, pub uuid.UUID, sale, pubComm int64, meta string) map[string]any {
	members := map[uuid.UUID]uuid.UUID{}
	if rows, err := s.pool.Query(ctx, `SELECT p.id, tu.id FROM publishers p JOIN users u ON lower(u.email) = lower(p.email)
JOIN tenant_users tu ON tu.user_id = u.id AND tu.tenant_id = p.tenant_id WHERE p.tenant_id = $1`, tenant); err == nil {
		for rows.Next() {
			var p, m uuid.UUID
			if rows.Scan(&p, &m) == nil {
				members[p] = m
			}
		}
		rows.Close()
	}
	roles := map[uuid.UUID]string{}
	roleOf := func(pub uuid.UUID) string {
		m, ok := members[pub]
		if !ok {
			return ""
		}
		if r, ok := roles[m]; ok {
			return r
		}
		roles[m] = s.lite.memberRoleCode(ctx, m)
		return roles[m]
	}
	key := map[string]string{"team_lead": "tl_bonus", "am": "am_bonus", "hod": "hod_bonus"}
	return func(project, campaign, pub uuid.UUID, sale, pubComm int64, meta string) map[string]any {
		level := s.orderLevel(ctx, tenant, project, campaign, metadataParams(meta))
		own, shares := s.orderSplit(ctx, tenant, campaign, pub, sale, level)
		mine := pubComm
		if own != nil {
			mine = *own
		}
		out := map[string]any{"level": level, "pub_bonus": mine, "tl_bonus": int64(0), "am_bonus": int64(0), "hod_bonus": int64(0), "other_bonus": int64(0)}
		total := mine
		for _, sh := range shares {
			k := key[roleOf(sh.Publisher)]
			if k == "" {
				k = "other_bonus"
			}
			out[k] = out[k].(int64) + sh.Amount
			total += sh.Amount
		}
		out["bonus_total"] = total
		return out
	}
}

// A commission's payment is determined by its earnings, not by the advertiser's payment state.
func reconcileCommissionState(total, settled int64) string {
	switch {
	case total <= 0:
		return "none"
	case settled >= total:
		return "paid"
	case settled > 0:
		return "partial"
	default:
		return "unpaid"
	}
}

// reconcileLines: each member record's TeamLead and AM by name, from the manager line.
func (s *Server) reconcileLines(ctx context.Context, tenant uuid.UUID) map[uuid.UUID]reconcileLine {
	out := map[uuid.UUID]reconcileLine{}
	managers, _ := s.lite.Managers(ctx, tenant)
	names, _ := s.memberNames(ctx, tenant)
	rows, err := s.pool.Query(ctx, `SELECT p.id, tu.id FROM publishers p JOIN users u ON lower(u.email) = lower(p.email)
JOIN tenant_users tu ON tu.user_id = u.id AND tu.tenant_id = p.tenant_id WHERE p.tenant_id = $1`, tenant)
	if err != nil {
		return out
	}
	defer rows.Close()
	roles := map[uuid.UUID]string{}
	roleOf := func(m uuid.UUID) string {
		if v, ok := roles[m]; ok {
			return v
		}
		roles[m] = s.lite.memberRoleCode(ctx, m)
		return roles[m]
	}
	for rows.Next() {
		var pub, member uuid.UUID
		if rows.Scan(&pub, &member) != nil {
			continue
		}
		var l reconcileLine
		for _, m := range splitLine(managers, member)[1:] {
			switch roleOf(m) {
			case "team_lead":
				if l.tl == "" {
					l.tl = names[m].Name
				}
			case "am":
				if l.am == "" {
					l.am = names[m].Name
				}
			}
		}
		out[pub] = l
	}
	return out
}

// partnerState: what the partner has paid on a case and whether that is all of it. An order set to "paid" by hand
// before payments were recorded counts as paid in full.
func partnerState(status string, owed, got int64) (int64, string) {
	if status == "paid" && got < owed {
		got = owed
	}
	switch {
	case owed > 0 && got >= owed, owed <= 0 && (status == "paid" || got > 0):
		return got, "paid"
	case got > 0:
		return got, "partial"
	}
	return got, "unpaid"
}
