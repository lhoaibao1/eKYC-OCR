package server

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// What a partner pays and when (owner, 2026-10-01). Partners pay by milestones: per order (CPS/CPA/CPL) at a rate
// that rises with the number of orders in the period, or a percentage that rises with the revenue reached. Each
// project also has its own reconciliation day and payment terms. Configuration lives in SQLite; the estimate for a
// period is computed from the orders in Postgres and is only an estimate until the partner confirms it.

type billingTier struct {
	From  float64 `json:"from"`  // orders (basis count) or revenue in đồng (basis revenue) reached in the period
	Value float64 `json:"value"` // đồng per order (unit fixed) or percent of revenue (unit percent)
}

// categoryRate: what the partner pays for one product / package code (owner, 2026-10-01: partners also pay by
// their own category — High / Medium / Low, gói vay…).
type categoryRate struct {
	Category string  `json:"category"`
	Unit     string  `json:"unit"` // fixed (đ / đơn) | percent (% giá trị đơn)
	Value    float64 `json:"value"`
}

type projectBilling struct {
	Kind  string `json:"kind"`  // cps | cpa | cpl
	Unit  string `json:"unit"`  // fixed (đ / đơn) | percent (% doanh số)
	Basis string `json:"basis"` // count | revenue | category — what the milestones measure
	// Basis category: the partner field holding the code, and the rate per code.
	CategoryField string         `json:"category_field"`
	CategoryRates []categoryRate `json:"category_rates"`
	TierMode      string         `json:"tier_mode"`    // whole: the reached level applies to every order; step: each band at its own rate
	CountStatus   string         `json:"count_status"` // approved | approved_hold — which orders count
	Tiers         []billingTier  `json:"tiers"`
	Period        string         `json:"period"`        // month | half_month
	ReconcileDay  int            `json:"reconcile_day"` // day of the next month the partner reconciles (1–28)
	PaymentDays   int            `json:"payment_days"`  // paid N days after reconciliation
	PaymentDay    int            `json:"payment_day"`   // or a fixed day of the month (0 = use payment_days)
	Invoice       bool           `json:"invoice"`       // partner needs a VAT invoice before paying
	Note          string         `json:"note"`
}

func projectBillingSetting(project uuid.UUID) string { return "project_billing:" + project.String() }

func defaultBilling() projectBilling {
	return projectBilling{Kind: "cpl", Unit: "fixed", Basis: "count", TierMode: "whole", CountStatus: "approved", Tiers: []billingTier{}, Period: "month", ReconcileDay: 10, PaymentDays: 15}
}

func (s *Server) projectBilling(ctx context.Context, tenant, project uuid.UUID) projectBilling {
	b := defaultBilling()
	if raw, _ := s.lite.TenantSetting(ctx, tenant, projectBillingSetting(project)); raw != "" {
		_ = json.Unmarshal([]byte(raw), &b)
	}
	if b.Tiers == nil {
		b.Tiers = []billingTier{}
	}
	if b.CategoryRates == nil {
		b.CategoryRates = []categoryRate{}
	}
	return b
}

// categoryRateFor: the rate for one code (ignoring case), if the project pays by category.
func (b projectBilling) categoryRateFor(code string) (categoryRate, bool) {
	if b.Basis != "category" {
		return categoryRate{}, false
	}
	code = strings.ToLower(strings.TrimSpace(code))
	for _, c := range b.CategoryRates {
		if strings.ToLower(c.Category) == code {
			return c, true
		}
	}
	return categoryRate{}, false
}

// categoryPayout: what the partner pays for one order by its category code (fixed per order or % of its value).
func (s *Server) categoryPayout(ctx context.Context, tenant, campaign uuid.UUID, params map[string]string, sale int64) (int64, bool) {
	var project uuid.UUID
	if s.pool.QueryRow(ctx, `SELECT project_id FROM campaigns WHERE id = $1 AND tenant_id = $2`, campaign, tenant).Scan(&project) != nil {
		return 0, false
	}
	b := s.projectBilling(ctx, tenant, project)
	if b.Basis != "category" {
		return 0, false
	}
	c, ok := b.categoryRateFor(params[b.CategoryField])
	if !ok {
		return 0, false
	}
	if c.Unit == "percent" {
		return int64(math.Round(float64(sale) * c.Value / 100)), true
	}
	return int64(math.Round(c.Value)), true
}

