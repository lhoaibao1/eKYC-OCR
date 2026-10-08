package integration

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/3rdvn/affiliate-saas/backend/server"
	"github.com/3rdvn/affiliate-saas/internal/outbox"
	"github.com/3rdvn/affiliate-saas/tests/harness"
)

func TestAffiliateEngine(t *testing.T) {
	env := harness.Boot(t)
	stamp := time.Now().UnixNano()
	platformEmail := fmt.Sprintf("eng-owner-%d@example.test", stamp)
	platformPass := "platform-pass-1"
	id := mustUser(t, env, platformEmail, platformPass)
	if err := grantOwner(t, env, id); err != nil {
		t.Fatal(err)
	}
	owner := newClient()
	if st, _ := call(t, env, owner, http.MethodPost, "/api/v1/auth/login", "", nilMap(platformEmail, platformPass)); st != 200 {
		t.Fatalf("platform login %d", st)
	}
	planCode := fmt.Sprintf("eng%d", stamp%1000000)
	modules := []string{
		"dashboard", "advertisers", "projects", "campaigns", "publishers", "tracking", "clicks",
		"leads", "conversions", "postback", "finance", "payments", "reports", "api",
	}
	st, body := call(t, env, owner, http.MethodPost, "/api/v1/control/plans", "", map[string]any{
		"code": planCode, "name": "Engine", "modules": modules, "quotas": map[string]int64{"api_requests": 1000},
	})
	if st != 201 {
		t.Fatalf("plan %d %#v", st, body)
	}
	a := provisionTenant(t, env, owner, planCode, fmt.Sprintf("neta%d", stamp%1000000), fmt.Sprintf("a-%d@example.test", stamp))
	b := provisionTenant(t, env, owner, planCode, fmt.Sprintf("netb%d", stamp%1000000), fmt.Sprintf("b-%d@example.test", stamp))

	fixed := map[string]any{
		"advertiser": map[string]any{"model": "fixed", "fixed_minor": 20000, "rate_bps": 9000},
		"publisher":  map[string]any{"model": "fixed", "fixed_minor": 15000, "rate_bps": 9000},
	}
	camp := makeCampaign(t, env, a, "Fixed", "fixed-"+fmt.Sprint(stamp%100000), fixed, "approval")
	pub := makePublisher(t, env, a, "Ada Partner", fmt.Sprintf("ada-%d@pubs.test", stamp), "")
	approveMembership(t, env, a, camp.ID, pub)
	link := makeLink(t, env, a, camp.ID, pub)
	clickID := hitLink(t, env, link)

	st, _ = call(t, env, a.Client, http.MethodPost, "/api/v1/postbacks/not-a-token", "", map[string]any{"external_order_id": "x", "status": "approved", "sale_amount": "10"})
	if st != 401 {
		t.Fatalf("invalid token %d", st)
	}
	st, _ = call(t, env, a.Client, http.MethodPost, "/api/v1/postbacks/"+camp.Token, "", map[string]any{"status": "approved"})
	if st != 400 {
		t.Fatalf("malformed %d", st)
	}
	st, events := call(t, env, a.Client, http.MethodGet, "/api/v1/campaigns/"+camp.ID+"/postbacks", "", nil)
	if st != 200 || !hasResult(events, "rejected") {
		t.Fatalf("audit %d %#v", st, events)
	}

	order := map[string]any{"external_order_id": "ord-fixed", "status": "approved", "sale_amount": "100", "click_id": clickID}
	st, conv := call(t, env, a.Client, http.MethodPost, "/api/v1/postbacks/"+camp.Token, "", order)
	if st != 200 || num(data(conv)["publisher_commission"]) != 15000 || data(conv)["idempotent"] == true {
		t.Fatalf("fixed conversion %d %#v", st, conv)
	}
	st, again := call(t, env, a.Client, http.MethodPost, "/api/v1/postbacks/"+camp.Token, "", order)
	if st != 200 || data(again)["idempotent"] != true || data(again)["id"] != data(conv)["id"] {
		t.Fatalf("replay %d %#v", st, again)
	}
	if countEarnings(t, env, a, data(conv)["id"].(string)) != 1 {
		t.Fatal("duplicate earning")
	}
	st, zeroFixed := call(t, env, a.Client, http.MethodPost, "/api/v1/postbacks/"+camp.Token, "", map[string]any{
		"external_order_id": "ord-zero-fixed", "status": "approved", "sale_amount": "0", "click_id": clickID,
	})
	if st != 200 || num(data(zeroFixed)["publisher_commission"]) != 15000 {
		t.Fatalf("zero fixed must not use sale math %d %#v", st, zeroFixed)
	}

	changed := map[string]any{
		"advertiser": map[string]any{"model": "fixed", "fixed_minor": 1},
		"publisher":  map[string]any{"model": "fixed", "fixed_minor": 1},
	}
	updateCampaign(t, env, a, camp, changed)
	st, replay := call(t, env, a.Client, http.MethodPost, "/api/v1/postbacks/"+camp.Token, "", order)
	if st != 200 || data(replay)["idempotent"] != true || num(data(replay)["publisher_commission"]) != 15000 {
		t.Fatalf("frozen replay %d %#v", st, replay)
	}
	if countEarnings(t, env, a, data(conv)["id"].(string)) != 1 {
		t.Fatal("rule change created another earning")
	}

	pctCamp := makeCampaign(t, env, a, "Percent", "pct-"+fmt.Sprint(stamp%100000), map[string]any{
		"advertiser": map[string]any{"model": "percent", "rate_bps": 2000},
		"publisher":  map[string]any{"model": "percent", "rate_bps": 1000},
	}, "open")
	approveMembership(t, env, a, pctCamp.ID, pub)
	st, pct := call(t, env, a.Client, http.MethodPost, "/api/v1/postbacks/"+pctCamp.Token, "", map[string]any{
		"external_order_id": "ord-pct", "status": "approved", "sale_amount": "100000", "publisher_id": pub,
	})
	if st != 200 || num(data(pct)["publisher_commission"]) != 10000 {
		t.Fatalf("percent %d %#v", st, pct)
	}
	st, zero := call(t, env, a.Client, http.MethodPost, "/api/v1/postbacks/"+pctCamp.Token, "", map[string]any{
		"external_order_id": "ord-zero", "status": "approved", "sale_amount": "0", "publisher_id": pub,
	})
	if st != 200 || num(data(zero)["publisher_commission"]) != 0 {
		t.Fatalf("zero percent %d %#v", st, zero)
	}

	vip := makePublisher(t, env, a, "Vip", fmt.Sprintf("vip-%d@pubs.test", stamp), "vip")
	tier := makeCampaign(t, env, a, "Tier", "tier-"+fmt.Sprint(stamp%100000), map[string]any{
		"advertiser": map[string]any{"model": "percent", "rate_bps": 2000},
		"publisher": map[string]any{
			"model":  "tier",
			"tiers":  []map[string]any{{"min_sale": 0, "rate_bps": 500}, {"min_sale": 1000, "rate_bps": 800}},
			"groups": map[string]any{"vip": 900},
		},
	}, "open")
	st, low := call(t, env, a.Client, http.MethodPost, "/api/v1/postbacks/"+tier.Token, "", map[string]any{
		"external_order_id": "tier-low", "status": "approved", "sale_amount": "500", "publisher_id": pub,
	})
	if st != 200 || num(data(low)["publisher_commission"]) != 25 {
		t.Fatalf("tier low %d %#v", st, low)
	}
	st, high := call(t, env, a.Client, http.MethodPost, "/api/v1/postbacks/"+tier.Token, "", map[string]any{
		"external_order_id": "tier-high", "status": "approved", "sale_amount": "1000", "publisher_id": vip,
	})
	if st != 200 || num(data(high)["publisher_commission"]) != 90 {
		t.Fatalf("tier group %d %#v", st, high)
	}

	st, hold := call(t, env, a.Client, http.MethodPost, "/api/v1/postbacks/"+pctCamp.Token, "", map[string]any{
		"external_order_id": "ord-hold", "status": "hold", "sale_amount": "4000", "publisher_id": pub,
	})
	if st != 200 || data(hold)["status"] != "hold" {
		t.Fatalf("hold %d %#v", st, hold)
	}
	if countEarnings(t, env, a, data(hold)["id"].(string)) != 0 {
		t.Fatal("hold created an earning")
	}
	st, held := call(t, env, a.Client, http.MethodPost, "/api/v1/postbacks/"+pctCamp.Token, "", map[string]any{
		"external_order_id": "ord-hold", "status": "approved", "sale_amount": "4000", "publisher_id": pub,
	})
	if st != 200 || data(held)["status"] != "approved" || num(data(held)["publisher_commission"]) != 400 {
		t.Fatalf("hold approve %d %#v", st, held)
	}

	st, cancel := call(t, env, a.Client, http.MethodPost, "/api/v1/postbacks/"+pctCamp.Token, "", map[string]any{
		"external_order_id": "ord-pct", "status": "cancelled", "sale_amount": "100000", "publisher_id": pub,
	})
	if st != 200 || data(cancel)["status"] != "cancelled" {
		t.Fatalf("clawback %d %#v", st, cancel)
	}
	st, ledger := call(t, env, a.Client, http.MethodGet, "/api/v1/finance/ledger", "", nil)
	if st != 200 || !hasKind(ledger, "clawback") || !hasKind(ledger, "earning") {
		t.Fatalf("ledger %d %#v", st, ledger)
	}
	st, _ = call(t, env, a.Client, http.MethodPost, "/api/v1/finance/adjustments", "", map[string]any{
		"publisher_id": pub, "amount": -500, "reason": "goodwill correction", "idempotency_key": "adj-12345678",
	})
	if st != 201 {
		t.Fatalf("adjustment %d", st)
	}
	st, ledger = call(t, env, a.Client, http.MethodGet, "/api/v1/finance/ledger", "", nil)
	if !hasKind(ledger, "adjustment") {
		t.Fatalf("adjustment missing %#v", ledger)
	}

	st, mapped := call(t, env, a.Client, http.MethodPut, "/api/v1/projects/"+a.ProjectID+"/integration", "", map[string]any{
		"fields": map[string]string{"external_order_id": "transaction_id", "sale_amount": "amount"},
		"status": map[string]string{"SUCCESS": "approved"},
	})
	if st != 200 {
		t.Fatalf("adapter %d %#v", st, mapped)
	}
	st, ext := call(t, env, a.Client, http.MethodPost, "/api/v1/postbacks/"+pctCamp.Token, "", map[string]any{
		"transaction_id": "tx-55", "status": "SUCCESS", "amount": "25000", "publisher_id": pub,
	})
	if st != 200 || data(ext)["status"] != "approved" || num(data(ext)["publisher_commission"]) != 2500 {
		t.Fatalf("mapped postback %d %#v", st, ext)
	}

	payPub := makePublisher(t, env, a, "Pay", fmt.Sprintf("pay-%d@pubs.test", stamp), "")
	payCamp := makeCampaign(t, env, a, "Pay", "pay-"+fmt.Sprint(stamp%100000), fixed, "open")
	st, payConv := call(t, env, a.Client, http.MethodPost, "/api/v1/postbacks/"+payCamp.Token, "", map[string]any{
		"external_order_id": "pay-1", "status": "approved", "sale_amount": "10", "publisher_id": payPub,
	})
	if st != 200 {
		t.Fatalf("pay conv %d %#v", st, payConv)
	}
	st, badPay := callHeader(t, env, a.Client, http.MethodPost, "/api/v1/payouts", "", map[string]any{
		"publisher_id": payPub, "amount": 1,
	}, "Idempotency-Key", "payout-key-1")
	if st != 422 {
		t.Fatalf("client total must not win %d %#v", st, badPay)
	}
	st, paid := callHeader(t, env, a.Client, http.MethodPost, "/api/v1/payouts", "", map[string]any{"publisher_id": payPub}, "Idempotency-Key", "payout-key-1")
	if st != 201 || num(data(paid)["amount"]) != 15000 || data(paid)["status"] != "paid" {
		t.Fatalf("server payout %d %#v", st, paid)
	}
	st, dup := callHeader(t, env, a.Client, http.MethodPost, "/api/v1/payouts", "", map[string]any{"publisher_id": payPub}, "Idempotency-Key", "payout-key-1")
	if st != 200 || data(dup)["idempotent"] != true || data(dup)["id"] != data(paid)["id"] {
		t.Fatalf("duplicate payout %d %#v", st, dup)
	}

	payPub2 := makePublisher(t, env, a, "Race", fmt.Sprintf("race-%d@pubs.test", stamp), "")
	st, _ = call(t, env, a.Client, http.MethodPost, "/api/v1/postbacks/"+payCamp.Token, "", map[string]any{
		"external_order_id": "pay-race", "status": "approved", "sale_amount": "10", "publisher_id": payPub2,
	})
	if st != 200 {
		t.Fatal(st)
	}
	var wg sync.WaitGroup
	codes := make([]int, 2)
	payloads := make([]map[string]any, 2)
	for i, key := range []string{"race-key-aaa", "race-key-bbb"} {
		wg.Add(1)
		go func(i int, key string) {
			defer wg.Done()
			codes[i], payloads[i] = callHeader(t, env, a.Client, http.MethodPost, "/api/v1/payouts", "", map[string]any{"publisher_id": payPub2}, "Idempotency-Key", key)
		}(i, key)
	}
	wg.Wait()
	wins := 0
	for i := range codes {
		if codes[i] == 201 {
			wins++
		}
	}
	if wins != 1 {
		t.Fatalf("concurrent payout wins=%d codes=%v %#v %#v", wins, codes, payloads[0], payloads[1])
	}

	st, bCamps := call(t, env, b.Client, http.MethodGet, "/api/v1/campaigns/"+camp.ID, "", nil)
	if st != 404 {
		t.Fatalf("tenant B read campaign %d %#v", st, bCamps)
	}
	st, _ = call(t, env, b.Client, http.MethodPut, "/api/v1/campaigns/"+camp.ID, "", campaignBody(b.ProjectID, "Hijack", "hijack", changed, "approval"))
	if st != 404 {
		t.Fatalf("tenant B write campaign %d", st)
	}
	st, pubs := call(t, env, b.Client, http.MethodGet, "/api/v1/publishers", "", nil)
	if st != 200 || containsID(pubs, pub) {
		t.Fatalf("tenant B publishers %d %#v", st, pubs)
	}
	st, leads := call(t, env, b.Client, http.MethodGet, "/api/v1/leads", "", nil)
	if st != 200 || containsOrder(leads, "ord-fixed") {
		t.Fatalf("tenant B leads %d %#v", st, leads)
	}
	st, bfin := call(t, env, b.Client, http.MethodGet, "/api/v1/finance/ledger", "", nil)
	if st != 200 || len(rows(bfin)) != 0 {
		t.Fatalf("tenant B finance %d %#v", st, bfin)
	}
	st, _ = call(t, env, b.Client, http.MethodGet, "/api/v1/tenant/context", a.ID, nil)
	if st != 403 {
		t.Fatalf("cross tenant header %d", st)
	}
	st, report := call(t, env, a.Client, http.MethodGet, "/api/v1/reports/summary", "", nil)
	if st != 200 || len(rowsOf(report, "conversions")) == 0 {
		t.Fatalf("report %d %#v", st, report)
	}

	st, _ = call(t, env, owner, http.MethodGet, "/api/v1/open/conversions", "", nil)
	if st != 401 {
		t.Fatalf("missing license %d", st)
	}
	past := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	st, expired := call(t, env, a.Client, http.MethodPost, "/api/v1/tenant/api-licenses", "", map[string]any{
		"name": "old", "scopes": []string{"conversions.read"}, "modules": []string{"conversions"},
		"rate_limit_per_minute": 10, "quota_per_day": 10, "expires_at": past,
	})
	if st != 201 {
		t.Fatalf("expired issue %d %#v", st, expired)
	}
	token := tokenOf(expired)
	st, _ = callAuth(t, env, "/api/v1/open/conversions", "Bearer "+token)
	if st != 401 {
		t.Fatalf("expired license %d", st)
	}
	st, wrongScope := call(t, env, a.Client, http.MethodPost, "/api/v1/tenant/api-licenses", "", map[string]any{
		"name": "ping-only", "scopes": []string{"api.ping"}, "modules": []string{"api"},
		"rate_limit_per_minute": 10, "quota_per_day": 10,
	})
	if st != 201 {
		t.Fatal(st)
	}
	st, _ = callAuth(t, env, "/api/v1/open/conversions", "Bearer "+tokenOf(wrongScope))
	if st != 403 {
		t.Fatalf("missing scope %d", st)
	}
	st, wrongMod := call(t, env, a.Client, http.MethodPost, "/api/v1/tenant/api-licenses", "", map[string]any{
		"name": "mod", "scopes": []string{"conversions.read"}, "modules": []string{"api"},
		"rate_limit_per_minute": 10, "quota_per_day": 10,
	})
	st, _ = callAuth(t, env, "/api/v1/open/conversions", "Bearer "+tokenOf(wrongMod))
	if st != 403 {
		t.Fatalf("missing module %d", st)
	}
	bare := provisionTenant(t, env, owner, planCode, fmt.Sprintf("bare%d", stamp%1000000), fmt.Sprintf("bare-%d@example.test", stamp))
	st, _ = call(t, env, owner, http.MethodPost, "/api/v1/control/licenses", "", map[string]any{
		"tenant_id": bare.ID, "plan_code": planCode, "status": "ACTIVE",
		"disabled_modules": []string{"conversions"},
		"expires_at":       time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339),
	})
	if st != 201 {
		t.Fatalf("disable module %d", st)
	}
	st, blocked := call(t, env, bare.Client, http.MethodPost, "/api/v1/tenant/api-licenses", "", map[string]any{
		"name": "conv", "scopes": []string{"conversions.read"}, "modules": []string{"conversions"},
		"rate_limit_per_minute": 10, "quota_per_day": 10,
	})
	if st != 201 {
		t.Fatalf("bare license %d %#v", st, blocked)
	}
	st, _ = callAuth(t, env, "/api/v1/open/conversions", "Bearer "+tokenOf(blocked))
	if st != 403 {
		t.Fatalf("disabled module %d", st)
	}
	st, quota := call(t, env, a.Client, http.MethodPost, "/api/v1/tenant/api-licenses", "", map[string]any{
		"name": "quota", "scopes": []string{"conversions.read"}, "modules": []string{"conversions"},
		"rate_limit_per_minute": 100, "quota_per_day": 1,
	})
	if st != 201 {
		t.Fatal(st)
	}
	qToken := "Bearer " + tokenOf(quota)
	if st, _ = callAuth(t, env, "/api/v1/open/conversions", qToken); st != 200 {
		t.Fatalf("quota first %d", st)
	}
	if st, _ = callAuth(t, env, "/api/v1/open/conversions", qToken); st != 429 {
		t.Fatalf("quota exceeded %d", st)
	}
	st, rate := call(t, env, a.Client, http.MethodPost, "/api/v1/tenant/api-licenses", "", map[string]any{
		"name": "rate", "scopes": []string{"conversions.read"}, "modules": []string{"conversions"},
		"rate_limit_per_minute": 1, "quota_per_day": 100,
	})
	rToken := "Bearer " + tokenOf(rate)
	if st, _ = callAuth(t, env, "/api/v1/open/conversions", rToken); st != 200 {
		t.Fatalf("rate first %d", st)
	}
	if st, _ = callAuth(t, env, "/api/v1/open/conversions", rToken); st != 429 {
		t.Fatalf("rate limited %d", st)
	}
	st, listed := call(t, env, owner, http.MethodGet, "/api/v1/control/api-licenses", "", nil)
	if st != 200 || len(rows(listed)) == 0 {
		t.Fatalf("control api licenses %d %#v", st, listed)
	}
}

