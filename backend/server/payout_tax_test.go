package server

import "testing"

// Thuế TNCN is read as a % (10, "10%", 0.1 from a % cell); an amount over 100 đ from an older file stays đồng.
func TestTaxPercent(t *testing.T) {
	cases := []struct {
		v         xlsxValue
		want      float64
		isPct, ok bool
	}{
		{xlsxValue{Text: "10%"}, 10, true, true},
		{xlsxValue{Text: "10"}, 10, true, true},
		{xlsxValue{Text: "0.1", Num: 0.1, IsNum: true}, 10, true, true},
		{xlsxValue{Text: "5", Num: 5, IsNum: true}, 5, true, true},
		{xlsxValue{Text: "150000", Num: 150000, IsNum: true}, 150000, false, true},
		{xlsxValue{Text: "1.500.000"}, 1500000, false, true},
		{xlsxValue{Text: "50%"}, 0, false, false},
		{xlsxValue{Text: "abc"}, 0, false, false},
	}
	for _, c := range cases {
		got, isPct, ok := taxPercent(c.v)
		if got != c.want || isPct != c.isPct || ok != c.ok {
			t.Errorf("%q: got %v %v %v", c.v.Text, got, isPct, ok)
		}
	}
}

// A withdrawal keeps back the tax of the credits it uses, oldest first.
func TestTaxPlan(t *testing.T) {
	p := taxPlan{{Amount: 1000000, Tax: 100000}, {Amount: 500000, Tax: 0}}
	if p.taxOn(600000) != 60000 || p.taxOn(1000000) != 100000 || p.taxOn(1500000) != 100000 || p.due() != 100000 {
		t.Fatal(p.taxOn(600000), p.taxOn(1500000))
	}
}

// Ngày cập nhật comes from the partner's own field.
func TestPartnerUpdatedAt(t *testing.T) {
	at, ok := partnerUpdatedAt(map[string]string{"update_time": "2026-10-20T12:12:48", "confirmed_time": "2026-11-24T11:31:27"})
	if !ok || at.In(vnLocation()).Format("2006-01-02 15:04") != "2026-10-20 12:12" {
		t.Fatal(at, ok)
	}
	if at, ok := partnerUpdatedAt(map[string]string{"conversion_modified_time": "1787730776920"}); !ok || at.UnixMilli() != 1787730776920 {
		t.Fatal(at, ok)
	}
	fe := `[{"status":"Hard Reject","received_at":"2026-10-13T10:22:56+07:00"},{"status":"Pending eSign","received_at":"2026-10-13T10:15:31+07:00"}]`
	if at, ok := partnerUpdatedAt(map[string]string{"status_histories": fe}); !ok || at.In(vnLocation()).Format("15:04") != "10:22" {
		t.Fatal(at, ok)
	}
	if _, ok := partnerUpdatedAt(map[string]string{"time": "2026-10-20 10:00:00"}); ok {
		t.Fatal("a conversion time is no update time")
	}
	if _, ok := partnerUpdatedAt(map[string]string{"postback_time": "2026-10-20 10:00:00"}); ok {
		t.Fatal("Permate postback_time is the order time")
	}
	if at, ok := partnerUpdatedAt(map[string]string{"status_histories": "[]", "sent_at": "2026-10-13T09:00:00+07:00"}); !ok || at.In(vnLocation()).Format("15:04") != "09:00" {
		t.Fatal(at, ok)
	}
}

func TestLastPartnerStep(t *testing.T) {
	fe := `[{"status":"Referral code","received_at":"2026-10-24T12:19:34+07:00"},{"status":"App login","received_at":"2026-10-24T11:57:00+07:00"}]`
	if got := lastPartnerStep(map[string]string{"status_histories": fe}); got != "Referral code" || stepActor(got) != "partner" {
		t.Fatal(got)
	}
	if got := lastPartnerStep(map[string]string{"status": "2", "partner_status": "Từ chối"}); got != "Từ chối" {
		t.Fatal(got)
	}
	if got := lastPartnerStep(map[string]string{"status": "2"}); got != "" {
		t.Fatal(got)
	}
	if stepActor("Start loan onboarding") != "customer" || stepActor("Pending eSign") != "customer" || stepActor("PL Disbursed") != "partner" {
		t.Fatal("actor")
	}
}
