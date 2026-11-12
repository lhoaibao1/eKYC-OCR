package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

func TestSSOSignupFlow(t *testing.T) {
	s, base, tenant := bootSignupServer(t)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	port, _ := fakeSMTP(t)
	rawMail, _ := json.Marshal(smtpConfig{Host: "127.0.0.1", Port: port, Security: "none", FromEmail: "hub@example.test"})
	must(s.lite.SaveTenantSetting(ctx, uuid.Nil, smtpSettingKey, string(rawMail)))
	rawCfg, _ := json.Marshal(signupConfig{Enabled: true, TenantID: tenant.String(), PublicURL: "https://hub.example.test"})
	must(s.lite.SaveTenantSetting(ctx, uuid.Nil, signupSettingKey, string(rawCfg)))
	org := "8f9267cc-8328-4ff6-a68d-57c0ce6b009d"
	rawOAuth, _ := json.Marshal(oauthConfig{
		PublicURL: "https://hub.example.test",
		Google:    oauthProviderConfig{Enabled: true, ClientID: "gid", ClientSecret: "gsec"},
		Microsoft: oauthProviderConfig{Enabled: true, ClientID: "mid", ClientSecret: "msec", Tenant: org, AllowedDomains: []string{"3rd-vn.io.vn"}},
	})
	must(s.lite.SaveTenantSetting(ctx, uuid.Nil, oauthSettingKey, string(rawOAuth)))

	var suffix [4]byte
	_, _ = rand.Read(suffix[:])
	gmail := "sso-" + hex.EncodeToString(suffix[:]) + "@gmail.test"

	newClient := func() *http.Client {
		jar, _ := cookiejar.New(nil)
		return &http.Client{Jar: jar, Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	// signIn runs start → provider → callback with the given claims and returns where the browser is sent.
	signIn := func(c *http.Client, provider string, claims map[string]any) string {
		t.Helper()
		res, err := c.Get(base + "/api/v1/auth/oauth/" + provider + "/start")
		must(err)
		res.Body.Close()
		loc, _ := url.Parse(res.Header.Get("Location"))
		q := loc.Query()
		claims["nonce"] = q.Get("nonce")
		claims["exp"] = time.Now().Add(time.Hour).Unix()
		withTokenEndpoint(t, claims)
		res, err = c.Get(base + "/api/v1/auth/oauth/" + provider + "/callback?code=x&state=" + url.QueryEscape(q.Get("state")))
		must(err)
		res.Body.Close()
		return res.Header.Get("Location")
	}
	jsonCall := func(c *http.Client, method, path string, body any) (int, map[string]any) {
		t.Helper()
		raw, _ := json.Marshal(body)
		req, _ := http.NewRequest(method, base+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		res, err := c.Do(req)
		must(err)
		defer res.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}
	google := func() map[string]any {
		return map[string]any{"iss": "https://accounts.google.com", "aud": "gid", "sub": "g-" + gmail, "email": gmail, "email_verified": true, "name": "Người Google"}
	}

	// New Google address → sign-up tab with the identity parked.
	c1 := newClient()
	if loc := signIn(c1, "google", google()); loc != "/auth/login?tab=signup&sso=google" {
		t.Fatalf("new google user went to %q", loc)
	}
	if code, out := jsonCall(c1, "GET", "/api/v1/auth/sso/pending", nil); code != 200 || out["data"].(map[string]any)["email"] != gmail {
		t.Fatalf("pending: %d %v", code, out)
	}
	if code, _ := jsonCall(c1, "POST", "/api/v1/auth/sso/complete", map[string]string{"display_name": "Người Google", "phone": "bad"}); code != 400 {
		t.Fatalf("bad phone accepted: %d", code)
	}
	if code, out := jsonCall(c1, "POST", "/api/v1/auth/sso/complete", map[string]string{"display_name": "Người Google", "phone": "0912345678"}); code != 200 {
		t.Fatalf("complete: %d %v", code, out)
	}
	if code, out := jsonCall(c1, "GET", "/api/v1/auth/me", nil); code != 200 || out["data"].(map[string]any)["user"].(map[string]any)["email"] != gmail {
		t.Fatalf("not signed in after sso sign-up: %d %v", code, out)
	}
	if code, _ := jsonCall(c1, "GET", "/api/v1/auth/sso/pending", nil); code != 404 {
		t.Fatalf("pending identity reusable: %d", code)
	}

	// Next time the same Google account signs straight in.
	c2 := newClient()
	if loc := signIn(c2, "google", google()); loc != "/dashboard" {
		t.Fatalf("returning google user went to %q", loc)
	}

	// An unverified Google address cannot open or create anything.
	c3 := newClient()
	bad := google()
	bad["email_verified"] = false
	bad["sub"] = "g-other"
	bad["email"] = "unverified-" + gmail
	if loc := signIn(c3, "google", bad); !strings.Contains(loc, "oauth_error=not_linked") {
		t.Fatalf("unverified google went to %q", loc)
	}

	// Microsoft: only the company domain, only the company tenant.
	ms := func(email, tid string) map[string]any {
		return map[string]any{"iss": "https://login.microsoftonline.com/" + tid + "/v2.0", "tid": tid, "oid": "o-" + email, "aud": "mid", "sub": "s-" + email, "email": email, "name": "Nhân viên"}
	}
	c4 := newClient()
	if loc := signIn(c4, "microsoft", ms("someone-"+hex.EncodeToString(suffix[:])+"@gmail.com", org)); !strings.Contains(loc, "oauth_error=domain") {
		t.Fatalf("outside domain went to %q", loc)
	}
	c5 := newClient()
	if loc := signIn(c5, "microsoft", ms("staff-"+hex.EncodeToString(suffix[:])+"@3rd-vn.io.vn", "11111111-2222-3333-4444-555555555555")); !strings.Contains(loc, "oauth_error=exchange") {
		t.Fatalf("other tenant went to %q", loc)
	}
	c6 := newClient()
	if loc := signIn(c6, "microsoft", ms("staff-"+hex.EncodeToString(suffix[:])+"@3rd-vn.io.vn", org)); loc != "/auth/login?tab=signup&sso=microsoft" {
		t.Fatalf("company staff went to %q", loc)
	}
}

func TestEmailDomainAllowed(t *testing.T) {
	if !emailDomainAllowed("a@x.com", nil) || !emailDomainAllowed("A@3RD-VN.IO.VN", []string{"3rd-vn.io.vn"}) {
		t.Fatal("allowed domain refused")
	}
	if emailDomainAllowed("a@evil3rd-vn.io.vn", []string{"3rd-vn.io.vn"}) || emailDomainAllowed("a@3rd-vn.io.vn.evil.com", []string{"3rd-vn.io.vn"}) {
		t.Fatal("look-alike domain accepted")
	}
}

func TestRefData(t *testing.T) {
	loadRefData()
	if len(refProvinces) != 34 {
		t.Fatalf("provinces = %d", len(refProvinces))
	}
	total := 0
	for _, w := range refWards {
		total += len(w)
	}
	if total != 3321 {
		t.Fatalf("wards = %d", total)
	}
	var banks []map[string]any
	if err := json.Unmarshal(banksJSON, &banks); err != nil || len(banks) < 50 {
		t.Fatalf("banks: %v %d", err, len(banks))
	}
	if len(refIssuers) != 3+34 {
		t.Fatalf("issuers = %d", len(refIssuers))
	}
}

func TestCreatePublisherAccount(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	ctx := context.Background()
	port, inbox := fakeSMTP(t)
	rawMail, _ := json.Marshal(smtpConfig{Host: "127.0.0.1", Port: port, Security: "none", FromEmail: "hub@example.test"})
	if err := s.lite.SaveTenantSetting(ctx, uuid.Nil, smtpSettingKey, string(rawMail)); err != nil {
		t.Fatal(err)
	}
	rawCfg, _ := json.Marshal(signupConfig{Enabled: false, TenantID: tenant.String(), PublicURL: "https://hub.example.test"})
	_ = s.lite.SaveTenantSetting(ctx, uuid.Nil, signupSettingKey, string(rawCfg))
	if err := s.lite.ensureFixedRoles(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	var lead string
	if err := s.lite.db.QueryRowContext(ctx, `SELECT id FROM roles WHERE tenant_id = ? AND code = 'team_lead'`, tenant.String()).Scan(&lead); err != nil {
		t.Fatal(err)
	}
	var suffix [4]byte
	_, _ = rand.Read(suffix[:])
	email := "member-" + hex.EncodeToString(suffix[:]) + "@example.test"
	res, err := s.createPublisherAccount(ctx, tenant, "Trần Lead", email, "", uuid.MustParse(lead), "", memberProfile{Phone: "0912345678", BankName: "VietinBank", Address: "12 Lê Lợi, Phường Ba Đình, Thành phố Hà Nội"})
	if err != nil || !res["created"] || !res["invited"] {
		t.Fatalf("create: %v %v", res, err)
	}
	select {
	case m := <-inbox:
		if !strings.Contains(mailText(m), "/reset-password?token=") {
			t.Fatalf("invite has no link:\n%s", m)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no invitation mail")
	}
	var member uuid.UUID
	var uid uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT tu.id, u.id FROM tenant_users tu JOIN users u ON u.id = tu.user_id WHERE u.email = $1`, email).Scan(&member, &uid); err != nil {
		t.Fatal(err)
	}
	if !s.lite.canRefer(ctx, member, referralRolesNarrow) {
		t.Fatal("TeamLead role not assigned")
	}
	p, _, _ := s.lite.Account(ctx, uid)
	if p.BankName != "VietinBank" || p.Phone != "0912345678" || !strings.HasPrefix(p.Address, "12 Lê Lợi") {
		t.Fatalf("profile not copied: %+v", p)
	}
	again, err := s.createPublisherAccount(ctx, tenant, "X", email, "password-1", uuid.MustParse(lead), "", memberProfile{})
	if err != nil || !again["existed"] {
		t.Fatalf("second create: %v %v", again, err)
	}
}

func TestSalesLineManagers(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	ctx := context.Background()
	if err := s.lite.ensureFixedRoles(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	role := func(code string) uuid.UUID {
		var id string
		if err := s.lite.db.QueryRowContext(ctx, `SELECT id FROM roles WHERE tenant_id = ? AND code = ?`, tenant.String(), code).Scan(&id); err != nil {
			t.Fatalf("role %s: %v", code, err)
		}
		return uuid.MustParse(id)
	}
	var suffix [4]byte
	_, _ = rand.Read(suffix[:])
	make := func(name, code, manager string) uuid.UUID {
		email := name + "-" + hex.EncodeToString(suffix[:]) + "@example.test"
		if _, err := s.createPublisherAccount(ctx, tenant, name, email, "password-123", role(code), manager, memberProfile{}); err != nil {
			t.Fatal(err)
		}
		var id uuid.UUID
		if err := s.pool.QueryRow(ctx, `SELECT tu.id FROM tenant_users tu JOIN users u ON u.id = tu.user_id WHERE u.email = $1`, email).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	hod := make("hod", "hod", "")
	am := make("am", "am", hod.String())
	lead := make("lead", "team_lead", am.String())
	check := func(roleCode string, manager uuid.UUID, ok bool) {
		t.Helper()
		_, err := s.checkManager(ctx, tenant, roleCode, manager.String())
		if (err == nil) != ok {
			t.Fatalf("%s managed by %s: err=%v want ok=%v", roleCode, s.lite.memberRoleCode(ctx, manager), err, ok)
		}
	}
	check("publisher", lead, true)
	check("dsa", lead, true)
	check("tsa", lead, true)
	check("publisher", am, true) // no TeamLead: the AM manages them directly
	check("publisher", hod, false)
	check("team_lead", am, true)
	check("team_lead", hod, false)
	check("am", hod, true)
	check("am", lead, false)
	check("hod", hod, false)
	managers, _ := s.lite.Managers(ctx, tenant)
	if managers[lead] != am || managers[am] != hod {
		t.Fatalf("line not stored: lead→%v am→%v", managers[lead], managers[am])
	}
}

func TestGroupsAreLabels(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	ctx := context.Background()
	if err := s.lite.ensureFixedRoles(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	var suffix [4]byte
	_, _ = rand.Read(suffix[:])
	member := func(name, code string) uuid.UUID {
		var rid string
		_ = s.lite.db.QueryRowContext(ctx, `SELECT id FROM roles WHERE tenant_id = ? AND code = ?`, tenant.String(), code).Scan(&rid)
		email := name + "-" + hex.EncodeToString(suffix[:]) + "@example.test"
		if _, err := s.createPublisherAccount(ctx, tenant, name, email, "password-123", uuid.MustParse(rid), "", memberProfile{}); err != nil {
			t.Fatal(err)
		}
		var id uuid.UUID
		_ = s.pool.QueryRow(ctx, `SELECT tu.id FROM tenant_users tu JOIN users u ON u.id = tu.user_id WHERE u.email = $1`, email).Scan(&id)
		return id
	}
	hod, am, lead := member("hod", "hod"), member("am", "am"), member("lead", "team_lead")
	code := "K" + strings.ToUpper(hex.EncodeToString(suffix[:]))
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.lite.ensureGroups(ctx))
	store := func(g memberGroup) {
		_, err := s.lite.db.ExecContext(ctx, `INSERT INTO member_group(id, tenant_id, code, name, kind, manager_member_id, parent_id, created_at) VALUES (?,?,?,?,?,?,?,0)`,
			g.ID, tenant.String(), g.Code, g.Name, g.Kind, g.ManagerID, g.ParentID)
		must(err)
	}
	channel, msg := s.validateGroup(ctx, tenant, uuid.NewString(), groupBody{Name: "Kênh Miền Bắc", Code: code, Kind: "channel", ManagerID: hod.String()})
	if msg != "" {
		t.Fatal(msg)
	}
	store(channel)
	if _, msg := s.validateGroup(ctx, tenant, "x", groupBody{Name: "Kênh sai", Kind: "channel", ManagerID: am.String()}); msg == "" {
		t.Fatal("a channel run by an AM was accepted")
	}
	if _, msg := s.validateGroup(ctx, tenant, "x", groupBody{Name: "Đội sai", Kind: "team", ManagerID: am.String()}); msg == "" {
		t.Fatal("a team run by an AM was accepted")
	}
	if _, msg := s.validateGroup(ctx, tenant, "x", groupBody{Name: "Đội lạc", Kind: "team", ManagerID: lead.String(), ParentID: channel.ID}); msg == "" {
		t.Fatal("a team straight inside a channel was accepted")
	}
	region, msg := s.validateGroup(ctx, tenant, uuid.NewString(), groupBody{Name: "Vùng Hà Nội", Code: "V" + code, Kind: "region", ManagerID: am.String(), ParentID: channel.ID})
	if msg != "" {
		t.Fatal(msg)
	}
	store(region)
	team, msg := s.validateGroup(ctx, tenant, uuid.NewString(), groupBody{Name: "Đội Hà Nội 1", Kind: "team", ManagerID: lead.String(), ParentID: region.ID})
	if msg != "" || team.Code != "DOI-HA-NOI-1" {
		t.Fatalf("team: %q %q", msg, team.Code)
	}
	store(team)
	// Groups are labels only (owner, 2026-10-10): they never put anyone under a manager.
	managers, _ := s.lite.Managers(ctx, tenant)
	if _, ok := managers[am]; ok {
		t.Fatalf("a group gave the AM a manager: %v", managers[am])
	}
	if _, ok := managers[lead]; ok {
		t.Fatalf("a group gave the TeamLead a manager: %v", managers[lead])
	}
	// The HOD reaches the team through channel → region → team.
	if codes := s.lite.groupCodesRunBy(ctx, tenant, map[uuid.UUID]bool{hod: true}); len(codes) != 3 {
		t.Fatalf("HOD reach: %v", codes)
	}
}

func TestEmailChange(t *testing.T) {
	s, base, tenant := bootSignupServer(t)
	ctx := context.Background()
	port, inbox := fakeSMTP(t)
	rawMail, _ := json.Marshal(smtpConfig{Host: "127.0.0.1", Port: port, Security: "none", FromEmail: "hub@example.test"})
	_ = s.lite.SaveTenantSetting(ctx, uuid.Nil, smtpSettingKey, string(rawMail))
	rawCfg, _ := json.Marshal(signupConfig{Enabled: false, TenantID: tenant.String(), PublicURL: "https://hub.example.test"})
	_ = s.lite.SaveTenantSetting(ctx, uuid.Nil, signupSettingKey, string(rawCfg))
	if err := s.lite.ensureFixedRoles(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	var pub string
	_ = s.lite.db.QueryRowContext(ctx, `SELECT id FROM roles WHERE tenant_id = ? AND code = 'publisher'`, tenant.String()).Scan(&pub)
	var suffix [4]byte
	_, _ = rand.Read(suffix[:])
	old := "old-" + hex.EncodeToString(suffix[:]) + "@example.test"
	next := "new-" + hex.EncodeToString(suffix[:]) + "@3rd-vn.io.vn"
	if _, err := s.createPublisherAccount(ctx, tenant, "Đổi Mail", old, "password-123", uuid.MustParse(pub), "", memberProfile{}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `INSERT INTO publishers (tenant_id, name, email, status) VALUES ($1, 'Đổi Mail', $2, 'approved')`, tenant, old); err != nil {
		t.Fatal(err)
	}
	var uid uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT id FROM users WHERE email = $1`, old).Scan(&uid); err != nil {
		t.Fatal(err)
	}
	ask := func(password, email string) int {
		body, _ := json.Marshal(map[string]string{"email": email, "password": password})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/account/email", bytes.NewReader(body)).WithContext(platformhttp.WithUser(ctx, uid))
		rec := httptest.NewRecorder()
		s.requestEmailChange(rec, req)
		return rec.Code
	}
	if code := ask("wrong-password", next); code != http.StatusBadRequest {
		t.Fatalf("wrong password: %d", code)
	}
	other := "other-" + hex.EncodeToString(suffix[:]) + "@example.test"
	if _, err := s.createPublisherAccount(ctx, tenant, "Khác", other, "password-123", uuid.MustParse(pub), "", memberProfile{}); err != nil {
		t.Fatal(err)
	}
	if code := ask("password-123", other); code != http.StatusConflict {
		t.Fatalf("taken email: %d", code)
	}
	if code := ask("password-123", next); code != http.StatusOK {
		t.Fatalf("ask: %d", code)
	}
	var token string
	select {
	case m := <-inbox:
		text := mailText(m)
		if !strings.Contains(text, "/confirm-email?token=") || !strings.Contains(text, next) {
			t.Fatalf("mail:\n%s", text)
		}
		token = tokenInMail.FindStringSubmatch(text)[1]
	case <-time.After(5 * time.Second):
		t.Fatal("no confirmation mail")
	}
	// Nothing changes until the link is used.
	var email string
	_ = s.pool.QueryRow(ctx, `SELECT email FROM users WHERE id = $1`, uid).Scan(&email)
	if email != old {
		t.Fatalf("changed before confirming: %s", email)
	}
	res, err := http.Post(base+"/api/v1/auth/email-change", "application/json", strings.NewReader(`{"token":"`+token+`"}`))
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("confirm: %v %v", res.StatusCode, err)
	}
	_ = s.pool.QueryRow(ctx, `SELECT email FROM users WHERE id = $1`, uid).Scan(&email)
	var pubEmail string
	_ = s.pool.QueryRow(ctx, `SELECT email FROM publishers WHERE tenant_id = $1 AND name = 'Đổi Mail' AND email IN ($2, $3)`, tenant, old, next).Scan(&pubEmail)
	if email != next || pubEmail != next {
		t.Fatalf("after confirm: user %s member %s", email, pubEmail)
	}
	again, _ := http.Post(base+"/api/v1/auth/email-change", "application/json", strings.NewReader(`{"token":"`+token+`"}`))
	if again.StatusCode != http.StatusGone {
		t.Fatalf("link reused: %d", again.StatusCode)
	}
}

func TestZaloSiteVerify(t *testing.T) {
	s, base, _ := bootSignupServer(t)
	ctx := context.Background()
	raw, _ := json.Marshal(oauthConfig{PublicURL: "https://hub.example.test", Zalo: oauthProviderConfig{Verify: "Abc123_zalo"}})
	if err := s.lite.SaveTenantSetting(ctx, uuid.Nil, oauthSettingKey, string(raw)); err != nil {
		t.Fatal(err)
	}
	res, err := http.Get(base + "/api/v1/auth/oauth/zalo/site-verify/Abc123_zalo")
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("verify page: %v %v", res.StatusCode, err)
	}
	body, _ := io.ReadAll(res.Body)
	if !strings.Contains(string(body), `content="Abc123_zalo"`) {
		t.Fatalf("body %s", body)
	}
	if res, _ := http.Get(base + "/api/v1/auth/oauth/zalo/site-verify/other123"); res.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown code answered %d", res.StatusCode)
	}
}

func TestDataScope(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	ctx := context.Background()
	if err := s.lite.ensureFixedRoles(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	role := func(code string) uuid.UUID {
		var id string
		if err := s.lite.db.QueryRowContext(ctx, `SELECT id FROM roles WHERE tenant_id = ? AND code = ?`, tenant.String(), code).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return uuid.MustParse(id)
	}
	var suffix [4]byte
	_, _ = rand.Read(suffix[:])
	tag := hex.EncodeToString(suffix[:])
	type person struct{ member, publisher uuid.UUID }
	add := func(name, code, manager string) person {
		email := name + "-" + tag + "@example.test"
		var pub uuid.UUID
		if err := s.pool.QueryRow(ctx, `INSERT INTO publishers (tenant_id, name, email, status) VALUES ($1,$2,$3,'approved') RETURNING id`, tenant, name, email).Scan(&pub); err != nil {
			t.Fatal(err)
		}
		if _, err := s.createPublisherAccount(ctx, tenant, name, email, "password-123", role(code), manager, memberProfile{}); err != nil {
			t.Fatal(err)
		}
		var member uuid.UUID
		if err := s.pool.QueryRow(ctx, `SELECT tu.id FROM tenant_users tu JOIN users u ON u.id = tu.user_id WHERE u.email = $1`, email).Scan(&member); err != nil {
			t.Fatal(err)
		}
		return person{member, pub}
	}
	admin := add("scope-admin", "admin", "")
	lead := add("scope-lead", "team_lead", "")
	mine := add("scope-pub", "publisher", lead.member.String())
	other := add("scope-other", "publisher", "")
	scopeOf := func(p person) dataScope {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req = req.WithContext(platformhttp.WithTenant(platformhttp.WithUser(ctx, uuid.New()), tenant, p.member))
		return s.dataScope(req)
	}
	if d := scopeOf(admin); !d.All {
		t.Fatal("admin must see the whole unit")
	}
	if d := scopeOf(mine); d.All || !d.Publisher(mine.publisher) || d.Publisher(other.publisher) || d.Publisher(lead.publisher) {
		t.Fatalf("publisher scope wrong: %+v", d.Publishers)
	}
	if d := scopeOf(lead); d.All || !d.Publisher(lead.publisher) || !d.Publisher(mine.publisher) || d.Publisher(other.publisher) {
		t.Fatalf("team lead scope wrong: %+v", d.Publishers)
	}
	if d := scopeOf(person{member: uuid.New()}); d.All || len(d.Publishers) != 0 {
		t.Fatal("no role must mean no data")
	}
	// Signing up by oneself leaves a pending member record for the admins.
	email := "scope-signup-" + tag + "@example.test"
	if _, err := s.createMemberAccount(ctx, newMember{Tenant: tenant, Email: email, Name: "Tự đăng ký", Phone: "0912345678", Source: "member.signup"}); err != nil {
		t.Fatal(err)
	}
	var status string
	if err := s.pool.QueryRow(ctx, `SELECT status FROM publishers WHERE tenant_id = $1 AND email = $2`, tenant, email).Scan(&status); err != nil || status != "pending" {
		t.Fatalf("self sign-up member record: %q %v", status, err)
	}
}

func TestSubmitKYC(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	ctx := context.Background()
	var suffix [4]byte
	_, _ = rand.Read(suffix[:])
	email := "kyc-" + hex.EncodeToString(suffix[:]) + "@example.test"
	user, err := s.createMemberAccount(ctx, newMember{Tenant: tenant, Email: email, Name: "KYC", Source: "member.signup"})
	if err != nil {
		t.Fatal(err)
	}
	pngBytes := func() []byte {
		var b bytes.Buffer
		_ = png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 4, 4)))
		return b.Bytes()
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("qr", "001099012345|123456789|Nguyễn Văn An|15081999|Nam|Số 12 Lê Lợi, Phường Hoàn Kiếm, Thành phố Hà Nội|20042021")
	for _, side := range kycSides {
		fw, _ := mw.CreateFormFile(side, side+".png")
		_, _ = fw.Write(pngBytes())
	}
	// The face check: a challenge issued by the server, one photo per step, done at a human pace.
	if err := s.lite.ensureEKYC(ctx); err != nil {
		t.Fatal(err)
	}
	steps := newChallenge()
	rawSteps, _ := json.Marshal(steps)
	challenge := uuid.NewString()
	if _, err := s.lite.db.ExecContext(ctx, `INSERT INTO kyc_challenge(id, user_id, steps, expires_at) VALUES (?,?,?,?)`, challenge, user.ID.String(), string(rawSteps), time.Now().Add(time.Minute).Unix()); err != nil {
		t.Fatal(err)
	}
	_ = mw.WriteField("challenge_id", challenge)
	_ = mw.WriteField("timings", "[900,2100,3300,4600,5900]")
	for i := range steps {
		fw, _ := mw.CreateFormFile(fmt.Sprintf("step_%d", i), "step.png")
		_, _ = fw.Write(pngBytes())
	}
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/tenant/account/kyc", &body).WithContext(platformhttp.WithTenant(platformhttp.WithUser(ctx, user.ID), tenant, uuid.New()))
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	s.submitKYC(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("submit: %d %s", rec.Code, rec.Body.String())
	}
	// The same challenge cannot be used twice.
	if _, ok := s.lite.takeChallenge(ctx, user.ID, challenge); ok {
		t.Fatal("a used challenge was accepted again")
	}
	k, found, err := s.lite.KYC(ctx, user.ID)
	if err == nil && len(k.Liveness) != len(steps) {
		t.Fatalf("liveness steps not kept: %+v", k.Liveness)
	}
	if err != nil || !found || k.Status != "pending" || k.FullName != "Nguyễn Văn An" || !k.FromQR {
		t.Fatalf("kyc %+v %v", k, err)
	}
	p, _, _ := s.lite.Account(ctx, user.ID)
	if p.IDNumber != "001099012345" || p.DateOfBirth != "1999-08-15" || p.IDIssueDate != "2021-04-20" || p.IDIssuePlace == "" {
		t.Fatalf("profile not filled from the card: %+v", p)
	}
	// Photos are encrypted on disk and come back intact.
	photos := append([]string{}, kycSides...)
	for i, a := range steps {
		if photographed(a) {
			photos = append(photos, fmt.Sprintf("step_%d", i))
		}
	}
	if len(photos) != len(kycSides)+2 {
		t.Fatalf("a challenge must photograph exactly the turns left and right: %v", steps)
	}
	for _, side := range photos {
		raw, err := os.ReadFile(filepath.Join(s.kycDir(), k.files[side]))
		if err != nil || bytes.Contains(raw, []byte("PNG")) {
			t.Fatalf("%s photo not stored encrypted: %v", side, err)
		}
		plain, err := s.openKYCImage(k.files[side])
		if err != nil || !bytes.Equal(plain, pngBytes()) {
			t.Fatalf("%s photo does not decrypt: %v", side, err)
		}
	}
	var name, idNumber string
	if err := s.pool.QueryRow(ctx, `SELECT p.name, mp.id_number FROM publishers p JOIN member_profiles mp ON mp.publisher_id = p.id WHERE p.tenant_id = $1 AND p.email = $2`, tenant, email).Scan(&name, &idNumber); err != nil || name != "Nguyễn Văn An" || idNumber != "001099012345" {
		t.Fatalf("member record not filled from the card: %q %q %v", name, idNumber, err)
	}

	// Only Admin / Sale Admin review; approving approves the member record (no contract step yet).
	if err := s.lite.ensureFixedRoles(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	as := func(code string) *http.Request {
		var rid string
		_ = s.lite.db.QueryRowContext(ctx, `SELECT id FROM roles WHERE tenant_id = ? AND code = ?`, tenant.String(), code).Scan(&rid)
		mail := code + "-rev-" + hex.EncodeToString(suffix[:]) + "@example.test"
		if _, err := s.createPublisherAccount(ctx, tenant, code, mail, "password-123", uuid.MustParse(rid), "", memberProfile{}); err != nil {
			t.Fatal(err)
		}
		var uid, member uuid.UUID
		_ = s.pool.QueryRow(ctx, `SELECT u.id, tu.id FROM tenant_users tu JOIN users u ON u.id = tu.user_id WHERE u.email = $1`, mail).Scan(&uid, &member)
		body, _ := json.Marshal(map[string]string{"decision": "approved"})
		req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body)).WithContext(platformhttp.WithTenant(platformhttp.WithUser(ctx, uid), tenant, member))
		rc := chi.NewRouteContext()
		rc.URLParams.Add("userID", user.ID.String())
		return req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rc))
	}
	rec = httptest.NewRecorder()
	s.reviewKYC(rec, as("team_lead"))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("a TeamLead reviewed an identity: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	s.reviewKYC(rec, as("sale_admin"))
	if rec.Code != http.StatusOK {
		t.Fatalf("review: %d %s", rec.Code, rec.Body.String())
	}
	var status string
	_ = s.pool.QueryRow(ctx, `SELECT status FROM publishers WHERE tenant_id = $1 AND email = $2`, tenant, email).Scan(&status)
	if k, _, _ := s.lite.KYC(ctx, user.ID); k.Status != "approved" || status != "approved" {
		t.Fatalf("after approval: kyc %q member %q", k.Status, status)
	}
}

