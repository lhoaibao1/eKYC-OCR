package server

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestRefererSource(t *testing.T) {
	for in, want := range map[string]string{
		"":                                   "",
		"https://l.facebook.com/l.php?u=x":   "facebook.com",
		"https://m.facebook.com/story":       "facebook.com",
		"https://www.google.com/":            "google.com",
		"https://zalo.me/g/abc":              "zalo.me",
		"android-app://com.facebook.katana/": "com.facebook.katana",
	} {
		if got := refererSource(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// owner, 2026-11-18: Báo cáo Click / Báo cáo nguồn — each click with its subs, UTM and the order it led to.
func TestReadClicksWithOrders(t *testing.T) {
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
		_, _ = s.pool.Exec(ctx, `DELETE FROM conversions WHERE campaign_id=$1`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM clicks WHERE campaign_id=$1`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM campaigns WHERE id=$1`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM projects WHERE id=$1`, project)
		_, _ = s.pool.Exec(ctx, `DELETE FROM advertisers WHERE id=$1`, adv)
		_, _ = s.pool.Exec(ctx, `DELETE FROM publishers WHERE id=$1`, pub)
	})
	exec(`INSERT INTO advertisers(id,tenant_id,name,status,integration_status) VALUES($1,$2,'Src test','active','unconfigured')`, adv, tenant)
	exec(`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,'Src test','active')`, project, tenant, adv)
	exec(`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission) VALUES($1,$2,$3,'Src test',$4,'active','https://example.test',$5,'open','{}')`, camp, tenant, project, camp.String(), hashToken(camp.String()))
	exec(`INSERT INTO publishers(id,tenant_id,name,email,status) VALUES($1,$2,'Src test',$3,'approved')`, pub, tenant, pub.String()+"@example.test")
	now := time.Now()
	click := func(utm, sub1, ref string, at time.Time) uuid.UUID {
		id := uuid.New()
		exec(`INSERT INTO clicks (id, public_id, tenant_id, tracking_link_id, publisher_id, campaign_id, project_id, occurred_at, destination, utm_source, sub1, referer, ip) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'https://example.test',$9,$10,$11,'1.2.3.4')`,
			id, "clk_s"+uuid.NewString()[:12], tenant, uuid.New(), pub, camp, project, at, utm, sub1, ref)
		return id
	}
	fb := click("facebook", "ads-1", "https://l.facebook.com/x", now.Add(-time.Hour))
	click("facebook", "ads-2", "", now.Add(-2*time.Hour))
	click("tiktok", "", "", now.Add(-48*time.Hour))
	exec(`INSERT INTO conversions(tenant_id,campaign_id,project_id,publisher_id,click_id,external_order_id,status,sale_amount,advertiser_payout,publisher_commission,network_revenue) VALUES($1,$2,$3,$4,$5,'at:SRC-1','approved',1000,100,40,60)`, tenant, camp, project, pub, fb)
	all := dataScope{All: true}
	rows, err := s.readClicks(ctx, tenant, all, nil, nil, nil, &camp, 100)
	if err != nil || len(rows) != 3 {
		t.Fatalf("clicks: %d %v", len(rows), err)
	}
	if rows[0].Order != "SRC-1" || rows[0].OrderStatus != "approved" || rows[0].Commission != 40 || rows[0].Sub1 != "ads-1" || refererSource(rows[0].Referer) != "facebook.com" {
		t.Fatalf("newest click: %+v", rows[0])
	}
	from := now.Add(-24 * time.Hour)
	recent, err := s.readClicks(ctx, tenant, all, nil, &from, nil, &camp, 100)
	if err != nil || len(recent) != 2 {
		t.Fatalf("date filter: %d %v", len(recent), err)
	}
	other := uuid.New()
	if none, _ := s.readClicks(ctx, tenant, all, &other, nil, nil, &camp, 100); len(none) != 0 {
		t.Fatalf("another member's filter: %d", len(none))
	}
	if mine, _ := s.readClicks(ctx, tenant, dataScope{Publishers: map[uuid.UUID]bool{other: true}}, nil, nil, nil, &camp, 100); len(mine) != 0 {
		t.Fatalf("out of scope: %d", len(mine))
	}
}
