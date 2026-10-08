package server

import (
	"testing"

	"github.com/3rdvn/affiliate-saas/backend/internal/integration"
)

func TestUnfilledMacro(t *testing.T) {
	m := integration.Mapping{Fields: map[string]string{"external_order_id": "transaction_id", "status": "conv_status"}}
	if got := unfilledMacro(map[string]string{"transaction_id": "{transaction_id}", "conv_status": "approved"}, m); got != "{transaction_id}" {
		t.Fatalf("template link: %q", got)
	}
	if got := unfilledMacro(map[string]string{"transaction_id": "TX123", "conv_status": "{conv_status}"}, m); got != "{conv_status}" {
		t.Fatalf("template status: %q", got)
	}
	// The HUB's own link names the fields itself: external_order_id={transaction_id}.
	if got := unfilledMacro(map[string]string{"external_order_id": "{transaction_id}", "status": "{conv_status}"}, m); got != "{transaction_id}" {
		t.Fatalf("HUB field names: %q", got)
	}
	if got := unfilledMacro(map[string]string{"transaction_id": "TX123", "conv_status": "approved"}, m); got != "" {
		t.Fatalf("real postback flagged: %q", got)
	}
}