func TestEKYCLinkWorksOnce(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	ctx := context.Background()
	var suffix [4]byte
	_, _ = rand.Read(suffix[:])
	email := "ekyc-" + hex.EncodeToString(suffix[:]) + "@example.test"
	user, err := s.createMemberAccount(ctx, newMember{Tenant: tenant, Email: email, Name: "EKYC", Source: "member.signup"})
	if err != nil {
		t.Fatal(err)
	}
	var member uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT id FROM tenant_users WHERE user_id = $1`, user.ID).Scan(&member); err != nil {
		t.Fatal(err)
	}
	signedIn := platformhttp.WithTenant(platformhttp.WithUser(ctx, user.ID), tenant, member)
	rec := httptest.NewRecorder()
	s.kycHandoff(rec, httptest.NewRequest(http.MethodPost, "/", nil).WithContext(signedIn))
	if rec.Code != http.StatusOK {
		t.Fatalf("handoff: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Data struct {
			URL string `json:"url"`
		} `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if !strings.Contains(out.Data.URL, "/ekyc?token=") {
		t.Fatalf("link: %s", out.Data.URL)
	}
	token := out.Data.URL[strings.LastIndex(out.Data.URL, "token=")+6:]
	open := func() *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]string{"token": token})
		rec := httptest.NewRecorder()
		s.ekycOpen(rec, httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body)))
		return rec
	}
	first := open()
	if first.Code != http.StatusOK {
		t.Fatalf("open: %d %s", first.Code, first.Body.String())
	}
	if again := open(); again.Code != http.StatusUnauthorized {
		t.Fatalf("the link opened twice: %d", again.Code)
	}
	// The session works for eKYC only, and the raw link does not.
	var sess struct {
		Data struct {
			Session string `json:"session"`
		} `json:"data"`
	}
	_ = json.Unmarshal(first.Body.Bytes(), &sess)
	probe := func(tok string) int {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("X-KYC-Token", tok)
		s.ekycAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })).ServeHTTP(rec, req)
		return rec.Code
	}
	if probe(sess.Data.Session) != http.StatusNoContent || probe(token) != http.StatusUnauthorized {
		t.Fatal("eKYC session / link check is wrong")
	}
	// A phone link: while a phone works on it the computer is told to wait, and cancelling from the computer kills
	// the link and the phone's session, but not the computer's own.
	pcSession := sess.Data.Session
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/", nil).WithContext(platformhttp.WithTenant(platformhttp.WithUser(ctx, user.ID), tenant, member))
	req.Header.Set("X-KYC-Token", pcSession)
	s.ekycPhoneLink(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("phone link: %d %s", rec.Code, rec.Body.String())
	}
	var pl struct {
		Data struct {
			URL string `json:"url"`
		} `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &pl)
	token = pl.Data.URL[strings.LastIndex(pl.Data.URL, "token=")+6:]
	phone := open()
	if phone.Code != http.StatusOK {
		t.Fatalf("phone open: %d", phone.Code)
	}
	var phoneSess struct {
		Data struct {
			Session string `json:"session"`
		} `json:"data"`
	}
	_ = json.Unmarshal(phone.Body.Bytes(), &phoneSess)
	meActive := func() bool {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(platformhttp.WithTenant(platformhttp.WithUser(ctx, user.ID), tenant, member))
		s.ekycMe(rec, req)
		var out struct {
			Data struct {
				PhoneActive bool `json:"phone_active"`
			} `json:"data"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out.Data.PhoneActive
	}
	if !meActive() {
		t.Fatal("the computer was not told a phone is working")
	}
	// The phone reports its step; the computer sees it.
	prog := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("step=face"))
	prog.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	prog.Header.Set("X-KYC-Token", phoneSess.Data.Session)
	pr := httptest.NewRecorder()
	s.ekycAuth(http.HandlerFunc(s.ekycProgress)).ServeHTTP(pr, prog)
	if pr.Code != http.StatusNoContent {
		t.Fatalf("progress: %d", pr.Code)
	}
	if active, step := s.lite.phoneState(ctx, user.ID.String()); !active || step != "face" {
		t.Fatalf("phone state: %v %q", active, step)
	}
	cancel := httptest.NewRequest(http.MethodPost, "/", nil).WithContext(platformhttp.WithUser(ctx, user.ID))
	cancel.Header.Set("X-KYC-Token", pcSession)
	s.ekycPhoneCancel(httptest.NewRecorder(), cancel)
	if probe(phoneSess.Data.Session) != http.StatusUnauthorized || probe(pcSession) != http.StatusNoContent || meActive() {
		t.Fatal("cancel did not end the phone session and keep the computer's")
	}

	// Once approved, no new link is made.
	if err := s.lite.ensureKYC(ctx); err != nil {
		t.Fatal(err)
	}
	_, _ = s.lite.db.ExecContext(ctx, `INSERT INTO kyc_request (user_id, tenant_id, status, id_number, full_name, front_file, back_file, submitted_at) VALUES (?,?,'approved','','','','',1)`, user.ID.String(), tenant.String())
	rec = httptest.NewRecorder()
	s.kycHandoff(rec, httptest.NewRequest(http.MethodPost, "/", nil).WithContext(signedIn))
	if rec.Code != http.StatusConflict {
		t.Fatalf("a link was made for an approved identity: %d", rec.Code)
	}
}

