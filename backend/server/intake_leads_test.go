package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func TestCleanIntake(t *testing.T) {
	loadRefData()
	province := refProvinces[0].Name
	now := time.Date(2026, 10, 9, 0, 0, 0, 0, time.UTC)
	ok := intakeInput{Name: "  Nguyễn   Văn A ", DOB: "05/03/1990", IDNumber: "079 090 001 234", Phone: "+84 912 345 678", CustomerType: "salary", Province: province, LoanAmount: 30_000_000, LoanTerm: 24}
	got, msg := cleanIntake(ok, now)
	if msg != "" {
		t.Fatalf("valid form refused: %s", msg)
	}
	if got.Name != "Nguyễn Văn A" || got.DOB != "1990-03-05" || got.IDNumber != "079090001234" || got.Phone != "0912345678" {
		t.Fatalf("not normalised: %+v", got)
	}
	bad := map[string]func(*intakeInput){
		"name":     func(in *intakeInput) { in.Name = " " },
		"dob":      func(in *intakeInput) { in.DOB = "31/02/1990" },
		"future":   func(in *intakeInput) { in.DOB = "01/01/2030" },
		"id":       func(in *intakeInput) { in.IDNumber = "12345678901" },
		"phone":    func(in *intakeInput) { in.Phone = "091234567" },
		"type":     func(in *intakeInput) { in.CustomerType = "other" },
		"province": func(in *intakeInput) { in.Province = "Tỉnh Không Có" },
		"amount":   func(in *intakeInput) { in.LoanAmount = 0 },
		"term":     func(in *intakeInput) { in.LoanTerm = 0 },
	}
	for name, change := range bad {
		in := ok
		change(&in)
		if _, msg := cleanIntake(in, now); msg == "" {
			t.Errorf("%s: bad value accepted", name)
		}
	}
}

func TestMaskIntakeFields(t *testing.T) {
	row := map[string]any{"fields": map[string]string{"customer_phone": "0912345678", "id_number": "079090001234", "customer_name": "A"}}
	maskIntakeFields(row, false)
	f := row["fields"].(map[string]string)
	if f["customer_phone"] == "0912345678" || f["id_number"] == "079090001234" || f["customer_name"] != "A" {
		t.Fatalf("masking wrong: %v", f)
	}
}

