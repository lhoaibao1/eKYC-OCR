package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/3rdvn/affiliate-saas/backend/internal/integration"
)

// The AM's price is 100k; the AM gives the TeamLead 80k, the TeamLead gives the member 60k: member 60k, TL 20k,
// AM 20k. The admin's own price for the TeamLead (90k) does not count while their AM passes a rate down.
func TestSplitAmountsDownTheLine(t *testing.T) {
	am, tl, user := uuid.New(), uuid.New(), uuid.New()
	c := splitContext{
		managers: map[uuid.UUID]uuid.UUID{user: tl, tl: am},
		prices:   map[uuid.UUID]splitRate{am: {Kind: "fixed", Amount: 100000}, tl: {Kind: "fixed", Amount: 90000}},
		members:  map[uuid.UUID]splitRate{tl: {Kind: "fixed", Amount: 80000}, user: {Kind: "fixed", Amount: 60000}},
	}
	own, shares := c.amounts(splitLine(c.managers, user), 0)
	if own == nil || *own != 60000 {
		t.Fatalf("member gets %v, want 60000", own)
	}
	got := map[uuid.UUID]int64{}
	for _, s := range shares {
		got[s.Member] = s.Amount
	}
	if got[tl] != 20000 || got[am] != 20000 || len(got) != 2 {
		t.Fatalf("shares %v, want TL 20000 and AM 20000", got)
	}

	// Not set for the member yet: they get 0 and the TeamLead keeps all 80k.
	delete(c.members, user)
	own, shares = c.amounts(splitLine(c.managers, user), 0)
	if *own != 0 || len(shares) != 2 || shares[0].Amount != 80000 {
		t.Fatalf("unset member: own %d shares %v", *own, shares)
	}

	// A TeamLead with no AM above uses the admin's price for them.
	c.managers = map[uuid.UUID]uuid.UUID{user: tl}
	c.members = map[uuid.UUID]splitRate{user: {Kind: "fixed", Amount: 50000}}
	own, shares = c.amounts(splitLine(c.managers, user), 0)
	if *own != 50000 || len(shares) != 1 || shares[0].Member != tl || shares[0].Amount != 40000 {
		t.Fatalf("partner TL: own %d shares %v", *own, shares)
	}

	// A member with no priced manager keeps the campaign price, unless the admin gave them their own.
	c.managers = map[uuid.UUID]uuid.UUID{}
	if own, _ := c.amounts(splitLine(c.managers, user), 0); own != nil {
		t.Fatalf("no line: own %v, want campaign price", *own)
	}
	c.prices[user] = splitRate{Kind: "fixed", Amount: 70000}
	if own, shares := c.amounts(splitLine(c.managers, user), 0); own == nil || *own != 70000 || len(shares) != 0 {
		t.Fatalf("own price: %v %v", own, shares)
	}
}

// Percent rates are taken from the order value, and nobody passes down more than they get after a cut.
func TestSplitAmountsPercentAndCap(t *testing.T) {
	tl, user := uuid.New(), uuid.New()
	c := splitContext{
		managers: map[uuid.UUID]uuid.UUID{user: tl},
		prices:   map[uuid.UUID]splitRate{tl: {Kind: "percent", Amount: 300}},
		members:  map[uuid.UUID]splitRate{user: {Kind: "percent", Amount: 500}},
	}
	own, shares := c.amounts(splitLine(c.managers, user), 10_000_000)
	if *own != 300000 || len(shares) != 0 {
		t.Fatalf("capped: own %d shares %v", *own, shares)
	}
	c.members[user] = splitRate{Kind: "percent", Amount: 200}
	own, shares = c.amounts(splitLine(c.managers, user), 10_000_000)
	if *own != 200000 || len(shares) != 1 || shares[0].Amount != 100000 {
		t.Fatalf("2%% of 3%%: own %d shares %v", *own, shares)
	}
}