func TestMembersHeadGroups(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	ctx := context.Background()
	if err := s.lite.ensureFixedRoles(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	var suffix [4]byte
	_, _ = rand.Read(suffix[:])
	tag := hex.EncodeToString(suffix[:])
	member := func(name, code string) (dbgen.Publisher, uuid.UUID) {
		var rid string
		_ = s.lite.db.QueryRowContext(ctx, `SELECT id FROM roles WHERE tenant_id = ? AND code = ?`, tenant.String(), code).Scan(&rid)
		email := name + "-" + tag + "@example.test"
		if _, err := s.createPublisherAccount(ctx, tenant, name, email, "password-123", uuid.MustParse(rid), "", memberProfile{}); err != nil {
			t.Fatal(err)
		}
		var id uuid.UUID
		_ = s.pool.QueryRow(ctx, `SELECT tu.id FROM tenant_users tu JOIN users u ON u.id = tu.user_id WHERE u.email = $1`, email).Scan(&id)
		var row dbgen.Publisher
		if err := s.pool.QueryRow(ctx, `INSERT INTO publishers (tenant_id, name, email, status) VALUES ($1,$2,$3,'approved') RETURNING id, tenant_id, name, email, status, group_code, postback_url, created_at, updated_at`, tenant, name, email).
			Scan(&row.ID, &row.TenantID, &row.Name, &row.Email, &row.Status, &row.GroupCode, &row.PostbackUrl, &row.CreatedAt, &row.UpdatedAt); err != nil {
			t.Fatal(err)
		}
		return row, id
	}
	am, amID := member("am", "am")
	lead, leadID := member("lead", "team_lead")
	pub, _ := member("pub", "publisher")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.lite.ensureGroups(ctx))
	region, team := uuid.NewString(), uuid.NewString()
	for _, g := range []memberGroup{
		{ID: region, Code: "R" + strings.ToUpper(tag), Name: "Vùng thử", Kind: "region"},
		{ID: team, Code: "T" + strings.ToUpper(tag), Name: "Team thử", Kind: "team", ParentID: region},
	} {
		_, err := s.lite.db.ExecContext(ctx, `INSERT INTO member_group(id, tenant_id, code, name, kind, manager_member_id, parent_id, created_at) VALUES (?,?,?,?,?,'',?,0)`,
			g.ID, tenant.String(), g.Code, g.Name, g.Kind, g.ParentID)
		must(err)
	}
	admin := platformhttp.WithTenant(platformhttp.WithPlatformRole(ctx, "owner"), tenant, uuid.New()) // unit-wide
	call := func(row dbgen.Publisher, want []string) (int, string) {
		req := httptest.NewRequest(http.MethodPut, "/", nil).WithContext(admin)
		return s.setLeadGroups(req, tenant, row, want)
	}
	head := func(id string) string {
		var m string
		_ = s.lite.db.QueryRowContext(ctx, `SELECT manager_member_id FROM member_group WHERE id = ?`, id).Scan(&m)
		return m
	}
	// A region needs an AM, a team a TeamLead.
	if code, _ := call(lead, []string{region}); code != http.StatusBadRequest {
		t.Fatalf("a TeamLead was given a region: %d", code)
	}
	if code, _ := call(pub, []string{team}); code != http.StatusBadRequest {
		t.Fatalf("a Publisher was given a team: %d", code)
	}
	if code, msg := call(am, []string{region}); code != 0 {
		t.Fatalf("AM → region: %d %s", code, msg)
	}
	if code, msg := call(lead, []string{team}); code != 0 {
		t.Fatalf("TeamLead → team: %d %s", code, msg)
	}
	if head(region) != amID.String() || head(team) != leadID.String() {
		t.Fatal("heads not stored")
	}
	// Groups are labels only (owner, 2026-10-10): heading a team does not put the TeamLead under the region's AM.
	if managers, _ := s.lite.Managers(ctx, tenant); managers[leadID] == amID {
		t.Fatalf("heading a team gave the TeamLead a manager: %v", managers[leadID])
	}
	if led := s.lite.groupsHeadedBy(ctx, tenant, leadID); len(led) != 1 || led[0].ID != team {
		t.Fatalf("groupsHeadedBy: %+v", led)
	}
	// Taking the team away.
	if code, _ := call(lead, nil); code != 0 || head(team) != "" {
		t.Fatalf("release: %d head=%q", code, head(team))
	}
}

