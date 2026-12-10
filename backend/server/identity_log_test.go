package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// Nhật ký định danh & hợp đồng (owner, 2026-12-10: "cài đặt xem log rồi này kia chứ?"): every eKYC / contract event
// writes one audit row without secrets, and GET /identity-log lists them (with the older history derived from the
// rows kept) paged and filtered, for the unit's admins only.
func TestIdentityLogEventsAndEndpoint(t *testing.T) {
	s, _, _ := bootSignupServer(t)
	ctx := context.Background()
	tenant, slug := aaTenant(t, s)
	m, email := aaMember(t, s, tenant, slug, "Logged", "publisher")
	admin, _ := aaMember(t, s, tenant, slug, "Admin", "admin")
	older, _ := aaMember(t, s, tenant, slug, "Older", "publisher")
	for _, ensure := range []func(context.Context) error{s.lite.ensureKYC, s.lite.ensureKYCExempt, s.lite.ensureContracts} {
		if err := ensure(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.pool.Exec(ctx, `UPDATE publishers SET status = 'approved' WHERE id = $1`, m.Publisher); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.lite.SaveTenantSetting(ctx, uuid.Nil, ekycSetting, "") })

	// Old history (before any logged event) of another member: an eKYC sent and approved, an exemption, a contract
	// signed and approved.
	const cccd = "079123456789"
	old := time.Now().Add(-48 * time.Hour).Unix()
	if _, err := s.lite.db.Exec(`INSERT INTO kyc_request (user_id, tenant_id, status, id_number, full_name, front_file, back_file, submitted_at, reviewed_by, reviewed_at)
		VALUES (?,?,'approved',?,'LAB Older','','',?,?,?)`, older.User.String(), tenant.String(), cccd, old, admin.User.String(), old+60); err != nil {
		t.Fatal(err)
	}
	if _, err := s.lite.db.Exec(`INSERT INTO kyc_exempt (user_id, tenant_id, granted_by, granted_at, note) VALUES (?,?,?,?,'')`, older.User.String(), tenant.String(), admin.User.String(), old+90); err != nil {
		t.Fatal(err)
	}
	if _, err := s.lite.db.Exec(`INSERT INTO contract_doc (id, tenant_id, publisher_id, version, number, status, requested_at, requested_by, signed_at, ip, device, approved_at, approved_by, company_file_name)
		VALUES (?,?,?,1,?,'approved',?,'LAB Admin',?,'203.0.113.9','Chrome trên Windows',?,'LAB Admin','Hop-dong.pdf')`,
		uuid.NewString(), tenant.String(), older.Publisher.String(), contractPrefix+cccd, old+120, old+180, old+240); err != nil {
		t.Fatal(err)
	}

	// The admin's request on HUB (as admin-apply builds it), then each handler.
	base, err := s.peopleRequest(ctx, tenant, admin.User, tenant, peopleOp{Op: "contract"})
	if err != nil {
		t.Fatal(err)
	}
	call := func(r *http.Request, h http.HandlerFunc, method, query, body string, params ...string) (int, map[string]any) {
		t.Helper()
		rctx := chi.NewRouteContext()
		for i := 0; i+1 < len(params); i += 2 {
			rctx.URLParams.Add(params[i], params[i+1])
		}
		req := r.Clone(context.WithValue(r.Context(), chi.RouteCtxKey, rctx))
		req.Method, req.URL.RawQuery = method, query
		req.Header = http.Header{"Content-Type": {"application/json"}}
		req.Body = io.NopCloser(bytes.NewReader([]byte(body)))
		rec := httptest.NewRecorder()
		h(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	pub := m.Publisher.String()
	steps := []struct {
		h          http.HandlerFunc
		method     string
		body       string
		params     []string
		wantStatus int
	}{
		{s.putEKYCSettings, "PUT", `{"url":"https://ekyc.lab.example","enabled":false}`, nil, 200},
		{s.putContractPartyA, "PUT", `{"tax_code":"0312345678","account_number":"","bank":"LAB Bank"}`, nil, 200},
		{s.putMailTemplates, "PUT", `{"templates":{"contract_request":{"subject":"LAB ký hợp đồng"}}}`, nil, 200},
		{s.requestContract, "POST", `{}`, []string{"publisher", pub}, 201},
		{s.remindContract, "POST", `{}`, []string{"publisher", pub}, 200},
		{s.cancelContract, "POST", `{}`, []string{"publisher", pub}, 200},
	}
	for i, st := range steps {
		if code, out := call(base, st.h, st.method, "", st.body, st.params...); code != st.wantStatus {
			t.Fatalf("step %d: %d %v", i, code, out)
		}
	}
	if err := s.setKYCExempt(base.Context(), m.User, true, "LAB exempt"); err != nil {
		t.Fatal(err)
	}
	if err := s.setKYCExempt(base.Context(), m.User, false, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.askKYCAgain(base, m.User, "LAB chụp lại"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.lite.db.Exec(`UPDATE kyc_request SET status = 'pending', id_number = ?, submitted_at = 0 WHERE user_id = ?`, cccd, m.User.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.decideKYC(base, m.User, "rejected", "LAB mờ"); err != nil {
		t.Fatal(err)
	}

	// The rows written: each action once, target = the person, no secrets.
	rows, err := s.pool.Query(ctx, `SELECT action, target, metadata, coalesce(actor_user_id::text, '') FROM audit_logs WHERE tenant_id = $1
		AND (action LIKE 'kyc.%' OR action LIKE 'ekyc.%' OR action LIKE 'contract.%')`, tenant)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for rows.Next() {
		var action, target, meta, actor string
		if err := rows.Scan(&action, &target, &meta, &actor); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(meta, cccd) || strings.Contains(meta, "token") {
			t.Fatalf("%s carries a secret: %s", action, meta)
		}
		if actor != admin.User.String() {
			t.Fatalf("%s actor %q", action, actor)
		}
		got[action] = target
	}
	rows.Close()
	for action, target := range map[string]string{
		"ekyc.settings_changed": "", "contract.party_a_changed": "", "contract.template_changed": "",
		"contract.requested": pub, "contract.reminded": pub, "contract.cancelled": pub,
		"kyc.exempt_on": m.User.String(), "kyc.exempt_off": m.User.String(), "kyc.requested": m.User.String(), "kyc.rejected": m.User.String(),
	} {
		if v, ok := got[action]; !ok || v != target {
			t.Errorf("%s: logged=%v target=%q want %q", action, ok, v, target)
		}
	}

	// The endpoint: everything, newest first; the old history marked legacy.
	list := func(r *http.Request, query string) (int, []map[string]any, int) {
		t.Helper()
		code, out := call(r, s.identityLog, "GET", query, "")
		d, _ := out["data"].(map[string]any)
		var items []map[string]any
		if d != nil {
			for _, it := range d["items"].([]any) {
				items = append(items, it.(map[string]any))
			}
			return code, items, int(d["total"].(float64))
		}
		return code, nil, 0
	}
	code, items, total := list(base, "limit=200")
	if code != 200 || total != len(items) || total < 15 {
		t.Fatalf("all: %d, %d items, total %d", code, len(items), total)
	}
	legacy := map[string]bool{}
	for i, it := range items {
		at := func(x map[string]any) time.Time { v, _ := time.Parse(time.RFC3339Nano, x["at"].(string)); return v }
		if i > 0 && at(it).After(at(items[i-1])) {
			t.Fatal("not newest first")
		}
		if it["legacy"] == true {
			legacy[it["action"].(string)] = true
		}
	}
	for _, a := range []string{"kyc.submitted", "kyc.approved", "kyc.exempt_on", "contract.requested", "contract.signed", "contract.approved"} {
		if !legacy[a] {
			t.Errorf("old history misses %s (%v)", a, legacy)
		}
	}
	// Paging.
	_, page, pageTotal := list(base, "limit=5&offset=5")
	if len(page) != 5 || pageTotal != total || page[0]["id"] != items[5]["id"] {
		t.Fatalf("page 2: %d items, total %d", len(page), pageTotal)
	}
	// Filters: kind, action, member search (name / email), member id, dates.
	_, contracts, _ := list(base, "kind=contract&limit=200")
	for _, it := range contracts {
		if it["kind"] != "contract" {
			t.Fatalf("kind filter: %v", it)
		}
	}
	if _, one, n := list(base, "action=contract.reminded"); n != 1 || one[0]["actor"] != "LAB Admin" {
		t.Fatalf("action filter: %d %v", n, one)
	}
	if _, found, n := list(base, "q="+strings.ToUpper(email[:12])+"&limit=200"); n == 0 {
		t.Fatalf("search by email: %d %v", n, found)
	} else if mem, _ := found[0]["member"].(map[string]any); mem["publisher_id"] != pub {
		t.Fatalf("member join: %v", found[0])
	}
	if _, _, n := list(base, "q=nobody-like-this"); n != 0 {
		t.Fatal("search matched nobody")
	}
	if _, _, n := list(base, "member="+m.User.String()+"&limit=200"); n != total-3-6 { // all but the settings changes and the other member's old history
		t.Fatalf("member filter: %d of %d", n, total)
	}
	today := time.Now().In(vnLocation()).Format("2006-01-02")
	if _, recent, n := list(base, "from="+today+"&to="+today+"&limit=200"); n == 0 || n == total {
		t.Fatalf("date filter: %d of %d", n, total)
	} else {
		for _, it := range recent {
			if it["legacy"] == true {
				t.Fatal("old history in today's range")
			}
		}
	}

	// A member cannot read it.
	mine, err := s.peopleRequest(ctx, tenant, m.User, m.User, peopleOp{Op: "account"})
	if err != nil {
		t.Fatal(err)
	}
	if code, _, _ := list(mine, ""); code != http.StatusForbidden {
		t.Fatalf("member read the log: %d", code)
	}
}