// A member's link on an internal campaign opens our landing; the customer's form becomes a lead of that click (its
// link and member): codes run per project, one lead per visit, an ID number is taken once, the order is pending at
// the loan amount; a visit through a member who is not approved for the campaign is refused.
func TestIntakeLeadFlow(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	ctx := context.Background()
	var suffix [4]byte
	_, _ = rand.Read(suffix[:])
	tag := strings.ToUpper(hex.EncodeToString(suffix[:]))
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	adv, project, camp := uuid.New(), uuid.New(), uuid.New()
	slug := "IT" + tag
	exec(`INSERT INTO advertisers(id,tenant_id,name,status,integration_status) VALUES($1,$2,$3,'active','unconfigured')`, adv, tenant, "Intake "+tag)
	exec(`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,$4,'active')`, project, tenant, adv, "Intake "+tag)
	exec(`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission) VALUES($1,$2,$3,$4,$5,'active','https://example.test',$6,'approval','{"advertiser":{"model":"percent","rate_bps":400},"publisher":{"model":"percent","rate_bps":300}}')`, camp, tenant, project, "Intake "+tag, slug, hashToken(camp.String()))
	if err := os.MkdirAll(projectConfigDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projectConfigDir, slug+".json"), []byte(`{"code":"`+slug+`","report":"orders","intake":{"prefix":"IT"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	projectConfigs.Lock()
	projectConfigs.byCode, projectConfigs.stamp = nil, ""
	projectConfigs.Unlock()
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM conversions WHERE campaign_id = $1`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM clicks WHERE campaign_id = $1`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM campaign_memberships WHERE campaign_id = $1`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM campaigns WHERE id = $1`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM projects WHERE id = $1`, project)
		_, _ = s.pool.Exec(ctx, `DELETE FROM advertisers WHERE id = $1`, adv)
	})
	mkMember := func(join bool) uuid.UUID {
		var pub uuid.UUID
		if err := s.pool.QueryRow(ctx, `INSERT INTO publishers (tenant_id, name, email, status) VALUES ($1,'Intake',$2,'approved') RETURNING id`, tenant, "intake-"+uuid.NewString()[:8]+"@example.test").Scan(&pub); err != nil {
			t.Fatal(err)
		}
		if join {
			exec(`INSERT INTO campaign_memberships (tenant_id, campaign_id, publisher_id, status) VALUES ($1,$2,$3,'approved')`, tenant, camp, pub)
		}
		t.Cleanup(func() {
			_, _ = s.pool.Exec(ctx, `DELETE FROM conversions WHERE publisher_id = $1`, pub)
			_, _ = s.pool.Exec(ctx, `DELETE FROM clicks WHERE publisher_id = $1`, pub)
			_, _ = s.pool.Exec(ctx, `DELETE FROM publishers WHERE id = $1`, pub)
		})
		return pub
	}
	member, outsider := mkMember(true), mkMember(false)
	link := uuid.New()
	visit := func(pub uuid.UUID) string {
		id := "clk_" + strings.ToLower(uuid.NewString()[:12])
		exec(`INSERT INTO clicks (public_id, tenant_id, tracking_link_id, publisher_id, campaign_id, project_id, ip, user_agent, referer, destination, sub1, sub2, sub3, sub4, sub5, utm_source, utm_medium, utm_campaign, utm_content, utm_term)
VALUES ($1,$2,$3,$4,$5,$6,'127.0.0.1','test','','', '', '', '', '', '', '', '', '', '', '')`, id, tenant, link, pub, camp, project)
		return id
	}
	loadRefData()
	send := func(click, cccd string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]any{"full_name": "Khách Thử", "dob": "05/03/1990", "id_number": cccd, "phone": "0912345678", "customer_type": "freelance", "province": refProvinces[0].Name, "loan_amount": 20000000, "loan_term": 12, "consent": true})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/intake/"+click, bytes.NewReader(body))
		req.RemoteAddr = "10.9.8." + strconv.Itoa(len(click)) + ":1"
		rc := chi.NewRouteContext()
		rc.URLParams.Add("click", click)
		req = req.WithContext(context.WithValue(ctx, chi.RouteCtxKey, rc))
		rec := httptest.NewRecorder()
		s.submitIntakeForm(rec, req)
		return rec
	}
	first := visit(member)
	if rec := send(first, "079090000001"); rec.Code != http.StatusCreated {
		t.Fatalf("first lead %d %s", rec.Code, rec.Body.String())
	}
	if rec := send(first, "079090000009"); rec.Code != http.StatusConflict {
		t.Fatalf("a second form on the same visit must be refused, got %d", rec.Code)
	}
	if rec := send(visit(member), "079090000001"); rec.Code != http.StatusConflict {
		t.Fatalf("same ID number must be refused, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := send(visit(member), "079090000002"); rec.Code != http.StatusCreated {
		t.Fatalf("second lead %d %s", rec.Code, rec.Body.String())
	}
	if rec := send(visit(outsider), "079090000003"); rec.Code == http.StatusCreated {
		t.Fatalf("a member not approved for the campaign must not get leads")
	}
	rows, err := s.pool.Query(ctx, `SELECT external_order_id, status, sale_amount, publisher_id, metadata::jsonb #>> '{params,_link_id}' FROM conversions WHERE campaign_id = $1 ORDER BY external_order_id`, camp)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for rows.Next() {
		var code, status, linkID string
		var sale int64
		var pub uuid.UUID
		if err := rows.Scan(&code, &status, &sale, &pub, &linkID); err != nil {
			t.Fatal(err)
		}
		if status != "pending" || sale != 20000000 || pub != member || linkID != link.String() {
			t.Fatalf("lead %s: %s %d %s %s", code, status, sale, pub, linkID)
		}
		got = append(got, code)
	}
	rows.Close()
	if strings.Join(got, ",") != "IT-000001,IT-000002" {
		t.Fatalf("codes %v", got)
	}
	// Processing a lead by hand keeps its member and its click (owner, 2026-10-10: a rejected lead lost its member).
	var leadID uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT id FROM conversions WHERE campaign_id = $1 AND external_order_id = 'IT-000001'`, camp).Scan(&leadID); err != nil {
		t.Fatal(err)
	}
	reject := ""
	for _, st := range s.orderStatuses(ctx, tenant) {
		if st.Base == "rejected" {
			reject = st.Key
		}
	}
	if code, msg, _ := s.setLeadStatus(ctx, tenant, dataScope{All: true}, uuid.Nil, leadID, reject, "test"); code != http.StatusOK {
		t.Fatalf("process lead %d %s", code, msg)
	}
	var status string
	var pubOK, clickOK bool
	if err := s.pool.QueryRow(ctx, `SELECT status, publisher_id = $2, click_id IS NOT NULL FROM conversions WHERE id = $1`, leadID, member).Scan(&status, &pubOK, &clickOK); err != nil {
		t.Fatal(err)
	}
	if status != "rejected" || !pubOK || !clickOK {
		t.Fatalf("after processing: status %s, member kept %v, click kept %v", status, pubOK, clickOK)
	}

	// Who sees the leads (owner, 2026-10-10): a processor who is not the admin sees only the leads assigned to them.
	if err := s.lite.ensureFixedRoles(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	var rid string
	_ = s.lite.db.QueryRowContext(ctx, `SELECT id FROM roles WHERE tenant_id = ? AND code = 'publisher'`, tenant.String()).Scan(&rid)
	email := "proc-" + strings.ToLower(tag) + "@example.test"
	if _, err := s.createPublisherAccount(ctx, tenant, "Proc", email, "password-123", uuid.MustParse(rid), "", memberProfile{}); err != nil {
		t.Fatal(err)
	}
	var proc, procUser uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT tu.id, u.id FROM tenant_users tu JOIN users u ON u.id = tu.user_id WHERE u.email = $1`, email).Scan(&proc, &procUser); err != nil {
		t.Fatal(err)
	}
	if _, err := s.lite.db.ExecContext(ctx, `INSERT INTO user_permission_overrides(tenant_user_id, permission_key, effect) VALUES (?, 'leads.manage', 'allow')`, proc.String()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = s.lite.db.Exec(`DELETE FROM user_permission_overrides WHERE tenant_user_id = ?`, proc.String())
		_, _ = s.pool.Exec(ctx, `DELETE FROM tenant_users WHERE id = $1`, proc)
		_, _ = s.pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, procUser)
	})
	seen := func() []string {
		list, err := s.intakeLeadRows(ctx, tenant, proc, false)
		if err != nil {
			t.Fatal(err)
		}
		var codes []string
		for _, l := range list {
			if strings.HasPrefix(fmt.Sprint(l["external_order_id"]), "IT-") {
				codes = append(codes, fmt.Sprint(l["external_order_id"]))
			}
		}
		return codes
	}
	if all, err := s.intakeLeadRows(ctx, tenant, uuid.Nil, true); err != nil || len(all) < 2 {
		t.Fatalf("the admin sees %d leads (%v), want every one", len(all), err)
	}
	if got := seen(); len(got) != 0 {
		t.Fatalf("a processor saw leads not assigned to them: %v", got)
	}
	if err := s.mergeDeeplinkParams(ctx, tenant, leadID, map[string]string{"_handler": proc.String()}); err != nil {
		t.Fatal(err)
	}
	if got := seen(); strings.Join(got, ",") != "IT-000001" {
		t.Fatalf("the assigned processor sees %v, want IT-000001", got)
	}
}

