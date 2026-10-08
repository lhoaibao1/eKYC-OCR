package server

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestDashRangeAndCount(t *testing.T) {
	loc := vnLocation()
	d := parseDashRange(httptest.NewRequest("GET", "/?from=2026-10-01&to=2026-10-07", nil))
	if d.hourly || len(d.buckets) != 7 || !d.start.Equal(time.Date(2026, 10, 1, 0, 0, 0, 0, loc)) {
		t.Fatalf("7 days: hourly=%v buckets=%d start=%v", d.hourly, len(d.buckets), d.start)
	}
	if p := d.previous(); !p.start.Equal(time.Date(2026, 9, 24, 0, 0, 0, 0, loc)) || !p.end.Equal(d.start) {
		t.Fatalf("previous %v – %v", p.start, p.end)
	}
	one := parseDashRange(httptest.NewRequest("GET", "/?from=2026-10-07&to=2026-10-07", nil))
	if !one.hourly || len(one.buckets) != 24 {
		t.Fatalf("one day: hourly=%v buckets=%d", one.hourly, len(one.buckets))
	}
	if h := parseDashRange(httptest.NewRequest("GET", "/?range=24h", nil)); !h.hourly || len(h.buckets) != 24 {
		t.Fatalf("24h: %v %d", h.hourly, len(h.buckets))
	}

	at := func(day, hour int) time.Time { return time.Date(2026, 10, day, hour, 30, 0, 0, loc) }
	approvedAt := at(3, 23) // the partner's approval / reconciliation time is not used: orders count on the day they came in
	member := pgtype.UUID{Bytes: uuid.New(), Valid: true}
	orders := []dashOrder{
		{status: "approved", commission: 100, sale: 1000, created: at(1, 23), approved: &approvedAt, publisher: member}, // 23:30 VN is still the 1st
		{status: "approved", commission: 70, sale: 500, created: at(2, 9)},                                              // nobody's: no commission
		{status: "rejected", created: at(1, 10)},
		{status: "pending", created: at(2, 0)},
		{status: "approved", commission: 50, created: at(9, 1), approved: ptrTime(at(9, 2))}, // outside the range
	}
	clicks := []dashClick{{at: at(1, 1).UTC()}, {at: at(7, 23)}, {at: at(8, 0)}}
	tot, series := dashCount(d, orders, clicks)
	if tot.Clicks != 2 || tot.Orders != 4 || tot.Approved != 2 || tot.Commission != 100 || tot.Sale != 1500 {
		t.Fatalf("totals %+v", tot)
	}
	if tot.ApprovalRate == nil || int(*tot.ApprovalRate) != 66 {
		t.Fatalf("approval rate %v (2 approved of 3 decided)", tot.ApprovalRate)
	}
	if series["approved"][0] != 1 || series["commission"][0] != 100 || series["commission"][1] != 0 || series["approved"][1] != 1 || series["orders"][0] != 2 || series["clicks"][6] != 1 {
		t.Fatalf("series %v", series)
	}

	groups := map[uuid.UUID][]float64{}
	totals := map[uuid.UUID]float64{}
	for i := 0; i < 7; i++ {
		id := uuid.New()
		groups[id] = []float64{float64(i + 1)}
		totals[id] = float64(i + 1)
	}
	top := topSeries(groups, totals, map[uuid.UUID]string{}, 5, 1)
	if len(top) != 6 || top[0].Total != 7 || top[5].Label != "Khác" || top[5].Total != 3 {
		t.Fatalf("top %+v", top)
	}
}

func ptrTime(t time.Time) *time.Time { return &t }
