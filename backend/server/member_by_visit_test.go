package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// owner, 2026-11-16: VPBank UPL orders from Permate carry no member code (Permate returns only var1) — the member is
// found from the visit: same address within three minutes, else the only member clicking within a minute.
func TestMemberByVisit(t *testing.T) {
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
	adv, project, camp, pubA, pubB := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM clicks WHERE campaign_id=$1`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM campaigns WHERE id=$1`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM projects WHERE id=$1`, project)
		_, _ = s.pool.Exec(ctx, `DELETE FROM advertisers WHERE id=$1`, adv)
		_, _ = s.pool.Exec(ctx, `DELETE FROM publishers WHERE id IN ($1,$2)`, pubA, pubB)
	})
	exec(`INSERT INTO advertisers(id,tenant_id,name,status,integration_status) VALUES($1,$2,$3,'active','unconfigured')`, adv, tenant, "Visit "+tag)
	exec(`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,$4,'active')`, project, tenant, adv, "Visit "+tag)
	exec(`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission) VALUES($1,$2,$3,$4,$5,'active','https://example.test',$6,'open','{}')`, camp, tenant, project, "Visit "+tag, "VIS"+tag, hashToken(camp.String()))
	for _, p := range []uuid.UUID{pubA, pubB} {
		exec(`INSERT INTO publishers(id,tenant_id,name,email,status) VALUES($1,$2,'Visit test',$3,'approved')`, p, tenant, p.String()+"@example.test")
	}
	base := time.Date(2026, 11, 14, 9, 0, 0, 0, vnLocation())
	click := func(pub uuid.UUID, at time.Time, ip string) {
		exec(`INSERT INTO clicks (id, public_id, tenant_id, tracking_link_id, publisher_id, campaign_id, project_id, occurred_at, ip, destination) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,'https://example.test')`,
			uuid.New(), "clk_v"+uuid.NewString()[:10], tenant, uuid.New(), pub, camp, project, at, ip)
	}
	vn := func(at time.Time) string { return at.In(vnLocation()).Format("2006-01-02 15:04:05") }
	find := func(at time.Time, ip string) uuid.UUID { return s.memberByVisit(ctx, tenant, camp, vn(at), ip) }

	// 09:00 — A alone, from 1.2.3.4.
	click(pubA, base, "1.2.3.4")
	if got := find(base.Add(2*time.Second), "1.2.3.4"); got != pubA {
		t.Fatalf("same address: %v, want A", got)
	}
	// The partner saw the customer's IPv6: nobody else clicked in that minute, so it is still A.
	if got := find(base.Add(20*time.Second), "2402:800:61ae::1"); got != pubA {
		t.Fatalf("other address, one member in the minute: %v, want A", got)
	}
	// Two minutes later, another address: outside the minute, no address match — nobody.
	if got := find(base.Add(2*time.Minute), "9.9.9.9"); got != uuid.Nil {
		t.Fatalf("outside the minute without the address: %v, want nobody", got)
	}
	// …but the same address is accepted up to three minutes.
	if got := find(base.Add(2*time.Minute), "1.2.3.4"); got != pubA {
		t.Fatalf("same address at +2 min: %v, want A", got)
	}
	// 10:00 — A and B within the same minute.
	at := base.Add(time.Hour)
	click(pubA, at, "1.2.3.4")
	click(pubB, at.Add(10*time.Second), "5.6.7.8")
	if got := find(at.Add(5*time.Second), "2402:800:61ae::1"); got != uuid.Nil {
		t.Fatalf("two members in the minute, no address match: %v, want nobody", got)
	}
	if got := find(at.Add(12*time.Second), "5.6.7.8"); got != pubB {
		t.Fatalf("two members in the minute, address of B: %v, want B", got)
	}
	// Unreadable time: nobody.
	if got := s.memberByVisit(ctx, tenant, camp, "14/11/2026 09:00", "1.2.3.4"); got != uuid.Nil {
		t.Fatalf("bad time: %v", got)
	}
}

// owner, 2026-11-16: partners keep some of our subs and drop others — the click id is found in whichever field came
// back (configured one first, else any field carrying a click HUB recorded on this campaign).
func TestClickIDIn(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	tag := uuid.NewString()[:8]
	adv, project, camp, other, pub := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM clicks WHERE campaign_id IN ($1,$2)`, camp, other)
		_, _ = s.pool.Exec(ctx, `DELETE FROM campaigns WHERE id IN ($1,$2)`, camp, other)
		_, _ = s.pool.Exec(ctx, `DELETE FROM projects WHERE id=$1`, project)
		_, _ = s.pool.Exec(ctx, `DELETE FROM advertisers WHERE id=$1`, adv)
		_, _ = s.pool.Exec(ctx, `DELETE FROM publishers WHERE id=$1`, pub)
	})
	exec(`INSERT INTO advertisers(id,tenant_id,name,status,integration_status) VALUES($1,$2,$3,'active','unconfigured')`, adv, tenant, "Clk "+tag)
	exec(`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,$4,'active')`, project, tenant, adv, "Clk "+tag)
	for i, c := range []uuid.UUID{camp, other} {
		exec(`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission) VALUES($1,$2,$3,$4,$5,'active','https://example.test',$6,'open','{}')`, c, tenant, project, "Clk "+tag, fmt.Sprintf("CLK%s%d", tag, i), hashToken(c.String()))
	}
	exec(`INSERT INTO publishers(id,tenant_id,name,email,status) VALUES($1,$2,'Clk test',$3,'approved')`, pub, tenant, pub.String()+"@example.test")
	hex32 := func() string { return strings.ReplaceAll(uuid.NewString(), "-", "") }
	mine, elsewhere := "clk_"+hex32(), "clk_"+hex32()
	for c, id := range map[uuid.UUID]string{camp: mine, other: elsewhere} {
		exec(`INSERT INTO clicks (id, public_id, tenant_id, tracking_link_id, publisher_id, campaign_id, project_id, destination) VALUES ($1,$2,$3,$4,$5,$6,$7,'https://example.test')`, uuid.New(), id, tenant, uuid.New(), pub, c, project)
	}
	cases := []struct {
		name   string
		params map[string]string
		sub    string
		want   string
	}{
		{"configured field", map[string]string{"var2": "clk_old1"}, "var2", "clk_old1"},
		{"only var1 came back", map[string]string{"var1": mine, "var2": ""}, "var2", mine},
		{"inside a longer sub", map[string]string{"var1": "3RDHubVietnam_" + mine}, "var2", mine},
		{"click of another campaign", map[string]string{"var1": elsewhere}, "var2", ""},
		{"unknown click", map[string]string{"var1": "clk_" + hex32()}, "var2", ""},
		{"no click at all", map[string]string{"var1": "3RDHubVietnam"}, "var2", ""},
	}
	for _, c := range cases {
		if got := s.clickIDIn(ctx, tenant, camp, c.params, c.sub); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
