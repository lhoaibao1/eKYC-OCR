package server

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	"github.com/google/uuid"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestEmberActionsScopedReportsExportsAndLinks(t *testing.T) {
	s, _, _ := bootSignupServer(t)
	ctx := context.Background()
	tenant, plan := uuid.New(), uuid.New()
	if _, err := s.pool.Exec(ctx, `INSERT INTO tenants(id,slug,name,status) VALUES($1,$2,'Ember isolated test','active')`, tenant, "ember-"+tenant.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `INSERT INTO plans(id,code,name) VALUES($1,$2,'Ember isolated test')`, plan, "ember-"+plan.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `INSERT INTO plan_modules(plan_id,module_key) SELECT $1,key FROM modules`, plan); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `INSERT INTO licenses(tenant_id,plan_id,status,starts_at) VALUES($1,$2,'ACTIVE',now()-interval '1 hour')`, tenant, plan); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM tenants WHERE id=$1`, tenant)
		_, _ = s.pool.Exec(ctx, `DELETE FROM plans WHERE id=$1`, plan)
	})
	if err := s.lite.ensureFixedRoles(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	tag := uuid.NewString()[:8]
	adv, project, camp := uuid.New(), uuid.New(), uuid.New()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO advertisers(id,tenant_id,name,status,integration_status) VALUES($1,$2,$3,'active','unconfigured')`, adv, tenant, "Ember test "+tag)
	exec(`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,$4,'active')`, project, tenant, adv, "Ember test "+tag)
	exec(`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission) VALUES($1,$2,$3,$4,$5,'active','https://example.test',$6,'open','{}')`, camp, tenant, project, "Ember test "+tag, "ember-"+tag, hashToken(camp.String()))
	type person struct{ user, member, pub uuid.UUID }
	people := []person{}
	t.Cleanup(func() {
		_, _ = s.lite.db.Exec(`DELETE FROM tracking_link WHERE campaign_id=?`, camp.String())
		_, _ = s.pool.Exec(ctx, `DELETE FROM audit_logs WHERE target=$1`, camp.String())
		for _, query := range []string{`DELETE FROM clicks WHERE campaign_id=$1`, `DELETE FROM conversions WHERE campaign_id=$1`, `DELETE FROM campaign_memberships WHERE campaign_id=$1`, `DELETE FROM campaigns WHERE id=$1`} {
			_, _ = s.pool.Exec(ctx, query, camp)
		}
		_, _ = s.pool.Exec(ctx, `DELETE FROM projects WHERE id=$1`, project)
		_, _ = s.pool.Exec(ctx, `DELETE FROM advertisers WHERE id=$1`, adv)
		for _, p := range people {
			_, _ = s.pool.Exec(ctx, `DELETE FROM publishers WHERE id=$1`, p.pub)
			_, _ = s.pool.Exec(ctx, `DELETE FROM audit_logs WHERE actor_user_id=$1`, p.user)
			_, _ = s.pool.Exec(ctx, `DELETE FROM tenant_users WHERE id=$1`, p.member)
			_, _ = s.pool.Exec(ctx, `DELETE FROM users WHERE id=$1`, p.user)
		}
	})
	add := func(role, name string) person {
		t.Helper()
		var p person
		var roleID string
		if err := s.lite.db.QueryRow(`SELECT id FROM roles WHERE tenant_id=? AND code=?`, tenant.String(), role).Scan(&roleID); err != nil {
			t.Fatal(err)
		}
		email := fmt.Sprintf("ember-%s-%s@example.test", name, tag)
		if err := s.pool.QueryRow(ctx, `INSERT INTO publishers(tenant_id,name,email,status) VALUES($1,$2,$3,'approved') RETURNING id`, tenant, name, email).Scan(&p.pub); err != nil {
			t.Fatal(err)
		}
		if _, err := s.createPublisherAccount(ctx, tenant, name, email, "testing-password-123", uuid.MustParse(roleID), "", memberProfile{}); err != nil {
			t.Fatal(err)
		}
		if err := s.pool.QueryRow(ctx, `SELECT u.id,tu.id FROM users u JOIN tenant_users tu ON tu.user_id=u.id WHERE u.email=$1 AND tu.tenant_id=$2`, email, tenant).Scan(&p.user, &p.member); err != nil {
			t.Fatal(err)
		}
		people = append(people, p)
		return p
	}
	admin, am, tl, a, b := add("admin", "Admin"), add("am", "AM"), add("team_lead", "TL"), add("publisher", "Publisher-A"), add("publisher", "Secret-B")
	for child, parent := range map[uuid.UUID]uuid.UUID{tl.member: am.member, a.member: tl.member} {
		if err := s.lite.SetManager(ctx, tenant, child, parent, "test"); err != nil {
			t.Fatal(err)
		}
	}
	as := func(p person) *http.Request {
		return httptest.NewRequest("GET", "/", nil).WithContext(platformhttp.WithTenant(platformhttp.WithUser(ctx, p.user), tenant, p.member))
	}
	now := time.Now().In(vnLocation()).Add(-time.Minute)
	day := now.Format("2006-01-02")
	for _, p := range []person{a, b} {
		exec(`INSERT INTO campaign_memberships(tenant_id,campaign_id,publisher_id,status) VALUES($1,$2,$3,'approved')`, tenant, camp, p.pub)
		exec(`INSERT INTO conversions(tenant_id,campaign_id,project_id,publisher_id,external_order_id,status,sale_amount,advertiser_payout,publisher_commission,network_revenue,created_at,updated_at,approved_at) VALUES($1,$2,$3,$4,$5,'approved',1000000,20000,10000,10000,$6,$6,$6)`, tenant, camp, project, p.pub, p.pub.String(), now)
	}
	req := as(a)
	args := aiToolArgs{By: "user", Campaign: camp.String(), From: day, To: day}
	report, _, err := s.aiSalesReport(req, args)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(report)
	if len(report.Rows) != 1 || report.Rows[0].Key != a.pub.String() || report.Rows[0].Orders != 1 || strings.Contains(string(raw), "Secret-B") {
		t.Fatal("self report leaked or wrong", string(raw))
	}
	args.Target = b.pub.String()
	if _, _, err = s.aiSalesReport(req, args); err == nil {
		t.Fatal("publisher targets outside scope")
	}
	args.Target = ""
	args.By = "team"
	args.Target = tl.member.String()
	if _, _, err = s.aiSalesReport(req, args); err == nil {
		t.Fatal("publisher can target its manager's whole team")
	}
	report, _, err = s.aiSalesReport(as(am), args)
	if err != nil || len(report.Rows) != 1 || report.Rows[0].Orders != 1 {
		t.Fatal("AM team report", err, report)
	}
	args.By = "user"
	args.Target = ""
	args.Team = tl.member.String()
	report, _, err = s.aiSalesReport(as(am), args)
	if err != nil || len(report.Rows) != 1 || report.Rows[0].Key != a.pub.String() {
		t.Fatal("users inside selected team", err, report)
	}
	args.Team = ""
	args.By = "branch"
	args.Target = am.member.String()
	report, _, err = s.aiSalesReport(as(am), args)
	if err != nil || len(report.Rows) != 1 || report.Rows[0].Orders != 1 {
		t.Fatal("AM branch report", err, report)
	}
	args.By = "user"
	args.Target = ""
	report, _, err = s.aiSalesReport(as(admin), args)
	if err != nil || len(report.Rows) != 2 {
		t.Fatal("admin report", err, report)
	}
	exportReq := as(a)
	exportReq.URL.RawQuery = "by=user&from=" + day + "&to=" + day + "&campaign_id=" + camp.String()
	w := httptest.NewRecorder()
	s.exportAIReport(w, exportReq)
	if w.Code != 200 {
		t.Fatal("export", w.Code, w.Body.String())
	}
	z, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	xml := ""
	for _, f := range z.File {
		if strings.HasSuffix(f.Name, ".xml") {
			r, _ := f.Open()
			body, _ := io.ReadAll(r)
			r.Close()
			xml += string(body)
		}
	}
	if strings.Contains(xml, "Secret-B") || !strings.Contains(xml, "Publisher-A") {
		t.Fatal("xlsx scope mismatch")
	}
	if _, err = s.lite.db.Exec(`INSERT INTO user_permission_overrides(tenant_user_id,permission_key,effect) VALUES(?,'reports.read','deny')`, a.member.String()); err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	s.exportAIReport(w, exportReq)
	if w.Code != 403 {
		t.Fatal("stale download survives revocation", w.Code)
	}
	_, _ = s.lite.db.Exec(`DELETE FROM user_permission_overrides WHERE tenant_user_id=? AND permission_key='reports.read'`, a.member.String())
	createReq := aiExecutionRequest(as(a), "Tạo giúp tôi link chiến dịch", s.aiAccess(as(a)))
	linkArgs := aiToolArgs{Campaign: camp.String(), Name: "Ember test", UTMSource: "organic"}
	link, err := s.aiCreateLink(createReq, linkArgs)
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.aiCreateLink(createReq, linkArgs)
	if err != nil || fmt.Sprint(link["id"]) != fmt.Sprint(again["id"]) {
		t.Fatal("tool retry duplicated mutation", err)
	}
	var count int
	_ = s.lite.db.QueryRow(`SELECT count(*) FROM tracking_link WHERE campaign_id=? AND publisher_id=?`, camp.String(), a.pub.String()).Scan(&count)
	if count != 1 {
		t.Fatal("duplicate link", count)
	}
	linkArgs.Publisher = b.pub.String()
	if _, err = s.aiCreateLink(createReq, linkArgs); err == nil {
		t.Fatal("publisher creates another person's link")
	}
	exec(`UPDATE campaigns SET status='paused' WHERE id=$1`, camp)
	pausedReq := aiExecutionRequest(as(a), "Tạo link mới", s.aiAccess(as(a)))
	if _, err = s.aiCreateLink(pausedReq, aiToolArgs{Campaign: camp.String(), Name: "Paused"}); err == nil {
		t.Fatal("paused campaign created link")
	}
}