func TestOutboxDelivery(t *testing.T) {
	env := harness.Boot(t)
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)

	var tenantID string
	if err := env.Pool.QueryRow(t.Context(), `INSERT INTO tenants (slug, name) VALUES ($1, 'Outbox') RETURNING id`, fmt.Sprintf("ob%d", time.Now().UnixNano()%1000000)).Scan(&tenantID); err != nil {
		t.Fatal(err)
	}
	payload := fmt.Sprintf(`{"url":"%s","conversion_id":"x"}`, srv.URL)
	if _, err := env.Pool.Exec(t.Context(), `INSERT INTO outbox (tenant_id, kind, payload, idempotency_key, status) VALUES ($1, 'publisher_postback', $2, 'pb-1', 'pending')`, tenantID, payload); err != nil {
		t.Fatal(err)
	}
	proc := outbox.New(env.Pool)
	if err := proc.RunOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if hits != 1 {
		t.Fatalf("hits %d", hits)
	}
	if err := proc.RunOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if hits != 1 {
		t.Fatal("delivered job ran twice")
	}
	if _, err := env.Pool.Exec(t.Context(), `INSERT INTO outbox (tenant_id, kind, payload, idempotency_key, status) VALUES ($1, 'publisher_postback', '{"url":"http://127.0.0.1:1/nope"}', 'pb-2', 'pending')`, tenantID); err != nil {
		t.Fatal(err)
	}
	if err := proc.RunOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	var status string
	var attempts int
	if err := env.Pool.QueryRow(t.Context(), `SELECT status, attempts FROM outbox WHERE tenant_id = $1 AND idempotency_key = 'pb-2'`, tenantID).Scan(&status, &attempts); err != nil {
		t.Fatal(err)
	}
	if status != "pending" || attempts != 1 {
		t.Fatalf("retry status=%s attempts=%d", status, attempts)
	}
}

