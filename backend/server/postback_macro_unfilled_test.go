package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/3rdvn/affiliate-saas/backend/internal/integration"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

func TestClearUnfilledMacro(t *testing.T) {
	for in, want := range map[string]string{
		"{click_sub}":                          "",
		" {aff_sub} ":                          "",
		"{click_uuid}_{event_id}":              "{click_uuid}_{event_id}", // not one whole macro: kept as it is
		"clk_abc123":                           "clk_abc123",
		"":                                     "",
		"8d0f3c2e-1b2a-4c3d-9e8f-001122334455": "8d0f3c2e-1b2a-4c3d-9e8f-001122334455",
		"x{aff_sub}":                           "x{aff_sub}",
	} {
		if got := clearUnfilledMacro(in); got != want {
			t.Errorf("clearUnfilledMacro(%q) = %q, want %q", in, got, want)
		}
	}
}

// owner, 2026-11-04: Permate (pmrevo) may send click_sub / aff_sub unfilled. The order is still recorded (no member,
// no click) instead of being refused; a real click id still attaches its click and member as before.
func TestPostbackUnfilledClickMacro(t *testing.T) {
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
	adv, project, campID, pub, clk := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM ledger_entries WHERE conversion_id IN (SELECT id FROM conversions WHERE campaign_id=$1)`, campID)
		_, _ = s.pool.Exec(ctx, `DELETE FROM earnings WHERE conversion_id IN (SELECT id FROM conversions WHERE campaign_id=$1)`, campID)
		_, _ = s.pool.Exec(ctx, `DELETE FROM postback_events WHERE campaign_id=$1`, campID)
		_, _ = s.pool.Exec(ctx, `DELETE FROM conversions WHERE campaign_id=$1`, campID)
		_, _ = s.pool.Exec(ctx, `DELETE FROM clicks WHERE campaign_id=$1`, campID)
		_, _ = s.pool.Exec(ctx, `DELETE FROM campaigns WHERE id=$1`, campID)
		_, _ = s.pool.Exec(ctx, `DELETE FROM projects WHERE id=$1`, project)
		_, _ = s.pool.Exec(ctx, `DELETE FROM advertisers WHERE id=$1`, adv)
		_, _ = s.pool.Exec(ctx, `DELETE FROM publishers WHERE id=$1`, pub)
	})
	exec(`INSERT INTO advertisers(id,tenant_id,name,status,integration_status) VALUES($1,$2,$3,'active','unconfigured')`, adv, tenant, "Macro "+tag)
	exec(`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,$4,'active')`, project, tenant, adv, "Macro "+tag)
	exec(`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission) VALUES($1,$2,$3,$4,$5,'active','https://example.test',$6,'open','{"advertiser":{"model":"fixed","fixed_minor":200000},"publisher":{"model":"fixed","fixed_minor":50000}}')`, campID, tenant, project, "Macro "+tag, "MAC"+tag, hashToken(campID.String()))
	exec(`INSERT INTO publishers(id,tenant_id,name,email,status) VALUES($1,$2,'Macro test',$3,'approved')`, pub, tenant, pub.String()+"@example.test")
	exec(`INSERT INTO clicks (id, public_id, tenant_id, tracking_link_id, publisher_id, campaign_id, project_id, destination) VALUES ($1,$2,$3,$4,$5,$6,$7,'https://example.test')`, clk, "clk_mac"+tag, tenant, uuid.New(), pub, campID, project)
	c, err := s.q.GetCampaign(ctx, dbgen.GetCampaignParams{ID: campID, TenantID: tenant})
	if err != nil {
		t.Fatal(err)
	}
	camp := dbgen.GetCampaignByTokenHashRow(c)

	type row struct {
		publisher, click *uuid.UUID
	}
	order := func(ext string) row {
		t.Helper()
		var r row
		if err := s.pool.QueryRow(ctx, `SELECT publisher_id, click_id FROM conversions WHERE campaign_id=$1 AND external_order_id=$2`, campID, ext).Scan(&r.publisher, &r.click); err != nil {
			t.Fatalf("order %s not recorded: %v", ext, err)
		}
		return r
	}
	send := func(payload map[string]string) ingestOutcome {
		t.Helper()
		out, err := s.ingestPostback(ctx, camp, payload, "{}")
		if err != nil {
			t.Fatal(err)
		}
		if out.invalid || out.aerr != nil || out.status != 0 {
			t.Fatalf("postback %v refused: %+v", payload, out)
		}
		return out
	}

	// (a) click id left as the partner's macro: recorded, no click, no member.
	send(map[string]string{"external_order_id": "A-" + tag, "status": "pending", "click_id": "{click_sub}"})
	if r := order("A-" + tag); r.publisher != nil || r.click != nil {
		t.Fatalf("unfilled click macro attached publisher %v click %v", r.publisher, r.click)
	}
	// (b) a real click id still attaches its click and member.
	send(map[string]string{"external_order_id": "B-" + tag, "status": "pending", "click_id": "clk_mac" + tag})
	if r := order("B-" + tag); r.publisher == nil || *r.publisher != pub || r.click == nil || *r.click != clk {
		t.Fatalf("real click: publisher %v click %v, want %v %v", r.publisher, r.click, pub, clk)
	}
	// (c) publisher id left as the partner's macro: recorded, no member.
	send(map[string]string{"external_order_id": "C-" + tag, "status": "pending", "publisher_id": "{aff_sub}"})
	if r := order("C-" + tag); r.publisher != nil {
		t.Fatalf("unfilled publisher macro attached publisher %v", r.publisher)
	}
	// A real member UUID is still taken as before.
	send(map[string]string{"external_order_id": "D-" + tag, "status": "pending", "publisher_id": pub.String(), "click_id": "{click_sub}"})
	if r := order("D-" + tag); r.publisher == nil || *r.publisher != pub || r.click != nil {
		t.Fatalf("real publisher: publisher %v click %v", r.publisher, r.click)
	}
	// A filled but unknown click id is still refused (unchanged behaviour).
	out, err := s.ingestPostback(ctx, camp, map[string]string{"external_order_id": "E-" + tag, "status": "pending", "click_id": "clk_nope" + tag}, "{}")
	if err != nil {
		t.Fatal(err)
	}
	if out.aerr == nil || !strings.Contains(out.aerr.Error(), "click does not belong") {
		t.Fatalf("unknown click accepted: %+v", out)
	}
	// Permate's test postback: the order id is two macros joined, click / member unfilled. It is a test, not an
	// order: no conversion, one postback event marked "test". A lone "{order_id}" stays a test as before.
	for _, ext := range []string{"{click_uuid}_{event_id}", "{order_id}"} {
		counts := func() (orders, tests int) {
			_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM conversions WHERE campaign_id=$1`, campID).Scan(&orders)
			_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM postback_events WHERE campaign_id=$1 AND result='test'`, campID).Scan(&tests)
			return
		}
		before, testsBefore := counts()
		out, err := s.ingestPostback(ctx, camp, map[string]string{"external_order_id": ext, "status": "pending", "click_id": "{click_sub}", "publisher_id": "{aff_sub}"}, "{}")
		if err != nil {
			t.Fatal(err)
		}
		if !out.test || !out.invalid || out.aerr != nil {
			t.Fatalf("test postback %q not treated as a test: %+v", ext, out)
		}
		after, tests := counts()
		if after != before {
			t.Fatalf("test postback %q recorded an order (%d → %d)", ext, before, after)
		}
		if tests != testsBefore+1 {
			t.Fatalf("test postback %q left no 'test' postback event", ext)
		}
	}
}

func TestUnfilledMacroJoinedOrderID(t *testing.T) {
	m := integration.Mapping{Fields: map[string]string{"external_order_id": "external_order_id", "status": "status"}}
	for v, unfilled := range map[string]bool{
		"{click_uuid}_{event_id}": true,
		"abc_{event_id}":          true,
		"{order_id}":              true,
		"u1_e1":                   false,
		"clk_x":                   false,
	} {
		got := unfilledMacro(map[string]string{"external_order_id": v, "status": "pending"}, m)
		if (got != "") != unfilled {
			t.Errorf("order id %q: unfilledMacro = %q, want unfilled=%v", v, got, unfilled)
		}
	}
	// Status keeps the whole-value rule: a status word around a macro is not read as a test.
	if got := unfilledMacro(map[string]string{"external_order_id": "u1_e1", "status": "x_{status}"}, m); got != "" {
		t.Errorf("status with an inner macro flagged: %q", got)
	}
	if got := unfilledMacro(map[string]string{"external_order_id": "u1_e1", "status": "{status}"}, m); got != "{status}" {
		t.Errorf("whole status macro: %q", got)
	}
}

// The UAT-only VPBANK-UPL file (releases/UAT-Desktop/config/projects, not in git) must pass the HUB's own reader.
func TestProjectConfigUATVPBankUPL(t *testing.T) {
	f := "../../releases/UAT-Desktop/config/projects/VPBANK-UPL.json"
	if _, err := os.Stat(f); err != nil {
		t.Skip("UAT file not present")
	}
	c := readProjectConfig(f)
	if c.err != nil {
		t.Fatal(c.err)
	}
	if c.Code != "VPBANK-UPL" || c.Partner != "permate" || c.Report != "orders" || c.Sync == nil || c.Sync.Enabled || c.Sync.MemberSub != "var3" || c.Sync.ClickSub != "var2" {
		t.Fatalf("unexpected config %+v", c)
	}
	if c.Postback == nil || c.Postback.Fields["click_id"] != "unique_id" || c.Postback.Fields["publisher_id"] != "" || c.LeadFields["sub_id"] != "var3" {
		t.Fatalf("postback / lead fields %+v %v", c.Postback, c.LeadFields)
	}
}
