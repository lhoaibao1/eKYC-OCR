package server

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
)

func TestAdminApplyValidateStates(t *testing.T) {
	for _, tc := range []struct {
		kind  string
		after any
	}{
		{"lock", map[string]any{}},
		{"lock", map[string]any{"locked": nil}},
		{"member", memberState{Name: "Test", Email: "invalid"}},
		{"member", memberState{Name: "Test", Email: "test@example.test", Phone: "abc"}},
		{"member", memberState{Name: "Test", Email: "test@example.test", BankAccountNumber: "abc"}},
		{"account", accountState{DisplayName: "Test", BankAccountNumber: "12"}},
		{"roles", rolesState{Roles: []string{uuid.NewString(), uuid.NewString()}}},
		{"roles", rolesState{}},
		{"kyc", kycState{Status: "rejected"}},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			after, err := json.Marshal(tc.after)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := canonicalPeopleAfter(peopleOp{Op: tc.kind, After: after}); err == nil {
				t.Fatal("invalid target state accepted")
			}
		})
	}
	want := accountState{DisplayName: "Tester", Phone: "0900000000", BankAccountNumber: "00001234"}
	input := accountState{DisplayName: " Tester ", Phone: " 0900000000 ", BankAccountNumber: " 00001234 "}
	b, _ := json.Marshal(input)
	got, err := canonicalPeopleAfter(peopleOp{Op: "account", After: b})
	expected, _ := json.Marshal(want)
	if err != nil || !sameState(got, expected) {
		t.Fatalf("canonical account: got %s, err %v", got, err)
	}
}

func TestAdminApplyRechecksHUBRights(t *testing.T) {
	s, _, _ := bootSignupServer(t)
	ctx := context.Background()
	tenant, slug := aaTenant(t, s)
	admin, _ := aaMember(t, s, tenant, slug, "Admin", "admin")
	member, _ := aaMember(t, s, tenant, slug, "Publisher", "publisher")
	sale, _ := aaMember(t, s, tenant, slug, "SaleAdmin", "sale_admin")
	lead, _ := aaMember(t, s, tenant, slug, "TeamLead", "team_lead")
	pubRole := aaRole(t, s, tenant, "publisher")
	adminRole := aaRole(t, s, tenant, "admin")
	refused := func(actor uuid.UUID, op peopleOp) {
		t.Helper()
		op.Actor = actor.String()
		result, _, err := s.applyPeopleOp(ctx, op)
		if err != nil || result != "conflict" {
			t.Fatalf("%s must be refused: result %s, err %v", op.Op, result, err)
		}
	}
	refused(member.User, aaOp(tenant, "roles", member.Member, rolesState{[]string{pubRole}}, rolesState{[]string{adminRole}}))
	refused(admin.User, aaOp(tenant, "roles", admin.Member, rolesState{[]string{adminRole}}, rolesState{[]string{pubRole}}))
	refused(admin.User, aaOp(tenant, "lock", admin.Publisher, lockState{}, lockState{true}))
	refused(sale.User, aaOp(tenant, "lock", admin.Publisher, lockState{}, lockState{true}))
	refused(lead.User, aaOp(tenant, "lock", member.Publisher, lockState{}, lockState{true}))
	refused(admin.User, aaOp(tenant, "account", member.User, accountState{}, accountState{DisplayName: "Changed"}))
	refused(member.User, aaOp(tenant, "kyc_exempt", member.User, exemptState{}, exemptState{Exempt: true}))
	refused(lead.User, aaOp(tenant, "kyc_exempt", member.User, exemptState{}, exemptState{Exempt: true}))
	otherTenant, _ := aaTenant(t, s)
	refused(admin.User, aaOp(otherTenant, "roles", member.Member, rolesState{[]string{pubRole}}, rolesState{[]string{adminRole}}))
	m, err := s.peopleState(ctx, tenant, "member", member.Publisher)
	if err != nil {
		t.Fatal(err)
	}
	var before memberState
	if err := json.Unmarshal(m, &before); err != nil {
		t.Fatal(err)
	}
	after := before
	after.Email = "changed-" + before.Email
	refused(sale.User, aaOp(tenant, "member", member.Publisher, before, after))
	if afterState, err := s.peopleState(ctx, tenant, "member", member.Publisher); err != nil || !sameState(afterState, m) {
		t.Fatal("refused change touched the member")
	}
	if err := GrantPlatform(ctx, s.pool, member.User, "support"); err != nil {
		t.Fatal(err)
	}
	refused(admin.User, aaOp(tenant, "roles", member.Member, rolesState{[]string{pubRole}}, rolesState{[]string{adminRole}}))
	refused(admin.User, aaOp(tenant, "lock", member.Publisher, lockState{}, lockState{true}))
	refused(admin.User, aaOp(tenant, "kyc_exempt", member.User, exemptState{}, exemptState{Exempt: true}))
}
