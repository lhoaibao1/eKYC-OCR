package server

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// owner, 2026-11-20: TinVay CPS 2 — a campaign copied from TinVay, no API, paused until its link is right.
func TestCloneCampaign(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	ctx := context.Background()
	var slug string
	if err := s.pool.QueryRow(ctx, `SELECT slug FROM tenants WHERE id=$1`, tenant).Scan(&slug); err != nil {
		t.Fatal(err)
	}
	adv, project, camp := uuid.New(), uuid.New(), uuid.New()
	code := "CLN" + strings.ToUpper(uuid.NewString()[:6])
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO advertisers(id,tenant_id,name,status,integration_status) VALUES($1,$2,'Clone adv','active','unconfigured')`, adv, tenant)
	exec(`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,'Clone src','active')`, project, tenant, adv)
	exec(`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission) VALUES($1,$2,$3,'Clone src',$4,'paused','https://example.test/src',$5,'open','{"advertiser":{"model":"percent","rate_bps":200}}')`, camp, tenant, project, code, hashToken(camp.String()))
	if err := s.lite.ensureOffer(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.lite.ensureSplit(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.lite.db.Exec(`INSERT INTO campaign_offer(campaign_id, tenant_id, commission_table) VALUES(?,?,?)`, camp.String(), tenant.String(), `[{"label":"High","kind":"percent","rate_bps":150}]`); err != nil {
		t.Fatal(err)
	}
	member := uuid.New()
	if _, err := s.lite.db.Exec(`INSERT INTO member_price(tenant_id, campaign_id, tenant_user_id, level, kind, amount, updated_at) VALUES(?,?,?,?,?,?,0)`, tenant.String(), camp.String(), member.String(), "High", "percent", 120); err != nil {
		t.Fatal(err)
	}
	_ = s.lite.SaveTenantSetting(ctx, tenant, "payout_plan:"+project.String(), `{"x":1}`)
	newCode := code + "2"
	var newID, newProject uuid.UUID
	t.Cleanup(func() {
		for _, q := range []string{`DELETE FROM campaign_offer WHERE campaign_id IN (?,?)`, `DELETE FROM member_price WHERE campaign_id IN (?,?)`, `DELETE FROM campaign_content WHERE campaign_id IN (?,?)`} {
			_, _ = s.lite.db.Exec(q, camp.String(), newID.String())
		}
		_, _ = s.lite.db.Exec(`DELETE FROM tenant_setting WHERE key IN (?,?)`, "payout_plan:"+project.String(), "payout_plan:"+newProject.String())
		_, _ = s.pool.Exec(ctx, `DELETE FROM campaigns WHERE id IN ($1,$2)`, camp, newID)
		_, _ = s.pool.Exec(ctx, `DELETE FROM projects WHERE id IN ($1,$2)`, project, newProject)
		_, _ = s.pool.Exec(ctx, `DELETE FROM advertisers WHERE id=$1`, adv)
	})
	out, err := s.CloneCampaign(ctx, slug, code, newCode, "Clone two", "https://example.test/cps2")
	if err != nil {
		t.Fatal(err)
	}
	var status, dest, commission string
	if err := s.pool.QueryRow(ctx, `SELECT id, project_id, status, destination_url, commission FROM campaigns WHERE tenant_id=$1 AND slug=$2`, tenant, newCode).Scan(&newID, &newProject, &status, &dest, &commission); err != nil {
		t.Fatalf("%s: %v", out, err)
	}
	if status != "paused" || dest != "https://example.test/cps2" || newProject == project || !strings.Contains(commission, "rate_bps") {
		t.Fatalf("new campaign: %s %s %v %s", status, dest, newProject, commission)
	}
	var table string
	_ = s.lite.db.QueryRow(`SELECT commission_table FROM campaign_offer WHERE campaign_id=?`, newID.String()).Scan(&table)
	var amount int64
	_ = s.lite.db.QueryRow(`SELECT amount FROM member_price WHERE campaign_id=? AND tenant_user_id=?`, newID.String(), member.String()).Scan(&amount)
	plan, _ := s.lite.TenantSetting(ctx, tenant, "payout_plan:"+newProject.String())
	if !strings.Contains(table, "High") || amount != 120 || plan != `{"x":1}` {
		t.Fatalf("copied: table %q price %d plan %q", table, amount, plan)
	}
	if _, err := s.CloneCampaign(ctx, slug, code, newCode, "Again", ""); err == nil {
		t.Fatal("a taken code was accepted")
	}
}
