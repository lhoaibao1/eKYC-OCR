package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math/big"
	"testing"

	"github.com/google/uuid"

	"github.com/3rdvn/affiliate-saas/backend/internal/integration"
)

// Due commissions of an identified member with a bank account go on one open slip; a second run adds nothing,
// a member without a bank account gets no slip.
func TestPayoutRun(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	withAutoEarnings(t, s, tenant)
	ctx := context.Background()
	var slug string
	if err := s.pool.QueryRow(ctx, `SELECT slug FROM tenants WHERE id = $1`, tenant).Scan(&slug); err != nil {
		t.Fatal(err)
	}
	var b [4]byte
	_, _ = rand.Read(b[:])
	tag := hex.EncodeToString(b[:])
	adv, project, camp := uuid.New(), uuid.New(), uuid.New()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO advertisers(id,tenant_id,name,status,integration_status) VALUES($1,$2,$3,'active','unconfigured')`, adv, tenant, "Pay "+tag)
	exec(`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,$4,'active')`, project, tenant, adv, "Pay "+tag)
	exec(`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission) VALUES($1,$2,$3,$4,$5,'active','https://example.test',$6,'open','{"advertiser":{"model":"fixed","fixed_minor":200000},"publisher":{"model":"fixed","fixed_minor":50000}}')`, camp, tenant, project, "Pay "+tag, "PAY"+tag, hashToken(camp.String()))
	var pubs []uuid.UUID
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM payout_lines WHERE payout_id IN (SELECT id FROM payouts WHERE publisher_id = ANY($1))`, pubs)
		_, _ = s.pool.Exec(ctx, `DELETE FROM ledger_entries WHERE conversion_id IN (SELECT id FROM conversions WHERE campaign_id=$1)`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM payouts WHERE publisher_id = ANY($1)`, pubs)
		_, _ = s.pool.Exec(ctx, `DELETE FROM earnings WHERE conversion_id IN (SELECT id FROM conversions WHERE campaign_id=$1)`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM conversions WHERE campaign_id=$1`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM campaigns WHERE id=$1`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM projects WHERE id=$1`, project)
		_, _ = s.pool.Exec(ctx, `DELETE FROM advertisers WHERE id=$1`, adv)
		_, _ = s.pool.Exec(ctx, `DELETE FROM member_profiles WHERE publisher_id = ANY($1)`, pubs)
		for _, p := range pubs {
			_, _ = s.pool.Exec(ctx, `DELETE FROM publishers WHERE id=$1`, p)
		}
		_, _ = s.pool.Exec(ctx, `DELETE FROM audit_logs WHERE actor_user_id IN (SELECT id FROM users WHERE email LIKE $1)`, "%-"+tag+"@example.test")
		_, _ = s.pool.Exec(ctx, `DELETE FROM tenant_users WHERE user_id IN (SELECT id FROM users WHERE email LIKE $1)`, "%-"+tag+"@example.test")
		_, _ = s.pool.Exec(ctx, `DELETE FROM users WHERE email LIKE $1`, "%-"+tag+"@example.test")
	})
	mk := func(name string, bank string) uuid.UUID {
		n, _ := rand.Int(rand.Reader, big.NewInt(900000))
		id, err := s.CreateMember(ctx, MemberInput{Tenant: slug, Name: name, Email: name + "-" + tag + "@example.test", Phone: "0912345678", Code: fmt.Sprintf("RD98%06d", n.Int64()+100000)})
		if err != nil {
			t.Fatal(err)
		}
		pub := uuid.MustParse(id)
		pubs = append(pubs, pub)
		exec(`UPDATE publishers SET status = 'approved' WHERE id = $1`, pub)
		if bank != "" {
			if err := s.saveMemberProfile(ctx, pub, memberProfile{BankName: "VCB", BankAccountNumber: bank, BankAccountName: "TEST"}); err != nil {
				t.Fatal(err)
			}
		}
		return pub
	}
	paid, nobank := mk("paid", "0123456789"), mk("nobank", "")
	approve := func(pub uuid.UUID, order string) {
		row, err := s.campaignRow(ctx, tenant, camp)
		if err != nil {
			t.Fatal(err)
		}
		for _, st := range []string{"pending", "approved"} {
			tx, _ := s.pool.Begin(ctx)
			payout := int64(200000)
			if _, err := s.applyOrder(ctx, s.q.WithTx(tx), row, integration.Normalized{ExternalOrderID: order, Status: st, AdvertiserPayout: &payout, PublisherID: pub.String()}); err != nil {
				tx.Rollback(ctx)
				t.Fatal(err)
			}
			if err := tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
		}
	}
	approve(paid, "PAY-A-"+tag)
	approve(paid, "PAY-B-"+tag)
	approve(nobank, "PAY-C-"+tag)
	var due int
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM earnings e JOIN conversions c ON c.id = e.conversion_id WHERE c.campaign_id = $1 AND e.due_on IS NOT NULL`, camp).Scan(&due)
	if due != 3 {
		t.Fatalf("earnings with a due date: %d, want 3", due)
	}
	slip := func(pub uuid.UUID) (int, int64, int) {
		var n, lines int
		var amount int64
		_ = s.pool.QueryRow(ctx, `SELECT count(*), coalesce(sum(amount), 0), coalesce(sum((SELECT count(*) FROM payout_lines l WHERE l.payout_id = p.id)), 0) FROM payouts p WHERE p.publisher_id = $1 AND p.status = 'draft'`, pub).Scan(&n, &amount, &lines)
		return n, amount, lines
	}
	// Not due yet (the project's partner pays after reconciliation): no slip.
	if _, err := s.runPayouts(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	if n, _, _ := slip(paid); n != 0 {
		t.Fatalf("slip before the due date: %d", n)
	}
	exec(`UPDATE earnings SET due_on = current_date WHERE conversion_id IN (SELECT id FROM conversions WHERE campaign_id = $1)`, camp)
	for i := 0; i < 2; i++ {
		if _, err := s.runPayouts(ctx, tenant); err != nil {
			t.Fatal(err)
		}
	}
	if n, amount, lines := slip(paid); n != 1 || amount != 100000 || lines != 2 {
		t.Fatalf("slip of the member with a bank account: %d slips, %d đ, %d lines", n, amount, lines)
	}
	if n, _, _ := slip(nobank); n != 0 {
		t.Fatalf("a member without a bank account got %d slips", n)
	}
}