// An approved order under AM → TeamLead → member pays all three, and cancelling it takes all three back.
func TestSplitEarningsOnApproval(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	withAutoEarnings(t, s, tenant)
	ctx := context.Background()
	if err := s.lite.ensureFixedRoles(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	var slug string
	if err := s.pool.QueryRow(ctx, `SELECT slug FROM tenants WHERE id = $1`, tenant).Scan(&slug); err != nil {
		t.Fatal(err)
	}
	var b [4]byte
	_, _ = rand.Read(b[:])
	tag := hex.EncodeToString(b[:])
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	adv, project, camp := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO advertisers(id,tenant_id,name,status,integration_status) VALUES($1,$2,$3,'active','unconfigured')`, adv, tenant, "Split "+tag)
	exec(`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,$4,'active')`, project, tenant, adv, "Split "+tag)
	exec(`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission) VALUES($1,$2,$3,$4,$5,'active','https://example.test',$6,'open','{"advertiser":{"model":"fixed","fixed_minor":200000},"publisher":{"model":"fixed","fixed_minor":50000}}')`, camp, tenant, project, "Split "+tag, "SPLIT"+tag, hashToken(camp.String()))
	var pubs []uuid.UUID
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM ledger_entries WHERE conversion_id IN (SELECT id FROM conversions WHERE campaign_id=$1)`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM earnings WHERE conversion_id IN (SELECT id FROM conversions WHERE campaign_id=$1)`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM conversions WHERE campaign_id=$1`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM campaigns WHERE id=$1`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM projects WHERE id=$1`, project)
		_, _ = s.pool.Exec(ctx, `DELETE FROM advertisers WHERE id=$1`, adv)
		_, _ = s.lite.db.ExecContext(ctx, `DELETE FROM member_price WHERE campaign_id=?`, camp.String())
		_, _ = s.lite.db.ExecContext(ctx, `DELETE FROM member_rate WHERE campaign_id=?`, camp.String())
		for _, p := range pubs {
			_, _ = s.pool.Exec(ctx, `DELETE FROM publishers WHERE id=$1`, p)
		}
		_, _ = s.pool.Exec(ctx, `DELETE FROM audit_logs WHERE actor_user_id IN (SELECT id FROM users WHERE email LIKE $1)`, "%-"+tag+"@example.test")
		_, _ = s.pool.Exec(ctx, `DELETE FROM tenant_users WHERE user_id IN (SELECT id FROM users WHERE email LIKE $1)`, "%-"+tag+"@example.test")
		_, _ = s.pool.Exec(ctx, `DELETE FROM users WHERE email LIKE $1`, "%-"+tag+"@example.test")
	})
	mk := func(role, name string) (uuid.UUID, uuid.UUID) {
		n, _ := rand.Int(rand.Reader, big.NewInt(900000))
		code := fmt.Sprintf("RD99%06d", n.Int64()+100000)
		id, err := s.CreateMember(ctx, MemberInput{Tenant: slug, Name: name, Email: role + "-" + tag + "@example.test", Phone: "0912345678", Role: role, Code: code})
		if err != nil {
			t.Fatal(err)
		}
		pub := uuid.MustParse(id)
		pubs = append(pubs, pub)
		return pub, s.publisherMember(ctx, tenant, pub)
	}
	_, amM := mk("am", "AM Thử")
	tlP, tlM := mk("team_lead", "TL Thử")
	userP, userM := mk("publisher", "User Thử")
	if err := s.lite.SetManager(ctx, tenant, tlM, amM, "test"); err != nil {
		t.Fatal(err)
	}
	if err := s.lite.SetManager(ctx, tenant, userM, tlM, "test"); err != nil {
		t.Fatal(err)
	}
	if err := s.lite.ensureSplit(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.lite.db.ExecContext(ctx, `INSERT INTO member_price(tenant_id,campaign_id,tenant_user_id,kind,amount,updated_at) VALUES (?,?,?,'fixed',100000,0)`, tenant.String(), camp.String(), amM.String()); err != nil {
		t.Fatal(err)
	}
	for m, amount := range map[uuid.UUID]int64{tlM: 80000, userM: 60000} {
		if _, err := s.lite.db.ExecContext(ctx, `INSERT INTO member_rate(tenant_id,campaign_id,tenant_user_id,kind,amount,set_by,updated_at) VALUES (?,?,?,'fixed',?,'test',0)`, tenant.String(), camp.String(), m.String(), amount); err != nil {
			t.Fatal(err)
		}
	}
	// The member sees their own rate, not the campaign's 50 000.
	if r := s.ownRate(ctx, tenant, camp, userM, ""); r == nil || r.Amount != 60000 {
		t.Fatalf("member's own rate %v, want 60000", r)
	}
	if r := s.ownRate(ctx, tenant, camp, tlM, ""); r == nil || r.Amount != 80000 {
		t.Fatalf("TeamLead's rate %v, want 80000", r)
	}

	orderAs := func(ext, status string) error {
		row, err := s.campaignRow(ctx, tenant, camp)
		if err != nil {
			return err
		}
		tx, err := s.pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx)
		payout := int64(200000)
		if _, err := s.applyOrder(ctx, s.q.WithTx(tx), row, integration.Normalized{ExternalOrderID: ext, Status: status, AdvertiserPayout: &payout, PublisherID: userP.String()}); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	order := func(status string) error { return orderAs("SPLIT-"+tag, status) }
	if err := order("pending"); err != nil {
		t.Fatal(err)
	}
	if err := order("approved"); err != nil {
		t.Fatal(err)
	}
	earned := func() map[uuid.UUID]string {
		out := map[uuid.UUID]string{}
		rows, err := s.pool.Query(ctx, `SELECT e.publisher_id, e.kind, e.amount, e.status FROM earnings e JOIN conversions c ON c.id = e.conversion_id WHERE c.campaign_id = $1`, camp)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var p uuid.UUID
			var kind, status string
			var amount int64
			_ = rows.Scan(&p, &kind, &amount, &status)
			out[p] = fmt.Sprintf("%s %d %s", kind, amount, status)
		}
		return out
	}
	got := earned()
	amP := pubs[0]
	want := map[uuid.UUID]string{userP: "own 60000 payable", tlP: "share 20000 payable", amP: "share 20000 payable"}
	for p, w := range want {
		if got[p] != w {
			t.Fatalf("earnings %v, want %v", got, want)
		}
	}
	var commissionMinor, network int64
	_ = s.pool.QueryRow(ctx, `SELECT publisher_commission, network_revenue FROM conversions WHERE campaign_id=$1`, camp).Scan(&commissionMinor, &network)
	if commissionMinor != 60000 || network != 100000 {
		t.Fatalf("order commission %d network %d, want 60000 / 100000", commissionMinor, network)
	}
	if err := order("cancelled"); err != nil {
		t.Fatal(err)
	}
	got = earned()
	for p := range want {
		if !strings.HasSuffix(got[p], "reversed") {
			t.Fatalf("after cancelling: %v", got)
		}
	}
	var clawbacks int
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM ledger_entries l JOIN conversions c ON c.id = l.conversion_id WHERE c.campaign_id=$1 AND l.kind='clawback'`, camp).Scan(&clawbacks)
	if clawbacks != 3 {
		t.Fatalf("clawbacks %d, want 3", clawbacks)
	}
	// Rejected or cancelled orders keep their value but carry no money (owner, 2026-10-08).
	money := func(ext string) string {
		var sale, payout, own, net int64
		_ = s.pool.QueryRow(ctx, `SELECT sale_amount, advertiser_payout, publisher_commission, network_revenue FROM conversions WHERE campaign_id=$1 AND external_order_id=$2`, camp, ext).Scan(&sale, &payout, &own, &net)
		return fmt.Sprintf("%d/%d/%d", payout, own, net)
	}
	if m := money("SPLIT-" + tag); m != "0/0/0" {
		t.Fatalf("cancelled order money %s, want 0/0/0", m)
	}
	if err := orderAs("REJ-"+tag, "pending"); err != nil {
		t.Fatal(err)
	}
	if m := money("REJ-" + tag); m == "0/0/0" {
		t.Fatalf("pending order should show its expected commission, got %s", m)
	}
	if err := orderAs("REJ-"+tag, "rejected"); err != nil {
		t.Fatal(err)
	}
	if m := money("REJ-" + tag); m != "0/0/0" {
		t.Fatalf("rejected order money %s, want 0/0/0", m)
	}
	// Two pay parts (Lịch chi): a manager passes nobody more than they get in either part.
	if err := s.lite.SaveTenantSetting(ctx, tenant, payoutPlanKey(project), `{"first_bps":300,"first":"weekly","rest":"statement"}`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = s.lite.db.ExecContext(ctx, `DELETE FROM tenant_setting WHERE key = ?`, payoutPlanKey(project))
	})
	if _, err := s.lite.db.ExecContext(ctx, `UPDATE member_price SET first_amount = 70000 WHERE campaign_id = ? AND tenant_user_id = ?`, camp.String(), amM.String()); err != nil {
		t.Fatal(err)
	}
	f := func(v int64) *int64 { return &v }
	for _, c := range []struct {
		first int64
		ok    bool
	}{{75000, false}, {40000, false}, {50000, true}} {
		err := s.setMemberRate(ctx, tenant, camp, "", amM, tlM, amM, false, &splitRate{Kind: "fixed", Amount: 80000, First: f(c.first)})
		if (err == nil) != c.ok {
			t.Fatalf("TL kỳ 1 %d: %v", c.first, err)
		}
	}
	if r := s.lite.memberRates(ctx, tenant, camp, "")[tlM]; r.First == nil || *r.First != 50000 {
		t.Fatalf("kỳ 1 not stored: %+v", r)
	}
}

// Khoán hoa hồng by person: own price, a split under a priced manager (0 until set), or the campaign price.
func TestPricingFor(t *testing.T) {
	am, user, other := uuid.New(), uuid.New(), uuid.New()
	sc := splitContext{
		managers: map[uuid.UUID]uuid.UUID{user: am},
		prices:   map[uuid.UUID]splitRate{am: {Kind: "fixed", Amount: 100000}, user: {Kind: "fixed", Amount: 90000}},
		members:  map[uuid.UUID]splitRate{},
	}
	pl := pricingFor(sc, user, nil, nil)
	if pl.Source != "manager" || pl.ManagerRate.Amount != 100000 || pl.Effective.Amount != 0 {
		t.Fatalf("unset split: %+v", pl)
	}
	sc.members[user] = splitRate{Kind: "fixed", Amount: 70000}
	if pl = pricingFor(sc, user, nil, &splitRate{Kind: "fixed", Amount: 70000}); pl.Split.Amount != 70000 || pl.Effective.Amount != 70000 {
		t.Fatalf("split: %+v", pl)
	}
	if pl = pricingFor(sc, am, nil, nil); pl.Source != "price" || pl.Effective.Amount != 100000 {
		t.Fatalf("own price: %+v", pl)
	}
	if pl = pricingFor(sc, other, nil, nil); pl.Source != "" || pl.Effective != nil {
		t.Fatalf("no price: %+v", pl)
	}
}

// A level's own price wins over the price for every level (TinVay High / Medium / Low).
func TestSplitLevels(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	withAutoEarnings(t, s, tenant)
	ctx := context.Background()
	camp, member := uuid.New(), uuid.New()
	t.Cleanup(func() {
		_, _ = s.lite.db.ExecContext(ctx, `DELETE FROM member_price WHERE campaign_id = ?`, camp.String())
	})
	if err := s.lite.ensureSplit(ctx); err != nil {
		t.Fatal(err)
	}
	for lv, amount := range map[string]int64{"": 100, "High": 150} {
		if _, err := s.lite.db.ExecContext(ctx, `INSERT INTO member_price(tenant_id,campaign_id,tenant_user_id,level,kind,amount,updated_at) VALUES (?,?,?,?, 'percent', ?, 0)`, tenant.String(), camp.String(), member.String(), lv, amount); err != nil {
			t.Fatal(err)
		}
	}
	if got := s.lite.memberPrices(ctx, tenant, camp, "High")[member].Amount; got != 150 {
		t.Fatalf("High: %d, want 150", got)
	}
	if got := s.lite.memberPrices(ctx, tenant, camp, "Low")[member].Amount; got != 100 {
		t.Fatalf("Low falls back to every level: %d, want 100", got)
	}
	if got := metadataParams(`{"params":{"product_category":"High","n":2}}`)["product_category"]; got != "High" {
		t.Fatalf("metadata params: %q", got)
	}
}

// An order approved at the campaign price follows the prices set afterwards (owner, 2026-10-07: prices apply to
// every approved order, whenever it was approved), and the ledger records each change.
func TestRepriceApprovedOrders(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	withAutoEarnings(t, s, tenant)
	ctx := context.Background()
	if err := s.lite.ensureFixedRoles(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	var slug string
	if err := s.pool.QueryRow(ctx, `SELECT slug FROM tenants WHERE id = $1`, tenant).Scan(&slug); err != nil {
		t.Fatal(err)
	}
	var b [4]byte
	_, _ = rand.Read(b[:])
	tag := hex.EncodeToString(b[:])
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	adv, project, camp := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO advertisers(id,tenant_id,name,status,integration_status) VALUES($1,$2,$3,'active','unconfigured')`, adv, tenant, "Split "+tag)
	exec(`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,$4,'active')`, project, tenant, adv, "Split "+tag)
	exec(`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission) VALUES($1,$2,$3,$4,$5,'active','https://example.test',$6,'open','{"advertiser":{"model":"fixed","fixed_minor":200000},"publisher":{"model":"fixed","fixed_minor":50000}}')`, camp, tenant, project, "Split "+tag, "SPLIT"+tag, hashToken(camp.String()))
	var pubs []uuid.UUID
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM ledger_entries WHERE conversion_id IN (SELECT id FROM conversions WHERE campaign_id=$1)`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM earnings WHERE conversion_id IN (SELECT id FROM conversions WHERE campaign_id=$1)`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM conversions WHERE campaign_id=$1`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM campaigns WHERE id=$1`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM projects WHERE id=$1`, project)
		_, _ = s.pool.Exec(ctx, `DELETE FROM advertisers WHERE id=$1`, adv)
		_, _ = s.lite.db.ExecContext(ctx, `DELETE FROM member_price WHERE campaign_id=?`, camp.String())
		_, _ = s.lite.db.ExecContext(ctx, `DELETE FROM member_rate WHERE campaign_id=?`, camp.String())
		for _, p := range pubs {
			_, _ = s.pool.Exec(ctx, `DELETE FROM publishers WHERE id=$1`, p)
		}
		_, _ = s.pool.Exec(ctx, `DELETE FROM audit_logs WHERE actor_user_id IN (SELECT id FROM users WHERE email LIKE $1)`, "%-"+tag+"@example.test")
		_, _ = s.pool.Exec(ctx, `DELETE FROM tenant_users WHERE user_id IN (SELECT id FROM users WHERE email LIKE $1)`, "%-"+tag+"@example.test")
		_, _ = s.pool.Exec(ctx, `DELETE FROM users WHERE email LIKE $1`, "%-"+tag+"@example.test")
	})
	mk := func(role, name string) (uuid.UUID, uuid.UUID) {
		n, _ := rand.Int(rand.Reader, big.NewInt(900000))
		code := fmt.Sprintf("RD99%06d", n.Int64()+100000)
		id, err := s.CreateMember(ctx, MemberInput{Tenant: slug, Name: name, Email: role + "-" + tag + "@example.test", Phone: "0912345678", Role: role, Code: code})
		if err != nil {
			t.Fatal(err)
		}
		pub := uuid.MustParse(id)
		pubs = append(pubs, pub)
		return pub, s.publisherMember(ctx, tenant, pub)
	}
	_, amM := mk("am", "AM Thử")
	tlP, tlM := mk("team_lead", "TL Thử")
	userP, userM := mk("publisher", "User Thử")
	if err := s.lite.SetManager(ctx, tenant, tlM, amM, "test"); err != nil {
		t.Fatal(err)
	}
	if err := s.lite.SetManager(ctx, tenant, userM, tlM, "test"); err != nil {
		t.Fatal(err)
	}
	if err := s.lite.ensureSplit(ctx); err != nil {
		t.Fatal(err)
	}
	order := func(status string) error {
		row, err := s.campaignRow(ctx, tenant, camp)
		if err != nil {
			return err
		}
		tx, err := s.pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx)
		payout := int64(200000)
		if _, err := s.applyOrder(ctx, s.q.WithTx(tx), row, integration.Normalized{ExternalOrderID: "SPLIT-" + tag, Status: status, AdvertiserPayout: &payout, PublisherID: userP.String()}); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	if err := order("pending"); err != nil {
		t.Fatal(err)
	}
	if err := order("approved"); err != nil {
		t.Fatal(err)
	}
	var before int64
	_ = s.pool.QueryRow(ctx, `SELECT e.amount FROM earnings e JOIN conversions c ON c.id = e.conversion_id WHERE c.campaign_id = $1`, camp).Scan(&before)
	if before != 50000 {
		t.Fatalf("approved at the campaign price: %d, want 50000", before)
	}
	if _, err := s.lite.db.ExecContext(ctx, `INSERT INTO member_price(tenant_id,campaign_id,tenant_user_id,kind,amount,updated_at) VALUES (?,?,?,'fixed',100000,0)`, tenant.String(), camp.String(), amM.String()); err != nil {
		t.Fatal(err)
	}
	for m, amount := range map[uuid.UUID]int64{tlM: 80000, userM: 60000} {
		if _, err := s.lite.db.ExecContext(ctx, `INSERT INTO member_rate(tenant_id,campaign_id,tenant_user_id,kind,amount,set_by,updated_at) VALUES (?,?,?,'fixed',?,'test',0)`, tenant.String(), camp.String(), m.String(), amount); err != nil {
			t.Fatal(err)
		}
	}
	if r := s.ownRate(ctx, tenant, camp, userM, ""); r == nil || r.Amount != 60000 {
		t.Fatalf("member's own rate %v, want 60000", r)
	}
	if r := s.ownRate(ctx, tenant, camp, tlM, ""); r == nil || r.Amount != 80000 {
		t.Fatalf("TeamLead's rate %v, want 80000", r)
	}

	if n, err := s.recomputeCampaign(ctx, tenant, camp); err != nil || n != 1 {
		t.Fatalf("recompute: %d %v", n, err)
	}
	earned := func() map[uuid.UUID]string {
		out := map[uuid.UUID]string{}
		rows, err := s.pool.Query(ctx, `SELECT e.publisher_id, e.kind, e.amount, e.status FROM earnings e JOIN conversions c ON c.id = e.conversion_id WHERE c.campaign_id = $1`, camp)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var p uuid.UUID
			var kind, status string
			var amount int64
			_ = rows.Scan(&p, &kind, &amount, &status)
			out[p] = fmt.Sprintf("%s %d %s", kind, amount, status)
		}
		return out
	}
	got := earned()
	amP := pubs[0]
	want := map[uuid.UUID]string{userP: "own 60000 payable", tlP: "share 20000 payable", amP: "share 20000 payable"}
	for p, w := range want {
		if got[p] != w {
			t.Fatalf("earnings %v, want %v", got, want)
		}
	}
	var commissionMinor, network int64
	_ = s.pool.QueryRow(ctx, `SELECT publisher_commission, network_revenue FROM conversions WHERE campaign_id=$1`, camp).Scan(&commissionMinor, &network)
	if commissionMinor != 60000 || network != 100000 {
		t.Fatalf("order commission %d network %d, want 60000 / 100000", commissionMinor, network)
	}
	var adjustments int
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM ledger_entries l JOIN conversions c ON c.id = l.conversion_id WHERE c.campaign_id=$1 AND l.kind='adjustment'`, camp).Scan(&adjustments)
	if adjustments != 3 {
		t.Fatalf("adjustments %d, want 3 (member, TL, AM)", adjustments)
	}
	if n, _ := s.recomputeCampaign(ctx, tenant, camp); n != 0 {
		t.Fatalf("second recompute changed %d orders", n)
	}
}

