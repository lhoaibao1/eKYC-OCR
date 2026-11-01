package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"testing"

	"github.com/google/uuid"

	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Tích hợp → Thử postback runs the real postback steps and rolls them back: no order, no postback event; the same
// postback sent for real records both.
func TestPostbackDryRunWritesNothing(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	ctx := context.Background()
	var b [4]byte
	_, _ = rand.Read(b[:])
	tag := hex.EncodeToString(b[:])
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	adv, project, campID := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO advertisers(id,tenant_id,name,status,integration_status) VALUES($1,$2,$3,'active','unconfigured')`, adv, tenant, "Dry "+tag)
	exec(`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,$4,'active')`, project, tenant, adv, "Dry "+tag)
	exec(`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission) VALUES($1,$2,$3,$4,$5,'active','https://example.test',$6,'open','{"advertiser":{"model":"fixed","fixed_minor":200000},"publisher":{"model":"fixed","fixed_minor":50000}}')`, campID, tenant, project, "Dry "+tag, "DRY"+tag, hashToken(campID.String()))
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM postback_events WHERE campaign_id=$1`, campID)
		_, _ = s.pool.Exec(ctx, `DELETE FROM conversions WHERE campaign_id=$1`, campID)
		_, _ = s.pool.Exec(ctx, `DELETE FROM campaigns WHERE id=$1`, campID)
		_, _ = s.pool.Exec(ctx, `DELETE FROM projects WHERE id=$1`, project)
		_, _ = s.pool.Exec(ctx, `DELETE FROM advertisers WHERE id=$1`, adv)
	})
	c, err := s.q.GetCampaign(ctx, dbgen.GetCampaignParams{ID: campID, TenantID: tenant})
	if err != nil {
		t.Fatal(err)
	}
	camp := dbgen.GetCampaignByTokenHashRow(c)
	payload := map[string]string{"external_order_id": "DRY-" + tag, "status": "pending", "sale_amount": "1500000"}
	count := func() (orders, events int) {
		_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM conversions WHERE campaign_id=$1`, campID).Scan(&orders)
		_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM postback_events WHERE campaign_id=$1`, campID).Scan(&events)
		return
	}
	out, err := s.ingestPostback(withDryRun(ctx), camp, payload, "{}")
	if err != nil {
		t.Fatal(err)
	}
	if out.invalid || out.aerr != nil || out.norm.ExternalOrderID != "DRY-"+tag || out.norm.Status != "pending" || out.norm.SaleAmount != 1500000 {
		t.Fatalf("dry run outcome %+v", out)
	}
	if o, e := count(); o != 0 || e != 0 {
		t.Fatalf("dry run left %d orders, %d events", o, e)
	}
	// An unfilled macro (the partner's test button) is also left unrecorded in a dry run.
	if out, err := s.ingestPostback(withDryRun(ctx), camp, map[string]string{"external_order_id": "{transaction_id}", "status": "{status}"}, "{}"); err != nil || !out.test {
		t.Fatalf("macro dry run %+v %v", out, err)
	}
	if o, e := count(); o != 0 || e != 0 {
		t.Fatalf("macro dry run left %d orders, %d events", o, e)
	}
	if _, err := s.ingestPostback(ctx, camp, payload, "{}"); err != nil {
		t.Fatal(err)
	}
	if o, e := count(); o != 1 || e != 1 {
		t.Fatalf("real postback recorded %d orders, %d events; want 1, 1", o, e)
	}
}
