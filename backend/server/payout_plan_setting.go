package server

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Lịch chi hoa hồng in the Đối soát app (owner, 2026-10-31: "những chiến dịch sẽ chi theo tuần bao nhiêu % … 1 tuần
// trả 3% và T+1 sẽ trả 0.7% còn lại"; T+1 = after the monthly reconciliation; each person's rate stays in the HUB's
// Khoán hoa hồng, AM → TeamLead → member). Per project: pay everything when the partner pays (default), or two parts —
// up to first_bps of the order value the Monday after approval, the rest of each person's own rate once the
// partner's statement holding the order is locked (or a day of the next month). The HUB's payout run picks the
// earnings up by their due date, so the money goes back to the HUB's wallets on its own.

// restWaiting: the due date of a T+1 part whose statement is not locked yet — never picked by the payout run.
var restWaiting = time.Date(2999, 12, 31, 0, 0, 0, 0, vnZone)

func payoutPlanKey(project uuid.UUID) string { return "payout_plan:" + project.String() }

// A campaign may differ from its project (owner, 2026-11-01: "có dự án nhiều chiến dịch … có chiến dịch sẽ có 1 lần").
func campaignPlanKey(campaign uuid.UUID) string { return "payout_plan_campaign:" + campaign.String() }

// campaignPayoutPlan: the campaign's own schedule when it has one ({"first_bps":0} = one part), else its project's.
func (s *Server) campaignPayoutPlan(ctx context.Context, tenant, campaign, project uuid.UUID) *payoutPlan {
	if raw, _ := s.lite.TenantSetting(ctx, tenant, campaignPlanKey(campaign)); raw != "" {
		var p payoutPlan
		if json.Unmarshal([]byte(raw), &p) == nil {
			if p.FirstBps <= 0 {
				return nil
			}
			return &p
		}
	}
	return s.projectPayoutPlan(ctx, tenant, project)
}

// projectPayoutPlan: the Đối soát setting when there is one ({"first_bps":0} = pay in one part), else the project's
// config file.
func (s *Server) projectPayoutPlan(ctx context.Context, tenant, project uuid.UUID) *payoutPlan {
	if raw, _ := s.lite.TenantSetting(ctx, tenant, payoutPlanKey(project)); raw != "" {
		var p payoutPlan
		if json.Unmarshal([]byte(raw), &p) == nil {
			if p.FirstBps <= 0 {
				return nil
			}
			return &p
		}
	}
	if f := s.projectConfigOK(ctx, tenant, project); f != nil {
		return f.PayoutPlan
	}
	return nil
}

// statementRestDue: the T+1 due day of an order — the day its statement was locked, or "waiting".
func (s *Server) statementRestDue(ctx context.Context, conv uuid.UUID) time.Time {
	var at *time.Time
	_ = s.pool.QueryRow(ctx, `SELECT max(COALESCE(st.locked_at, st.updated_at)) FROM finance_statement_items i JOIN finance_statements st ON st.id = i.statement_id
WHERE i.conversion_id = $1 AND st.status = 'locked'`, conv).Scan(&at)
	if at == nil {
		return restWaiting
	}
	d := at.In(vnZone)
	return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, vnZone)
}

// releaseStatementRest: the statement was locked — the waiting T+1 parts of its cases fall due today, and their
// people hear it in Thông báo.
func (s *Server) releaseStatementRest(ctx context.Context, tenant, statement uuid.UUID) {
	rows, err := s.pool.Query(ctx, `UPDATE earnings e SET due_on = CURRENT_DATE
FROM finance_statement_items i WHERE i.statement_id = $2 AND e.conversion_id = i.conversion_id AND e.tenant_id = $1
  AND e.part = 2 AND e.status = 'payable' AND e.due_on >= $3::date
RETURNING e.publisher_id, e.amount`, tenant, statement, restWaiting)
	if err != nil {
		s.log.Warn("release T+1", "statement", statement, "err", err)
		return
	}
	sums := map[uuid.UUID]int64{}
	for rows.Next() {
		var pub uuid.UUID
		var amount int64
		if rows.Scan(&pub, &amount) == nil {
			sums[pub] += amount
		}
	}
	rows.Close()
	for pub, amount := range sums {
		s.dsNotify(tenant, []uuid.UUID{s.publisherUser(ctx, tenant, pub)}, "my_money", "Phần T+1 "+groupThousands(amount)+" đ đã đến hạn chi",
			"Biên bản đối soát tháng đã chốt; khoản này vào kỳ chi tới.", "")
	}
}

