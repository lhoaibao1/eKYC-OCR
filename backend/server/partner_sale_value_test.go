package server

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// owner, 2026-11-18: a Partner answering 200 with an error body is not a delivery.
func TestPartnerRefused(t *testing.T) {
	for body, want := range map[string]bool{
		`{"status":"error","message":"Undefined array key 0"}`: true,
		`{"status":"FAILED"}`:                   true,
		`{"success":false,"error":"bad click"}`: true,
		`{"status":"success"}`:                  false,
		`{"status":1}`:                          false,
		`OK`:                                    false,
		``:                                      false,
	} {
		if got := partnerRefused([]byte(body)) != ""; got != want {
			t.Errorf("%s: refused=%v, want %v", body, got, want)
		}
	}
	if got := partnerRefused([]byte(`{"status":"error","message":"Undefined array key 0"}`)); got != "đối tác báo lỗi: Undefined array key 0" {
		t.Errorf("reason: %q", got)
	}
}

// owner, 2026-11-18: Permate fills {sale_value} (số tiền giải ngân) — 0 until it knows. A value typed in Đối soát
// stays whatever the partner sends; the partner's figure only fills an order without one.
func TestImportKeepsKnownSaleWhenPartnerSendsNone(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	ctx := context.Background()
	adv, project, camp, pub := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM ledger_entries WHERE conversion_id IN (SELECT id FROM conversions WHERE campaign_id=$1)`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM earnings WHERE conversion_id IN (SELECT id FROM conversions WHERE campaign_id=$1)`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM conversions WHERE campaign_id=$1`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM campaigns WHERE id=$1`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM projects WHERE id=$1`, project)
		_, _ = s.pool.Exec(ctx, `DELETE FROM advertisers WHERE id=$1`, adv)
		_, _ = s.pool.Exec(ctx, `DELETE FROM publishers WHERE id=$1`, pub)
	})
	exec(`INSERT INTO advertisers(id,tenant_id,name,status,integration_status) VALUES($1,$2,'Sale test','active','unconfigured')`, adv, tenant)
	exec(`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,'Sale test','active')`, project, tenant, adv)
	exec(`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission) VALUES($1,$2,$3,'Sale test',$4,'active','https://example.test',$5,'open','{"advertiser":{"model":"percent","rate_bps":287},"publisher":{"model":"percent","rate_bps":100}}')`, camp, tenant, project, camp.String(), hashToken(camp.String()))
	exec(`INSERT INTO publishers(id,tenant_id,name,email,status) VALUES($1,$2,'Sale test',$3,'approved')`, pub, tenant, pub.String()+"@example.test")
	codes := map[string]uuid.UUID{"RD9002": pub}
	cfg := partnerSyncConfig{MemberSub: "var3", Source: "json"}
	row := func(sale int64, unknown bool) atTransaction {
		r := atTransaction{"transaction_id": "SV1", "status": "1", "is_confirmed": "1", "transaction_value": sale, "commission": int64(1336500),
			"_params": map[string]string{"var3": "RD9002", "sale_value": "0.0"}}
		if unknown {
			r["_sale_unknown"] = true
		}
		return r
	}
	saleOf := func() int64 {
		var v int64
		if err := s.pool.QueryRow(ctx, `SELECT sale_amount FROM conversions WHERE campaign_id=$1 AND external_order_id='SV1'`, camp).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if _, _, err := s.importTransaction(ctx, tenant, camp, cfg, row(0, true), codes); err != nil {
		t.Fatal(err)
	}
	// The first value comes with the partner's latest payout for it (Permate: 10 000 000 / 243 000 where HUB still
	// had the payout of an earlier pull): both are taken.
	first := row(10000000, true)
	first["commission"] = int64(243000)
	if _, _, err := s.importTransaction(ctx, tenant, camp, cfg, first, codes); err != nil {
		t.Fatalf("first value with the partner's new payout: %v", err)
	}
	var payout int64
	if err := s.pool.QueryRow(ctx, `SELECT advertiser_payout FROM conversions WHERE campaign_id=$1 AND external_order_id='SV1'`, camp).Scan(&payout); err != nil || saleOf() != 10000000 || payout != 243000 {
		t.Fatalf("first value: value %d payout %d %v", saleOf(), payout, err)
	}
	exec(`UPDATE conversions SET sale_amount = 0, advertiser_payout = 1336500 WHERE campaign_id=$1 AND external_order_id='SV1'`, camp)
	// Typed in Đối soát.
	exec(`UPDATE conversions SET sale_amount = 55000000 WHERE campaign_id=$1 AND external_order_id='SV1'`, camp)
	if _, _, err := s.importTransaction(ctx, tenant, camp, cfg, row(0, true), codes); err != nil {
		t.Fatal(err)
	}
	if got := saleOf(); got != 55000000 {
		t.Fatalf("partner sent 0: value %d, want the typed 55000000 kept", got)
	}
	// A different figure from the partner never overwrites a value the order has.
	if _, _, err := s.importTransaction(ctx, tenant, camp, cfg, row(100000000, true), codes); err != nil {
		t.Fatal(err)
	}
	if got := saleOf(); got != 55000000 {
		t.Fatalf("partner sent 100000000: value %d, want the typed 55000000 kept", got)
	}
}
