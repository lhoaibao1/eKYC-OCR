package instance

import (
	"testing"

	"github.com/3rdvn/affiliate-saas/backend/internal/release"
)

func TestNormalizeDomain(t *testing.T) {
	got, err := NormalizeDomain(" HTTPS://Domain-A.com/app ")
	if err != nil || got != "domain-a.com" {
		t.Fatalf("%s %v", got, err)
	}
	for _, raw := range []string{"", "10.1.2.3", "localhost", "not a host"} {
		if _, err := NormalizeDomain(raw); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}

func TestNext(t *testing.T) {
	if err := Next(Active, Suspended); err != nil {
		t.Fatal(err)
	}
	if err := Next(Active, Revoked); err != nil {
		t.Fatal(err)
	}
	if err := Next(Suspended, Revoked); err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{{Suspended, Active}, {Revoked, Active}, {Revoked, Suspended}, {Active, Active}} {
		if err := Next(pair[0], pair[1]); err == nil {
			t.Fatalf("allowed %s", pair)
		}
	}
}

func TestInstallationChannel(t *testing.T) {
	got, err := InstallationChannel("")
	if err != nil || got != release.Partner {
		t.Fatal(got, err)
	}
	if _, err := InstallationChannel(release.Internal); err == nil {
		t.Fatal("installation chose INTERNAL")
	}
}
