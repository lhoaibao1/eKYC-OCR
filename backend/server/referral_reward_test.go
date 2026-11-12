package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Mời CTV (owner, 2026-11-07): the invited person qualifies → ONE ordinary order on the inviter in the MOI-CTV
// campaign, commission = the tier of the table, never two, paid like any order (member statements), never a partner case.

func TestReferralMigrationMatches(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "migrations", "0026_referral_rewards.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != referralRewardsSQL {
		t.Fatal("migrations/0026_referral_rewards.sql and referralRewardsSQL differ — keep them word for word")
	}
}

func tierRow(label string, from, to, amount int64) offerRate {
	return offerRate{Label: label, Kind: "fixed", AmountMinor: amount, FromMinor: from, ToMinor: to}
}

func TestReferralTierTable(t *testing.T) {
	good := []offerRate{tierRow("Trên 5 tr", 5_000_001, 0, 50000), tierRow("1–5 tr", 1_000_000, 5_000_000, 20000), tierRow("100k–1 tr", 100000, 999999, 10000)}
	for _, tc := range []struct {
		name  string
		rows  []offerRate
		ok    bool
		refer bool
	}{
		{"empty", nil, true, true},
		{"good", good, true, true},
		{"overlap", []offerRate{tierRow("a", 100000, 999999, 1), tierRow("b", 999999, 0, 2)}, false, true},
		{"open not last", []offerRate{tierRow("a", 100000, 0, 1), tierRow("b", 200000, 300000, 2)}, false, true},
		{"to < from", []offerRate{tierRow("a", 500000, 100000, 1)}, false, true},
		{"from 0", []offerRate{tierRow("a", 0, 100000, 1)}, false, true},
		{"same label", []offerRate{tierRow("Mức", 1, 10, 1), tierRow("mức ", 11, 0, 2)}, false, true},
		{"percent", []offerRate{{Label: "a", Kind: "percent", RateBps: 100, FromMinor: 1}}, false, true},
		{"no amount", []offerRate{tierRow("a", 1, 0, 0)}, false, true},
		{"tier on a partner campaign", []offerRate{tierRow("a", 1, 0, 1)}, false, false},
		{"plain row on a partner campaign", []offerRate{{Label: "a", Kind: "fixed", AmountMinor: 5}}, true, false},
	} {
		_, err := campaignOffer{CommissionRates: tc.rows}.cleanedFor(tc.refer)
		if (err == nil) != tc.ok {
			t.Fatalf("%s: %v", tc.name, err)
		}
	}
	clean, err := campaignOffer{CommissionRates: good}.cleanedFor(true)
	if err != nil || clean.CommissionRates[0].FromMinor != 100000 || clean.CommissionRates[2].ToMinor != 0 {
		t.Fatalf("not sorted by from: %+v %v", clean.CommissionRates, err)
	}
	for v, want := range map[int64]int64{0: 0, 99999: 0, 100000: 10000, 999999: 10000, 1_000_000: 20000, 5_000_000: 20000, 5_000_001: 50000, 9_000_000_000: 50000} {
		got, ok := pickTier(clean.CommissionRates, v)
		if (want == 0) == ok || got.AmountMinor != want {
			t.Fatalf("tier for %d: %+v %v want %d", v, got, ok, want)
		}
	}
	if _, ok := pickTier([]offerRate{tierRow("a", 100000, 200000, 1), tierRow("b", 500000, 0, 2)}, 300000); ok {
		t.Fatal("a value between tiers found a tier")
	}
	if tieredTable([]offerRate{{Label: "a", Kind: "fixed", AmountMinor: 5}}) || !tieredTable(good) {
		t.Fatal("tieredTable")
	}
}

type refFixture struct {
	t                     *testing.T
	s                     *Server
	ctx                   context.Context
	tenant, plan          uuid.UUID
	adv, project, camp    uuid.UUID // the partner campaign the invitees' own orders come from
	iadv, mproject, mcamp uuid.UUID // the internal advertiser and the MOI-CTV campaign
	users                 []uuid.UUID
}

type refPerson struct {
	user, member, pub uuid.UUID
	name              string
}

