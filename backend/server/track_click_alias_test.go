package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// owner, 2026-11-18: Dinos sends traffic to its HUB link as ?s1=<their click id>&s2=<affiliate id>; HUB read only
// sub1, so the click kept the link's own "click_id" text and the postback carried no click id.
func TestTrackClickAcceptsShortSubNames(t *testing.T) {
	s, _, _ := bootSignupServer(t)
	ctx := context.Background()
	tenant, plan := uuid.New(), uuid.New()
	adv, project, camp, pub, linkID := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	code := "al" + uuid.NewString()[:12]
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_, _ = s.lite.db.Exec(`DELETE FROM tracking_link WHERE id = ?`, linkID.String())
		_, _ = s.pool.Exec(ctx, `DELETE FROM clicks WHERE campaign_id=$1`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM campaigns WHERE id=$1`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM projects WHERE id=$1`, project)
		_, _ = s.pool.Exec(ctx, `DELETE FROM advertisers WHERE id=$1`, adv)
		_, _ = s.pool.Exec(ctx, `DELETE FROM publishers WHERE id=$1`, pub)
		_, _ = s.pool.Exec(ctx, `DELETE FROM usage_counters WHERE tenant_id=$1`, tenant)
		_, _ = s.pool.Exec(ctx, `DELETE FROM licenses WHERE tenant_id=$1`, tenant)
		_, _ = s.pool.Exec(ctx, `DELETE FROM tenants WHERE id=$1`, tenant)
		_, _ = s.pool.Exec(ctx, `DELETE FROM plans WHERE id=$1`, plan)
	})
	exec(`INSERT INTO tenants(id,slug,name,status) VALUES($1,$2,'Alias test','active')`, tenant, "al-"+tenant.String())
	exec(`INSERT INTO plans(id,code,name) VALUES($1,$2,'Alias test')`, plan, "al-"+plan.String())
	exec(`INSERT INTO plan_modules(plan_id,module_key) SELECT $1,key FROM modules`, plan)
	exec(`INSERT INTO licenses(tenant_id,plan_id,status,starts_at) VALUES($1,$2,'ACTIVE',now()-interval '1 hour')`, tenant, plan)
	exec(`INSERT INTO advertisers(id,tenant_id,name,status,integration_status) VALUES($1,$2,'Alias test','active','unconfigured')`, adv, tenant)
	exec(`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,'Alias test','active')`, project, tenant, adv)
	exec(`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission) VALUES($1,$2,$3,'Alias test',$4,'active','https://example.test/?x={sub1}',$5,'open','{}')`, camp, tenant, project, camp.String(), hashToken(camp.String()))
	exec(`INSERT INTO publishers(id,tenant_id,name,email,status) VALUES($1,$2,'Alias test',$3,'approved')`, pub, tenant, pub.String()+"@example.test")
	if err := s.lite.ensureTrackingLinks(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.lite.db.ExecContext(ctx, `INSERT INTO tracking_link (`+trackingLinkCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		linkID.String(), tenant.String(), camp.String(), project.String(), pub.String(), "", code, "", "active", "click_id", "affiliate_id", "", "", "", "", "", "", "", "", time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	hit := func(query string) (string, string) {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/t/"+code+"?"+query, nil)
		route := chi.NewRouteContext()
		route.URLParams.Add("code", code)
		r = r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, route))
		rr := httptest.NewRecorder()
		s.trackClick(rr, r)
		if rr.Code >= 400 {
			t.Fatalf("click %s: %d %s", query, rr.Code, rr.Body.String())
		}
		var sub1, sub2 string
		if err := s.pool.QueryRow(ctx, `SELECT sub1, sub2 FROM clicks WHERE campaign_id=$1 ORDER BY occurred_at DESC, id LIMIT 1`, camp).Scan(&sub1, &sub2); err != nil {
			t.Fatal(err)
		}
		return sub1, sub2
	}
	if a, b := hit("s1=818a6d76cd411ff4c6a1d197db78941e&s2=57316"); a != "818a6d76cd411ff4c6a1d197db78941e" || b != "57316" {
		t.Fatalf("s1/s2: %q %q", a, b)
	}
	var raw string
	if err := s.pool.QueryRow(ctx, `SELECT raw_query FROM clicks WHERE campaign_id=$1 ORDER BY occurred_at DESC, id LIMIT 1`, camp).Scan(&raw); err != nil || raw != "s1=818a6d76cd411ff4c6a1d197db78941e&s2=57316" {
		t.Fatalf("raw query kept: %q %v", raw, err)
	}
	if a, _ := hit("sub1=own&s1=short"); a != "own" {
		t.Fatalf("sub1 wins: %q", a)
	}
	if a, b := hit(""); a != "click_id" || b != "affiliate_id" {
		t.Fatalf("nothing on the link: %q %q", a, b)
	}
}