func TestCleanIntakeMAFC(t *testing.T) {
	now := time.Date(2026, 10, 11, 5, 0, 0, 0, time.UTC) // 11/10/2026 in Vietnam
	ok := intakeInput{Name: " Nguyễn  Văn A ", DOB: "11/10/2004", IDNumber: "079204000001", Phone: "0912345678", IssueDate: "20/06/2022", IssuePlace: "CCS", LoanAmount: 30000000}
	got, msg := cleanIntakeMAFC(ok, now)
	if msg != "" || got.Name != "Nguyễn Văn A" || got.DOB != "2004-10-11" || got.IssueDate != "2022-06-20" {
		t.Fatalf("exactly 22 today must pass: %q %+v", msg, got)
	}
	young := ok
	young.DOB = "12/10/2004" // turns 22 tomorrow
	if _, msg := cleanIntakeMAFC(young, now); !strings.Contains(msg, "22 tuổi") {
		t.Fatalf("one day short of 22 must be refused, got %q", msg)
	}
	for name, mutate := range map[string]func(*intakeInput){
		"place":        func(in *intakeInput) { in.IssuePlace = "Hà Nội" },
		"issue future": func(in *intakeInput) { in.IssueDate = "01/01/2027" },
		"issue before": func(in *intakeInput) { in.IssueDate = "01/01/2000" },
		"amount":       func(in *intakeInput) { in.LoanAmount = 0 },
		"id":           func(in *intakeInput) { in.IDNumber = "12345" },
	} {
		in := ok
		mutate(&in)
		if _, msg := cleanIntakeMAFC(in, now); msg == "" {
			t.Fatalf("%s must be refused", name)
		}
	}
}
