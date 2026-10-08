package server

import "testing"

func TestLeadParamsMergeAndMap(t *testing.T) {
	meta := mergeLeadParams("{}", map[string]string{"fullname": "Nguyen Van A", "sdt": "0912345678", "api_key": "x"})
	meta = mergeLeadParams(meta, map[string]string{"tinh": "Ha Noi"})
	fields := defaultLeadFields()
	fmap := map[string]string{"customer_name": "fullname", "customer_phone": "sdt", "province": "tinh"}
	got := leadValues(fields, fmap, meta, false)
	if got["customer_name"] != "Nguyen Van A" || got["customer_phone"] != "0912345678" || got["province"] != "Ha Noi" {
		t.Fatalf("%v", got)
	}
	if masked := leadValues(fields, fmap, meta, true); masked["customer_phone"] != "091****678" || masked["customer_name"] != "Nguyen Van A" {
		t.Fatalf("%v", masked)
	}
	if rawPostbackKeys(`{"a":1}`)["a"] != true || rawPostbackKeys("x=1&y=2")["y"] != true {
		t.Fatal("keys")
	}
	if got := leadValues(fields, nil, mergeLeadParams("{}", map[string]string{"sub_id": "s1"}), false); got["sub_id"] != "s1" {
		t.Fatalf("same-name param: %v", got)
	}
	if m := mergeLeadParams("{}", map[string]string{"api_key": "x"}); m != `{"params":{}}` {
		t.Fatalf("secret kept: %s", m)
	}
}