// resetOldReferralDraft: the test database may still hold the never-released first draft of referral_rewards
// (status / wallet columns); it is made again in today's shape.
func resetOldReferralDraft(t *testing.T, s *Server) {
	t.Helper()
	ctx := context.Background()
	var old bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'referral_rewards' AND column_name = 'wallet_credit_id')`).Scan(&old); err != nil {
		t.Fatal(err)
	}
	if old {
		if _, err := s.pool.Exec(ctx, `DROP TABLE IF EXISTS referral_reward_events; DROP TABLE referral_rewards`); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.pool.Exec(ctx, `DROP TABLE IF EXISTS referral_reward_events`); err != nil {
		t.Fatal(err)
	}
	s.ensureReferralRewards(ctx)
}

func newRefFixture(t *testing.T) *refFixture {
	s, _, _ := bootSignupServer(t) // works in a temporary directory: config/projects below is the test's own
	releaseAll(t, s)
	resetOldReferralDraft(t, s)
	ctx := context.Background()
	f := &refFixture{t: t, s: s, ctx: ctx, tenant: uuid.New(), plan: uuid.New(), adv: uuid.New(), project: uuid.New(), camp: uuid.New(), iadv: uuid.New(), mproject: uuid.New(), mcamp: uuid.New()}
	f.exec(`INSERT INTO tenants(id,slug,name,status) VALUES($1,$2,'Referral test','active')`, f.tenant, "ref-"+f.tenant.String())
	f.exec(`INSERT INTO plans(id,code,name) VALUES($1,$2,'Referral test')`, f.plan, "ref-"+f.plan.String())
	f.exec(`INSERT INTO plan_modules(plan_id,module_key) SELECT $1,key FROM modules`, f.plan)
	f.exec(`INSERT INTO licenses(tenant_id,plan_id,status,starts_at) VALUES($1,$2,'ACTIVE',now()-interval '1 hour')`, f.tenant, f.plan)
	if err := s.lite.ensureFixedRoles(ctx, f.tenant); err != nil {
		t.Fatal(err)
	}
	if err := s.lite.ensureKYC(ctx); err != nil {
		t.Fatal(err)
	}
	f.exec(`INSERT INTO advertisers(id,tenant_id,name,status,integration_status) VALUES($1,$2,'Referral partner','active','unconfigured')`, f.adv, f.tenant)
	f.exec(`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,'Partner project','active')`, f.project, f.tenant, f.adv)
	f.exec(`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission) VALUES($1,$2,$3,'Partner campaign',$4,'active','https://example.test',$5,'open','{"advertiser":{"model":"fixed","amount":1000},"publisher":{"model":"fixed","amount":500}}')`, f.camp, f.tenant, f.project, "REF-"+f.camp.String()[:8], hashToken(f.camp.String()))
	f.exec(`INSERT INTO advertisers(id,tenant_id,name,status,integration_status) VALUES($1,$2,'3RDVN (nội bộ)','active','unconfigured')`, f.iadv, f.tenant)
	f.exec(`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,'Mời CTV','active')`, f.mproject, f.tenant, f.iadv)
	f.exec(`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission,conversion_cap,created_at) VALUES($1,$2,$3,'Mời CTV','MOI-CTV','active','https://example.test/signup',$4,'open','{"advertiser":{"model":"fixed","fixed_minor":0},"publisher":{"model":"fixed","fixed_minor":0}}',0,now()-interval '1 day')`, f.mcamp, f.tenant, f.mproject, hashToken(f.mcamp.String()))
	if err := os.MkdirAll(projectConfigDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projectConfigDir, "MOI-CTV.json"), []byte(`{"code":"MOI-CTV","name":"Mời CTV","report":"orders","referral":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	projectConfigs.Lock()
	projectConfigs.byCode, projectConfigs.stamp = nil, ""
	projectConfigs.Unlock()
	t.Cleanup(func() {
		s.notifyWG.Wait()
		time.Sleep(200 * time.Millisecond) // background repricing after a table change
		for _, table := range []string{"member_statements", "referral_rewards", "member_referrals", "notifications", "conversion_assignments", "conversion_status_history", "outbox", "ledger_entries", "earnings", "conversions", "campaigns", "projects", "advertisers", "member_profiles", "publishers", "audit_logs", "tenant_users", "licenses"} {
			_, _ = s.pool.Exec(ctx, "DELETE FROM "+table+" WHERE tenant_id=$1", f.tenant)
		}
		_, _ = s.pool.Exec(ctx, `DELETE FROM tenants WHERE id=$1`, f.tenant)
		for _, u := range f.users {
			_, _ = s.pool.Exec(ctx, `DELETE FROM users WHERE id=$1`, u)
		}
		_, _ = s.pool.Exec(ctx, `DELETE FROM plans WHERE id=$1`, f.plan)
		projectConfigs.Lock()
		projectConfigs.byCode, projectConfigs.stamp = nil, ""
		projectConfigs.Unlock()
	})
	return f
}

func (f *refFixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.s.pool.Exec(f.ctx, sql, args...); err != nil {
		f.t.Fatal(err)
	}
}

func (f *refFixture) roleID(code string) uuid.UUID {
	f.t.Helper()
	var id string
	if err := f.s.lite.db.QueryRow(`SELECT id FROM roles WHERE tenant_id=? AND code=?`, f.tenant.String(), code).Scan(&id); err != nil {
		f.t.Fatal(err)
	}
	return uuid.MustParse(id)
}