// holdStatementRest: the statement was opened again — T+1 parts not yet on a payment slip wait again.
func (s *Server) holdStatementRest(ctx context.Context, tenant, statement uuid.UUID) {
	if _, err := s.pool.Exec(ctx, `UPDATE earnings e SET due_on = $3::date
FROM finance_statement_items i WHERE i.statement_id = $2 AND e.conversion_id = i.conversion_id AND e.tenant_id = $1
  AND e.part = 2 AND e.status = 'payable' AND e.due_on < $3::date
  AND NOT EXISTS (SELECT 1 FROM payout_lines l JOIN payouts p ON p.id = l.payout_id WHERE l.earning_id = e.id AND p.status <> 'cancelled')`, tenant, statement, restWaiting); err != nil {
		s.log.Warn("hold T+1", "statement", statement, "err", err)
	}
}

type payoutPlanView struct {
	ProjectID uuid.UUID          `json:"project_id"`
	Project   string             `json:"project"`
	Partner   string             `json:"partner"`
	Campaigns []string           `json:"campaigns"`
	Source    string             `json:"source"` // doisoat | config | none
	Plan      *payoutPlan        `json:"plan"`
	Items     []campaignPlanView `json:"items"`
}

// campaignPlanView: one campaign of the project — its own schedule (own = true) or the project's.
type campaignPlanView struct {
	ID   uuid.UUID   `json:"campaign_id"`
	Code string      `json:"code"`
	Name string      `json:"name"`
	Own  bool        `json:"own"`
	Plan *payoutPlan `json:"plan"`
}

// GET /finance/payout-plans — every project with its schedule.
func (s *Server) listPayoutPlans(w http.ResponseWriter, r *http.Request) {
	if !s.featureGate(w, r, "doi_soat") || !s.allow(w, r, "finance", "reconcile.read") {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	rows, err := s.pool.Query(ctx, `SELECT pr.id, pr.name, COALESCE(a.name, ''), COALESCE(array_agg(upper(c.slug) ORDER BY c.slug) FILTER (WHERE c.id IS NOT NULL), '{}')
FROM projects pr LEFT JOIN advertisers a ON a.id = pr.advertiser_id LEFT JOIN campaigns c ON c.project_id = pr.id
WHERE pr.tenant_id = $1 GROUP BY pr.id, pr.name, a.name ORDER BY a.name, pr.name`, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	var out []payoutPlanView
	for rows.Next() {
		var v payoutPlanView
		if err := rows.Scan(&v.ProjectID, &v.Project, &v.Partner, &v.Campaigns); err != nil {
			rows.Close()
			writeInternal(w, r, err)
			return
		}
		out = append(out, v)
	}
	rows.Close()
	for i := range out {
		v := &out[i]
		v.Source = "none"
		if raw, _ := s.lite.TenantSetting(ctx, tenant, payoutPlanKey(v.ProjectID)); raw != "" {
			v.Source = "doisoat"
		} else if f := s.projectConfigOK(ctx, tenant, v.ProjectID); f != nil && f.PayoutPlan != nil {
			v.Source = "config"
		}
		v.Plan = s.projectPayoutPlan(ctx, tenant, v.ProjectID)
		v.Items = []campaignPlanView{}
		crows, err := s.pool.Query(ctx, `SELECT id, upper(slug), name FROM campaigns WHERE tenant_id = $1 AND project_id = $2 ORDER BY slug`, tenant, v.ProjectID)
		if err == nil {
			for crows.Next() {
				var c campaignPlanView
				if crows.Scan(&c.ID, &c.Code, &c.Name) == nil {
					v.Items = append(v.Items, c)
				}
			}
			crows.Close()
		}
		for j := range v.Items {
			c := &v.Items[j]
			raw, _ := s.lite.TenantSetting(ctx, tenant, campaignPlanKey(c.ID))
			c.Own = raw != ""
			c.Plan = s.campaignPayoutPlan(ctx, tenant, c.ID, v.ProjectID)
		}
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"projects": out, "can_edit": s.canManualCase(r)})
}

// PUT /finance/payout-plans/{project} {first_bps, rest: "statement"|"day", rest_day} — first_bps 0 = one part.
// Open commissions of the project are priced again right away (the HUB's repricing), paid ones stay as they are.
func (s *Server) putPayoutPlan(w http.ResponseWriter, r *http.Request) {
	if !s.featureGate(w, r, "doi_soat") {
		return
	}
	if !s.canManualCase(r) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "chỉ admin đặt lịch chi")
		return
	}
	project, ok := pathID(w, r, "project")
	if !ok {
		return
	}
	var body payoutPlan
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	if msg := cleanPayoutPlan(&body); msg != "" {
		badRequest(w, r, msg)
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	var campaigns []uuid.UUID
	rows, err := s.pool.Query(ctx, `SELECT id FROM campaigns WHERE tenant_id = $1 AND project_id = $2`, tenant, project)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	for rows.Next() {
		var id uuid.UUID
		if rows.Scan(&id) == nil {
			campaigns = append(campaigns, id)
		}
	}
	rows.Close()
	if len(campaigns) == 0 {
		badRequest(w, r, "dự án chưa có chiến dịch")
		return
	}
	raw, _ := json.Marshal(body)
	if err := s.lite.SaveTenantSetting(ctx, tenant, payoutPlanKey(project), string(raw)); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.recomputeAfterPricing(tenant, campaigns)
	s.financeAudit(ctx, tenant, "finance.payout_plan", project.String(), map[string]any{"first_bps": body.FirstBps, "mode": body.Mode, "rest": body.Rest, "rest_day": body.RestDay})
	platformhttp.WriteData(w, http.StatusOK, body)
}

