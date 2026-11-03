package server

import (
	"context"
	"encoding/json"
	"fmt"
	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	"github.com/google/uuid"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPartnerStatusAndMoney(t *testing.T) {
	for _, tc := range []struct{ status, confirmed, want string }{{"0", "0", "pending"}, {"1", "0", "hold"}, {"1", "1", "approved"}, {"2", "0", "rejected"}} {
		got, err := atTransactionStatus(atTransaction{"status": json.Number(tc.status), "is_confirmed": json.Number(tc.confirmed)})
		if err != nil || got != tc.want {
			t.Fatalf("status %s/%s: %s %v", tc.status, tc.confirmed, got, err)
		}
	}
	if _, err := atTransactionStatus(atTransaction{"status": "bad"}); err == nil {
		t.Fatal("invalid status accepted")
	}
	for _, v := range []any{nil, "bad", "NaN", "Inf", "-1", "9223372036854775808"} {
		if _, err := partnerAmount(v); err == nil {
			t.Fatalf("invalid amount accepted: %v", v)
		}
	}
	if got, err := partnerAmount(json.Number("1072000000.0")); err != nil || got != 1072000000 {
		t.Fatalf("money: %d %v", got, err)
	}
}

func TestPartnerTransactionTimestamp(t *testing.T) {
	stamp := partnerTransactionTime(atTransaction{"transaction_time": "2026-09-30T20:03:17", "time_zone": "+07:00"})
	if stamp == nil || stamp.Format(time.RFC3339) != "2026-09-30T13:03:17Z" {
		t.Fatalf("partner timestamp: %v", stamp)
	}
	if partnerTransactionTime(atTransaction{"transaction_time": "invalid"}) != nil {
		t.Fatal("invalid timestamp accepted")
	}
}
func TestPartnerPaginationAndParameters(t *testing.T) {
	pages := 0
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pages++
		if r.URL.Query().Get("offset") != fmt.Sprint((pages-1)*100) || r.URL.Query().Has("page") {
			t.Error("transactions must use offset, not page")
		}
		if r.Header.Get("Authorization") != "Token test-key" || r.URL.Query().Get("merchant") != "test-merchant" {
			t.Error("incorrect API authentication/filter")
		}
		rows := []atTransaction{}
		for i := 0; i < 100; i++ {
			merchant := "other"
			if i%2 == 0 {
				merchant = "test-merchant"
			}
			rows = append(rows, atTransaction{"merchant": merchant, "id": fmt.Sprintf("%d-%d", pages, i), "transaction_id": fmt.Sprintf("order-%d-%d", pages, i)})
		}
		if pages == 2 {
			rows = rows[:1]
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": rows, "total": 101})
	}))
	defer ts.Close()
	rows, err := fetchAccesstradeWithClient(context.Background(), ts.Client(), ts.URL, "test-key", "test-merchant", time.Now().Add(-time.Hour), time.Now(), 0)
	if err != nil || pages != 2 || len(rows) != 51 {
		t.Fatalf("pagination: %d pages, %d rows, %v", pages, len(rows), err)
	}
	flat := flatParams(atTransaction{"id": json.Number("6997817930567730686"), "_extra": map[string]any{"parameters": map[string]any{"sub1": "wrong"}, "sub_params": map[string]any{"sub1": "RD260076_NNF006"}}})
	if flat["id"] != "6997817930567730686" || memberSubCode(flat["sub1"]) != "RD260076" {
		t.Fatalf("lost id/sub: %v", flat)
	}
}
func TestPartnerMalformedResponse(t *testing.T) {
	for _, body := range []string{`{"error":"invalid key"}`, `{"total":2,"data":[]}`, `invalid json`} {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) }))
		_, err := fetchAccesstradeWithClient(context.Background(), ts.Client(), ts.URL, "key", "test", time.Now(), time.Now(), 0)
		ts.Close()
		if err == nil {
			t.Fatalf("accepted incomplete response: %s", body)
		}
	}
}

