package server

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

// FE: a lead from last week disbursed today counts as an order last week and an approval today; others stay on
// the day the order came in.
func TestDashApprovalDay(t *testing.T) {
	loc := vnLocation()
	today := time.Date(2026, 10, 23, 0, 0, 0, 0, loc)
	d := dashRange{start: today, end: today.Add(24 * time.Hour), buckets: []time.Time{today}}
	week := today.AddDate(0, 0, -7).Add(10 * time.Hour)
	noon := today.Add(12 * time.Hour)
	pub := pgtype.UUID{Valid: true}
	fe := dashOrder{publisher: pub, status: "approved", sale: 100, commission: 3, created: week, approved: &noon, byApproval: true}
	at := dashOrder{publisher: pub, status: "approved", sale: 50, commission: 2, created: week, approved: &noon}
	held := dashOrder{publisher: pub, status: "hold", biz: "da_duyet", created: noon}
	tot, _ := dashCount(d, []dashOrder{fe, at, held}, nil)
	if tot.Orders != 1 || tot.Approved != 2 || tot.Commission != 3 || tot.Sale != 100 || tot.ApprovalRate == nil || *tot.ApprovalRate != 100 {
		t.Fatalf("%+v", tot)
	}
}