func (b projectBilling) cleaned() (projectBilling, string) {
	in := func(v string, ok ...string) bool {
		for _, o := range ok {
			if v == o {
				return true
			}
		}
		return false
	}
	if !in(b.Kind, "cps", "cpa", "cpl") || !in(b.Unit, "fixed", "percent") || !in(b.Basis, "count", "revenue", "category") ||
		!in(b.TierMode, "whole", "step") || !in(b.CountStatus, "approved", "approved_hold") || !in(b.Period, "month", "half_month") {
		return b, "Cấu hình không hợp lệ"
	}
	if b.ReconcileDay < 1 || b.ReconcileDay > 28 || b.PaymentDays < 0 || b.PaymentDays > 120 || b.PaymentDay < 0 || b.PaymentDay > 28 {
		return b, "Ngày đối soát 1–28, thanh toán sau 0–120 ngày, ngày thanh toán cố định 0–28"
	}
	if len(b.Tiers) > 20 {
		return b, "Tối đa 20 mốc"
	}
	for _, t := range b.Tiers {
		if t.From < 0 || t.Value < 0 || (b.Unit == "percent" && t.Value > 100) {
			return b, "Mốc và mức không hợp lệ"
		}
	}
	sort.Slice(b.Tiers, func(i, j int) bool { return b.Tiers[i].From < b.Tiers[j].From })
	b.CategoryField = strings.TrimSpace(b.CategoryField)
	rates := make([]categoryRate, 0, len(b.CategoryRates))
	seenCat := map[string]bool{}
	for _, c := range b.CategoryRates {
		c.Category = strings.TrimSpace(c.Category)
		if c.Category == "" {
			continue
		}
		if !in(c.Unit, "fixed", "percent") || c.Value < 0 || (c.Unit == "percent" && c.Value > 100) {
			return b, "Mức theo mã " + c.Category + " không hợp lệ"
		}
		if seenCat[strings.ToLower(c.Category)] {
			return b, "Trùng mã " + c.Category
		}
		seenCat[strings.ToLower(c.Category)] = true
		rates = append(rates, c)
	}
	if len(rates) > 100 {
		return b, "Tối đa 100 mã"
	}
	b.CategoryRates = rates
	if b.Basis == "category" && (b.CategoryField == "" || len(rates) == 0) {
		return b, "Chọn trường mã danh mục và nhập mức cho ít nhất một mã"
	}
	b.Note = strings.TrimSpace(b.Note)
	if len([]rune(b.Note)) > 1000 {
		return b, "Ghi chú tối đa 1000 ký tự"
	}
	return b, ""
}

// GET /projects/{id}/billing
func (s *Server) getProjectBilling(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "projects", "projects.read") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	platformhttp.WriteData(w, http.StatusOK, s.projectBilling(r.Context(), tenantID, id))
}

// PUT /projects/{id}/billing
func (s *Server) putProjectBilling(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "projects", "projects.manage") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body projectBilling
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	clean, msg := body.cleaned()
	if msg != "" {
		badRequest(w, r, msg)
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	if _, err := s.q.GetProject(r.Context(), dbgen.GetProjectParams{ID: id, TenantID: tenantID}); err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "project not found")
		return
	}
	raw, _ := json.Marshal(clean)
	if err := s.lite.SaveTenantSetting(r.Context(), tenantID, projectBillingSetting(id), string(raw)); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, clean)
}

var vnZone = time.FixedZone("ICT", 7*3600)

type billingPeriod struct {
	Label     string `json:"label"`
	From      string `json:"from"`
	To        string `json:"to"`
	Reconcile string `json:"reconcile"`
	PayBy     string `json:"pay_by"`
	start     time.Time
	end       time.Time
}

// periodsOf: the billing periods of one month (one, or the 1–15 / 16–end halves) with their reconcile and pay dates.
func (b projectBilling) periodsOf(month time.Time) []billingPeriod {
	first := time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, vnZone)
	next := first.AddDate(0, 1, 0)
	spans := [][2]time.Time{{first, next}}
	if b.Period == "half_month" {
		mid := first.AddDate(0, 0, 15)
		spans = [][2]time.Time{{first, mid}, {mid, next}}
	}
	out := make([]billingPeriod, 0, len(spans))
	for _, sp := range spans {
		// Reconciled on the set day of the month after the period ends; paid N days later, or on a fixed day after.
		rec := time.Date(sp[1].Year(), sp[1].Month(), b.ReconcileDay, 0, 0, 0, 0, vnZone)
		if !rec.After(sp[1].Add(-time.Second)) {
			rec = rec.AddDate(0, 1, 0)
		}
		pay := rec.AddDate(0, 0, b.PaymentDays)
		if b.PaymentDay > 0 {
			pay = time.Date(rec.Year(), rec.Month(), b.PaymentDay, 0, 0, 0, 0, vnZone)
			if !pay.After(rec) {
				pay = pay.AddDate(0, 1, 0)
			}
		}
		label := fmt.Sprintf("Tháng %02d/%d", first.Month(), first.Year())
		if b.Period == "half_month" {
			label = fmt.Sprintf("%02d–%02d/%02d/%d", sp[0].Day(), sp[1].AddDate(0, 0, -1).Day(), first.Month(), first.Year())
		}
		out = append(out, billingPeriod{Label: label, From: sp[0].Format("2006-01-02"), To: sp[1].AddDate(0, 0, -1).Format("2006-01-02"),
			Reconcile: rec.Format("2006-01-02"), PayBy: pay.Format("2006-01-02"), start: sp[0], end: sp[1]})
	}
	return out
}

