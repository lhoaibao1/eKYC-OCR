package policy

import (
	"testing"
	"time"

	"github.com/3rdvn/affiliate-saas/backend/internal/instance"
	"github.com/3rdvn/affiliate-saas/backend/internal/release"
)

func TestDecidePartnerExample(t *testing.T) {
	in := Input{
		InstanceID: "inst", CurrentVersion: "1.2.3", Channel: release.Partner, Status: instance.Active,
		LicenseOpen: true, Modules: map[string]bool{"dashboard": true},
		Releases: []Release{
			{Product: release.Product, Version: "1.3.0-rc.1", Channel: release.Internal, Status: release.Published, Notes: "internal"},
			{Product: release.Product, Version: "1.3.0-rc.2", Channel: release.UAT, Status: release.Published, Notes: "uat"},
			{Product: release.Product, Version: "1.3.0", Channel: release.Partner, Status: release.Published, Notes: "partner"},
			{Product: release.Product, Version: "1.4.0-rc.1", Channel: release.Internal, Status: release.Published, Notes: "next"},
			{Product: release.Product, Version: "1.4.0", Channel: release.Partner, Status: release.Approved, Notes: "not published"},
			{Product: release.Product, Version: "9.0.0", Channel: release.Partner, Status: release.Retired, Notes: "retired"},
			{Product: release.Product, Version: "1.3.0-rc.9", Channel: release.Partner, Status: release.Published, Notes: "partner rc"},
		},
	}
	got, err := Decide(in)
	if err != nil {
		t.Fatal(err)
	}
	if !got.UpdateAvailable || got.Release == nil || got.Release.Version != "1.3.0" || got.Release.Notes != "partner" {
		t.Fatalf("%#v", got)
	}
	again, err := Decide(in)
	if err != nil || again.Release.Version != got.Release.Version {
		t.Fatalf("not deterministic %#v %v", again, err)
	}
}

func TestDecideOrderingAndModules(t *testing.T) {
	releases := []Release{
		{Product: release.Product, Version: "1.2.9", Channel: release.Partner, Status: release.Published, Notes: "nine"},
		{Product: release.Product, Version: "1.2.10", Channel: release.Partner, Status: release.Published, Notes: "ten"},
		{Product: release.Product, Version: "1.2.11", Channel: release.Partner, Status: release.Published, Notes: "gated", RequiredModules: []string{"fraud"}},
	}
	got, err := Decide(Input{
		CurrentVersion: "1.2.9", Channel: release.Partner, Status: instance.Active,
		LicenseOpen: true, Modules: map[string]bool{"dashboard": true}, Releases: releases,
	})
	if err != nil || !got.UpdateAvailable || got.Release.Version != "1.2.10" {
		t.Fatalf("%#v %v", got, err)
	}
	wide, err := Decide(Input{
		CurrentVersion: "1.2.9", Channel: release.Partner, Status: instance.Active,
		LicenseOpen: true, Modules: map[string]bool{"fraud": true}, Releases: releases,
	})
	if err != nil || wide.Release.Version != "1.2.11" {
		t.Fatalf("%#v %v", wide, err)
	}
	same, err := Decide(Input{
		CurrentVersion: "1.2.10", Channel: release.Partner, Status: instance.Active,
		LicenseOpen: true, Modules: map[string]bool{"dashboard": true}, Releases: releases,
	})
	if err != nil || same.UpdateAvailable || same.Denied != "" {
		t.Fatalf("%#v %v", same, err)
	}
}

func TestDecideDenied(t *testing.T) {
	releases := []Release{{Product: release.Product, Version: "2.0.0", Channel: release.UAT, Status: release.Published, Notes: "uat"}}
	for _, status := range []string{instance.Suspended, instance.Revoked} {
		got, err := Decide(Input{CurrentVersion: "1.2.3", Channel: release.UAT, Status: status, LicenseOpen: true, Releases: releases})
		if err != nil || got.UpdateAvailable || got.Release != nil || got.Denied == "" {
			t.Fatalf("%s %#v", status, got)
		}
	}
	blocked, err := Decide(Input{CurrentVersion: "1.2.3", Channel: release.UAT, Status: instance.Active, LicenseOpen: false, Releases: releases})
	if err != nil || blocked.Denied != DeniedLicense || blocked.Release != nil {
		t.Fatalf("%#v", blocked)
	}
	uat, err := Decide(Input{CurrentVersion: "1.2.3", Channel: release.UAT, Status: instance.Active, LicenseOpen: true, Releases: releases})
	if err != nil || uat.Release.Version != "2.0.0" {
		t.Fatalf("%#v", uat)
	}
	wrong, err := Decide(Input{CurrentVersion: "1.2.3", Channel: release.Partner, Status: instance.Active, LicenseOpen: true, Releases: releases})
	if err != nil || wrong.UpdateAvailable {
		t.Fatalf("%#v", wrong)
	}
}

func TestLicenseOpen(t *testing.T) {
	now := time.Date(2026, 9, 26, 0, 0, 0, 0, time.UTC)
	past := now.Add(-time.Hour)
	future := now.Add(time.Hour)
	if !LicenseOpen("ACTIVE", past, &future, now) || !LicenseOpen("TRIAL", past, nil, now) {
		t.Fatal("open")
	}
	if LicenseOpen("SUSPENDED", past, &future, now) || LicenseOpen("ACTIVE", past, &past, now) || LicenseOpen("ACTIVE", future, nil, now) {
		t.Fatal("closed")
	}
}
