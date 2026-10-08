package server

import (
	"testing"
	"time"
)

// Each partner's approval time, as it arrives (real samples from the orders, 2026-10-07).
func TestPartnerApprovedAt(t *testing.T) {
	cases := []struct {
		cfg   approvedTimeConfig
		value string
		want  string
	}{
		{approvedTimeConfig{Field: "f", Format: "local_vn"}, "2026-08-31T23:59:59", "2026-08-31T16:59:59Z"},
		{approvedTimeConfig{Field: "f", Format: "local_vn"}, "2026-10-03 16:07:30", "2026-10-03T09:07:30Z"},
		{approvedTimeConfig{Field: "f", Format: "unix_ms"}, "1787635431145", "2026-08-25T05:23:51.145Z"},
		{approvedTimeConfig{Field: "f", Format: "fe_history", Statuses: []string{"PL Disbursed"}},
			`[{"status":"PL Disbursed","received_at":"2026-10-03T15:22:09+07:00"},{"status":"Pending Disbursement","received_at":"2026-10-03T15:10:39+07:00"}]`, "2026-10-03T08:22:09Z"},
	}
	for _, c := range cases {
		got, ok := partnerApprovedAt(&c.cfg, map[string]string{"f": c.value})
		if !ok || got.UTC().Format(time.RFC3339Nano) != c.want {
			t.Errorf("%s %q → %v %v, want %s", c.cfg.Format, c.value, got.UTC(), ok, c.want)
		}
	}
	// A cut-off FE history still gives the complete entries.
	cut := `[{"app_id":"1","offer_amt":26000000,"received_at":"2026-10-03T15:22:09+07:00","remark":null,"status":"PL Disbursed"},{"app_id":"1","cash_amt"`
	if got, ok := partnerApprovedAt(&approvedTimeConfig{Field: "f", Format: "fe_history", Statuses: []string{"PL Disbursed"}}, map[string]string{"f": cut}); !ok || got.UTC().Format(time.RFC3339) != "2026-10-03T08:22:09Z" {
		t.Errorf("cut history: %v %v", got, ok)
	}
	// ACCESSTRADE: a future confirmed_time (expected reconciliation) gives way to update_time.
	at := &approvedTimeConfig{Field: "confirmed_time,update_time", Format: "local_vn"}
	if got, ok := partnerApprovedAt(at, map[string]string{"confirmed_time": "2099-01-01T00:00:00", "update_time": "2026-10-05T09:14:43"}); !ok || got.UTC().Format(time.RFC3339) != "2026-10-05T02:14:43Z" {
		t.Errorf("future confirmed_time: %v %v", got, ok)
	}
	if _, ok := partnerApprovedAt(&approvedTimeConfig{Field: "f", Format: "local_vn"}, map[string]string{}); ok {
		t.Error("an empty field gives no time")
	}
}
