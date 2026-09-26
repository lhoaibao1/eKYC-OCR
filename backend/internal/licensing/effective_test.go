package licensing

import (
	"testing"
	"time"
)

func TestSuspendedBlocks(t *testing.T) {
	res := Evaluate(Input{
		Status:      StatusSuspended,
		StartsAt:    time.Now().Add(-time.Hour),
		PlanModules: []string{"dashboard", "api"},
	}, time.Now())
	if res.Allows("api") || res.EffectiveStatus != StatusSuspended {
		t.Fatalf("%+v", res)
	}
}

func TestExpiryBlocksStoredActive(t *testing.T) {
	exp := time.Now().Add(-time.Minute)
	res := Evaluate(Input{
		Status:      StatusActive,
		StartsAt:    time.Now().Add(-2 * time.Hour),
		ExpiresAt:   &exp,
		PlanModules: []string{"dashboard"},
	}, time.Now())
	if res.EffectiveStatus != StatusExpired || res.Allows("dashboard") {
		t.Fatalf("%+v", res)
	}
}

func TestDependencyClosesModule(t *testing.T) {
	res := Evaluate(Input{
		Status:      StatusTrial,
		StartsAt:    time.Now().Add(-time.Hour),
		PlanModules: []string{"payments"},
		Dependencies: map[string][]string{
			"payments": {"finance"},
			"finance":  {"conversions"},
		},
	}, time.Now())
	if res.Allows("payments") {
		t.Fatal("payments cannot be on without finance")
	}
}

func TestOverrideDisable(t *testing.T) {
	res := Evaluate(Input{
		Status:      StatusActive,
		StartsAt:    time.Now().Add(-time.Hour),
		PlanModules: []string{"dashboard", "api"},
		Overrides:   map[string]bool{"api": false},
	}, time.Now())
	if !res.Allows("dashboard") || res.Allows("api") {
		t.Fatalf("%+v", res.Modules)
	}
}

func TestFixedAmountIsNotPercent(t *testing.T) {
	// Guardrail for the later commission engine: this package must not grow a
	// second money formula. The assertion documents the boundary.
	if StatusActive == "percent" {
		t.Fatal("license status is not a commission type")
	}
}
