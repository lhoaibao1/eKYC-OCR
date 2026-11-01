package server

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// withAutoEarnings switches commission booking on for one test (it is off by default: money_http.go → postEarning).
func withAutoEarnings(t *testing.T, s *Server, tenant uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	if err := s.lite.SaveTenantSetting(ctx, tenant, "auto_earnings", "on"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.lite.SaveTenantSetting(ctx, tenant, "auto_earnings", "") })
}

func TestAutoEarningsOffByDefault(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	ctx := context.Background()
	if s.autoEarnings(ctx, tenant) {
		t.Fatal("approved orders must not book commission unless the unit switches it on")
	}
	withAutoEarnings(t, s, tenant)
	if !s.autoEarnings(ctx, tenant) {
		t.Fatal("switch did not take")
	}
}