func (f *refFixture) lookup(email string) refPerson {
	f.t.Helper()
	var p refPerson
	if err := f.s.pool.QueryRow(f.ctx, `SELECT u.id, tu.id, p.id, u.display_name FROM users u JOIN tenant_users tu ON tu.user_id=u.id AND tu.tenant_id=$1
JOIN publishers p ON p.tenant_id=$1 AND lower(p.email)=lower(u.email) WHERE u.email=$2`, f.tenant, email).Scan(&p.user, &p.member, &p.pub, &p.name); err != nil {
		f.t.Fatal(err)
	}
	f.users = append(f.users, p.user)
	return p
}

// staff: an admin-made member (approved record) with a role and, optionally, a manager.
func (f *refFixture) staff(role, name string, manager uuid.UUID) refPerson {
	f.t.Helper()
	email := strings.ToLower(name) + "-" + f.tenant.String()[:8] + "@example.test"
	f.exec(`INSERT INTO publishers(tenant_id,name,email,status) VALUES($1,$2,$3,'approved')`, f.tenant, name, email)
	mgr := ""
	if manager != uuid.Nil {
		mgr = manager.String()
	}
	if _, err := f.s.createPublisherAccount(f.ctx, f.tenant, name, email, "test-only-password-123", f.roleID(role), mgr, memberProfile{}); err != nil {
		f.t.Fatal(err)
	}
	return f.lookup(email)
}

// invitee: someone who signs up by themselves with referrer's code (same path as email / Google sign-up).
func (f *refFixture) invitee(name, phone string, referrer refPerson) refPerson {
	f.t.Helper()
	email := strings.ToLower(name) + "-" + f.tenant.String()[:8] + "@example.test"
	if _, err := f.s.createMemberAccount(f.ctx, newMember{Tenant: f.tenant, Email: email, Name: name, PasswordHash: "x", Phone: phone, Manager: referrer.member.String(), Source: "member.signup"}); err != nil {
		f.t.Fatal(err)
	}
	return f.lookup(email)
}

func (f *refFixture) kyc(p refPerson, status, idNumber string) {
	f.t.Helper()
	if _, err := f.s.lite.db.Exec(`INSERT INTO kyc_request (user_id, tenant_id, status, id_number, full_name, front_file, back_file, submitted_at) VALUES (?,?,?,?,?,'','',?)
ON CONFLICT(user_id) DO UPDATE SET status=excluded.status, id_number=excluded.id_number`, p.user.String(), f.tenant.String(), status, idNumber, p.name, time.Now().Unix()); err != nil {
		f.t.Fatal(err)
	}
}

// order: one of the invitee's own orders on the partner campaign (or on another campaign).
func (f *refFixture) orderOn(camp, project uuid.UUID, p refPerson, amount int64, status string) uuid.UUID {
	f.t.Helper()
	var id uuid.UUID
	if err := f.s.pool.QueryRow(f.ctx, `INSERT INTO conversions(tenant_id,campaign_id,project_id,publisher_id,external_order_id,status,sale_amount,advertiser_payout,publisher_commission,network_revenue,approved_at)
VALUES($1,$2,$3,$4,$5,$6,$7,1000,500,500,now()) RETURNING id`, f.tenant, camp, project, p.pub, "ORD-"+uuid.NewString()[:8], status, amount).Scan(&id); err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f *refFixture) order(p refPerson, amount int64, status string) uuid.UUID {
	return f.orderOn(f.camp, f.project, p, amount, status)
}

func (f *refFixture) scan() referralScanResult {
	f.t.Helper()
	res, err := f.s.scanReferralRewards(f.ctx, f.tenant, uuid.Nil)
	if err != nil {
		f.t.Fatal(err)
	}
	return res
}

type moiOrder struct {
	id                         uuid.UUID
	code, status               string
	pub                        uuid.UUID
	sale, payout, commission   int64
	params                     map[string]string
	source                     uuid.UUID
	rewardConversion           *uuid.UUID
	rowsForInvitee, moiForPubs int
}

// moi: the MOI-CTV order made for an invitee (id uuid.Nil = none).
func (f *refFixture) moi(invitee refPerson) moiOrder {
	f.t.Helper()
	var o moiOrder
	_ = f.s.pool.QueryRow(f.ctx, `SELECT count(*) FROM referral_rewards WHERE tenant_id=$1 AND invitee_member_id=$2`, f.tenant, invitee.member).Scan(&o.rowsForInvitee)
	var meta string
	err := f.s.pool.QueryRow(f.ctx, `SELECT c.id, c.external_order_id, c.status, c.publisher_id, c.sale_amount, c.advertiser_payout, c.publisher_commission, c.metadata, rr.source_conversion_id, rr.conversion_id
FROM referral_rewards rr JOIN conversions c ON c.id = rr.conversion_id WHERE rr.tenant_id=$1 AND rr.invitee_member_id=$2`, f.tenant, invitee.member).
		Scan(&o.id, &o.code, &o.status, &o.pub, &o.sale, &o.payout, &o.commission, &meta, &o.source, &o.rewardConversion)
	if err != nil {
		return o
	}
	o.params = metadataParams(meta)
	return o
}

