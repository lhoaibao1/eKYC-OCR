package server

import "testing"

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
