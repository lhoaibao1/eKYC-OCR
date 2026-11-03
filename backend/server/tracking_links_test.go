package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// A link belongs to whoever makes it; only Admin / Sale Admin make one for someone else; 4 working links per
// campaign at most; the short code is found again from SQLite.
func TestTrackingLinksOwnAndLimit(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	ctx := context.Background()
	if err := s.lite.ensureFixedRoles(ctx, tenant); err != nil {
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
	adv, project, camp := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO advertisers(id,tenant_id,name,status,integration_status) VALUES($1,$2,$3,'active','unconfigured')`, adv, tenant, "Link "+tag)
	exec(`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,$4,'active')`, project, tenant, adv, "Link "+tag)
	exec(`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission) VALUES($1,$2,$3,$4,$5,'active','https://example.test/?s={click_id}',$6,'open','{"advertiser":{"model":"fixed","fixed_minor":1000},"publisher":{"model":"fixed","fixed_minor":500}}')`, camp, tenant, project, "Link "+tag, "L"+tag, hashToken(camp.String()))
	t.Cleanup(func() {
		_, _ = s.lite.db.Exec(`DELETE FROM tracking_link WHERE campaign_id = ?`, camp.String())
		_, _ = s.pool.Exec(ctx, `DELETE FROM campaign_memberships WHERE campaign_id=$1`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM campaigns WHERE id=$1`, camp)
		_, _ = s.pool.Exec(ctx, `DELETE FROM projects WHERE id=$1`, project)
		_, _ = s.pool.Exec(ctx, `DELETE FROM advertisers WHERE id=$1`, adv)
	})
	type person struct{ user, member, pub uuid.UUID }
	add := func(name, role string) person {
		var roleID string
		_ = s.lite.db.QueryRowContext(ctx, `SELECT id FROM roles WHERE tenant_id = ? AND code = ?`, tenant.String(), role).Scan(&roleID)
		email := name + "-" + tag + "@example.test"
		var p person
		if err := s.pool.QueryRow(ctx, `INSERT INTO publishers (tenant_id, name, email, status) VALUES ($1,$2,$3,'approved') RETURNING id`, tenant, name, email).Scan(&p.pub); err != nil {
			t.Fatal(err)
		}
		if _, err := s.createPublisherAccount(ctx, tenant, name, email, "password-123", uuid.MustParse(roleID), "", memberProfile{}); err != nil {
			t.Fatal(err)
		}
		_ = s.pool.QueryRow(ctx, `SELECT u.id, tu.id FROM users u JOIN tenant_users tu ON tu.user_id = u.id WHERE u.email = $1`, email).Scan(&p.user, &p.member)
		exec(`INSERT INTO campaign_memberships (tenant_id, campaign_id, publisher_id, status) VALUES ($1,$2,$3,'approved')`, tenant, camp, p.pub)
		t.Cleanup(func() { _, _ = s.pool.Exec(ctx, `DELETE FROM publishers WHERE id=$1`, p.pub) })
		return p
	}
	pubA, pubB, admin := add("linka", "publisher"), add("linkb", "publisher"), add("linkadm", "admin")
	as := func(p person) *http.Request {
		return httptest.NewRequest(http.MethodPost, "/", nil).WithContext(platformhttp.WithTenant(platformhttp.WithUser(ctx, p.user), tenant, p.member))
	}
	// A Publisher naming someone else still gets their own link.
	code, msg, l := s.makeTrackingLink(as(pubA), linkInput{CampaignID: camp, PublisherID: pubB.pub.String(), Name: "Facebook"})
	if code != http.StatusCreated || l.PublisherID != pubA.pub || l.Name != "Facebook" {
		t.Fatalf("own link: %d %s %v", code, msg, l.PublisherID)
	}
	found, err := s.lite.trackingLinkByCode(ctx, l.Code)
	if err != nil || found.ID != l.ID {
		t.Fatalf("lookup by code: %v", err)
	}
	for i := 0; i < 3; i++ {
		if code, msg, _ := s.makeTrackingLink(as(pubA), linkInput{CampaignID: camp}); code != http.StatusCreated {
			t.Fatalf("link %d: %d %s", i+2, code, msg)
		}
	}
	if code, _, _ := s.makeTrackingLink(as(pubA), linkInput{CampaignID: camp}); code != http.StatusConflict {
		t.Fatalf("fifth link: %d, want refused", code)
	}
	// Admin makes one for someone not yet on the campaign: they are enrolled, no error.
	newbie := add("linkc", "publisher")
	exec(`DELETE FROM campaign_memberships WHERE campaign_id=$1 AND publisher_id=$2`, camp, newbie.pub)
	if code, msg, l := s.makeTrackingLink(as(admin), linkInput{CampaignID: camp, PublisherID: newbie.pub.String()}); code != http.StatusCreated || l.PublisherID != newbie.pub {
		t.Fatalf("admin for a member not on the campaign: %d %s", code, msg)
	}
	// Admin makes one for B.
	code, msg, l = s.makeTrackingLink(as(admin), linkInput{CampaignID: camp, PublisherID: pubB.pub.String()})
	if code != http.StatusCreated || l.PublisherID != pubB.pub {
		t.Fatalf("admin for B: %d %s %v", code, msg, l.PublisherID)
	}
}
