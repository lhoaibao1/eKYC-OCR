package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"mime/quotedprintable"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/3rdvn/affiliate-saas/backend/internal/auth"
)

// A member moved from the old system keeps their employee code: partner orders carrying it map to them, the code
// cannot be given twice, and automatic numbering is not shifted by it.
func TestCreateMemberKeepsCode(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	ctx := context.Background()
	var slug string
	if err := s.pool.QueryRow(ctx, `SELECT slug FROM tenants WHERE id = $1`, tenant).Scan(&slug); err != nil {
		t.Fatal(err)
	}
	var b [4]byte
	_, _ = rand.Read(b[:])
	tag := hex.EncodeToString(b[:])
	n, _ := rand.Int(rand.Reader, big.NewInt(9000))
	code := fmt.Sprintf("RD99%04d", n.Int64()+1000)
	var before int
	_ = s.lite.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq),0) FROM member_number WHERE tenant_id = ? AND year = 99 AND seq > 0`, tenant.String()).Scan(&before)
	id, err := s.CreateMember(ctx, MemberInput{Tenant: slug, Name: "Trần Thử", Email: "keep-" + tag + "@example.test", Phone: "0912345678", Code: code})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = s.pool.Exec(ctx, `DELETE FROM publishers WHERE id::text = $1`, id) })
	codes, err := s.memberCodePublishers(ctx, tenant)
	if err != nil {
		t.Fatal(err)
	}
	if codes[code].String() != id {
		t.Fatalf("code %s maps to %v, want %s", code, codes[code], id)
	}
	if _, err := s.CreateMember(ctx, MemberInput{Tenant: slug, Name: "Khác", Email: "other-" + tag + "@example.test", Code: code}); err == nil {
		t.Fatal("the same code was given twice")
	}
	var after int
	_ = s.lite.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq),0) FROM member_number WHERE tenant_id = ? AND year = 99 AND seq > 0`, tenant.String()).Scan(&after)
	if after != before {
		t.Fatalf("automatic numbering moved: %d → %d", before, after)
	}
	var status string
	_ = s.pool.QueryRow(ctx, `SELECT status FROM publishers WHERE id::text = $1`, id).Scan(&status)
	if status != "pending" {
		t.Fatalf("member status %q", status)
	}
}

// The welcome mail carries the sign-in name and a first password that really signs in.
func TestCreateMemberWelcomeMail(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	ctx := context.Background()
	port, inbox := fakeSMTP(t)
	rawMail, _ := json.Marshal(smtpConfig{Host: "127.0.0.1", Port: port, Security: "none", FromEmail: "hub@example.test"})
	if err := s.lite.SaveTenantSetting(ctx, uuid.Nil, smtpSettingKey, string(rawMail)); err != nil {
		t.Fatal(err)
	}
	rawCfg, _ := json.Marshal(signupConfig{Enabled: false, TenantID: tenant.String(), PublicURL: "https://hub.example.test"})
	_ = s.lite.SaveTenantSetting(ctx, uuid.Nil, signupSettingKey, string(rawCfg))
	var slug string
	_ = s.pool.QueryRow(ctx, `SELECT slug FROM tenants WHERE id = $1`, tenant).Scan(&slug)
	var b [4]byte
	_, _ = rand.Read(b[:])
	email := "welcome-" + hex.EncodeToString(b[:]) + "@example.test"
	n, _ := rand.Int(rand.Reader, big.NewInt(9000))
	code := fmt.Sprintf("RD98%04d", n.Int64()+1000)
	id, err := s.CreateMember(ctx, MemberInput{Tenant: slug, Name: "Lê Mới", Email: email, Code: code, Welcome: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = s.pool.Exec(ctx, `DELETE FROM publishers WHERE id::text = $1`, id) })
	var text string
	select {
	case m := <-inbox:
		decoded, _ := io.ReadAll(quotedprintable.NewReader(strings.NewReader(m)))
		text = string(decoded)
	case <-time.After(5 * time.Second):
		t.Fatal("no welcome mail")
	}
	if !strings.Contains(text, "Tên đăng nhập: "+email) || !strings.Contains(text, code) || !strings.Contains(text, "/auth/login") {
		t.Fatalf("welcome mail:\n%s", text)
	}
	m := regexp.MustCompile(`Mật khẩu: (\S+)`).FindStringSubmatch(text)
	if m == nil {
		t.Fatalf("no password in the mail:\n%s", text)
	}
	var hash string
	_ = s.pool.QueryRow(ctx, `SELECT password_hash FROM users WHERE email = $1`, email).Scan(&hash)
	if auth.VerifyPassword(hash, m[1]) != nil {
		t.Fatal("the mailed password does not sign in")
	}
}

// Orders that came before the member had an account (FE agent_code "3RDVN"+code) go to them once they are created.
func TestEarlierOrdersFollowTheCode(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	ctx := context.Background()
	var slug string
	_ = s.pool.QueryRow(ctx, `SELECT slug FROM tenants WHERE id = $1`, tenant).Scan(&slug)
	var b [4]byte
	_, _ = rand.Read(b[:])
	tag := hex.EncodeToString(b[:])
	n, _ := rand.Int(rand.Reader, big.NewInt(9000))
	code := fmt.Sprintf("RD97%04d", n.Int64()+1000)
	adv, project, camp := uuid.New(), uuid.New(), uuid.New()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO advertisers(id,tenant_id,name,status,integration_status) VALUES($1,$2,$3,'active','unconfigured')`, adv, tenant, "Code "+tag)
	exec(`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,$4,'active')`, project, tenant, adv, "Code "+tag)
	exec(`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission) VALUES($1,$2,$3,$4,$5,'active','https://example.test',$6,'open','{"advertiser":{"model":"fixed","fixed_minor":1000},"publisher":{"model":"fixed","fixed_minor":500}}')`, camp, tenant, project, "Code "+tag, "K"+tag, hashToken(camp.String()))
	var lead uuid.UUID
	if err := s.pool.QueryRow(ctx, `INSERT INTO conversions (tenant_id, campaign_id, project_id, external_order_id, status, sale_amount, advertiser_payout, publisher_commission, network_revenue, commission_snapshot, metadata)
VALUES ($1,$2,$3,'FE-1','pending',0,1000,500,500,'{}',$4) RETURNING id`, tenant, camp, project, `{"params":{"agent_code":"3RDVN`+code+`"}}`).Scan(&lead); err != nil {
		t.Fatal(err)
	}
	if err := s.lite.SaveTenantSetting(ctx, tenant, partnerSyncSetting(project), `{"source":"json","member_sub":"agent_code"}`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM conversions WHERE campaign_id=$1`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM campaigns WHERE id=$1`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM projects WHERE id=$1`, project)
		_, _ = s.pool.Exec(ctx, `DELETE FROM advertisers WHERE id=$1`, adv)
	})
	id, err := s.CreateMember(ctx, MemberInput{Tenant: slug, Name: "Mã Cũ", Email: "code-" + tag + "@example.test", Code: code})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = s.pool.Exec(ctx, `DELETE FROM publishers WHERE id::text = $1`, id) })
	var owner string
	_ = s.pool.QueryRow(ctx, `SELECT COALESCE(publisher_id::text, '') FROM conversions WHERE id = $1`, lead).Scan(&owner)
	if owner != id {
		t.Fatalf("lead owner %q, want %s", owner, id)
	}
}
