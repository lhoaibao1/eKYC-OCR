package server

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
)

// owner, 2026-11-18: Dinos (a Partner) got no postback — AccessTrade TinVay returns the member code but not our click
// id (aff_sub), so orders had a member and no click, and the Partner's {sub1} came out empty. The member's own click
// at the partner's click_time is attached, on new orders and on orders already in the HUB.
func TestImportAttachesMembersClickByClickTime(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	ctx := context.Background()
	adv, project, camp, pub, other := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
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
		_, _ = s.pool.Exec(ctx, `DELETE FROM clicks WHERE campaign_id=$1`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM campaigns WHERE id=$1`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM projects WHERE id=$1`, project)
		_, _ = s.pool.Exec(ctx, `DELETE FROM advertisers WHERE id=$1`, adv)
		_, _ = s.pool.Exec(ctx, `DELETE FROM publishers WHERE id IN ($1,$2)`, pub, other)
	})
	exec(`INSERT INTO advertisers(id,tenant_id,name,status,integration_status) VALUES($1,$2,'Near test','active','unconfigured')`, adv, tenant)
	exec(`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,'Near test','active')`, project, tenant, adv)
	exec(`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission) VALUES($1,$2,$3,'Near test',$4,'active','https://example.test',$5,'open','{"advertiser":{"model":"percent","rate_bps":200},"publisher":{"model":"percent","rate_bps":100}}')`, camp, tenant, project, camp.String(), hashToken(camp.String()))
	for _, p := range []uuid.UUID{pub, other} {
		exec(`INSERT INTO publishers(id,tenant_id,name,email,status) VALUES($1,$2,'Near test',$3,'approved')`, p, tenant, p.String()+"@example.test")
	}
	click := func(p uuid.UUID, at time.Time, sub1 string) uuid.UUID {
		id := uuid.New()
		exec(`INSERT INTO clicks (id, public_id, tenant_id, tracking_link_id, publisher_id, campaign_id, project_id, occurred_at, destination, sub1) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'https://example.test',$9)`,
			id, "clk_n"+uuid.NewString()[:12], tenant, uuid.New(), p, camp, project, at, sub1)
		return id
	}
	at := time.Date(2026, 11, 18, 0, 31, 24, 0, vnLocation())
	click(other, at, "someone-else") // another member at the same second never gives their click
	click(pub, at.Add(-50*time.Second), "dinos-old")
	mine := click(pub, at, "dinos-123")
	codes := map[string]uuid.UUID{"RD9001": pub}
	cfg := partnerSyncConfig{MemberSub: "sub1"}
	row := func(order, clickTime string) atTransaction {
		return atTransaction{"transaction_id": order, "conversion_id": order, "status": json.Number("1"), "is_confirmed": json.Number("1"), "transaction_value": json.Number("10000000"),
			"commission": json.Number("200000"), "transaction_time": "2026-11-18T00:45:28", "time_zone": "+00:00", "click_time": clickTime,
			"_extra": map[string]any{"sub_params": map[string]any{"sub1": "RD9001"}}}
	}
	clickOf := func(order string) uuid.UUID {
		t.Helper()
		var c *uuid.UUID
		if err := s.pool.QueryRow(ctx, `SELECT click_id FROM conversions WHERE campaign_id=$1 AND external_order_id=$2`, camp, "at:"+order).Scan(&c); err != nil {
			t.Fatal(err)
		}
		if c == nil {
			return uuid.Nil
		}
		return *c
	}
	// New order: the member's click nearest the partner's click time (00:31:26 VN).
	if _, _, err := s.importTransaction(ctx, tenant, camp, cfg, row("N1", "2026-11-18T00:31:26"), codes); err != nil {
		t.Fatal(err)
	}
	if got := clickOf("N1"); got != mine {
		t.Fatalf("new order click %v, want %v", got, mine)
	}
	// An order already in the HUB without a click gets it on the next sync, as an update.
	if _, _, err := s.importTransaction(ctx, tenant, camp, cfg, row("N2", ""), codes); err != nil {
		t.Fatal(err)
	}
	if got := clickOf("N2"); got != uuid.Nil {
		t.Fatalf("no click time, still a click: %v", got)
	}
	outcome, _, err := s.importTransaction(ctx, tenant, camp, cfg, row("N2", "2026-11-18T00:31:25"), codes)
	if err != nil || outcome != "updated" || clickOf("N2") != mine {
		t.Fatalf("existing order: %s %v click %v", outcome, err, clickOf("N2"))
	}
	// Nothing near the click time: no click.
	if _, _, err := s.importTransaction(ctx, tenant, camp, cfg, row("N3", "2026-11-18T09:00:00"), codes); err != nil {
		t.Fatal(err)
	}
	if got := clickOf("N3"); got != uuid.Nil {
		t.Fatalf("far click time: %v", got)
	}
}