func TestPartnerConversionIdentity(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"total":2,"data":[{"merchant":"test","id":"same","transaction_id":"same-order","conversion_id":"c1"},{"merchant":"test","id":"same","transaction_id":"same-order","conversion_id":"c2"}]}`)
	}))
	defer ts.Close()
	rows, err := fetchAccesstradeWithClient(context.Background(), ts.Client(), ts.URL, "key", "test", time.Now(), time.Now(), 0)
	if err != nil || len(rows) != 2 {
		t.Fatalf("independent conversions collapsed: %v", err)
	}
}

func TestPartnerSyncCalendarRange(t *testing.T) {
	now := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
	since, until := partnerSyncRange(partnerSyncConfig{Since: "2026-08-01", Until: "2026-08-31"}, now)
	if since.UTC().Format(time.RFC3339) != "2026-07-31T17:00:00Z" || until.UTC().Format(time.RFC3339) != "2026-08-31T16:59:59Z" {
		t.Fatalf("calendar range: %v %v", since, until)
	}
	_, until = partnerSyncRange(partnerSyncConfig{Since: "2026-08-01"}, now)
	if !until.Equal(now.Add(24 * time.Hour)) {
		t.Fatal("open range must reach a day ahead (partner local time stamped as UTC)")
	}
}
func TestPartnerImportIdempotentAndConfirmedEarnings(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	withAutoEarnings(t, s, tenant)
	ctx := context.Background()
	adv, project, camp, pub := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO advertisers(id,tenant_id,name,status,integration_status) VALUES($1,$2,'Sync test','active','unconfigured')`, adv, tenant)
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM ledger_entries WHERE conversion_id IN (SELECT id FROM conversions WHERE campaign_id=$1)`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM earnings WHERE conversion_id IN (SELECT id FROM conversions WHERE campaign_id=$1)`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM conversions WHERE campaign_id=$1`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM campaigns WHERE id=$1`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM projects WHERE id=$1`, project)
		_, _ = s.pool.Exec(ctx, `DELETE FROM advertisers WHERE id=$1`, adv)
		_, _ = s.pool.Exec(ctx, `DELETE FROM publishers WHERE id=$1`, pub)
	})
	exec(`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,'Sync test','active')`, project, tenant, adv)
	exec(`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission) VALUES($1,$2,$3,'Sync test',$4,'active','https://example.test',$5,'open','{"advertiser":{"model":"percent","rate_bps":200},"publisher":{"model":"percent","rate_bps":100}}')`, camp, tenant, project, camp.String(), hashToken(camp.String()))
	exec(`INSERT INTO publishers(id,tenant_id,name,email,status) VALUES($1,$2,'Sync test',$3,'approved')`, pub, tenant, pub.String()+"@example.test")
	row := atTransaction{"transaction_id": "sync-test-order", "status": json.Number("1"), "is_confirmed": json.Number("0"), "transaction_value": json.Number("10000000"), "commission": json.Number("200000"), "transaction_time": "2026-09-30T20:03:17", "time_zone": "+00:00", "_extra": map[string]any{"sub_params": map[string]any{"sub1": "RD260076_NNF006"}}}
	cfg := partnerSyncConfig{MemberSub: "sub1"}
	outcome, matched, err := s.importTransaction(ctx, tenant, camp, cfg, row, nil)
	if err != nil || matched || outcome != "created" {
		t.Fatalf("first import: %s %v %v", outcome, matched, err)
	}
	// ACCESSTRADE "+00:00" is really Vietnam time: 20:03 VN = 13:03 UTC.
	var occurred time.Time
	if err := s.pool.QueryRow(ctx, `SELECT created_at FROM conversions WHERE campaign_id=$1`, camp).Scan(&occurred); err != nil || occurred.UTC().Format(time.RFC3339) != "2026-09-30T13:03:17Z" {
		t.Fatalf("stored source date: %v %v", occurred, err)
	}
	outcome, _, err = s.importTransaction(ctx, tenant, camp, cfg, row, nil)
	if err != nil || outcome != "unchanged" {
		t.Fatalf("repeat import: %s %v", outcome, err)
	}
	var count int
	if err = s.pool.QueryRow(ctx, `SELECT count(*) FROM earnings WHERE conversion_id IN(SELECT id FROM conversions WHERE campaign_id=$1)`, camp).Scan(&count); err != nil || count != 0 {
		t.Fatalf("unconfirmed earnings %d %v", count, err)
	}
	row["is_confirmed"] = json.Number("1")
	_, _, err = s.importTransaction(ctx, tenant, camp, cfg, row, nil)
	if err != nil {
		t.Fatal(err)
	}
	// A subsequently identified publisher must receive exactly one earning, even
	// if the unassigned order had already been confirmed by the partner.
	codes := map[string]uuid.UUID{"RD260076": pub}
	outcome, matched, err = s.importTransaction(ctx, tenant, camp, cfg, row, codes)
	if err != nil || !matched || outcome != "updated" {
		t.Fatalf("assign approved: %s %v %v", outcome, matched, err)
	}
	_, _, err = s.importTransaction(ctx, tenant, camp, cfg, row, codes)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.pool.QueryRow(ctx, `SELECT count(*) FROM earnings WHERE conversion_id IN(SELECT id FROM conversions WHERE campaign_id=$1)`, camp).Scan(&count); err != nil || count != 1 {
		t.Fatalf("duplicate/missing earnings %d %v", count, err)
	}
	row["status"] = json.Number("2")
	_, _, err = s.importTransaction(ctx, tenant, camp, cfg, row, codes)
	if err != nil {
		t.Fatal(err)
	}
	var status string
	if err = s.pool.QueryRow(ctx, `SELECT status FROM conversions WHERE campaign_id=$1`, camp).Scan(&status); err != nil || status != "cancelled" {
		t.Fatalf("reversal: %s %v", status, err)
	}
	outcome, _, err = s.importTransaction(ctx, tenant, camp, cfg, row, codes)
	if err != nil || outcome != "unchanged" {
		t.Fatalf("repeat reversal: %s %v", outcome, err)
	}
	// Advertiser totals must include orders beyond the 200-row recent-order list,
	// while a viewer without a data scope must see none of those amounts.
	exec(`INSERT INTO conversions(tenant_id,campaign_id,project_id,external_order_id,status,sale_amount,advertiser_payout,publisher_commission,network_revenue) SELECT $1,$2,$3,'extra-'||i,'pending',10,0,0,0 FROM generate_series(1,201) AS i`, tenant, camp, project)
	member := uuid.New()
	if err := s.lite.ReplaceOverrides(ctx, member, map[string]string{"conversions.read": "allow"}); err != nil {
		t.Fatal(err)
	}
	viewer := platformhttp.WithTenant(ctx, tenant, member)
	req := httptest.NewRequest(http.MethodGet, "/advertisers", nil).WithContext(platformhttp.WithPlatformRole(viewer, "owner"))
	totals, err := s.advertiserTotals(req)
	// Doanh số counts approved orders only (2026-10-23): these are pending or cancelled.
	if err != nil || totals[adv].Orders != 202 || totals[adv].Sale != 0 {
		t.Fatalf("all-order totals: %+v %v", totals[adv], err)
	}
	totals, err = s.advertiserTotals(req.WithContext(viewer))
	if err != nil || totals[adv].Orders != 0 {
		t.Fatalf("totals outside scope: %+v %v", totals[adv], err)
	}
	// JSON APIs use their own field names, not ACCESSTRADE's aliases. Discover
	// imported fields and apply a newly saved report map to historical orders.
	apiConfig := genericSyncConfig{OrderField: "code", StatusField: "state", SaleField: "value", PayoutField: "reward", StatusMap: map[string]string{"accepted": "hold"}}
	jsonRows, err := normalizeGenericRows([]map[string]any{{"code": "generic-order", "state": "accepted", "value": 15000, "reward": 50, "customer": map[string]any{"phone": "0912345678"}, "token": "secret"}}, apiConfig)
	if err != nil {
		t.Fatal(err)
	}
	jsonCfg := partnerSyncConfig{Source: "json"}
	outcome, _, err = s.importTransaction(ctx, tenant, camp, jsonCfg, jsonRows[0], nil)
	if err != nil || outcome != "created" {
		t.Fatalf("JSON import: %s %v", outcome, err)
	}
	outcome, _, err = s.importTransaction(ctx, tenant, camp, jsonCfg, jsonRows[0], nil)
	if err != nil || outcome != "unchanged" {
		t.Fatalf("JSON repeat: %s %v", outcome, err)
	}
	view := s.fieldMapView(ctx, tenant, camp)
	found := false
	for _, key := range view["seen"].([]string) {
		if key == "customer.phone" {
			found = true
		}
		if key == "token" {
			t.Fatal("credential offered as source field")
		}
	}
	if !found || len(view["samples"].([]map[string]string)) == 0 {
		t.Fatal("API metadata missing from field map")
	}
	if err := s.lite.SaveTenantSetting(ctx, tenant, campaignFieldMapSetting(camp), `{"customer_phone":"customer.phone"}`); err != nil {
		t.Fatal(err)
	}
	var metadata string
	var amount int64
	if err := s.pool.QueryRow(ctx, `SELECT metadata,sale_amount FROM conversions WHERE campaign_id=$1 AND external_order_id='generic-order'`, camp).Scan(&metadata, &amount); err != nil {
		t.Fatal(err)
	}
	values := leadValues(s.leadFields(ctx, tenant), s.campaignFieldMap(ctx, tenant, camp), metadata, false)
	if values["customer_phone"] != "0912345678" || amount != 15000 {
		t.Fatal("historical map changed money or missed API field")
	}
	// Reports need the complete imported range, including rows beyond the old 200 limit.
	listed, err := s.q.ListConversions(ctx, tenant)
	if err != nil || len(listed) < 203 {
		t.Fatalf("report list truncated: %d %v", len(listed), err)
	}
	for _, conversionID := range []string{"stage-1", "stage-2"} {
		row := atTransaction{"id": "repeated-id", "transaction_id": "repeated-order", "conversion_id": conversionID, "status": "0", "transaction_value": 0, "commission": 0}
		cfg := partnerSyncConfig{Source: "accesstrade"}
		for _, want := range []string{"created", "unchanged"} {
			got, _, err := s.importTransaction(ctx, tenant, camp, cfg, row, nil)
			if err != nil || got != want {
				t.Fatalf("stage import %s: %s %v", conversionID, got, err)
			}
		}
	}
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM conversions WHERE campaign_id=$1 AND external_order_id IN ('at:stage-1','at:stage-2')`, camp).Scan(&count); err != nil || count != 2 {
		t.Fatalf("source conversion identity: %d %v", count, err)
	}
	legacy := atTransaction{"transaction_id": "legacy-order", "conversion_id": "legacy-conversion", "status": "0", "transaction_value": 0, "commission": 0}
	if _, _, err := s.importTransaction(ctx, tenant, camp, partnerSyncConfig{Source: "json"}, legacy, nil); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.importTransaction(ctx, tenant, camp, partnerSyncConfig{Source: "accesstrade"}, legacy, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM conversions WHERE campaign_id=$1 AND metadata::jsonb #>> '{params,conversion_id}'='legacy-conversion'`, camp).Scan(&count); err != nil || count != 1 {
		t.Fatalf("legacy replay duplicated conversion: %d %v", count, err)
	}
}