func (f *refFixture) moiCount() int {
	f.t.Helper()
	var n int
	_ = f.s.pool.QueryRow(f.ctx, `SELECT count(*) FROM conversions WHERE tenant_id=$1 AND campaign_id=$2`, f.tenant, f.mcamp).Scan(&n)
	return n
}

func (f *refFixture) call(handler http.HandlerFunc, p refPerson, method, path string, body any, id uuid.UUID, want int) map[string]any {
	f.t.Helper()
	raw, _ := json.Marshal(body)
	r := httptest.NewRequest(method, path, bytes.NewReader(raw)).WithContext(platformhttp.WithTenant(platformhttp.WithUser(f.ctx, p.user), f.tenant, p.member))
	if id != uuid.Nil {
		route := chi.NewRouteContext()
		route.URLParams.Add("id", id.String())
		r = r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, route))
	}
	rr := httptest.NewRecorder()
	handler(rr, r)
	if rr.Code != want {
		f.t.Fatalf("%s %s: %d want %d: %s", method, path, rr.Code, want, rr.Body.String())
	}
	var out map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &out)
	return out
}

func (f *refFixture) table(admin refPerson, rows []offerRate, want int) {
	f.t.Helper()
	f.call(f.s.putCampaignOffer, admin, "PUT", "/", map[string]any{"commission_rates": rows}, f.mcamp, want)
}

func setFeatures(t *testing.T, s *Server, on string) {
	t.Helper()
	if err := s.lite.SaveTenantSetting(context.Background(), uuid.Nil, releaseItemsKey, on); err != nil {
		t.Fatal(err)
	}
	featureCache.Lock()
	featureCache.at = time.Time{}
	featureCache.Unlock()
}

