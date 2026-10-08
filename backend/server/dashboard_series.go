package server

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	platformhttp "github.com/3rdvn/affiliate-saas/internal/platform/http"
)

// Tổng quan (owner, 2026-10-08: a dashboard laid out like Cloudflare's analytics): KPI cards with a sparkline and
// the change against the period before, lines over time that can be grouped, and bars stacked by status / project.
// Everything is counted for the members in the viewer's data scope.
//
//	GET /dashboard/overview?range=24h|7d|30d|90d  or  ?from=YYYY-MM-DD&to=YYYY-MM-DD
//	GET /dashboard/series?…&metric=clicks|orders|approved|commission|sale&group=none|campaign|project|member|status
//
// Everything counts on the day the order came in (owner, 2026-10-08: the partners' approval / reconciliation times
// are not approval days — ACCESSTRADE reconciles weeks of orders in one batch). Commission counts only orders that
// belong to a member: an unassigned order earns nobody anything.

type dashRange struct {
	start, end time.Time // [start, end)
	hourly     bool
	buckets    []time.Time
}

func (d dashRange) index(t time.Time) int {
	if t.Before(d.start) || !t.Before(d.end) {
		return -1
	}
	if d.hourly {
		return int(t.Sub(d.start) / time.Hour)
	}
	// Days in Vietnam time.
	loc := vnLocation()
	day := time.Date(t.In(loc).Year(), t.In(loc).Month(), t.In(loc).Day(), 0, 0, 0, 0, loc)
	i := int(day.Sub(d.start).Hours()/24 + 0.5)
	if i < 0 || i >= len(d.buckets) {
		return -1
	}
	return i
}

// previous: the same length just before.
func (d dashRange) previous() dashRange {
	span := d.end.Sub(d.start)
	return dashRange{start: d.start.Add(-span), end: d.start, hourly: d.hourly}
}