func TestOnlyRows(t *testing.T) {
	rows := []atTransaction{
		{"transaction_id": "1", "product_category": "High"},
		{"transaction_id": "2", "product_category": "Medium"},
		{"transaction_id": "3", "_params": map[string]string{"product_category": "high"}},
	}
	got := onlyRows(rows, partnerSyncConfig{OnlyField: "product_category", OnlyValues: []string{"High"}})
	if len(got) != 2 || str(got[0]["transaction_id"]) != "1" || str(got[1]["transaction_id"]) != "3" {
		t.Fatalf("%v", got)
	}
	if len(onlyRows(rows, partnerSyncConfig{})) != 3 {
		t.Fatal("no filter must keep all")
	}
}

func TestApplyRewrites(t *testing.T) {
	p := map[string]string{"product_category": "Medium", "x": "1"}
	applyRewrites(p, []valueRewrite{{Field: "product_category", From: "*", To: "High"}})
	if p["product_category"] != "High" || p["_orig_product_category"] != "Medium" {
		t.Fatalf("%v", p)
	}
	q := map[string]string{"product_category": "Low"}
	applyRewrites(q, []valueRewrite{{Field: "product_category", From: "medium", To: "High"}})
	if q["product_category"] != "Low" {
		t.Fatal("only the named value is rewritten")
	}
}

