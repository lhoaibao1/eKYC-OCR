package server

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Tích hợp API: a Partner's key reads its orders with Authorization: Token; its postbacks fire when an order comes in
// and when it changes status, filtered by status; taking the Partner role away closes the API.
func TestPartnerAPIAndPostbacks(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	ctx := context.Background()
	if err := s.lite.ensureFixedRoles(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	if err := s.lite.ensurePartnerAPI(ctx); err != nil {
		t.Fatal(err)
	}
	var slug string
	if err := s.pool.QueryRow(ctx, `SELECT slug FROM tenants WHERE id = $1`, tenant).Scan(&slug); err != nil {
		t.Fatal(err)
	}
	var b [4]byte
	_, _ = rand.Read(b[:])
	tag := hex.EncodeToString(b[:])
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	n, _ := rand.Int(rand.Reader, big.NewInt(900000))
	id, err := s.CreateMember(ctx, MemberInput{Tenant: slug, Name: "Partner Thử", Email: "partner-" + tag + "@example.test", Phone: "0912345678", Role: "partner", Code: fmt.Sprintf("RD97%06d", n.Int64()+100000)})
	if err != nil {
		t.Fatal(err)
	}
	pub := uuid.MustParse(id)
	member := s.publisherMember(ctx, tenant, pub)
	if s.lite.memberRoleCode(ctx, member) != partnerRole {
		t.Fatalf("member role %q", s.lite.memberRoleCode(ctx, member))
	}
	adv, project, camp := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO advertisers(id,tenant_id,name,status,integration_status) VALUES($1,$2,$3,'active','unconfigured')`, adv, tenant, "Nguồn bí mật "+tag)
	exec(`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,$4,'active')`, project, tenant, adv, "PA "+tag)
	exec(`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission) VALUES($1,$2,$3,$4,$5,'active','https://example.test',$6,'open','{"advertiser":{"model":"fixed","fixed_minor":200000},"publisher":{"model":"fixed","fixed_minor":50000}}')`, camp, tenant, project, "Vay thử "+tag, "PA"+tag, hashToken(camp.String()))
	hookAll, hookApproved, keyID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	t.Cleanup(func() {
		_, _ = s.lite.db.ExecContext(ctx, `DELETE FROM partner_delivery WHERE hook_id IN (?, ?)`, hookAll, hookApproved)
		_, _ = s.lite.db.ExecContext(ctx, `DELETE FROM partner_seen WHERE hook_id IN (?, ?)`, hookAll, hookApproved)
		_, _ = s.lite.db.ExecContext(ctx, `DELETE FROM partner_hook WHERE member_id = ?`, member.String())
		_, _ = s.lite.db.ExecContext(ctx, `DELETE FROM partner_key WHERE member_id = ?`, member.String())
		_, _ = s.pool.Exec(ctx, `DELETE FROM conversions WHERE campaign_id=$1`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM clicks WHERE campaign_id=$1`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM campaigns WHERE id=$1`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM projects WHERE id=$1`, project)
		_, _ = s.pool.Exec(ctx, `DELETE FROM advertisers WHERE id=$1`, adv)
		_, _ = s.pool.Exec(ctx, `DELETE FROM publishers WHERE id=$1`, pub)
		_, _ = s.pool.Exec(ctx, `DELETE FROM audit_logs WHERE actor_user_id IN (SELECT id FROM users WHERE email LIKE $1)`, "%-"+tag+"@example.test")
		_, _ = s.pool.Exec(ctx, `DELETE FROM tenant_users WHERE user_id IN (SELECT id FROM users WHERE email LIKE $1)`, "%-"+tag+"@example.test")
		_, _ = s.pool.Exec(ctx, `DELETE FROM users WHERE email LIKE $1`, "%-"+tag+"@example.test")
	})

	var mu sync.Mutex
	hits := map[string][]string{}
	partner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.URL.Path] = append(hits[r.URL.Path], r.URL.RawQuery)
		mu.Unlock()
		_, _ = w.Write([]byte("OK"))
	}))
	defer partner.Close()
	old := postbackTargetCheck
	postbackTargetCheck = func(context.Context, string) error { return nil }
	postbackDialGuard = false // the test server is on 127.0.0.1
	defer func() { postbackTargetCheck = old; postbackDialGuard = true }()

	key, err := newAPIKey()
	if err != nil || len(key) != 40 {
		t.Fatalf("key %q %v", key, err)
	}
	start := time.Now().Add(-time.Minute).Unix()
	if _, err := s.lite.db.ExecContext(ctx, `INSERT INTO partner_key (id, tenant_id, member_id, name, key_hash, last4, created_at) VALUES (?,?,?,?,?,?,?)`, keyID, tenant.String(), member.String(), "Production", hashAPIKey(key), key[36:], start); err != nil {
		t.Fatal(err)
	}
	for hid, statuses := range map[string]string{hookAll: "", hookApproved: "approved"} {
		path := "/all"
		if statuses != "" {
			path = "/approved"
		}
		campaigns := camp.String()
		if statuses != "" {
			campaigns = "" // the second hook sits on no campaign of its own here; only its status filter matters
		}
		if _, err := s.lite.db.ExecContext(ctx, `INSERT INTO partner_hook (id, tenant_id, member_id, name, url, method, events, statuses, campaigns, status, created_at, cursor_at) VALUES (?,?,?,?,?,'GET','new,status',?,?,'active',?,?)`,
			hid, tenant.String(), member.String(), "Hook "+path, partner.URL+path+"?o={order_id}&s={status}&ev={event}&c={campaign_code}&amt={sale_amount}", statuses, campaigns, start, start); err != nil {
			t.Fatal(err)
		}
	}
	// The click the partner's own tracking rode on (sub1 + utm_source appended to the pulled link).
	clk := uuid.New()
	exec(`INSERT INTO clicks (id, public_id, tenant_id, tracking_link_id, publisher_id, campaign_id, project_id, destination, sub1, utm_source) VALUES ($1,$2,$3,$4,$5,$6,$7,'https://example.test','abc-1','fb_ads')`, clk, "clk_pa"+tag, tenant, uuid.New(), pub, camp, project)
	exec(`INSERT INTO conversions (tenant_id, campaign_id, project_id, publisher_id, click_id, external_order_id, status, sale_amount, advertiser_payout, publisher_commission, network_revenue) VALUES ($1,$2,$3,$4,$5,'at:PB-1','pending',5000000,0,50000,0)`, tenant, camp, project, pub, clk)
	s.queuePartnerPostbacks(ctx)
	s.deliverPartnerPostbacks(ctx)
	exec(`UPDATE conversions SET status='approved', updated_at = now() + interval '2 seconds' WHERE campaign_id=$1`, camp)
	s.queuePartnerPostbacks(ctx)
	s.deliverPartnerPostbacks(ctx)

	q := func(st, ev string) string { return "o=PB-1&s=" + st + "&ev=" + ev + "&c=PA" + tag + "&amt=5000000" }
	if got, want := strings.Join(hits["/all"], "|"), q("pending", "new")+"|"+q("approved", "status"); got != want {
		t.Fatalf("all-status postback got %q, want %q", got, want)
	}
	if got, want := strings.Join(hits["/approved"], "|"), q("approved", "status"); got != want {
		t.Fatalf("approved-only postback got %q, want %q", got, want)
	}

	h := s.Handler()
	call := func(header, value string) (int, map[string]any) {
		req := httptest.NewRequest("GET", "/api/partner/v1/conversions?updated_from="+time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)+"&updated_to="+time.Now().Add(time.Hour).UTC().Format(time.RFC3339), nil)
		req.Header.Set(header, value)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	if code, _ := call("Authorization", "Token "+strings.Repeat("A", 40)); code != http.StatusUnauthorized {
		t.Fatalf("wrong key answered %d", code)
	}
	if code, _ := call("X-API-Key", key); code != http.StatusUnauthorized {
		t.Fatalf("X-API-Key header answered %d", code)
	}
	code, out := call("Authorization", "Token "+key)
	if code != http.StatusOK {
		t.Fatalf("partner API answered %d: %v", code, out)
	}
	rows, _ := out["data"].([]any)
	if len(rows) != 1 {
		t.Fatalf("partner API rows %v", out)
	}
	if row := rows[0].(map[string]any); row["order_id"] != "PB-1" || row["status"] != "approved" || row["campaign_code"] != "PA"+tag || row["sub1"] != "abc-1" || row["utm_source"] != "fb_ads" {
		t.Fatalf("partner API row %v", row)
	}
	// The test order: same shape, marked test, the status and sub1 asked for.
	treq := httptest.NewRequest("GET", "/api/partner/v1/conversions?test=1&status=approved&sub1=abc-9", nil)
	treq.Header.Set("Authorization", "Token "+key)
	trec := httptest.NewRecorder()
	h.ServeHTTP(trec, treq)
	var tout struct {
		Data []partnerOrder `json:"data"`
		Test bool           `json:"test"`
	}
	_ = json.Unmarshal(trec.Body.Bytes(), &tout)
	if trec.Code != 200 || !tout.Test || len(tout.Data) != 1 || tout.Data[0].Status != "approved" || tout.Data[0].Sub1 != "abc-9" || !strings.HasPrefix(tout.Data[0].OrderID, "TEST-") {
		t.Fatalf("test order %d %s", trec.Code, trec.Body.String())
	}
	raw, _ := json.Marshal(out)
	if strings.Contains(string(raw), "Nguồn bí mật") || strings.Contains(string(raw), "advertiser") {
		t.Fatalf("partner API shows the order source: %s", raw)
	}
	var used int64
	_ = s.lite.db.QueryRowContext(ctx, `SELECT last_used_at FROM partner_key WHERE id = ?`, keyID).Scan(&used)
	if used == 0 {
		t.Fatal("a successful call did not mark the key connected")
	}
	// One postback per campaign, one campaign per postback.
	b1 := hookBody{URL: partner.URL + "/x?o={order_id}", Campaigns: []string{camp.String()}}
	if msg := s.checkHookBody(ctx, tenant, member, "", &b1); msg == "" || !strings.Contains(msg, "đã có postback") {
		t.Fatalf("second postback on the same campaign: %q", msg)
	}
	if msg := s.checkHookBody(ctx, tenant, member, hookAll, &b1); msg != "" || b1.Name != "Vay thử "+tag {
		t.Fatalf("editing the campaign's own postback: %q name %q", msg, b1.Name)
	}
	b2 := hookBody{URL: partner.URL + "/x", Campaigns: []string{camp.String(), uuid.NewString()}}
	if msg := s.checkHookBody(ctx, tenant, member, "", &b2); msg != "Chọn một chiến dịch cho postback" {
		t.Fatalf("two campaigns in one postback: %q", msg)
	}
	// The issued key can be read back, and a new one retires the old.
	if err := s.lite.ensurePartnerAPI(ctx); err != nil {
		t.Fatal(err)
	}
	blob, _ := s.sealSecret([]byte(key))
	_, _ = s.lite.db.ExecContext(ctx, `UPDATE partner_key SET sealed = ? WHERE id = ?`, base64.StdEncoding.EncodeToString(blob), keyID)
	if got, _, _ := s.currentPartnerKey(ctx, tenant, member); got != key {
		t.Fatalf("key read back %q", got)
	}

	// The Partner role taken away: the same key is refused.
	if _, err := s.lite.db.ExecContext(ctx, `UPDATE user_roles SET role_id = (SELECT id FROM roles WHERE tenant_id = ? AND code = 'publisher') WHERE tenant_user_id = ?`, tenant.String(), member.String()); err != nil {
		t.Fatal(err)
	}
	if code, _ := call("Authorization", "Token "+key); code != http.StatusForbidden {
		t.Fatalf("key of a non-Partner answered %d", code)
	}
}
