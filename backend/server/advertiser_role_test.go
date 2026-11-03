package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Role Advertiser: sees only its advertiser's projects (lists and addresses), and answers lost-order tickets of
// its own campaigns (ADV xác nhận / từ chối), nothing further.
func TestAdvertiserRole(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	ctx := context.Background()
	if err := s.lite.ensureFixedRoles(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	var suffix [4]byte
	_, _ = rand.Read(suffix[:])
	tag := hex.EncodeToString(suffix[:])
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	type side struct{ adv, project, camp uuid.UUID }
	mk := func(name string) side {
		x := side{uuid.New(), uuid.New(), uuid.New()}
		exec(`INSERT INTO advertisers(id,tenant_id,name,status,integration_status) VALUES($1,$2,$3,'active','unconfigured')`, x.adv, tenant, name+tag)
		exec(`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,$4,'active')`, x.project, tenant, x.adv, name+tag)
		exec(`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission) VALUES($1,$2,$3,$4,$5,'active','https://example.test',$6,'open','{"advertiser":{"model":"fixed","fixed_minor":1000},"publisher":{"model":"fixed","fixed_minor":500}}')`, x.camp, tenant, x.project, "Camp "+name+tag, "C"+name+tag, hashToken(x.camp.String()))
		t.Cleanup(func() {
			_, _ = s.pool.Exec(ctx, `DELETE FROM lost_order_tickets WHERE tenant_id=$1 AND campaign_name=$2`, tenant, "Camp "+name+tag)
			_, _ = s.pool.Exec(ctx, `DELETE FROM campaigns WHERE id=$1`, x.camp)
			_, _ = s.pool.Exec(ctx, `DELETE FROM projects WHERE id=$1`, x.project)
			_, _ = s.pool.Exec(ctx, `DELETE FROM advertisers WHERE id=$1`, x.adv)
		})
		return x
	}
	mine, other := mk("Mine"), mk("Other")

	var roleID string
	if err := s.lite.db.QueryRowContext(ctx, `SELECT id FROM roles WHERE tenant_id = ? AND code = 'advertiser'`, tenant.String()).Scan(&roleID); err != nil {
		t.Fatal("role Advertiser missing: ", err)
	}
	if msg := func() string { _, m := s.checkMemberAdvertiser(ctx, tenant, "advertiser", ""); return m }(); msg == "" {
		t.Fatal("role Advertiser without an advertiser must be refused")
	}
	email := "adv-" + tag + "@example.test"
	var pub uuid.UUID
	if err := s.pool.QueryRow(ctx, `INSERT INTO publishers (tenant_id, name, email, status) VALUES ($1,'Adv user',$2,'approved') RETURNING id`, tenant, email).Scan(&pub); err != nil {
		t.Fatal(err)
	}
	if _, err := s.createPublisherAccount(ctx, tenant, "Adv user", email, "password-123", uuid.MustParse(roleID), "", memberProfile{}); err != nil {
		t.Fatal(err)
	}
	if err := s.lite.setMemberAdvertiser(ctx, tenant, pub, mine.adv.String()); err != nil {
		t.Fatal(err)
	}
	var member, user uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT tu.id, u.id FROM tenant_users tu JOIN users u ON u.id = tu.user_id WHERE u.email = $1`, email).Scan(&member, &user); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = s.pool.Exec(ctx, `DELETE FROM publishers WHERE id=$1`, pub) })
	signed := func(req *http.Request) *http.Request {
		return req.WithContext(platformhttp.WithTenant(platformhttp.WithUser(ctx, user), tenant, member))
	}

	d := s.dataScope(signed(httptest.NewRequest(http.MethodGet, "/", nil)))
	if d.All || !d.Advertiser || !d.Projects[mine.project] || d.Projects[other.project] || !d.Campaigns[mine.camp] || d.Campaigns[other.camp] {
		t.Fatalf("advertiser scope wrong: %+v", d)
	}

	// Addresses outside the advertiser are refused; its own pass through.
	guard := s.advertiserGuard(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }))
	for path, want := range map[string]int{
		"/api/v1/projects/" + mine.project.String():  http.StatusTeapot,
		"/api/v1/projects/" + other.project.String(): http.StatusNotFound,
		"/api/v1/campaigns/" + other.camp.String():   http.StatusNotFound,
		"/api/v1/advertisers/" + other.adv.String():  http.StatusNotFound,
		"/api/v1/campaigns/code/CMine" + tag:         http.StatusTeapot,
		"/api/v1/campaigns/code/COther" + tag:        http.StatusNotFound,
		"/api/v1/projects":                           http.StatusTeapot,
	} {
		rec := httptest.NewRecorder()
		guard.ServeHTTP(rec, signed(httptest.NewRequest(http.MethodGet, path, nil)))
		if rec.Code != want {
			t.Errorf("%s: %d, want %d", path, rec.Code, want)
		}
	}
	rec := httptest.NewRecorder()
	guard.ServeHTTP(rec, signed(httptest.NewRequest(http.MethodPost, "/api/v1/advertisers", nil)))
	if rec.Code != http.StatusForbidden {
		t.Errorf("creating an advertiser: %d", rec.Code)
	}

	// Lost-order tickets: theirs listed and answerable once (ADV xác nhận); someone else's not.
	ticket := func(camp string) uuid.UUID {
		var id uuid.UUID
		if err := s.pool.QueryRow(ctx, `INSERT INTO lost_order_tickets (tenant_id, code, order_code, customer_phone, campaign_name, occurred_at, sale_amount, description, status, status_label, history)
VALUES ($1,$2,'O1','0900000000',$3,'',0,'','received','3RD tiếp nhận','[]'::jsonb) RETURNING id`, tenant, "MDH-"+uuid.NewString()[:8], camp).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	own, foreign := ticket("Camp Mine"+tag), ticket("Camp Other"+tag)
	rec = httptest.NewRecorder()
	s.listLostOrders(rec, signed(httptest.NewRequest(http.MethodGet, "/", nil)))
	var list struct {
		Data []struct {
			ID uuid.UUID `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	seen := map[uuid.UUID]bool{}
	for _, x := range list.Data {
		seen[x.ID] = true
	}
	if rec.Code != http.StatusOK || !seen[own] || seen[foreign] {
		t.Fatalf("lost-order list %d: own=%v foreign=%v", rec.Code, seen[own], seen[foreign])
	}
	advance := func(id uuid.UUID, status string) int {
		body, _ := json.Marshal(map[string]string{"status": status})
		req := signed(httptest.NewRequest(http.MethodPut, "/", bytes.NewReader(body)))
		rc := chi.NewRouteContext()
		rc.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rc))
		rec := httptest.NewRecorder()
		s.advanceLostOrder(rec, req)
		return rec.Code
	}
	if c := advance(foreign, "adv_confirmed"); c != http.StatusNotFound {
		t.Errorf("someone else's ticket: %d", c)
	}
	if c := advance(own, "recorded"); c != http.StatusBadRequest {
		t.Errorf("advertiser recording a ticket: %d", c)
	}
	if c := advance(own, "adv_confirmed"); c != http.StatusOK {
		t.Errorf("ADV xác nhận: %d", c)
	}
	if c := advance(own, "rejected"); c != http.StatusBadRequest {
		t.Errorf("answering twice: %d", c)
	}

	// Leads: only with "leads.manage", and only the advertiser's own.
	lead := func(camp, project uuid.UUID) uuid.UUID {
		var id uuid.UUID
		if err := s.pool.QueryRow(ctx, `INSERT INTO conversions (tenant_id, campaign_id, project_id, external_order_id, status, sale_amount, advertiser_payout, publisher_commission, network_revenue, commission_snapshot, metadata)
VALUES ($1,$2,$3,$4,'pending',0,1000,500,500,'{}','{}') RETURNING id`, tenant, camp, project, "L-"+uuid.NewString()[:8]).Scan(&id); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _, _ = s.pool.Exec(ctx, `DELETE FROM conversions WHERE id=$1`, id) })
		return id
	}
	ownLead, foreignLead := lead(mine.camp, mine.project), lead(other.camp, other.project)
	{
		body, _ := json.Marshal(map[string]string{"status": "rejected"})
		req := signed(httptest.NewRequest(http.MethodPut, "/", bytes.NewReader(body)))
		rec := httptest.NewRecorder()
		s.processLead(rec, req)
		if rec.Code != http.StatusForbidden || !bytes.Contains(rec.Body.Bytes(), []byte(`"forbidden"`)) {
			t.Errorf("lead processing without permission: %d %s", rec.Code, rec.Body.String())
		}
	}
	process := func(id uuid.UUID) int {
		code, msg, _ := s.setLeadStatus(ctx, tenant, d, user, id, "rejected", "khách hủy")
		if code != http.StatusOK && code != http.StatusNotFound {
			t.Log(msg)
		}
		return code
	}
	if c := process(foreignLead); c != http.StatusNotFound {
		t.Errorf("someone else's lead: %d", c)
	}
	if c := process(ownLead); c != http.StatusOK {
		t.Errorf("own lead: %d", c)
	}
	var status, note string
	_ = s.pool.QueryRow(ctx, `SELECT status, metadata::jsonb->'params'->>'_handled_note' FROM conversions WHERE id=$1`, ownLead).Scan(&status, &note)
	if status != "rejected" || note != "khách hủy" {
		t.Errorf("lead after processing: %q %q", status, note)
	}
}