// VPBank (owner, 2026-10-08): an order approved before the partner knew the loan amount gets the amount when it
// arrives, with its commission priced again; a rejected order takes a corrected value too.
func TestPartnerImportLateAmount(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	withAutoEarnings(t, s, tenant)
	ctx := context.Background()
	adv, project, camp, pub := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO advertisers(id,tenant_id,name,status,integration_status) VALUES($1,$2,'Late test','active','unconfigured')`, adv, tenant)
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM ledger_entries WHERE conversion_id IN (SELECT id FROM conversions WHERE campaign_id=$1)`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM earnings WHERE conversion_id IN (SELECT id FROM conversions WHERE campaign_id=$1)`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM conversions WHERE campaign_id=$1`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM campaigns WHERE id=$1`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM projects WHERE id=$1`, project)
		_, _ = s.pool.Exec(ctx, `DELETE FROM advertisers WHERE id=$1`, adv)
		_, _ = s.pool.Exec(ctx, `DELETE FROM publishers WHERE id=$1`, pub)
	})
	exec(`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,'Late test','active')`, project, tenant, adv)
	exec(`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission) VALUES($1,$2,$3,'Late test',$4,'active','https://example.test',$5,'open','{"advertiser":{"model":"percent","rate_bps":250},"publisher":{"model":"percent","rate_bps":100}}')`, camp, tenant, project, camp.String(), hashToken(camp.String()))
	exec(`INSERT INTO publishers(id,tenant_id,name,email,status) VALUES($1,$2,'Late test',$3,'approved')`, pub, tenant, pub.String()+"@example.test")
	codes := map[string]uuid.UUID{"RD260076": pub}
	cfg := partnerSyncConfig{MemberSub: "sub1"}
	order := func(id string, status, confirmed, value, comm string) atTransaction {
		return atTransaction{"transaction_id": id, "status": json.Number(status), "is_confirmed": json.Number(confirmed), "transaction_value": json.Number(value), "commission": json.Number(comm), "transaction_time": "2026-09-30T20:03:17", "time_zone": "+00:00", "_extra": map[string]any{"sub_params": map[string]any{"sub1": "RD260076_X"}}}
	}
	if _, _, err := s.importTransaction(ctx, tenant, camp, cfg, order("late-1", "1", "1", "0", "0"), codes); err != nil {
		t.Fatal(err)
	}
	money := func(id string) string {
		var sale, payout, comm, earned int64
		_ = s.pool.QueryRow(ctx, `SELECT sale_amount, advertiser_payout, publisher_commission, coalesce((SELECT sum(amount) FROM earnings e WHERE e.conversion_id = c.id), 0) FROM conversions c WHERE campaign_id=$1 AND external_order_id=$2`, camp, id).Scan(&sale, &payout, &comm, &earned)
		return fmt.Sprintf("%d/%d/%d/%d", sale, payout, comm, earned)
	}
	if m := money("late-1"); m != "0/0/0/0" {
		t.Fatalf("approved without amount: %s", m)
	}
	outcome, _, err := s.importTransaction(ctx, tenant, camp, cfg, order("late-1", "1", "1", "50000000", "1250000"), codes)
	if err != nil || outcome != "updated" {
		t.Fatalf("late amount: %s %v", outcome, err)
	}
	if m := money("late-1"); m != "50000000/1250000/500000/500000" {
		t.Fatalf("after the amount came: %s, want 50000000/1250000/500000/500000", m)
	}
	// Once it has an amount, a different one is still refused.
	if _, _, err := s.importTransaction(ctx, tenant, camp, cfg, order("late-1", "1", "1", "60000000", "1500000"), codes); err == nil {
		t.Fatal("a changed amount on a priced approved order must be refused")
	}
	// Rejected: the corrected value is kept, no money.
	if _, _, err := s.importTransaction(ctx, tenant, camp, cfg, order("late-2", "2", "0", "0", "0"), codes); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.importTransaction(ctx, tenant, camp, cfg, order("late-2", "2", "0", "30000000", "0"), codes); err != nil {
		t.Fatalf("rejected value update: %v", err)
	}
	if m := money("late-2"); m != "30000000/0/0/0" {
		t.Fatalf("rejected after value: %s", m)
	}
}

func TestMemberDefaults(t *testing.T) {
	nam, other := uuid.New(), uuid.New()
	codes := map[string]uuid.UUID{"RD260076": nam, "RD260147": other}
	c := partnerSyncConfig{MemberDefaults: map[string]string{"NNF": "RD260076"}}
	for raw, want := range map[string]uuid.UUID{"3RDVNNNF003": nam, "3rdvnnnf013": nam, "NNF015": nam, "abc_NNF9": nam, "RD260147_NNF006": other, "3RDVNRD260147": other, "RD260147_X": other, "3RDVNABC": uuid.Nil, "": uuid.Nil} {
		got, ok := c.memberFor(raw, codes)
		if got != want || ok != (want != uuid.Nil) {
			t.Errorf("%q → %v %v, want %v", raw, got, ok, want)
		}
	}
	if _, ok := (partnerSyncConfig{}).memberFor("3RDVNNNF003", codes); ok {
		t.Error("without member_defaults an NNF code has no member")
	}
}
