package integration

import "testing"

func TestMapsSuccessAndTransactionID(t *testing.T) {
	got, err := Normalize(map[string]string{
		"transaction_id": "ord-1",
		"status":         "SUCCESS",
		"amount":         "15000",
	}, DefaultMapping())
	if err != nil {
		t.Fatal(err)
	}
	if got.ExternalOrderID != "ord-1" || got.Status != "approved" || got.SaleAmount != 15000 {
		t.Fatalf("%+v", got)
	}
}

func TestRejectsFractionalMoney(t *testing.T) {
	_, err := Normalize(map[string]string{"order_id": "a", "status": "approved", "amount": "10.5"}, DefaultMapping())
	if err == nil {
		t.Fatal("fractional money must be rejected")
	}
}

func TestCustomFieldMap(t *testing.T) {
	m := DefaultMapping()
	m.Fields["external_order_id"] = "txn"
	m.Status["ok"] = "approved"
	got, err := Normalize(map[string]string{"txn": "9", "status": "OK", "amount": "1"}, m)
	if err != nil || got.ExternalOrderID != "9" || got.Status != "approved" {
		t.Fatalf("%+v %v", got, err)
	}
}
