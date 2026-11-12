package server

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/3rdvn/affiliate-saas/backend/internal/platform/config"
	"github.com/3rdvn/affiliate-saas/backend/internal/platform/db"
)

// fakeSMTP accepts mail on localhost and hands each message body to the channel.
func fakeSMTP(t *testing.T) (int, <-chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	out := make(chan string, 10)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				rd := bufio.NewReader(c)
				say := func(s string) { c.Write([]byte(s + "\r\n")) }
				say("220 fake")
				for {
					line, err := rd.ReadString('\n')
					if err != nil {
						return
					}
					cmd := strings.ToUpper(strings.TrimSpace(line))
					switch {
					case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
						say("250 fake")
					case strings.HasPrefix(cmd, "DATA"):
						say("354 go")
						var b strings.Builder
						for {
							l, err := rd.ReadString('\n')
							if err != nil {
								return
							}
							if l == ".\r\n" {
								break
							}
							b.WriteString(l)
						}
						out <- b.String()
						say("250 ok")
					case strings.HasPrefix(cmd, "QUIT"):
						say("221 bye")
						return
					default:
						say("250 ok")
					}
				}
			}(conn)
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, out
}

func bootSignupServer(t *testing.T) (*Server, string, uuid.UUID) {
	t.Helper()
	root, _ := filepath.Abs("../..")
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	// These tests create accounts; never let them near the live database.
	if url == os.Getenv("DATABASE_URL") || !strings.Contains(url, "_test") {
		t.Fatal("TEST_DATABASE_URL must be a separate *_test database, not the live one")
	}
	t.Chdir(t.TempDir()) // the server opens data/hub.sqlite relative to the working directory
	if err := os.Mkdir("data", 0o700); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := db.Migrate(ctx, pool, filepath.Join(root, "migrations")); err != nil {
		t.Fatal(err)
	}
	var tenant uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT id FROM tenants ORDER BY created_at LIMIT 1`).Scan(&tenant); err != nil {
		t.Skip("test database has no tenant")
	}
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	s, err := New(config.Config{AppEnv: "test", SigningKeySource: "env", SigningKeyID: "t", SigningPrivateKey: base64.StdEncoding.EncodeToString(priv)}, nil, pool)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return s, ts.URL, tenant
}

var tokenInMail = regexp.MustCompile(`token=([0-9a-f]{64})`)

func mailText(raw string) string { // undo quoted-printable soft breaks and escaped "="
	return strings.ReplaceAll(strings.ReplaceAll(raw, "=\r\n", ""), "=3D", "=")
}

func TestSignupFlow(t *testing.T) {
	s, base, tenant := bootSignupServer(t)
	ctx := context.Background()
	port, inbox := fakeSMTP(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	rawMail, _ := json.Marshal(smtpConfig{Host: "127.0.0.1", Port: port, Security: "none", FromEmail: "hub@example.test", FromName: "Hub"})
	must(s.lite.SaveTenantSetting(ctx, uuid.Nil, smtpSettingKey, string(rawMail)))
	rawCfg, _ := json.Marshal(signupConfig{Enabled: true, TenantID: tenant.String(), PublicURL: "https://hub.example.test"})
	must(s.lite.SaveTenantSetting(ctx, uuid.Nil, signupSettingKey, string(rawCfg)))

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: 20 * time.Second}
	call := func(method, path string, body any) (int, map[string]any) {
		t.Helper()
		var rd *bytes.Reader
		if body != nil {
			raw, _ := json.Marshal(body)
			rd = bytes.NewReader(raw)
		} else {
			rd = bytes.NewReader(nil)
		}
		req, _ := http.NewRequest(method, base+path, rd)
		req.Header.Set("Content-Type", "application/json")
		res, err := client.Do(req)
		must(err)
		defer res.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}
	nextMail := func() string {
		t.Helper()
		select {
		case m := <-inbox:
			return mailText(m)
		case <-time.After(5 * time.Second):
			t.Fatal("no mail arrived")
			return ""
		}
	}
	tokenOf := func(m string) string {
		t.Helper()
		match := tokenInMail.FindStringSubmatch(m)
		if match == nil {
			t.Fatalf("no token in mail:\n%s", m)
		}
		return match[1]
	}
	var suffix [4]byte
	_, _ = rand.Read(suffix[:])
	email := "signup-" + hex.EncodeToString(suffix[:]) + "@example.test"

	// Someone in the tenant hands out a referral code.
	var referrer uuid.UUID
	must(s.pool.QueryRow(ctx, `SELECT tu.id FROM tenant_users tu JOIN users u ON u.id = tu.user_id WHERE tu.tenant_id = $1 AND tu.status = 'active' AND u.status = 'active' LIMIT 1`, tenant).Scan(&referrer))
	ref, err := s.lite.ReferralCode(ctx, tenant, referrer)
	must(err)
	if again, _ := s.lite.ReferralCode(ctx, tenant, referrer); again != ref {
		t.Fatalf("referral code changed: %s then %s", ref, again)
	}
	// Only a TeamLead's or AM's code counts. Give the referrer exactly the TeamLead role.
	_, err = s.lite.db.ExecContext(ctx, `DELETE FROM user_roles WHERE tenant_user_id = ?`, referrer.String())
	must(err)
	if code, _ := call("GET", "/api/v1/auth/signup/referrer?code="+ref, nil); code != 404 {
		t.Fatalf("code of a member without TeamLead/AM accepted: %d", code)
	}
	var leadRole string
	must(s.lite.db.QueryRowContext(ctx, `SELECT id FROM roles WHERE tenant_id = ? AND code = 'team_lead'`, tenant.String()).Scan(&leadRole))
	must(s.lite.AssignRole(ctx, referrer, uuid.MustParse(leadRole)))
	// The code is the member's RD employee number.
	if !strings.HasPrefix(ref, "RD") || len(ref) != 7 {
		t.Fatalf("referral code is not an RD number: %s", ref)
	}
	if code, out := call("GET", "/api/v1/auth/signup/referrer?code="+strings.ToLower(ref), nil); code != 200 || out["data"].(map[string]any)["code"] != ref {
		t.Fatalf("referrer lookup: %d %v", code, out)
	}
	if code, _ := call("GET", "/api/v1/auth/signup/referrer?code=ZZZZZZZ", nil); code != 404 {
		t.Fatalf("unknown referrer: %d", code)
	}
	// Link mời CTV: the invite code names the same TeamLead; a new link retires the old code.
	invite, err := s.lite.InviteToken(ctx, tenant, referrer, false)
	must(err)
	if again, _ := s.lite.InviteToken(ctx, tenant, referrer, false); again != invite || !strings.HasPrefix(invite, "CTV") {
		t.Fatalf("invite code: %s then %s", invite, again)
	}
	if id, found, err := s.lite.MemberByReferral(ctx, tenant, invite, referralRolesNarrow); err != nil || !found || id != referrer {
		t.Fatalf("invite lookup: %v %v %v", id, found, err)
	}
	fresh, err := s.lite.InviteToken(ctx, tenant, referrer, true)
	must(err)
	if _, found, _ := s.lite.MemberByReferral(ctx, tenant, invite, referralRolesNarrow); found || fresh == invite {
		t.Fatalf("old invite still works after a new link")
	}
	if code, _ := call("GET", "/api/v1/auth/signup/referrer?code="+strings.ToLower(fresh), nil); code != 200 {
		t.Fatalf("new invite lookup: %d", code)
	}
	form := func(pw, name string) map[string]string {
		return map[string]string{"email": email, "password": pw, "display_name": name, "phone": "+84 912 345 678", "referral_code": ref}
	}

	if code, out := call("GET", "/api/v1/auth/signup", nil); code != 200 || out["data"].(map[string]any)["enabled"] != true {
		t.Fatalf("status: %d %v", code, out)
	}
	if code, _ := call("POST", "/api/v1/auth/signup", form("short", "A")); code != 400 {
		t.Fatalf("short password accepted: %d", code)
	}
	badRef := form("password-ok-1", "A")
	badRef["referral_code"] = "ZZZZZZZ"
	if code, _ := call("POST", "/api/v1/auth/signup", badRef); code != 400 {
		t.Fatalf("unknown referral accepted: %d", code)
	}
	badPhone := form("password-ok-1", "A")
	badPhone["phone"] = "12345"
	if code, _ := call("POST", "/api/v1/auth/signup", badPhone); code != 400 {
		t.Fatalf("bad phone accepted: %d", code)
	}

	// A stranger signs up first with a password they know; the owner then signs up with their own.
	if code, _ := call("POST", "/api/v1/auth/signup", form("stranger-password-1", "Stranger")); code != 202 {
		t.Fatalf("signup: %d", code)
	}
	strangerToken := tokenOf(nextMail())
	if code, _ := call("POST", "/api/v1/auth/signup", form("owner-password-123", "Owner Name")); code != 202 {
		t.Fatalf("second signup: %d", code)
	}
	ownerMail := nextMail()
	if !strings.Contains(ownerMail, "https://hub.example.test/verify-email?token=") {
		t.Fatalf("link missing:\n%s", ownerMail)
	}
	ownerToken := tokenOf(ownerMail)
	if code, _ := call("GET", "/api/v1/auth/signup/confirm?token="+strangerToken, nil); code != 404 {
		t.Fatalf("replaced token still valid: %d", code)
	}

	// Not confirmed yet: the right password says so, a wrong one stays generic.
	if code, out := call("POST", "/api/v1/auth/login", map[string]string{"email": email, "password": "owner-password-123"}); code != 403 || out["error"].(map[string]any)["code"] != "email_unverified" {
		t.Fatalf("unverified login: %d %v", code, out)
	}
	if code, _ := call("POST", "/api/v1/auth/login", map[string]string{"email": email, "password": "stranger-password-1"}); code != 401 {
		t.Fatalf("stranger password: %d", code)
	}

	if code, out := call("GET", "/api/v1/auth/signup/confirm?token="+ownerToken, nil); code != 200 || out["data"].(map[string]any)["email"] != email {
		t.Fatalf("check token: %d %v", code, out)
	}
	if code, _ := call("POST", "/api/v1/auth/signup/confirm", map[string]string{"token": ownerToken, "password": "stranger-password-1"}); code != 401 {
		t.Fatalf("wrong password confirmed: %d", code)
	}
	if code, out := call("POST", "/api/v1/auth/signup/confirm", map[string]string{"token": ownerToken, "password": "owner-password-123"}); code != 200 {
		t.Fatalf("confirm: %d %v", code, out)
	}
	if code, out := call("GET", "/api/v1/auth/me", nil); code != 200 || out["data"].(map[string]any)["user"].(map[string]any)["email"] != email {
		t.Fatalf("session after confirm: %d %v", code, out)
	}
	if code, _ := call("POST", "/api/v1/auth/signup/confirm", map[string]string{"token": ownerToken, "password": "owner-password-123"}); code != 404 {
		t.Fatalf("token reused: %d", code)
	}

	var members int
	must(s.pool.QueryRow(ctx, `SELECT count(*) FROM tenant_users tu JOIN users u ON u.id = tu.user_id WHERE u.email = $1 AND tu.tenant_id = $2 AND tu.status = 'active'`, email, tenant).Scan(&members))
	if members != 1 {
		t.Fatalf("membership rows = %d", members)
	}
	var role string
	var memberID uuid.UUID
	must(s.pool.QueryRow(ctx, `SELECT tu.id FROM tenant_users tu JOIN users u ON u.id = tu.user_id WHERE u.email = $1`, email).Scan(&memberID))
	must(s.lite.db.QueryRowContext(ctx, `SELECT r.code FROM user_roles ur JOIN roles r ON r.id = ur.role_id WHERE ur.tenant_user_id = ?`, memberID.String()).Scan(&role))
	if role != "publisher" {
		t.Fatalf("role = %q", role)
	}
	managers, err := s.lite.Managers(ctx, tenant)
	must(err)
	if managers[memberID] != referrer {
		t.Fatalf("manager = %v, want %v", managers[memberID], referrer)
	}
	var newUser uuid.UUID
	must(s.pool.QueryRow(ctx, `SELECT id FROM users WHERE email = $1`, email).Scan(&newUser))
	profile, _, err := s.lite.Account(ctx, newUser)
	must(err)
	if profile.Phone != "0912345678" {
		t.Fatalf("phone = %q", profile.Phone)
	}

	// Signing up again with a taken address sends a notice, not a new account, and answers the same way.
	if code, _ := call("POST", "/api/v1/auth/signup", form("another-password-1", "X")); code != 202 {
		t.Fatalf("existing signup: %d", code)
	}
	if notice := nextMail(); tokenInMail.MatchString(notice) || !strings.Contains(notice, "/auth/login") {
		t.Fatalf("notice mail wrong:\n%s", notice)
	}

	// Custom wording is used for the next mail; variables are filled in and HTML-escaped.
	custom, _ := json.Marshal(map[string]mailTemplate{"reset": {Subject: "Đổi mật khẩu cho {{ten}}", Body: "Xin chào <b>{{ten}}</b>"}})
	must(s.lite.SaveTenantSetting(ctx, uuid.Nil, mailTemplatesKey, string(custom)))

	// Forgotten password: an unknown address answers the same and sends nothing.
	if code, _ := call("POST", "/api/v1/auth/password/forgot", map[string]string{"email": "nobody-" + email}); code != 202 {
		t.Fatalf("forgot unknown: %d", code)
	}
	if code, _ := call("POST", "/api/v1/auth/password/forgot", map[string]string{"email": email}); code != 202 {
		t.Fatalf("forgot: %d", code)
	}
	resetMail := nextMail()
	if !strings.Contains(resetMail, "/reset-password?token=") || !strings.Contains(resetMail, "&lt;b&gt;Owner Name&lt;/b&gt;") {
		t.Fatalf("reset mail not built from the custom template:\n%s", resetMail)
	}
	resetToken := tokenOf(resetMail)
	select {
	case extra := <-inbox:
		t.Fatalf("unknown address got mail:\n%s", extra)
	default:
	}
	if code, out := call("GET", "/api/v1/auth/password/reset?token="+resetToken, nil); code != 200 || out["data"].(map[string]any)["email"] != email {
		t.Fatalf("check reset: %d %v", code, out)
	}
	if code, _ := call("POST", "/api/v1/auth/password/reset", map[string]string{"token": resetToken, "password": "short"}); code != 400 {
		t.Fatalf("short reset password: %d", code)
	}
	if code, _ := call("POST", "/api/v1/auth/password/reset", map[string]string{"token": resetToken, "password": "brand-new-password-9"}); code != 200 {
		t.Fatalf("reset: %d", code)
	}
	if code, _ := call("POST", "/api/v1/auth/password/reset", map[string]string{"token": resetToken, "password": "brand-new-password-9"}); code != 404 {
		t.Fatalf("reset token reused: %d", code)
	}
	var live int
	must(s.pool.QueryRow(ctx, `SELECT count(*) FROM sessions s JOIN users u ON u.id = s.user_id WHERE u.email = $1 AND s.revoked_at IS NULL`, email).Scan(&live))
	if live != 1 { // only the session the reset itself opened
		t.Fatalf("open sessions after reset = %d", live)
	}
	if code, _ := call("POST", "/api/v1/auth/login", map[string]string{"email": email, "password": "owner-password-123"}); code != 401 {
		t.Fatalf("old password still works: %d", code)
	}
	if code, _ := call("POST", "/api/v1/auth/login", map[string]string{"email": email, "password": "brand-new-password-9"}); code != 200 {
		t.Fatalf("new password: %d", code)
	}

	// The referral code is optional.
	noRef := map[string]string{"email": "noref-" + email, "password": "password-ok-1", "display_name": "No Ref", "phone": "0912345678"}
	if code, _ := call("POST", "/api/v1/auth/signup", noRef); code != 202 {
		t.Fatalf("sign-up without referral: %d", code)
	}
	nextMail()

	// Turned off: the form is closed.
	rawCfg, _ = json.Marshal(signupConfig{Enabled: false, TenantID: tenant.String(), PublicURL: "https://hub.example.test"})
	must(s.lite.SaveTenantSetting(ctx, uuid.Nil, signupSettingKey, string(rawCfg)))
	if code, _ := call("POST", "/api/v1/auth/signup", map[string]string{"email": "x" + email, "password": "owner-password-123", "display_name": "Y"}); code != 403 {
		t.Fatalf("disabled signup: %d", code)
	}
}

func TestRenderMailEscapesAndKeepsSubjectOneLine(t *testing.T) {
	msg := renderMail(mailTemplate{Subject: "Hi {{ten}}", Heading: "H", Body: "a\n\nb", Button: "Go", Footer: "f"}, mailFrame{Brand: "Hub", Design: defaultMailDesign()}, "x@y.test", "https://x.test/a?b=1&c=2",
		map[string]string{"ten": "Eve\r\nBcc: z@z.test <script>", "thuong_hieu": "Hub"})
	if strings.ContainsAny(msg.Subject, "\r\n") {
		t.Fatalf("subject has a line break: %q", msg.Subject)
	}
	if strings.Contains(msg.HTML, "<script>") || !strings.Contains(msg.HTML, "https://x.test/a?b=1&amp;c=2") || strings.Count(msg.HTML, "<p ") != 2 {
		t.Fatalf("html not escaped or paragraphs lost:\n%s", msg.HTML)
	}
}

func TestBuildMailRejectsHeaderInjection(t *testing.T) {
	cfg := smtpConfig{FromEmail: "a@b.test", FromName: "Hub"}
	if _, err := buildMail(cfg, mailMessage{To: "x@y.test", Subject: "hi\r\nBcc: z@z.test", Text: "t"}); err == nil {
		t.Fatal("subject with a line break must be refused")
	}
	raw, err := buildMail(cfg, mailMessage{To: "x@y.test", Subject: "Xác nhận", Text: "t", HTML: "<b>h</b>"})
	if err != nil || !strings.Contains(string(raw), "=?utf-8?q?") {
		t.Fatalf("subject not encoded: %v\n%s", err, raw)
	}
}

func TestNormalizePhone(t *testing.T) {
	good := map[string]string{"0912345678": "0912345678", "+84 912 345 678": "0912345678", "84912345678": "0912345678", "091.234.5678": "0912345678"}
	for in, want := range good {
		if got, ok := normalizePhone(in); !ok || got != want {
			t.Errorf("%q → %q %v", in, got, ok)
		}
	}
	for _, bad := range []string{"", "12345", "0012345678", "09123456789", "09a2345678"} {
		if _, ok := normalizePhone(bad); ok {
			t.Errorf("%q should be refused", bad)
		}
	}
}

func TestMailDesignFrame(t *testing.T) {
	d := defaultMailDesign()
	d.Signature = "Thân,\n{{thuong_hieu}} team"
	d.FooterNote = "Công ty ABC · Hotline 1900"
	d.ShowFallback = false
	d.Button = "#ff0000"
	f := mailFrame{Brand: "Hub", Design: d, LogoSrc: "https://app.test/api/v1/brand-assets/x.png"}
	msg := renderMail(mailTemplate{Subject: "S", Heading: "H", Body: "B", Button: "Go", Footer: "only this mail"}, f, "x@y.test", "https://app.test/verify?token=1", map[string]string{})
	for _, want := range []string{"Thân,<br>Hub team", "Công ty ABC", "only this mail", `src="https://app.test/api/v1/brand-assets/x.png"`, "background:#ff0000"} {
		if !strings.Contains(msg.HTML, want) {
			t.Fatalf("missing %q in:\n%s", want, msg.HTML)
		}
	}
	if strings.Contains(msg.HTML, d.FallbackText) {
		t.Fatal("fallback line shown although turned off")
	}
	if !strings.Contains(msg.Text, "Hub team") || !strings.Contains(msg.Text, "Công ty ABC") {
		t.Fatalf("plain text misses signature or footer:\n%s", msg.Text)
	}
	bad := defaultMailDesign()
	bad.Button = "red; background:url(x)"
	if bad.validate() == nil {
		t.Fatal("invalid colour accepted")
	}
}
