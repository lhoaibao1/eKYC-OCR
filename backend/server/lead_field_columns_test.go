package server

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
)

// owner, 2026-11-19: a report field added in Cài đặt goes into the saved columns of Đơn hàng, not hidden on HUB.
func TestShowNewOrderColumns(t *testing.T) {
	s, _, _ := bootSignupServer(t)
	ctx := context.Background()
	tenant := uuid.New()
	t.Cleanup(func() { _, _ = s.lite.db.Exec(`DELETE FROM tenant_setting WHERE tenant_id = ?`, tenant.String()) })
	// Nothing saved: left alone (the default shows every field with values).
	s.showNewOrderColumns(ctx, tenant, []string{"lf_x"})
	if raw, _ := s.lite.TenantSetting(ctx, tenant, "columns:conversions"); raw != "" {
		t.Fatalf("nothing saved, got %q", raw)
	}
	if err := s.lite.SaveTenantSetting(ctx, tenant, "columns:conversions", `["created_at","lf_product","status","lf_sub_id","advertiser"]`); err != nil {
		t.Fatal(err)
	}
	s.showNewOrderColumns(ctx, tenant, []string{"lf_lead_status", "lf_sub_id", "lf_sub_status"})
	raw, _ := s.lite.TenantSetting(ctx, tenant, "columns:conversions")
	var got []string
	_ = json.Unmarshal([]byte(raw), &got)
	want := []string{"created_at", "lf_product", "status", "lf_sub_id", "lf_lead_status", "lf_sub_status", "advertiser"}
	if len(got) != len(want) {
		t.Fatalf("columns %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("columns %v, want %v", got, want)
		}
	}
}
