package rbac

import "testing"

func TestDenyWins(t *testing.T) {
	d := Decide(
		[]Grant{{Permission: "members.manage", Scope: "TENANT"}},
		[]Override{{Permission: "members.manage", Effect: "deny"}},
		"members.manage",
	)
	if d.Allowed {
		t.Fatal("deny must win")
	}
}

func TestWidestScope(t *testing.T) {
	d := Decide(
		[]Grant{
			{Permission: "reports.read", Scope: "SELF"},
			{Permission: "reports.read", Scope: "LINE"},
		},
		nil,
		"reports.read",
	)
	if !d.Allowed || d.Scope != "LINE" {
		t.Fatalf("got %+v", d)
	}
}

func TestAllowOverride(t *testing.T) {
	d := Decide(nil, []Override{{Permission: "usage.read", Effect: "allow"}}, "usage.read")
	if !d.Allowed || d.Scope != "TENANT" {
		t.Fatalf("got %+v", d)
	}
}

func TestMissing(t *testing.T) {
	d := Decide([]Grant{{Permission: "other", Scope: "ALL"}}, nil, "members.manage")
	if d.Allowed {
		t.Fatal("unexpected allow")
	}
}
