package commission

import "testing"

func TestFixedDoesNotUseSale(t *testing.T) {
	spec := Spec{
		Advertiser: Side{Model: ModelFixed, FixedMinor: 20000, RateBps: 5000},
		Publisher:  Side{Model: ModelFixed, FixedMinor: 15000, RateBps: 9900},
	}
	got, err := Calculate(spec, 100, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if got.AdvertiserPayout != 20000 || got.PublisherCommission != 15000 || got.NetworkRevenue != 5000 {
		t.Fatalf("%+v", got)
	}
	zero, err := Calculate(spec, 0, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if zero.PublisherCommission != 15000 {
		t.Fatalf("fixed fee must survive a zero sale, got %+v", zero)
	}
}

func TestPercentAndZero(t *testing.T) {
	spec := Spec{
		Advertiser: Side{Model: ModelPercent, RateBps: 1000},
		Publisher:  Side{Model: ModelPercent, RateBps: 700},
	}
	got, err := Calculate(spec, 100000, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if got.AdvertiserPayout != 10000 || got.PublisherCommission != 7000 || got.NetworkRevenue != 3000 {
		t.Fatalf("%+v", got)
	}
	zero, err := Calculate(spec, 0, "", "")
	if err != nil || zero.PublisherCommission != 0 || zero.AdvertiserPayout != 0 {
		t.Fatalf("%+v %v", zero, err)
	}
}

func TestTierAndGroup(t *testing.T) {
	spec := Spec{
		Advertiser: Side{Model: ModelPercent, RateBps: 2000},
		Publisher: Side{
			Model:  ModelTier,
			Tiers:  []Tier{{MinSale: 0, RateBps: 500}, {MinSale: 1000, RateBps: 800}},
			Groups: map[string]int32{"vip": 900},
		},
	}
	low, err := Calculate(spec, 500, "", "")
	if err != nil || low.PublisherCommission != 25 {
		t.Fatalf("%+v %v", low, err)
	}
	high, err := Calculate(spec, 1000, "", "")
	if err != nil || high.PublisherCommission != 80 {
		t.Fatalf("%+v %v", high, err)
	}
	vip, err := Calculate(spec, 1000, "vip", "")
	if err != nil || vip.PublisherCommission != 90 {
		t.Fatalf("%+v %v", vip, err)
	}
}

func TestFixedGroupOverride(t *testing.T) {
	spec := Spec{
		Advertiser: Side{Model: ModelFixed, FixedMinor: 1},
		Publisher: Side{
			Model:       ModelFixed,
			FixedMinor:  10000,
			FixedGroups: map[string]int64{"gold": 20000},
			RateBps:     5000,
		},
	}
	got, err := Calculate(spec, 999999, "gold", "")
	if err != nil || got.PublisherCommission != 20000 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestCustomerCondition(t *testing.T) {
	spec := Spec{
		Advertiser: Side{Model: ModelFixed, FixedMinor: 100},
		Publisher:  Side{Model: ModelPercent, RateBps: 10000, CustomerGroups: []string{"new"}},
	}
	got, err := Calculate(spec, 50, "", "returning")
	if err != nil || got.PublisherCommission != 0 || got.AdvertiserPayout != 100 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestRejectsPercentOver100(t *testing.T) {
	_, err := Calculate(Spec{
		Advertiser: Side{Model: ModelPercent, RateBps: 10001},
		Publisher:  Side{Model: ModelFixed, FixedMinor: 1},
	}, 10, "", "")
	if err == nil {
		t.Fatal("expected invalid spec")
	}
}