type party struct {
	Client    *http.Client
	ID        string
	Password  string
	Email     string
	ProjectID string
}

type campaignRef struct {
	ID, Token, ProjectID, Slug, Name string
}

func provisionTenant(t *testing.T, env *harness.Env, owner *http.Client, plan, slug, email string) party {
	t.Helper()
	st, created := call(t, env, owner, http.MethodPost, "/api/v1/control/tenants", "", map[string]any{
		"name": slug, "slug": slug, "owner_email": email, "owner_password": "tenant-owner-1",
		"owner_name": "Owner", "plan_code": plan, "license_status": "ACTIVE",
		"expires_at": time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339),
	})
	if st != 201 {
		t.Fatalf("tenant %s %d %#v", slug, st, created)
	}
	p := party{Client: newClient(), ID: data(created)["id"].(string), Email: email, Password: "tenant-owner-1"}
	st, _ = call(t, env, p.Client, http.MethodPost, "/api/v1/auth/login", "", nilMap(email, p.Password))
	if st != 200 {
		t.Fatal(st)
	}
	st, adv := call(t, env, p.Client, http.MethodPost, "/api/v1/advertisers", "", map[string]any{"name": "Northwind", "connection": map[string]any{"mode": "postback"}})
	if st != 201 {
		t.Fatalf("advertiser %d %#v", st, adv)
	}
	st, project := call(t, env, p.Client, http.MethodPost, "/api/v1/projects", "", map[string]any{"advertiser_id": data(adv)["id"], "name": "Retail"})
	if st != 201 {
		t.Fatalf("project %d %#v", st, project)
	}
	p.ProjectID = data(project)["id"].(string)
	return p
}

