package integration

import "testing"

// FE Credit (owner, 2026-10-16): topup_amt when it is above 0, else offer_amt.
func TestSaleAmountTopupThenOffer(t *testing.T) {
	cases := []struct {
		p    map[string]string
		want int64
	}{
		{map[string]string{"topup_amt": "0", "offer_amt": "10000000"}, 10000000},
		{map[string]string{"topup_amt": "12581581", "offer_amt": "49000000"}, 12581581},
		{map[string]string{"offer_amt": "54000000"}, 54000000},
		{map[string]string{"topup_amt": "", "offer_amt": ""}, 0},
	}
	for _, c := range cases {
		if got, err := SaleAmount(c.p, "topup_amt|offer_amt"); err != nil || got != c.want {
			t.Fatalf("%v → %d %v, want %d", c.p, got, err, c.want)
		}
	}
}
