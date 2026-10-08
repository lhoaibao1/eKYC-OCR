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

func TestLeadWithoutAmount(t *testing.T) {
	got, err := Normalize(map[string]string{"order_id": "L1", "status": "pending"}, DefaultMapping())
	if err != nil || got.SaleAmount != 0 {
		t.Fatalf("%+v %v", got, err)
	}
}

// FE Credit: the top-up amount when there is one, else the cash amount.
func TestSaleAmountAlternatives(t *testing.T) {
	for _, c := range []struct {
		p    map[string]string
		want int64
	}{
		{map[string]string{"topup_amt": "59082899", "cash_amt": "75047000"}, 59082899},
		{map[string]string{"topup_amt": "0", "cash_amt": "46301000"}, 46301000},
		{map[string]string{"cash_amt": "12965000"}, 12965000},
		{map[string]string{}, 0},
	} {
		if got, err := SaleAmount(c.p, "topup_amt|cash_amt"); err != nil || got != c.want {
			t.Errorf("%v → %d %v, want %d", c.p, got, err, c.want)
		}
	}
}