func makeCampaign(t *testing.T, env *harness.Env, p party, name, slug string, commission map[string]any, eligibility string) campaignRef {
	t.Helper()
	st, body := call(t, env, p.Client, http.MethodPost, "/api/v1/campaigns", "", campaignBody(p.ProjectID, name, slug, commission, eligibility))
	if st != 201 {
		t.Fatalf("campaign %d %#v", st, body)
	}
	d := data(body)
	return campaignRef{ID: d["id"].(string), Token: d["postback_token"].(string), ProjectID: p.ProjectID, Slug: slug, Name: name}
}

func updateCampaign(t *testing.T, env *harness.Env, p party, c campaignRef, commission map[string]any) {
	t.Helper()
	body := campaignBody(c.ProjectID, c.Name, c.Slug, commission, "approval")
	st, res := call(t, env, p.Client, http.MethodPut, "/api/v1/campaigns/"+c.ID, "", body)
	if st != 200 {
		t.Fatalf("update campaign %d %#v", st, res)
	}
}

func campaignBody(project, name, slug string, commission map[string]any, eligibility string) map[string]any {
	if eligibility == "" {
		eligibility = "approval"
	}
	return map[string]any{
		"project_id": project, "name": name, "slug": slug, "status": "active",
		"destination_url": "https://example.com/buy?click={click_id}", "eligibility": eligibility,
		"commission": commission, "conversion_cap": 0,
	}
}