func TestReferralOrderFlow(t *testing.T) {
	f := newRefFixture(t)
	s, ctx := f.s, f.ctx
	admin := f.staff("admin", "RefAdmin", uuid.Nil)
	hod := f.staff("hod", "RefHod", uuid.Nil)
	am := f.staff("am", "RefAm", hod.member)
	tl := f.staff("team_lead", "RefLead", am.member)
	pubRef := f.staff("publisher", "RefPub", tl.member)
	if got := s.referralCampaignID(ctx, f.tenant); got != f.mcamp {
		t.Fatalf("MOI-CTV campaign not found from its config file: %v", got)
	}

	// Feature off: only TeamLead / AM codes; a Publisher's code is unknown; no scan.
	setFeatures(t, s, `{"on":[]}`)
	pubCode, _ := s.lite.ReferralCode(ctx, f.tenant, pubRef.member)
	tlCode, _ := s.lite.ReferralCode(ctx, f.tenant, tl.member)
	if _, err := s.resolveReferral(ctx, f.tenant, pubCode); !errors.Is(err, errReferralUnknown) {
		t.Fatalf("feature off, Publisher code accepted: %v", err)
	}
	if got, err := s.resolveReferral(ctx, f.tenant, tlCode); err != nil || got != tl.member.String() {
		t.Fatalf("TeamLead code: %v %v", got, err)
	}
	if res, _ := s.scanReferralRewards(ctx, f.tenant, uuid.Nil); res.Checked != 0 {
		t.Fatal("scan ran with the feature off")
	}
	f.call(s.myReferralPeople, tl, "GET", "/", nil, uuid.Nil, 404)
	setFeatures(t, s, `{"on":["*"]}`)
	if got, err := s.resolveReferral(ctx, f.tenant, pubCode); err != nil || got != pubRef.member.String() {
		t.Fatalf("feature on, Publisher code refused: %v %v", got, err)
	}
	if !s.lite.canRefer(ctx, hod.member, s.referralRoles(ctx)) || s.lite.canRefer(ctx, admin.member, s.referralRoles(ctx)) {
		t.Fatal("HOD must refer, admin must not")
	}

	// Someone who signed up before the campaign start never counts.
	early := f.invitee("RefEarly", "0911000001", tl)
	f.exec(`UPDATE member_referrals SET created_at = (SELECT created_at FROM campaigns WHERE id = $2) - interval '1 hour' WHERE invitee_member_id = $1`, early.member, f.mcamp)
	f.kyc(early, "approved", "001100000001")
	f.order(early, 2_000_000, "approved")

	// A: invited by the TeamLead → managed by the TeamLead. Empty table: nothing.
	a := f.invitee("RefA", "0911000002", tl)
	if mgr, _ := s.lite.Managers(ctx, f.tenant); mgr[a.member] != tl.member {
		t.Fatalf("A's manager: %v", mgr[a.member])
	}
	f.kyc(a, "approved", "001100000002")
	orderA := f.order(a, 2_000_000, "approved")
	if res := f.scan(); res.Checked != 0 || f.moiCount() != 0 {
		t.Fatalf("an order with an empty table: %+v", res)
	}

	// The table: duplicate labels / overlaps refused, a tier on a partner campaign refused; the good one sorted.
	f.table(admin, []offerRate{tierRow("Mức", 100000, 999999, 10000), tierRow("mức", 1_000_000, 0, 20000)}, 400)
	f.table(admin, []offerRate{tierRow("a", 100000, 999999, 10000), tierRow("b", 999999, 0, 20000)}, 400)
	f.call(s.putCampaignOffer, admin, "PUT", "/", map[string]any{"commission_rates": []offerRate{tierRow("a", 1, 0, 1)}}, f.camp, 400)
	f.table(admin, []offerRate{tierRow("Trên 5 tr", 5_000_001, 0, 50000), tierRow("1–5 tr", 1_000_000, 5_000_000, 20000), tierRow("100k–1 tr", 100000, 999999, 10000)}, 200)
	got := f.call(s.getCampaign, admin, "GET", "/", nil, f.mcamp, 200)["data"].(map[string]any)["offer"].(map[string]any)
	if got["referral"] != true || got["commission_rates"].([]any)[0].(map[string]any)["from_minor"].(float64) != 100000 {
		t.Fatalf("offer API: %v", got)
	}
	if got := f.call(s.getCampaign, admin, "GET", "/", nil, f.camp, 200)["data"].(map[string]any)["offer"].(map[string]any); got["referral"] != false {
		t.Fatal("partner campaign marked referral")
	}

	// A's eKYC: none → pending → exempt never counts; approved → one approved order.
	f.kyc(a, "pending", "001100000002")
	if f.scan(); f.moiCount() != 0 {
		t.Fatal("order with eKYC pending")
	}
	if err := s.lite.ensureKYCExempt(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.lite.db.Exec(`INSERT INTO kyc_exempt (user_id, tenant_id, granted_by, granted_at) VALUES (?,?,?,?)`, a.user.String(), f.tenant.String(), admin.user.String(), time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	if f.scan(); f.moiCount() != 0 {
		t.Fatal("a KYC exemption counted")
	}
	// An admin's price for the AM on MOI-CTV (should not be possible, set straight in the table): the referrer still
	// gets the whole tier, the AM nothing.
	if err := s.lite.ensureSplit(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.lite.db.Exec(`INSERT INTO member_price(tenant_id, campaign_id, tenant_user_id, level, kind, amount, first_amount, updated_at) VALUES (?,?,?,?,?,?,NULL,?)`,
		f.tenant.String(), f.mcamp.String(), am.member.String(), "", "fixed", 5000, time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	f.kyc(a, "approved", "001100000002")
	if res := f.scan(); res.Approved != 1 {
		t.Fatalf("A: %+v", res)
	}
	oa := f.moi(a)
	rdA := ""
	_ = s.lite.db.QueryRow(`SELECT rd FROM member_number WHERE tenant_user_id = ?`, a.member.String()).Scan(&rdA)
	wantCode := "MOICTV-" + strings.ToUpper(strings.ReplaceAll(a.member.String(), "-", "")[:8])
	if rdA != "" {
		wantCode = "MOICTV-" + strings.ToUpper(rdA)
	}
	if oa.id == uuid.Nil || oa.status != "approved" || oa.pub != tl.pub || oa.sale != 0 || oa.payout != 0 || oa.commission != 20000 || oa.code != wantCode {
		t.Fatalf("A's MOI-CTV order: %+v (want %s)", oa, wantCode)
	}
	if oa.params["_tier_value"] != "2000000" || oa.params["_biz_status"] != "approved" || oa.params["referral_source_conversion"] != orderA.String() ||
		oa.source != orderA || oa.rewardConversion == nil || *oa.rewardConversion != oa.id || oa.params["referral_invitee_member"] != a.member.String() {
		t.Fatalf("A's order params / dedup row: %+v", oa)
	}
	ownDefault := int64(0)
	want := s.orderEarnings(ctx, f.tenant, oa.id, f.mcamp, f.mproject, tl.pub, 0, ownDefault, oa.params, time.Now())
	if len(want) != 1 || want[0].Pub != tl.pub || want[0].Amount != 20000 {
		t.Fatalf("earnings of A's order (no manager share, no Khoán): %+v", want)
	}
	// Khoán / Chia refused and hidden on MOI-CTV.
	if problems, err := s.applyPricingChanges(ctx, f.tenant, am.member, []pricingChange{{Campaign: f.mcamp, Kind: "fixed", Amount: 1000}}, ""); err != nil || len(problems) != 1 {
		t.Fatalf("price on MOI-CTV: %v %v", problems, err)
	}
	if err := s.setMemberRate(ctx, f.tenant, f.mcamp, "", tl.member, pubRef.member, tl.member, false, &splitRate{Kind: "fixed", Amount: 1}); err == nil {
		t.Fatal("split on MOI-CTV accepted")
	}
	camps, _ := s.pricingCampaigns(ctx, f.tenant)
	for _, c := range camps {
		if c.id == f.mcamp {
			t.Fatal("MOI-CTV on Khoán hoa hồng")
		}
	}
	// Again, and another order of A's: still one order.
	f.order(a, 3_000_000, "paid")
	f.scan()
	if f.moiCount() != 1 || f.moi(a).rowsForInvitee != 1 {
		t.Fatal("A got two orders")
	}
	if f.moi(early).id != uuid.Nil {
		t.Fatal("signed up before the start, still an order")
	}

	// The table changes: the order follows it (auto earnings off: the order's commission is repriced).
	f.table(admin, []offerRate{tierRow("Trên 5 tr", 5_000_001, 0, 50000), tierRow("1–5 tr", 1_000_000, 5_000_000, 25000), tierRow("100k–1 tr", 100000, 999999, 10000)}, 200)
	if _, err := s.recomputeCampaign(ctx, f.tenant, f.mcamp); err != nil {
		t.Fatal(err)
	}
	if o := f.moi(a); o.commission != 25000 {
		t.Fatalf("after the table change: %d", o.commission)
	}

	// The order is paid through the member statement like any order (tier amount, the referrer only).
	period := time.Now().In(vnZone).Format("2006-01")
	s.ensureMemberStatements(ctx)
	live, err := s.memberEarnings(ctx, f.tenant, period)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range live[tl.pub] {
		if c.ID == oa.id {
			found = c.Amount == 25000 && c.Kind == "own" && c.Campaign == "MOI-CTV"
		}
	}
	for _, c := range live[am.pub] {
		if c.ID == oa.id {
			t.Fatal("the AM has a share of a MOI-CTV order")
		}
	}
	if !found {
		t.Fatalf("MOI-CTV order not in the TeamLead's member statement: %+v", live[tl.pub])
	}

	// …and is no partner's case: not in a statement for the internal advertiser, not in the Đối soát app's cases.
	s.ensureFinance(ctx)
	partnerCases := func(adv uuid.UUID) int64 {
		tx, err := s.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		var st uuid.UUID
		if err := tx.QueryRow(ctx, `INSERT INTO finance_statements (tenant_id, advertiser_id, period) VALUES ($1,$2,$3) RETURNING id`, f.tenant, adv, period).Scan(&st); err != nil {
			t.Fatal(err)
		}
		n, err := s.rebuildStatement(ctx, tx, f.tenant, st, adv, period)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if partnerCases(f.iadv) != 0 || partnerCases(f.adv) == 0 {
		t.Fatal("MOI-CTV orders in a partner statement (or the partner's own missing)")
	}
	s.ensureCaseAssignments(ctx)
	rows, err := s.pool.Query(ctx, idCasesSQL, f.tenant, nil, nil, nil, 1000, s.referralProjects(ctx, f.tenant))
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var x idCaseRow
		if err := rows.Scan(&x.ID, &x.Order, &x.CampaignID, &x.CampaignCode, &x.CampaignName, &x.ProjectID, &x.ProjectName, &x.PartnerName, &x.PartnerID,
			&x.PublisherID, &x.PublisherName, &x.Status, &x.SaleAmount, &x.AdvertiserPay, &x.CreatedAt, &x.ApprovedAt, &x.UpdatedAt, &x.Metadata,
			&x.AssignedAt, &x.AssignFrom, &x.AssignTo, &x.AssignCount); err != nil {
			t.Fatal(err)
		}
		if x.CampaignID == f.mcamp {
			t.Fatal("MOI-CTV order among the Đối soát app's partner cases")
		}
	}
	rows.Close()

	// B: invited by a Publisher → managed by that Publisher's TeamLead; the order goes to the Publisher. Orders below
	// every tier, of value 0, or pending wait; then 12 scans at once make one order.
	b := f.invitee("RefB", "0911000003", pubRef)
	if mgr, _ := s.lite.Managers(ctx, f.tenant); mgr[b.member] != tl.member {
		t.Fatalf("B's manager should be the Publisher's TeamLead: %v", mgr[b.member])
	}
	f.kyc(b, "approved", "001100000003")
	f.order(b, 50000, "approved")
	f.order(b, 0, "approved")
	f.order(b, 900000, "pending")
	if f.scan(); f.moi(b).id != uuid.Nil {
		t.Fatal("an order below the lowest tier / of value 0 / pending counted")
	}
	f.order(b, 500000, "approved")
	var wg sync.WaitGroup
	errs := make(chan error, 12)
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.scanReferralRewards(ctx, f.tenant, uuid.Nil)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if ob := f.moi(b); ob.rowsForInvitee != 1 || ob.pub != pubRef.pub || ob.commission != 10000 || ob.status != "approved" {
		t.Fatalf("parallel scans: %+v", ob)
	}
	var nB int
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM conversions WHERE campaign_id=$1 AND publisher_id=$2`, f.mcamp, pubRef.pub).Scan(&nB)
	if nB != 1 {
		t.Fatalf("%d MOI-CTV orders for B's inviter", nB)
	}

	// Cancelling an approved order with auto earnings off (no earnings booked): cancelled, nothing owed.
	if code, msg, _ := s.setLeadStatus(ctx, f.tenant, dataScope{All: true}, admin.user, f.moi(b).id, "cancelled", "đơn nguồn huỷ"); code != http.StatusOK {
		t.Fatalf("cancel B's order: %d %s", code, msg)
	}
	if ob := f.moi(b); ob.status != "cancelled" || ob.commission != 0 {
		t.Fatalf("cancelled order: %+v", ob)
	}
	f.scan()
	if f.moi(b).rowsForInvitee != 1 || f.moiCount() != 2 {
		t.Fatal("a cancelled MOI-CTV order was made again")
	}

	// C: same CCCD as the inviter → held, with the reason; approving it in Xử lý lead pays the tier.
	f.kyc(tl, "approved", "079200000099")
	c := f.invitee("RefC", "0911000005", tl)
	f.kyc(c, "approved", "079200000099")
	f.order(c, 1_500_000, "approved")
	if res := f.scan(); res.Held != 1 || res.Approved != 0 {
		t.Fatalf("same CCCD not held: %+v", res)
	}
	oc := f.moi(c)
	if oc.status != "hold" || oc.params["_biz_status"] != "hold" || !strings.Contains(oc.params["referral_flags"], "CCCD") {
		t.Fatalf("held order: %+v", oc)
	}
	if code, msg, _ := s.setLeadStatus(ctx, f.tenant, dataScope{All: true}, admin.user, oc.id, "approved", "đã gọi xác minh"); code != http.StatusOK {
		t.Fatalf("approve held order: %d %s", code, msg)
	}
	if oc = f.moi(c); oc.status != "approved" || oc.commission != 25000 {
		t.Fatalf("approved held order: %+v", oc)
	}
	// A locked member statement holding it: the order can no longer be cancelled.
	if _, err := s.buildMemberStatements(ctx, f.tenant, period, []uuid.UUID{tl.pub}, uuid.Nil, false); err != nil {
		t.Fatal(err)
	}
	f.exec(`UPDATE member_statements SET status='locked' WHERE tenant_id=$1 AND publisher_id=$2 AND period=$3`, f.tenant, tl.pub, period)
	if code, _, _ := s.setLeadStatus(ctx, f.tenant, dataScope{All: true}, admin.user, oc.id, "cancelled", ""); code == http.StatusOK {
		t.Fatal("cancelled an order of a locked member statement")
	}
	if f.moi(c).status != "approved" {
		t.Fatal("order changed under a locked statement")
	}
	var gross int64
	_ = s.pool.QueryRow(ctx, `SELECT gross FROM member_statements WHERE tenant_id=$1 AND publisher_id=$2 AND period=$3`, f.tenant, tl.pub, period).Scan(&gross)
	if gross != 50000 { // A 25.000 + C 25.000
		t.Fatalf("TeamLead's statement gross %d", gross)
	}

	// D: the inviter is locked → no order and no row (waits); unlocked → the order comes.
	pub2 := f.staff("publisher", "RefPubTwo", tl.member)
	d := f.invitee("RefD", "0911000006", pub2)
	f.kyc(d, "approved", "001100000006")
	f.order(d, 200000, "approved")
	f.exec(`UPDATE publishers SET status='disabled' WHERE id=$1`, pub2.pub)
	if f.scan(); f.moi(d).rowsForInvitee != 0 {
		t.Fatal("order / row for a locked inviter")
	}
	f.exec(`UPDATE publishers SET status='approved' WHERE id=$1`, pub2.pub)
	if f.scan(); f.moi(d).pub != pub2.pub {
		t.Fatal("no order after the inviter was unlocked")
	}

	// A paused campaign makes nothing; active again, it does.
	e := f.invitee("RefE", "0911000008", tl)
	f.kyc(e, "approved", "001100000009")
	old := f.order(e, 2_000_000, "approved") // approved before E signed up: never counts
	f.exec(`UPDATE conversion_status_history SET at = now() - interval '2 days' WHERE conversion_id=$1`, old)
	f.exec(`UPDATE conversions SET created_at = now() - interval '3 days', approved_at = now() - interval '2 days' WHERE id=$1`, old)
	if f.scan(); f.moi(e).rowsForInvitee != 0 {
		t.Fatal("an order from before the sign-up counted")
	}
	f.exec(`UPDATE campaigns SET status='paused' WHERE id=$1`, f.mcamp)
	laterE := f.order(e, 400000, "approved")
	if res := f.scan(); res.Checked != 0 || f.moi(e).rowsForInvitee != 0 {
		t.Fatal("a paused campaign made an order")
	}
	f.exec(`UPDATE campaigns SET status='active' WHERE id=$1`, f.mcamp)
	if f.scan(); f.moi(e).source != laterE {
		t.Fatal("E's later order not used")
	}

	// F: an order reassigned away between the scan and the write makes nothing.
	fi := f.invitee("RefF", "0911000010", tl)
	f.kyc(fi, "approved", "001100000011")
	orderF := f.order(fi, 300000, "approved")
	cand := referralCandidate{Invitee: fi.member, Referrer: tl.member, InviteePub: fi.pub, InviteeUser: fi.user, InviteeName: fi.name}
	f.exec(`UPDATE conversions SET publisher_id=$2 WHERE id=$1`, orderF, a.pub)
	if outcome, err := s.creditReferral(ctx, f.tenant, cand, referralOrder{ID: orderF, Code: "x", Amount: 300000}); err != nil || outcome != "" || f.moi(fi).rowsForInvitee != 0 {
		t.Fatalf("reassigned order: %q %v", outcome, err)
	}

	// G: a MOI-CTV order of the invitee's own is never a source order.
	g := f.invitee("RefG", "0911000012", tl)
	f.kyc(g, "approved", "001100000012")
	f.orderOn(f.mcamp, f.mproject, g, 2_000_000, "approved")
	if f.scan(); f.moi(g).rowsForInvitee != 0 {
		t.Fatal("a MOI-CTV order counted as the source")
	}

	// H: the code is taken (an RD used again) → suffixed; no RD → the member id.
	h := f.invitee("RefH", "0911000014", tl)
	f.kyc(h, "approved", "001100000014")
	rdH := ""
	_ = s.lite.db.QueryRow(`SELECT rd FROM member_number WHERE tenant_user_id = ?`, h.member.String()).Scan(&rdH)
	shortH := strings.ToUpper(strings.ReplaceAll(h.member.String(), "-", "")[:8])
	if rdH != "" {
		f.exec(`INSERT INTO conversions(tenant_id,campaign_id,project_id,external_order_id,status,sale_amount,advertiser_payout,publisher_commission,network_revenue) VALUES($1,$2,$3,$4,'cancelled',0,0,0,0)`, f.tenant, f.mcamp, f.mproject, "MOICTV-"+strings.ToUpper(rdH))
	}
	f.order(h, 1_200_000, "approved")
	f.scan()
	wantH := "MOICTV-" + shortH
	if rdH != "" {
		wantH = "MOICTV-" + strings.ToUpper(rdH) + "-" + shortH
	}
	if oh := f.moi(h); oh.code != wantH {
		t.Fatalf("taken code: %q want %q", oh.code, wantH)
	}
	k := f.invitee("RefK", "0911000016", tl)
	f.kyc(k, "approved", "001100000016")
	if _, err := s.lite.db.Exec(`DELETE FROM member_number WHERE tenant_user_id = ?`, k.member.String()); err != nil {
		t.Fatal(err)
	}
	f.order(k, 1_200_000, "approved")
	f.scan()
	if ok := f.moi(k); ok.code != "MOICTV-"+strings.ToUpper(strings.ReplaceAll(k.member.String(), "-", "")[:8]) {
		t.Fatalf("no RD: %q", ok.code)
	}

	// The member page: my invitees with where each stands, the table read only, what my orders earned.
	pending := f.invitee("RefP", "0911000018", tl)
	f.kyc(pending, "pending", "001100000018")
	people := f.call(s.myReferralPeople, tl, "GET", "/?page=1&page_size=50", nil, uuid.Nil, 200)["data"].(map[string]any)
	status := map[string]string{}
	for _, it := range people["items"].([]any) {
		m := it.(map[string]any)
		status[m["name"].(string)] = m["status"].(string) + "/" + m["order_state"].(string)
	}
	for name, st := range map[string]string{"RefEarly": "not_eligible/", "RefA": "ordered/approved", "RefC": "ordered/approved", "RefF": "waiting_order/", "RefP": "kyc_pending/"} {
		if status[name] != st {
			t.Fatalf("people: %v", status)
		}
	}
	program := people["program"].(map[string]any)
	if program["active"] != true || len(program["tiers"].([]any)) != 3 || people["earned"].(float64) < 50000 {
		t.Fatalf("program / earned: %v %v", program, people["earned"])
	}
	ref := f.call(s.myReferral, tl, "GET", "/", nil, uuid.Nil, 200)["data"].(map[string]any)
	if rw, _ := ref["reward"].(map[string]any); rw == nil || rw["campaign"].(map[string]any)["code"] != "MOI-CTV" {
		t.Fatalf("myReferral reward block: %v", ref["reward"])
	}
	f.call(s.myReferralPeople, admin, "GET", "/", nil, uuid.Nil, 403)

	// Deleting a member drops their invitations.
	f.call(s.deletePublisher, admin, "DELETE", "/", nil, pending.pub, 200)
	var n int
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM member_referrals WHERE invitee_member_id=$1`, pending.member).Scan(&n)
	if n != 0 {
		t.Fatal("member_referrals row left after the member was deleted")
	}
}