func parseDashRange(r *http.Request) dashRange {
	loc := vnLocation()
	now := time.Now().In(loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	q := r.URL.Query()
	var d dashRange
	from, err1 := time.ParseInLocation("2006-01-02", q.Get("from"), loc)
	to, err2 := time.ParseInLocation("2006-01-02", q.Get("to"), loc)
	switch {
	case q.Get("range") == "" && err1 == nil && err2 == nil:
		if to.Before(from) {
			from, to = to, from
		}
		if to.Sub(from) > 366*24*time.Hour {
			from = to.AddDate(-1, 0, 0)
		}
		d = dashRange{start: from, end: to.AddDate(0, 0, 1)}
		d.hourly = from.Equal(to)
	case q.Get("range") == "24h":
		end := now.Truncate(time.Hour).Add(time.Hour)
		d = dashRange{start: end.Add(-24 * time.Hour), end: end, hourly: true}
	case q.Get("range") == "30d":
		d = dashRange{start: today.AddDate(0, 0, -29), end: today.AddDate(0, 0, 1)}
	case q.Get("range") == "90d":
		d = dashRange{start: today.AddDate(0, 0, -89), end: today.AddDate(0, 0, 1)}
	default: // 7d
		d = dashRange{start: today.AddDate(0, 0, -6), end: today.AddDate(0, 0, 1)}
	}
	for t := d.start; t.Before(d.end); {
		d.buckets = append(d.buckets, t)
		if d.hourly {
			t = t.Add(time.Hour)
		} else {
			t = t.AddDate(0, 0, 1)
		}
	}
	return d
}

type dashOrder struct {
	campaign, project uuid.UUID
	publisher         pgtype.UUID
	status            string
	sale, commission  int64
	created           time.Time
	approved          *time.Time
}

type dashClick struct {
	campaign, project uuid.UUID
	publisher         uuid.UUID
	at                time.Time
}

// dashData loads the orders and clicks touching [from, to) for the viewer's scope.
func (s *Server) dashData(ctx context.Context, r *http.Request, tenant uuid.UUID, from, to time.Time) ([]dashOrder, []dashClick, error) {
	scope := s.dataScope(r)
	rows, err := s.pool.Query(ctx, `SELECT campaign_id, project_id, publisher_id, status, sale_amount, publisher_commission, created_at, approved_at
FROM conversions WHERE tenant_id = $1 AND created_at >= $2 AND created_at < $3`, tenant, from, to)
	if err != nil {
		return nil, nil, err
	}
	var orders []dashOrder
	for rows.Next() {
		var o dashOrder
		if err := rows.Scan(&o.campaign, &o.project, &o.publisher, &o.status, &o.sale, &o.commission, &o.created, &o.approved); err != nil {
			rows.Close()
			return nil, nil, err
		}
		if scope.Order(o.publisher, o.project) {
			orders = append(orders, o)
		}
	}
	rows.Close()
	crows, err := s.pool.Query(ctx, `SELECT campaign_id, project_id, coalesce(publisher_id, '00000000-0000-0000-0000-000000000000'::uuid), occurred_at FROM clicks WHERE tenant_id = $1 AND occurred_at >= $2 AND occurred_at < $3`, tenant, from, to)
	if err != nil {
		return nil, nil, err
	}
	defer crows.Close()
	var clicks []dashClick
	for crows.Next() {
		var c dashClick
		if err := crows.Scan(&c.campaign, &c.project, &c.publisher, &c.at); err != nil {
			return nil, nil, err
		}
		if scope.Click(c.publisher, c.campaign) {
			clicks = append(clicks, c)
		}
	}
	return orders, clicks, crows.Err()
}

func isApproved(status string) bool { return status == "approved" || status == "paid" }

// dashTotals: the five KPI numbers for a range.
type dashTotals struct {
	Clicks       int64    `json:"clicks"`
	Orders       int64    `json:"orders"`
	Approved     int64    `json:"approved"`
	Commission   int64    `json:"commission"`
	Sale         int64    `json:"sale"`
	ApprovalRate *float64 `json:"approval_rate"` // approved ÷ decided among the orders that came in; nil when none decided
}

func dashCount(d dashRange, orders []dashOrder, clicks []dashClick) (dashTotals, map[string][]float64) {
	n := len(d.buckets)
	series := map[string][]float64{}
	for _, k := range []string{"clicks", "orders", "approved", "commission", "sale", "approval_rate"} {
		series[k] = make([]float64, n)
	}
	decided, approvedIn := make([]float64, n), make([]float64, n)
	var t dashTotals
	var dec, appr int64
	for _, c := range clicks {
		if i := d.index(c.at); i >= 0 {
			series["clicks"][i]++
			t.Clicks++
		}
	}
	for _, o := range orders {
		if i := d.index(o.created); i >= 0 {
			series["orders"][i]++
			t.Orders++
			if o.status != "pending" && o.status != "hold" {
				decided[i]++
				dec++
				if isApproved(o.status) {
					approvedIn[i]++
					appr++
				}
			}
		}
		if isApproved(o.status) {
			if i := d.index(o.created); i >= 0 {
				series["approved"][i]++
				series["sale"][i] += float64(o.sale)
				t.Approved++
				t.Sale += o.sale
				if o.publisher.Valid {
					series["commission"][i] += float64(o.commission)
					t.Commission += o.commission
				}
			}
		}
	}
	for i := range decided {
		if decided[i] > 0 {
			series["approval_rate"][i] = approvedIn[i] / decided[i] * 100
		}
	}
	if dec > 0 {
		rate := float64(appr) / float64(dec) * 100
		t.ApprovalRate = &rate
	}
	return t, series
}

var dashStatusOrder = []string{"approved", "paid", "hold", "pending", "rejected", "cancelled"}

// GET /dashboard/overview
func (s *Server) dashboardOverview(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "dashboard", "") {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	d := parseDashRange(r)
	prev := d.previous()
	orders, clicks, err := s.dashData(ctx, r, tenant, prev.start, d.end)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	totals, series := dashCount(d, orders, clicks)
	prevTotals, _ := dashCount(dashRange{start: prev.start, end: prev.end, hourly: d.hourly, buckets: prevBuckets(prev, d)}, orders, clicks)
	// Orders by status, and by project, per bucket (by the day they came in).
	byStatus := map[string][]float64{}
	byProject := map[uuid.UUID][]float64{}
	projectTotal := map[uuid.UUID]float64{}
	for _, o := range orders {
		i := d.index(o.created)
		if i < 0 {
			continue
		}
		if byStatus[o.status] == nil {
			byStatus[o.status] = make([]float64, len(d.buckets))
		}
		byStatus[o.status][i]++
		if byProject[o.project] == nil {
			byProject[o.project] = make([]float64, len(d.buckets))
		}
		byProject[o.project][i]++
		projectTotal[o.project]++
	}
	statusSeries := []dashSeries{}
	for _, st := range dashStatusOrder {
		if v, ok := byStatus[st]; ok {
			statusSeries = append(statusSeries, dashSeries{Key: st, Label: st, Values: v, Total: sumOf(v)})
		}
	}
	names := s.dashNames(ctx, tenant, "project")
	projectSeries := topSeries(byProject, projectTotal, names, 5, len(d.buckets))
	platformhttp.WriteData(w, http.StatusOK, map[string]any{
		"buckets": bucketText(d), "hourly": d.hourly, "from": d.start, "to": d.end,
		"totals": totals, "previous": prevTotals, "spark": series,
		"by_status": statusSeries, "by_project": projectSeries,
	})
}

// prevBuckets lays the previous period's buckets out like the current one's.
func prevBuckets(prev, d dashRange) []time.Time {
	out := make([]time.Time, len(d.buckets))
	for i := range d.buckets {
		if d.hourly {
			out[i] = prev.start.Add(time.Duration(i) * time.Hour)
		} else {
			out[i] = prev.start.AddDate(0, 0, i)
		}
	}
	return out
}

func bucketText(d dashRange) []string {
	out := make([]string, len(d.buckets))
	for i, b := range d.buckets {
		out[i] = b.Format(time.RFC3339)
	}
	return out
}

type dashSeries struct {
	Key    string    `json:"key"`
	Label  string    `json:"label"`
	Values []float64 `json:"values"`
	Total  float64   `json:"total"`
}

func sumOf(v []float64) float64 {
	t := 0.0
	for _, x := range v {
		t += x
	}
	return t
}

// topSeries keeps the biggest groups and folds the rest into "Khác".
func topSeries(groups map[uuid.UUID][]float64, totals map[uuid.UUID]float64, names map[uuid.UUID]string, keep, n int) []dashSeries {
	ids := make([]uuid.UUID, 0, len(groups))
	for id := range groups {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		if totals[ids[i]] != totals[ids[j]] {
			return totals[ids[i]] > totals[ids[j]]
		}
		return names[ids[i]] < names[ids[j]]
	})
	out := []dashSeries{}
	var rest []float64
	for i, id := range ids {
		if i < keep {
			label := names[id]
			if label == "" {
				label = "Chưa gán"
				if id != uuid.Nil {
					label = "—"
				}
			}
			out = append(out, dashSeries{Key: id.String(), Label: label, Values: groups[id], Total: totals[id]})
			continue
		}
		if rest == nil {
			rest = make([]float64, n)
		}
		for k, v := range groups[id] {
			rest[k] += v
		}
	}
	if rest != nil {
		out = append(out, dashSeries{Key: "other", Label: "Khác", Values: rest, Total: sumOf(rest)})
	}
	return out
}