func makePublisher(t *testing.T, env *harness.Env, p party, name, email, group string) string {
	t.Helper()
	st, body := call(t, env, p.Client, http.MethodPost, "/api/v1/publishers", "", map[string]any{"name": name, "email": email, "group_code": group})
	if st != 201 {
		t.Fatalf("publisher %d %#v", st, body)
	}
	id := data(body)["id"].(string)
	st, body = call(t, env, p.Client, http.MethodPut, "/api/v1/publishers/"+id, "", map[string]any{"name": name, "status": "approved", "group_code": group})
	if st != 200 {
		t.Fatalf("approve publisher %d %#v", st, body)
	}
	return id
}

func approveMembership(t *testing.T, env *harness.Env, p party, campaignID, publisherID string) {
	t.Helper()
	st, body := call(t, env, p.Client, http.MethodPut, "/api/v1/campaigns/"+campaignID+"/memberships", "", map[string]any{"publisher_id": publisherID, "status": "approved"})
	if st != 200 {
		t.Fatalf("membership %d %#v", st, body)
	}
}

func makeLink(t *testing.T, env *harness.Env, p party, campaignID, publisherID string) string {
	t.Helper()
	// Links need the publisher registered and accepted on the campaign, open campaigns included.
	approveMembership(t, env, p, campaignID, publisherID)
	st, body := call(t, env, p.Client, http.MethodPost, "/api/v1/tracking-links", "", map[string]any{
		"campaign_id": campaignID, "publisher_id": publisherID, "sub1": "desk", "utm_source": "letter",
	})
	if st != 201 {
		t.Fatalf("link %d %#v", st, body)
	}
	return data(body)["code"].(string)
}