func TestDeleteAndLockMember(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	ctx := context.Background()
	if err := s.lite.ensureFixedRoles(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	var suffix [4]byte
	_, _ = rand.Read(suffix[:])
	tag := hex.EncodeToString(suffix[:])
	type person struct {
		email             string
		user, member, pub uuid.UUID
	}
	mk := func(name, code string) person {
		var rid string
		_ = s.lite.db.QueryRowContext(ctx, `SELECT id FROM roles WHERE tenant_id = ? AND code = ?`, tenant.String(), code).Scan(&rid)
		p := person{email: name + "-" + tag + "@example.test"}
		if _, err := s.createPublisherAccount(ctx, tenant, name, p.email, "password-123", uuid.MustParse(rid), "", memberProfile{}); err != nil {
			t.Fatal(err)
		}
		_ = s.pool.QueryRow(ctx, `SELECT tu.id, u.id FROM tenant_users tu JOIN users u ON u.id = tu.user_id WHERE u.email = $1`, p.email).Scan(&p.member, &p.user)
		if err := s.pool.QueryRow(ctx, `INSERT INTO publishers (tenant_id, name, email, status) VALUES ($1,$2,$3,'approved') RETURNING id`, tenant, name, p.email).Scan(&p.pub); err != nil {
			t.Fatal(err)
		}
		return p
	}
	admin, admin2, victim, keeper := mk("admin", "admin"), mk("admin2", "admin"), mk("victim", "publisher"), mk("keeper", "publisher")
	// The licence and permission layer is the same as for every other endpoint; the rules of deleting and locking
	// are what is tested here.
	do := func(actor, target person, act func(*http.Request, memberTarget) *memberRefusal) int {
		req := httptest.NewRequest(http.MethodDelete, "/", nil).WithContext(platformhttp.WithTenant(platformhttp.WithUser(ctx, actor.user), tenant, actor.member))
		mt, refusal := s.resolveMember(req, target.pub)
		if refusal != nil {
			return refusal.status
		}
		if refusal := act(req, mt); refusal != nil {
			t.Logf("refused: %s", refusal.code)
			return refusal.status
		}
		return http.StatusOK
	}
	remove := func(a, b person) int { return do(a, b, s.removeMember) }
	lock := func(a, b person, locked bool) int {
		return do(a, b, func(r *http.Request, mt memberTarget) *memberRefusal { return s.applyMemberLock(r, mt, locked) })
	}
	if code := remove(admin, admin); code != http.StatusConflict {
		t.Fatalf("deleted own account: %d", code)
	}
	// A member with money on record (here a payout) is kept — lock instead.
	if _, err := s.pool.Exec(ctx, `INSERT INTO payouts (tenant_id, publisher_id, status, amount, idempotency_key) VALUES ($1,$2,'paid',1000,$3)`, tenant, keeper.pub, "del-"+tag); err != nil {
		t.Fatal(err)
	}
	defer s.pool.Exec(ctx, `DELETE FROM payouts WHERE idempotency_key = $1`, "del-"+tag)
	if code := remove(admin, keeper); code != http.StatusConflict {
		t.Fatalf("deleted a member with history: %d", code)
	}
	// Locking ends sessions and blocks the login; unlocking brings it back.
	if _, err := s.pool.Exec(ctx, `INSERT INTO sessions (user_id, token_hash, expires_at) VALUES ($1, decode($2, 'hex'), now() + interval '1 day')`, victim.user, strings.Repeat("ab", 32)); err != nil {
		t.Fatal(err)
	}
	if code := lock(admin, victim, true); code != http.StatusOK {
		t.Fatalf("lock: %d", code)
	}
	var status string
	var live int
	_ = s.pool.QueryRow(ctx, `SELECT status FROM users WHERE id = $1`, victim.user).Scan(&status)
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM sessions WHERE user_id = $1 AND revoked_at IS NULL`, victim.user).Scan(&live)
	if status != "locked" || live != 0 {
		t.Fatalf("lock did not take: status=%q live sessions=%d", status, live)
	}
	if code := lock(admin, admin, true); code != http.StatusConflict {
		t.Fatalf("locked oneself: %d", code)
	}
	if code := lock(admin, victim, false); code != http.StatusOK {
		t.Fatalf("unlock: %d", code)
	}
	// Delete: the record, the login and the access data are all gone; the avatar file too.
	if err := os.MkdirAll(s.avatarDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(s.avatarPath(victim.user), []byte("x"), 0o600)
	if code := remove(admin, victim); code != http.StatusOK {
		t.Fatalf("delete: %d", code)
	}
	var n int
	_ = s.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM publishers WHERE id = $1) + (SELECT count(*) FROM users WHERE id = $2)`, victim.pub, victim.user).Scan(&n)
	var roles, numbers int
	_ = s.lite.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM user_roles WHERE tenant_user_id = ?), (SELECT count(*) FROM member_number WHERE tenant_user_id = ?)`, victim.member.String(), victim.member.String()).Scan(&roles, &numbers)
	if n != 0 || roles != 0 || numbers != 0 {
		t.Fatalf("member not fully removed: pg=%d roles=%d numbers=%d", n, roles, numbers)
	}
	if _, err := os.Stat(s.avatarPath(victim.user)); err == nil {
		t.Fatal("avatar file survived")
	}
	// Another admin can go while there is more than one; the number of admins in the unit is never allowed to hit 0.
	if code := remove(admin, admin2); code != http.StatusOK {
		t.Fatalf("delete second admin: %d", code)
	}
}

func TestAvatar(t *testing.T) {
	s, _, _ := bootSignupServer(t)
	img := image.NewNRGBA(image.Rect(0, 0, 600, 300)) // wide photo: the middle square is kept
	for x := 0; x < 600; x++ {
		for y := 0; y < 300; y++ {
			img.Set(x, y, color.NRGBA{200, 30, 30, 255})
		}
	}
	var src bytes.Buffer
	_ = png.Encode(&src, img)
	jpg, err := squareAvatar(src.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	out, _, err := image.Decode(bytes.NewReader(jpg))
	if err != nil || out.Bounds().Dx() != avatarSide || out.Bounds().Dy() != avatarSide {
		t.Fatalf("avatar is %v (%v), want %dx%d", out.Bounds(), err, avatarSide, avatarSide)
	}
	if _, err := squareAvatar([]byte("not an image")); err == nil {
		t.Fatal("a non-image was accepted")
	}
	user := uuid.New()
	if s.avatarURL(user) != "" {
		t.Fatal("a person with no photo must fall back to the mascot")
	}
	_ = os.MkdirAll(s.avatarDir(), 0o700)
	_ = os.WriteFile(s.avatarPath(user), jpg, 0o600)
	if !strings.HasPrefix(s.avatarURL(user), "/api/v1/avatars/"+user.String()+"?v=") {
		t.Fatalf("avatar url: %q", s.avatarURL(user))
	}
}
