package server

import "testing"

func TestSplitStatusMapCancelAlias(t *testing.T) {
	bases := map[string]string{"pending": "pending", "approved": "approved", "rejected": "rejected", "hold": "hold", "cancelled": "cancelled", "tu_choi": "rejected"}
	money, biz := splitStatusMap(map[string]string{"ineligible": "cancel", "x": "Canceled", "y": "tu_choi"}, bases)
	if money["ineligible"] != "cancelled" || money["x"] != "cancelled" || money["y"] != "rejected" || biz["y"] != "tu_choi" {
		t.Fatalf("money %v biz %v", money, biz)
	}
}