func hitLink(t *testing.T, env *harness.Env, code string) string {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, env.Base+"/api/v1/track/"+code, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusFound {
		t.Fatalf("click %d", res.StatusCode)
	}
	if res.Header.Get("Location") == "" || res.Header.Get("X-Click-Id") == "" {
		t.Fatalf("redirect headers %#v", res.Header)
	}
	return res.Header.Get("X-Click-Id")
}

func countEarnings(t *testing.T, env *harness.Env, p party, conversionID string) int {
	t.Helper()
	st, body := call(t, env, p.Client, http.MethodGet, "/api/v1/finance/earnings", "", nil)
	if st != 200 {
		t.Fatal(st)
	}
	n := 0
	for _, row := range rows(body) {
		if row["conversion_id"] == conversionID {
			n++
		}
	}
	return n
}

func hasResult(body map[string]any, result string) bool {
	for _, row := range rows(body) {
		if row["result"] == result {
			return true
		}
	}
	return false
}

func hasKind(body map[string]any, kind string) bool {
	for _, row := range rows(body) {
		if row["kind"] == kind {
			return true
		}
	}
	return false
}

func containsID(body map[string]any, id string) bool {
	for _, row := range rows(body) {
		if row["id"] == id {
			return true
		}
	}
	return false
}

func containsOrder(body map[string]any, order string) bool {
	for _, row := range rows(body) {
		if row["external_order_id"] == order {
			return true
		}
	}
	return false
}