// owner, 2026-12-13: Tinvay order 501621459 came back with no member and no click. The member had clicked the old
// TINVAY link, the order returned under TINVAY-CPS2 and both are the same AccessTrade deep link, so the click time was
// only looked up in CPS2. The click on a campaign with the same deep link now counts — and only then: another deep
// link, or a shared Scaleo /click, never does.
func TestImportFindsMemberByClickOnSameDeepLinkCampaign(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	ctx := context.Background()
	adv, project, camp, old, otherLink, scaleoA, scaleoB, pub := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	all := []uuid.UUID{camp, old, otherLink, scaleoA, scaleoB}
	t.Cleanup(func() {
		for _, c := range all {
			_, _ = s.pool.Exec(ctx, `DELETE FROM ledger_entries WHERE conversion_id IN (SELECT id FROM conversions WHERE campaign_id=$1)`, c)
			_, _ = s.pool.Exec(ctx, `DELETE FROM earnings WHERE conversion_id IN (SELECT id FROM conversions WHERE campaign_id=$1)`, c)
			_, _ = s.pool.Exec(ctx, `DELETE FROM conversions WHERE campaign_id=$1`, c)
			_, _ = s.pool.Exec(ctx, `DELETE FROM clicks WHERE campaign_id=$1`, c)
			_, _ = s.pool.Exec(ctx, `DELETE FROM campaigns WHERE id=$1`, c)
		}
		_, _ = s.pool.Exec(ctx, `DELETE FROM projects WHERE id=$1`, project)
		_, _ = s.pool.Exec(ctx, `DELETE FROM advertisers WHERE id=$1`, adv)
		_, _ = s.pool.Exec(ctx, `DELETE FROM publishers WHERE id=$1`, pub)
	})
	exec(`INSERT INTO advertisers(id,tenant_id,name,status,integration_status) VALUES($1,$2,'Link test','active','unconfigured')`, adv, tenant)
	exec(`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,'Link test','active')`, project, tenant, adv)
	exec(`INSERT INTO publishers(id,tenant_id,name,email,status) VALUES($1,$2,'Link test',$3,'approved')`, pub, tenant, pub.String()+"@example.test")
	mk := func(id uuid.UUID, url string) {
		exec(`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission) VALUES($1,$2,$3,'Link test',$4,'active',$5,$6,'open','{"advertiser":{"model":"percent","rate_bps":200},"publisher":{"model":"percent","rate_bps":100}}')`,
			id, tenant, project, id.String(), url, hashToken(id.String()))
	}
	deep := "https://go.isclix.com/deep_link/v6/111/222"
	mk(camp, deep+"?sub4=oneatweb&aff_sub={click_id}")
	mk(old, deep+"?sub4=oneatweb&Subid={sub1}")
	mk(otherLink, "https://go.isclix.com/deep_link/v6/111/333?sub4=oneatweb")
	mk(scaleoA, "https://go.dinos.click/click?a=1&o=1&aff_click_id={click_id}")
	mk(scaleoB, "https://go.dinos.click/click?a=1&o=2&aff_click_id={click_id}")
	click := func(c uuid.UUID, at time.Time) uuid.UUID {
		id := uuid.New()
		exec(`INSERT INTO clicks (id, public_id, tenant_id, tracking_link_id, publisher_id, campaign_id, project_id, occurred_at, destination) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'https://example.test')`,
			id, "clk_l"+uuid.NewString()[:12], tenant, uuid.New(), pub, c, project, at)
		return id
	}
	if got := s.sameLinkCampaigns(ctx, tenant, camp); len(got) != 2 {
		t.Fatalf("same deep link: %v, want camp + old only", got)
	}
	if got := s.sameLinkCampaigns(ctx, tenant, scaleoA); len(got) != 1 {
		t.Fatalf("Scaleo offers share /click but not a campaign: %v", got)
	}
	t1 := time.Date(2026, 12, 13, 18, 6, 11, 0, vnLocation())
	mine := click(old, t1)                  // the click, on the old campaign
	click(otherLink, t1.Add(2*time.Second)) // another deep link: ignored
	if got := s.memberByClickTime(ctx, tenant, camp, "2026-12-13T18:06:14"); got != pub {
		t.Fatalf("member by click on the same deep link: %v", got)
	}
	if got := s.clickNear(ctx, tenant, camp, pub, "2026-12-13T18:06:14"); got != mine {
		t.Fatalf("click on the old campaign: %v, want %v", got, mine)
	}
	// A click only on another deep link, or on another Scaleo offer, names nobody.
	only := time.Date(2026, 12, 13, 20, 0, 0, 0, vnLocation())
	click(otherLink, only)
	click(scaleoB, only)
	if got := s.memberByClickTime(ctx, tenant, camp, "2026-12-13T20:00:01"); got != uuid.Nil {
		t.Fatalf("other deep link: %v", got)
	}
	if got := s.memberByClickTime(ctx, tenant, scaleoA, "2026-12-13T20:00:01"); got != uuid.Nil {
		t.Fatalf("other Scaleo offer: %v", got)
	}
}