// FE Credit pays the first 3 % weekly and the rest of each person's rate on the 20th of the next month: a member at
// 3.5 % under an AM at 3.7 % gets 3 % + 0.5 %, the AM's 0.2 % difference is all in the second part.
func TestPayoutPlanParts(t *testing.T) {
	am, user := uuid.New(), uuid.New()
	sc := splitContext{
		managers: map[uuid.UUID]uuid.UUID{user: am},
		prices:   map[uuid.UUID]splitRate{am: {Kind: "percent", Amount: 370}},
		members:  map[uuid.UUID]splitRate{user: {Kind: "percent", Amount: 350}},
	}
	line := splitLine(sc.managers, user)
	const sale = 42003745
	own, shares := sc.amounts(line, sale)
	own1, shares1 := sc.capped(300).amounts(line, sale)
	if *own != 1470131 || *own1 != 1260112 || len(shares) != 1 || shares[0].Amount != 84007 || len(shares1) != 0 {
		t.Fatalf("own %d / %d, shares %v / %v", *own, *own1, shares, shares1)
	}
	mon := nextMonday(time.Date(2026, 10, 7, 15, 0, 0, 0, vnZone)) // Wednesday
	if mon.Format("2006-01-02") != "2026-10-12" {
		t.Fatalf("next Monday %s", mon)
	}
	if nextMonday(time.Date(2026, 10, 12, 9, 0, 0, 0, vnZone)).Format("2006-01-02") != "2026-10-19" {
		t.Fatal("a Monday approval waits for the next week")
	}
}