// dashNames: display names for campaigns, projects or members.
func (s *Server) dashNames(ctx context.Context, tenant uuid.UUID, kind string) map[uuid.UUID]string {
	out := map[uuid.UUID]string{}
	q := map[string]string{
		"campaign": `SELECT id, name FROM campaigns WHERE tenant_id = $1`,
		"project":  `SELECT id, name FROM projects WHERE tenant_id = $1`,
		"member":   `SELECT id, name FROM publishers WHERE tenant_id = $1`,
	}[kind]
	if q == "" {
		return out
	}
	rows, err := s.pool.Query(ctx, q, tenant)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var name string
		if rows.Scan(&id, &name) == nil {
			out[id] = strings.TrimSpace(name)
		}
	}
	if kind == "campaign" {
		for id := range out {
			if c, err := s.lite.Content(ctx, id); err == nil && strings.TrimSpace(c.Name) != "" {
				out[id] = strings.TrimSpace(c.Name)
			}
		}
	}
	return out
}

// GET /dashboard/series — one metric over time, whole or split by a group.
func (s *Server) dashboardSeries(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "dashboard", "") {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	d := parseDashRange(r)
	metric := r.URL.Query().Get("metric")
	group := r.URL.Query().Get("group")
	orders, clicks, err := s.dashData(ctx, r, tenant, d.start, d.end)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	n := len(d.buckets)
	type point struct {
		key uuid.UUID
		st  string
		i   int
		v   float64
	}
	var points []point
	keyOf := func(campaign, project uuid.UUID, pub uuid.UUID) uuid.UUID {
		switch group {
		case "campaign":
			return campaign
		case "project":
			return project
		case "member":
			return pub
		}
		return uuid.Nil
	}
	if metric == "clicks" {
		for _, c := range clicks {
			if i := d.index(c.at); i >= 0 {
				points = append(points, point{key: keyOf(c.campaign, c.project, c.publisher), i: i, v: 1})
			}
		}
	} else {
		for _, o := range orders {
			pub := uuid.Nil
			if o.publisher.Valid {
				pub = uuid.UUID(o.publisher.Bytes)
			}
			at := o.created
			v := 1.0
			switch metric {
			case "approved", "commission", "sale":
				if !isApproved(o.status) || (metric == "commission" && !o.publisher.Valid) {
					continue
				}
				if metric == "commission" {
					v = float64(o.commission)
				} else if metric == "sale" {
					v = float64(o.sale)
				}
			}
			if i := d.index(at); i >= 0 {
				points = append(points, point{key: keyOf(o.campaign, o.project, pub), st: o.status, i: i, v: v})
			}
		}
	}
	out := []dashSeries{}
	switch group {
	case "status":
		by := map[string][]float64{}
		for _, p := range points {
			if by[p.st] == nil {
				by[p.st] = make([]float64, n)
			}
			by[p.st][p.i] += p.v
		}
		for _, st := range dashStatusOrder {
			if v, ok := by[st]; ok {
				out = append(out, dashSeries{Key: st, Label: st, Values: v, Total: sumOf(v)})
			}
		}
	case "campaign", "project", "member":
		groups, totals := map[uuid.UUID][]float64{}, map[uuid.UUID]float64{}
		for _, p := range points {
			if groups[p.key] == nil {
				groups[p.key] = make([]float64, n)
			}
			groups[p.key][p.i] += p.v
			totals[p.key] += p.v
		}
		out = topSeries(groups, totals, s.dashNames(ctx, tenant, group), 5, n)
	default:
		v := make([]float64, n)
		for _, p := range points {
			v[p.i] += p.v
		}
		out = append(out, dashSeries{Key: "all", Label: "", Values: v, Total: sumOf(v)})
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"buckets": bucketText(d), "hourly": d.hourly, "series": out})
}
