package server

import "testing"

// Ecomobi (TNEX): one order's payout comes in three fields and is added up; the order key is _id.
func TestGenericPayoutSum(t *testing.T) {
	c := genericSyncConfig{OrderField: "_id", StatusField: "status", SaleField: "sale_amount", PayoutField: "payout_approved+payout_pending+payout_rejected", TimeField: "time", TimeFormat: "local_vn", StatusMap: map[string]string{"pending": "pending"}}
	rows := []map[string]any{{"_id": "5cbd", "status": "pending", "sale_amount": 401372.73, "payout_approved": 0, "payout_pending": 6421.96, "payout_rejected": 0, "time": "2019-04-22 10:15:24", "sub1": "RD260001"}}
	out, err := normalizeGenericRowsWith(rows, c, map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	if out[0]["commission"] != int64(6422) || out[0]["transaction_value"] != int64(401373) || out[0]["transaction_id"] != "5cbd" {
		t.Fatalf("got %v", out[0])
	}
	if out[0]["transaction_time"] != "2019-04-22T03:15:24Z" {
		t.Fatalf("time %v", out[0]["transaction_time"])
	}
}