// cleanPayoutPlan checks a schedule typed in and fills its fixed parts; the answer is the error to show, if any.
func cleanPayoutPlan(p *payoutPlan) string {
	if p.FirstBps < 0 || p.FirstBps > 10000 || (p.FirstBps > 0 && p.Rest != "statement" && (p.RestDay < 1 || p.RestDay > 28)) || (p.Mode != "" && p.Mode != "share") {
		return "% chi tuần từ 0 đến 100, ngày chi phần còn lại từ 1 đến 28"
	}
	p.First = "weekly"
	if p.Rest != "statement" {
		p.Rest = ""
	}
	return ""
}

// PUT /finance/payout-plans/campaign/{campaign} {first_bps, mode, rest, rest_day} or {"inherit": true} — a campaign's
// own schedule, or back to its project's. Its open commissions are priced again right away.
func (s *Server) putCampaignPayoutPlan(w http.ResponseWriter, r *http.Request) {
	if !s.featureGate(w, r, "doi_soat") {
		return
	}
	if !s.canManualCase(r) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "chỉ admin đặt lịch chi")
		return
	}
	campaign, ok := pathID(w, r, "campaign")
	if !ok {
		return
	}
	var body struct {
		payoutPlan
		Inherit bool `json:"inherit"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	var n int
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM campaigns WHERE tenant_id = $1 AND id = $2`, tenant, campaign).Scan(&n)
	if n == 0 {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "không thấy chiến dịch")
		return
	}
	value := ""
	if !body.Inherit {
		if msg := cleanPayoutPlan(&body.payoutPlan); msg != "" {
			badRequest(w, r, msg)
			return
		}
		raw, _ := json.Marshal(body.payoutPlan)
		value = string(raw)
	}
	if err := s.lite.SaveTenantSetting(ctx, tenant, campaignPlanKey(campaign), value); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.recomputeAfterPricing(tenant, []uuid.UUID{campaign})
	s.financeAudit(ctx, tenant, "finance.payout_plan", campaign.String(), map[string]any{"campaign": true, "inherit": body.Inherit, "first_bps": body.FirstBps, "mode": body.Mode, "rest": body.Rest})
	w.WriteHeader(http.StatusNoContent)
}
