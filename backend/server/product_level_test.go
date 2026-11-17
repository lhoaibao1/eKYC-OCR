package server

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/3rdvn/affiliate-saas/backend/internal/commission"
)

// owner, 2026-11-16: VPBank UPL — the order value typed in Đối soát left the member's commission at 0, and the
// commission did not follow the product (Sản phẩm = event_id → ETB / NTB) although the campaign's table has a row per
// product. Prod pays by Excel (auto earnings off), so the order's commission number itself must follow.
func TestProductLevelValueEditReprice(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	if s.autoEarnings(ctx, tenant) {
		t.Skip("test tenant books earnings; this covers the Excel (auto earnings off) path")
	}
	tag := uuid.NewString()[:8]
	adv, project, camp, pub := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	slug := "PL" + tag
	exec(`INSERT INTO advertisers(id,tenant_id,name,status,integration_status) VALUES($1,$2,$3,'active','unconfigured')`, adv, tenant, "Level "+tag)
	exec(`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,$4,'active')`, project, tenant, adv, "Level "+tag)
	exec(`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission) VALUES($1,$2,$3,$4,$5,'active','https://example.test',$6,'open','{"advertiser":{"model":"percent","rate_bps":287},"publisher":{"model":"fixed"}}')`, camp, tenant, project, "Level "+tag, slug, hashToken(camp.String()))
	exec(`INSERT INTO publishers(id,tenant_id,name,email,status) VALUES($1,$2,'Level test',$3,'approved')`, pub, tenant, pub.String()+"@example.test")
	if err := s.lite.ensureOffer(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.lite.db.ExecContext(ctx, `INSERT INTO campaign_offer(campaign_id, tenant_id, commission_table) VALUES(?,?,?)`, camp.String(), tenant.String(),
		`[{"label":"NTB","kind":"percent","rate_bps":200},{"label":"ETB","kind":"percent","rate_bps":160}]`); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(projectConfigDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfgFile := filepath.Join(projectConfigDir, slug+".json")
	if err := os.WriteFile(cfgFile, []byte(`{"code":"`+slug+`","report":"orders","lead_fields":{"product":"event_id"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	projectConfigs.Lock()
	projectConfigs.byCode, projectConfigs.stamp = nil, ""
	projectConfigs.Unlock()
	t.Cleanup(func() {
		_ = os.Remove(cfgFile)
		_, _ = s.lite.db.Exec(`DELETE FROM campaign_offer WHERE campaign_id = ?`, camp.String())
		_, _ = s.pool.Exec(ctx, `DELETE FROM conversions WHERE campaign_id=$1`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM campaigns WHERE id=$1`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM projects WHERE id=$1`, project)
		_, _ = s.pool.Exec(ctx, `DELETE FROM advertisers WHERE id=$1`, adv)
		_, _ = s.pool.Exec(ctx, `DELETE FROM publishers WHERE id=$1`, pub)
	})
	order := func(ext, product string) uuid.UUID {
		var id uuid.UUID
		if err := s.pool.QueryRow(ctx, `INSERT INTO conversions(tenant_id,campaign_id,project_id,publisher_id,external_order_id,status,sale_amount,advertiser_payout,publisher_commission,network_revenue,metadata)
VALUES($1,$2,$3,$4,$5,'approved',0,1336500,0,1336500,$6) RETURNING id`, tenant, camp, project, pub, ext, `{"params":{"event_id":"`+product+`","_orig_event_id":"x"}}`).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	etb, ntb := order("E-"+tag, "ETB"), order("N-"+tag, "NTB")
	spec, err := commission.Parse(`{"advertiser":{"model":"percent","rate_bps":287},"publisher":{"model":"fixed"}}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []uuid.UUID{etb, ntb} {
		// What Đối soát → Sửa case writes for a new order value, then the reprice it asks for.
		exec(`UPDATE conversions SET sale_amount = 55000000 WHERE id = $1`, id)
		if _, err := s.repriceOrder(ctx, tenant, camp, project, spec, id); err != nil {
			t.Fatal(err)
		}
	}
	for id, want := range map[uuid.UUID]int64{etb: 880000, ntb: 1100000} {
		var own int64
		if err := s.pool.QueryRow(ctx, `SELECT publisher_commission FROM conversions WHERE id=$1`, id).Scan(&own); err != nil {
			t.Fatal(err)
		}
		if own != want {
			t.Errorf("order %v: commission %d, want %d", id, own, want)
		}
	}
	// Đối soát report columns: the whole commission by who gets it, at the order's own level.
	b := s.reconcileBonus(ctx, tenant)(project, camp, pub, 55000000, 0, `{"params":{"event_id":"ETB"}}`)
	if b["level"] != "ETB" || b["pub_bonus"] != int64(880000) || b["bonus_total"] != int64(880000) {
		t.Errorf("reconcile bonus: %v", b)
	}
}
