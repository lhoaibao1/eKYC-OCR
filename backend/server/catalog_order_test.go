package server

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// The catalog order keeps only the unit's own campaigns, each once, in the order given; the list gives each
// campaign its place (1-based).
func TestCatalogOrder(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	ctx := context.Background()
	adv, project := uuid.New(), uuid.New()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO advertisers(id,tenant_id,name,status,integration_status) VALUES($1,$2,$3,'active','unconfigured')`, adv, tenant, "Order "+adv.String()[:6])
	exec(`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,$4,'active')`, project, tenant, adv, "Order "+adv.String()[:6])
	var ids []string
	for i := 0; i < 2; i++ {
		camp := uuid.New()
		exec(`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission) VALUES($1,$2,$3,$4,$5,'active','https://example.test',$6,'open','{"advertiser":{"model":"fixed","fixed_minor":1000},"publisher":{"model":"fixed","fixed_minor":500}}')`, camp, tenant, project, "Order "+camp.String()[:6], "ORD"+camp.String()[:6], hashToken(camp.String()))
		ids = append(ids, camp.String())
	}
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM campaigns WHERE project_id = $1`, project)
		_, _ = s.pool.Exec(ctx, `DELETE FROM projects WHERE id = $1`, project)
		_, _ = s.pool.Exec(ctx, `DELETE FROM advertisers WHERE id = $1`, adv)
	})
	in := []string{ids[1], "not-an-id", uuid.NewString(), ids[0], ids[1]}
	clean, err := s.cleanCampaignIDs(ctx, tenant, in)
	if err != nil {
		t.Fatal(err)
	}
	if len(clean) != 2 || clean[0] != ids[1] || clean[1] != ids[0] {
		t.Fatalf("clean %v", clean)
	}
	if err := s.lite.SaveTenantSetting(ctx, tenant, campaignOrderSetting, `["`+ids[1]+`","`+ids[0]+`"]`); err != nil {
		t.Fatal(err)
	}
	pos := s.catalogOrder(ctx, tenant)
	if pos[uuid.MustParse(ids[1])] != 1 || pos[uuid.MustParse(ids[0])] != 2 {
		t.Fatalf("order %v", pos)
	}
}
