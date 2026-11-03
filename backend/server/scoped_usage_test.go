package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

// The scoped home-page numbers (surface_http.go writeScopedUsage) now come from SQL; they must equal the old way —
// load everything, count what is in reach — on whatever the test database holds.
func TestScopedUsageMatchesCountingInGo(t *testing.T) {
	f := newSettleFixture(t) // a member of its own: its orders are the only ones in its scope
	s, tenant := f.s, f.tenant
	ctx := context.Background()
	var camp, project uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT id, project_id, tenant_id FROM campaigns ORDER BY created_at LIMIT 1`).Scan(&camp, &project, &tenant); err != nil {
		t.Skip("test database has no campaign")
	}
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM earnings WHERE publisher_id = $1`, f.pub)
		_, _ = s.pool.Exec(ctx, `DELETE FROM conversions WHERE publisher_id = $1`, f.pub)
	})
	for i, st := range []string{"approved", "approved", "pending", "paid"} {
		var conv uuid.UUID
		if err := s.pool.QueryRow(ctx, `INSERT INTO conversions (tenant_id, campaign_id, project_id, publisher_id, external_order_id, status, sale_amount, advertiser_payout, publisher_commission, network_revenue)
VALUES ($1, $2, $3, $4, $5, $6, 1000, 100, 50, 50) RETURNING id`, tenant, camp, project, f.pub, "scoped-"+uuid.NewString(), st).Scan(&conv); err != nil {
			t.Fatal(err)
		}
		es := "payable"
		if i == 3 {
			es = "settled"
		}
		if _, err := s.pool.Exec(ctx, `INSERT INTO earnings (tenant_id, conversion_id, publisher_id, amount, status) VALUES ($1, $2, $3, 50, $4)`, tenant, conv, f.pub, es); err != nil {
			t.Fatal(err)
		}
	}
	scope := dataScope{Publishers: map[uuid.UUID]bool{f.pub: true}}
	var clicks, conv, approved, pending, paid, payable, settled int64
	cl, _ := s.q.ListClicks(ctx, tenant)
	for _, c := range cl {
		if scope.Click(c.PublisherID, c.CampaignID) {
			clicks++
		}
	}
	cs, _ := s.q.ListConversions(ctx, tenant)
	for _, c := range cs {
		if !scope.Order(c.PublisherID, c.ProjectID) {
			continue
		}
		conv++
		switch c.Status {
		case "approved":
			approved++
		case "pending":
			pending++
		case "paid":
			paid++
		}
	}
	es, _ := s.q.ListEarnings(ctx, tenant)
	for _, e := range es {
		if scope.Publisher(e.PublisherID) {
			switch e.Status {
			case "payable":
				payable += e.Amount
			case "settled":
				settled += e.Amount
			}
		}
	}
	if conv != 4 || approved != 2 || pending != 1 || paid != 1 || payable != 150 || settled != 50 {
		t.Fatalf("fixture not as built: conv=%d approved=%d pending=%d paid=%d payable=%d settled=%d", conv, approved, pending, paid, payable, settled)
	}
	w := httptest.NewRecorder()
	s.writeScopedUsage(w, httptest.NewRequest("GET", "/", nil), tenant, scope)
	var out struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	got := func(k string) int64 { v, _ := out.Data[k].(float64); return int64(v) }
	for k, want := range map[string]int64{"clicks": clicks, "conversions": conv, "approved": approved, "pending": pending, "paid": paid, "payable_minor": payable, "paid_minor": settled} {
		if got(k) != want {
			t.Errorf("%s = %d, counting in Go gives %d", k, got(k), want)
		}
	}
}