func rows(body map[string]any) []map[string]any {
	raw, _ := body["data"].([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		if row, ok := item.(map[string]any); ok {
			out = append(out, row)
		}
	}
	return out
}

func rowsOf(body map[string]any, key string) []any {
	d, _ := body["data"].(map[string]any)
	list, _ := d[key].([]any)
	return list
}

func data(body map[string]any) map[string]any {
	d, _ := body["data"].(map[string]any)
	if d == nil {
		return map[string]any{}
	}
	return d
}

func num(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int64:
		return n
	case json.Number:
		i, _ := n.Int64()
		return i
	default:
		return -1
	}
}

func tokenOf(body map[string]any) string {
	d := data(body)
	return d["client_id"].(string) + "." + d["secret"].(string)
}

func nilMap(email, password string) map[string]any {
	return map[string]any{"email": email, "password": password}
}

func newClient() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar, Timeout: 30 * time.Second}
}

func call(t *testing.T, e *harness.Env, c *http.Client, method, path, tenant string, body any) (int, map[string]any) {
	t.Helper()
	return callHeader(t, e, c, method, path, tenant, body, "", "")
}

func callHeader(t *testing.T, e *harness.Env, c *http.Client, method, path, tenant string, body any, header, value string) (int, map[string]any) {
	t.Helper()
	var buf io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		buf = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, e.Base+path, buf)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if tenant != "" {
		req.Header.Set("X-Tenant-ID", tenant)
	}
	if header != "" {
		req.Header.Set(header, value)
	}
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	payload := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&payload)
	return res.StatusCode, payload
}

func callAuth(t *testing.T, e *harness.Env, path, auth string) (int, map[string]any) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, e.Base+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", auth)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	payload := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&payload)
	return res.StatusCode, payload
}

func mustUser(t *testing.T, env *harness.Env, email, password string) string {
	t.Helper()
	id, err := server.CreateActiveUser(t.Context(), env.Pool, email, password, "Owner")
	if err != nil {
		t.Fatal(err)
	}
	return id.String()
}

func grantOwner(t *testing.T, env *harness.Env, id string) error {
	t.Helper()
	uid, err := uuid.Parse(id)
	if err != nil {
		return err
	}
	return server.GrantPlatform(t.Context(), env.Pool, uid, "owner")
}
