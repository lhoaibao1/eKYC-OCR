package server

import "testing"

func TestStatusFromLabel(t *testing.T) {
	for label, want := range map[string]string{
		"Pending (Permate status 0)": "pending", "Approved (Permate status 1)": "approved",
		"Rejected (Permate status 2)": "rejected", "Chờ duyệt (AT status 0)": "pending",
		"Đã duyệt (AT status 1)": "approved", "Từ chối": "rejected",
		"Postback Permate (chưa có trạng thái thật)": "", "": "",
	} {
		if got := statusFromLabel(label); got != want {
			t.Errorf("%q → %q, want %q", label, got, want)
		}
	}
}

func TestMerchantIDs(t *testing.T) {
	if got := merchantIDs("2847, 2848"); len(got) != 2 || got[0] != int64(2847) || got[1] != int64(2848) {
		t.Fatalf("got %v", got)
	}
	if merchantIDs("2847 abc") != nil || merchantIDs("") != nil {
		t.Fatal("non-numeric or empty must give nil")
	}
}