// estimate: what the period earns under the milestone table.
func (b projectBilling) estimate(count int64, revenue int64) (amount float64, level float64, rate float64) {
	if len(b.Tiers) == 0 {
		return 0, 0, 0
	}
	measure := float64(count)
	if b.Basis == "revenue" {
		measure = float64(revenue)
	}
	apply := func(v float64, units float64, rev float64) float64 {
		if b.Unit == "percent" {
			return rev * v / 100
		}
		return units * v
	}
	// The level reached.
	idx := -1
	for i, t := range b.Tiers {
		if measure >= t.From {
			idx = i
		}
	}
	if idx < 0 {
		return 0, 0, 0
	}
	level, rate = b.Tiers[idx].From, b.Tiers[idx].Value
	if b.TierMode == "whole" || measure == 0 {
		return apply(rate, float64(count), float64(revenue)), level, rate
	}
	// Step: each band of the measure at its own rate; units and revenue split in proportion.
	for i := 0; i <= idx; i++ {
		lo := b.Tiers[i].From
		hi := measure
		if i < idx {
			hi = b.Tiers[i+1].From
		}
		share := (hi - lo) / measure
		if share <= 0 {
			continue
		}
		amount += apply(b.Tiers[i].Value, float64(count)*share, float64(revenue)*share)
	}
	return amount, level, rate
}

// GET /projects/{id}/billing/estimate?month=2026-09
func (s *Server) projectBillingEstimate(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "projects", "projects.read") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	month, err := time.ParseInLocation("2006-01", r.URL.Query().Get("month"), vnZone)
	if err != nil {
		now := time.Now().In(vnZone)
		month = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, vnZone)
	}
	ctx := r.Context()
	tenantID, _ := platformhttp.TenantID(ctx)
	b := s.projectBilling(ctx, tenantID, id)
	out := []map[string]any{}
	for _, p := range b.periodsOf(month) {
		var total, approved, hold, pending, rejected int64
		var sale, saleCounted, partnerPay, partnerPayCounted int64
		statuses := []string{"approved", "paid"}
		if b.CountStatus == "approved_hold" {
			statuses = append(statuses, "hold")
		}
		err := s.pool.QueryRow(ctx, `
SELECT count(*),
       count(*) FILTER (WHERE status IN ('approved','paid')),
       count(*) FILTER (WHERE status = 'hold'),
       count(*) FILTER (WHERE status = 'pending'),
       count(*) FILTER (WHERE status IN ('rejected','cancelled')),
       COALESCE(sum(sale_amount), 0),
       COALESCE(sum(sale_amount) FILTER (WHERE status = ANY($5)), 0),
       COALESCE(sum(advertiser_payout), 0),
       COALESCE(sum(advertiser_payout) FILTER (WHERE status = ANY($5)), 0)
FROM conversions WHERE tenant_id = $1 AND project_id = $2 AND created_at >= $3 AND created_at < $4`,
			tenantID, id, p.start, p.end, statuses).Scan(&total, &approved, &hold, &pending, &rejected, &sale, &saleCounted, &partnerPay, &partnerPayCounted)
		if err != nil {
			writeInternal(w, r, err)
			return
		}
		counted := approved
		if b.CountStatus == "approved_hold" {
			counted += hold
		}
		amount, level, rate := b.estimate(counted, saleCounted)
		breakdown := []map[string]any{}
		if b.Basis == "category" {
			amount, level, rate = 0, 0, 0
			rows, err := s.pool.Query(ctx, `
SELECT COALESCE(metadata::jsonb -> 'params' ->> $6, ''), count(*), COALESCE(sum(sale_amount), 0)
FROM conversions WHERE tenant_id = $1 AND project_id = $2 AND created_at >= $3 AND created_at < $4 AND status = ANY($5)
GROUP BY 1 ORDER BY 2 DESC`, tenantID, id, p.start, p.end, statuses, b.CategoryField)
			if err == nil {
				for rows.Next() {
					var code string
					var n, rev int64
					if rows.Scan(&code, &n, &rev) != nil {
						continue
					}
					part := 0.0
					c, ok := b.categoryRateFor(code)
					if ok {
						if c.Unit == "percent" {
							part = float64(rev) * c.Value / 100
						} else {
							part = float64(n) * c.Value
						}
						amount += part
					}
					breakdown = append(breakdown, map[string]any{"category": code, "orders": n, "revenue": rev, "unit": c.Unit, "value": c.Value, "priced": ok, "amount": int64(math.Round(part))})
				}
				rows.Close()
			}
		}
		out = append(out, map[string]any{
			"label": p.Label, "from": p.From, "to": p.To, "reconcile": p.Reconcile, "pay_by": p.PayBy,
			"orders": total, "approved": approved, "hold": hold, "pending": pending, "rejected": rejected,
			"counted": counted, "revenue": sale, "revenue_counted": saleCounted,
			"partner_payout": partnerPay, "partner_payout_counted": partnerPayCounted,
			"estimate": int64(math.Round(amount)), "level": level, "rate": rate, "breakdown": breakdown,
		})
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"config": b, "periods": out})
}
