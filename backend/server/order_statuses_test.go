package server

import "testing"

func TestStoredStatusTargetHonorsProjectAndUnitConfiguration(t *testing.T) {
	bases := map[string]string{"approved": "approved", "pending": "pending", "released": "approved", "waiting": "hold"}
	for _, tc := range []struct {
		params    map[string]string
		mapping   projectStatusMap
		base, biz string
	}{
		{map[string]string{"status": "1", "is_confirmed": "0"}, projectStatusMap{Map: map[string]string{"1": "waiting", "1_0": "released"}}, "approved", "released"},
		{map[string]string{"status": "PL Disbursed", "eligibility": "ELIGIBLE"}, projectStatusMap{GroupField: "eligibility", Map: map[string]string{"ELIGIBLE · PL Disbursed": "released"}}, "approved", "released"},
		{map[string]string{"_biz_status": "released"}, projectStatusMap{}, "approved", "released"},
		{map[string]string{"status": "1"}, projectStatusMap{Map: map[string]string{"1": "approved"}}, "approved", ""},
	} {
		base, biz, ok := storedStatusTarget(tc.params, tc.mapping, bases)
		if !ok || base != tc.base || biz != tc.biz {
			t.Fatalf("target %v: %q/%q/%v", tc.params, base, biz, ok)
		}
	}
	rows := []atTransaction{{"status": "0", "is_confirmed": "0"}}
	applyProjectStatuses(rows, map[string]string{"0": "released"}, bases)
	if rows[0]["status"] != "1" || rows[0]["is_confirmed"] != "1" {
		t.Fatal("normalization not applied", rows)
	}
	original := rows[0]["_params"].(map[string]string)
	if original["status"] != "0" || original["is_confirmed"] != "0" || original["_biz_status"] != "released" {
		t.Fatal("original partner status lost after mapping", original)
	}
}

func TestSplitStatusMapAndGenericBiz(t *testing.T) {
	bases := map[string]string{"pending": "pending", "hold": "hold", "approved": "approved", "rejected": "rejected", "cancelled": "cancelled", "da_giai_ngan": "hold", "cancel": "cancelled"}
	money, biz := splitStatusMap(map[string]string{"Disbursed": "da_giai_ngan", "x": "rejected"}, bases)
	if money["Disbursed"] != "hold" || biz["disbursed"] != "da_giai_ngan" || money["x"] != "rejected" || biz["x"] != "" {
		t.Fatalf("%v %v", money, biz)
	}
	c := genericSyncConfig{OrderField: "id", StatusField: "st", StrictStatus: true, Bases: bases, StatusMap: map[string]string{"PL Disbursed": "da_giai_ngan", "Cancellation": "cancel"}}
	out, err := normalizeGenericRows([]map[string]any{{"id": "1", "st": "PL Disbursed"}, {"id": "2", "st": "Cancellation"}}, c)
	if err != nil {
		t.Fatal(err)
	}
	if str(out[0]["status"]) != "1" || out[0]["_params"].(map[string]string)["_biz_status"] != "da_giai_ngan" || str(out[1]["status"]) != "2" {
		t.Fatalf("%v", out)
	}
}