// Kỳ 1 / kỳ 2 chosen per person (owner, 2026-10-31): the AM gets 3 % + 0.7 %, passes the TeamLead 2.8 % + 0.5 %;
// the AM keeps 0.2 % in each part, and the TeamLead's member at 3 % flat follows the plan's own cap.
func TestPayoutPartsChosenPerPerson(t *testing.T) {
	am, tl := uuid.New(), uuid.New()
	f := func(v int64) *int64 { return &v }
	sc := splitContext{
		managers: map[uuid.UUID]uuid.UUID{tl: am},
		prices:   map[uuid.UUID]splitRate{am: {Kind: "percent", Amount: 370, First: f(300)}},
		members:  map[uuid.UUID]splitRate{tl: {Kind: "percent", Amount: 330, First: f(280)}},
	}
	line := splitLine(sc.managers, tl)
	const sale = 100_000_000
	own, shares := sc.amounts(line, sale)
	own1, shares1 := sc.capped(300).amounts(line, sale)
	if *own != 3_300_000 || *own1 != 2_800_000 || len(shares) != 1 || shares[0].Amount != 400_000 || len(shares1) != 1 || shares1[0].Amount != 200_000 {
		t.Fatalf("own %d / %d, shares %v / %v", *own, *own1, shares, shares1)
	}
	// Kỳ 2 of each: TL 3.3 − 2.8 = 0.5 %, AM 0.4 − 0.2 = 0.2 %.
	if *own-*own1 != 500_000 || shares[0].Amount-shares1[0].Amount != 200_000 {
		t.Fatal("kỳ 2 wrong")
	}
	if (splitRate{Kind: "percent", Amount: 300, First: f(310)}).valid() {
		t.Fatal("a kỳ 1 above the whole rate must be refused")
	}
	if got := (splitRate{Kind: "percent", Amount: 350}).firstPart(300); got != 300 {
		t.Fatal("no own kỳ 1: the plan's cap", got)
	}
}
