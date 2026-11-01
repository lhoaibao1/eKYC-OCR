package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math/big"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

// A member's team is their TeamLead, their branch (nhánh) their AM, walked up member_manager; a TeamLead counts in
// their own team. ?team= / ?branch= keep only those people.
func TestSalesLines(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	ctx := context.Background()
	if err := s.lite.ensureFixedRoles(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	var slug string
	if err := s.pool.QueryRow(ctx, `SELECT slug FROM tenants WHERE id = $1`, tenant).Scan(&slug); err != nil {
		t.Fatal(err)
	}
	var b [4]byte
	_, _ = rand.Read(b[:])
	tag := hex.EncodeToString(b[:])
	var pubs []uuid.UUID
	t.Cleanup(func() {
		for _, p := range pubs {
			_, _ = s.pool.Exec(ctx, `DELETE FROM publishers WHERE id=$1`, p)
		}
		_, _ = s.pool.Exec(ctx, `DELETE FROM audit_logs WHERE actor_user_id IN (SELECT id FROM users WHERE email LIKE $1)`, "%-"+tag+"@example.test")
		_, _ = s.pool.Exec(ctx, `DELETE FROM tenant_users WHERE user_id IN (SELECT id FROM users WHERE email LIKE $1)`, "%-"+tag+"@example.test")
		_, _ = s.pool.Exec(ctx, `DELETE FROM users WHERE email LIKE $1`, "%-"+tag+"@example.test")
	})
	seq := 0
	mk := func(role, name string) (uuid.UUID, uuid.UUID) {
		n, _ := rand.Int(rand.Reader, big.NewInt(900000))
		seq++
		id, err := s.CreateMember(ctx, MemberInput{Tenant: slug, Name: name, Email: fmt.Sprintf("%s%d-%s@example.test", role, seq, tag), Phone: "0912345678", Role: role, Code: fmt.Sprintf("RD98%06d", n.Int64()+100000)})
		if err != nil {
			t.Fatal(err)
		}
		pub := uuid.MustParse(id)
		pubs = append(pubs, pub)
		return pub, s.publisherMember(ctx, tenant, pub)
	}
	hodP, hodM := mk("hod", "HOD Thử")
	amP, amM := mk("am", "AM Thử")
	tlP, tlM := mk("team_lead", "TL Thử")
	userP, userM := mk("publisher", "User Thử")
	loneP, loneM := mk("publisher", "Lẻ Thử") // straight under the AM, no TeamLead
	for m, mgr := range map[uuid.UUID]uuid.UUID{amM: hodM, tlM: amM, userM: tlM, loneM: amM} {
		if err := s.lite.SetManager(ctx, tenant, m, mgr, "test"); err != nil {
			t.Fatal(err)
		}
	}
	lines, err := s.salesLines(ctx, tenant)
	if err != nil {
		t.Fatal(err)
	}
	want := map[uuid.UUID]pubLine{
		userP: {Member: userM, TeamLead: tlM, AM: amM, HOD: hodM},
		tlP:   {Member: tlM, TeamLead: tlM, AM: amM, HOD: hodM},
		loneP: {Member: loneM, AM: amM, HOD: hodM},
		amP:   {Member: amM, AM: amM, HOD: hodM},
		hodP:  {Member: hodM, HOD: hodM},
	}
	for p, w := range want {
		if got := lines.byPub[p]; got != w {
			t.Errorf("%s: line %+v, want %+v", lines.pubName[p], got, w)
		}
	}
	keep := lineFilter(httptest.NewRequest("GET", "/?team="+tlM.String(), nil), lines)
	for p, in := range map[uuid.UUID]bool{userP: true, tlP: true, loneP: false, amP: false} {
		if keep(p, true) != in {
			t.Errorf("team filter on %s = %v, want %v", lines.pubName[p], !in, in)
		}
	}
	keep = lineFilter(httptest.NewRequest("GET", "/?branch="+amM.String(), nil), lines)
	for p, in := range map[uuid.UUID]bool{userP: true, tlP: true, loneP: true, amP: true, hodP: false} {
		if keep(p, true) != in {
			t.Errorf("branch filter on %s = %v, want %v", lines.pubName[p], !in, in)
		}
	}
	if keep(uuid.Nil, false) {
		t.Error("an order with no member kept by a branch filter")
	}
	if lineFilter(httptest.NewRequest("GET", "/", nil), lines) != nil {
		t.Error("no filter asked, yet one was made")
	}
}
