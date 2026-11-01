package server

import "testing"

func TestDeeplinkPayloadNotification(t *testing.T) {
	p := map[string]string{"id": "456", "lead_id": "123", "trans_id": "FEOL-1", "new_status": "APPROVED", "created_at": "2026-09-04T14:00:00+07:00",
		"payload": `{"status":"APPROVED","offer_amt":45000000,"remark":"ok"}`, "remark": "null"}
	deeplinkPayload(p)
	want := map[string]string{"id": "123", "notification_id": "456", "notified_at": "2026-09-04T14:00:00+07:00", "status": "APPROVED", "offer_amt": "45000000", "remark": "ok"}
	for k, v := range want {
		if p[k] != v {
			t.Fatalf("%s = %q, want %q", k, p[k], v)
		}
	}
	if _, ok := p["created_at"]; ok {
		t.Fatal("notification time must not overwrite the lead's created_at")
	}
	if _, ok := p["payload"]; ok {
		t.Fatal("inner payload should be flattened")
	}
	if deeplinkHasDetail(p) {
		t.Fatal("a status notification is not a full lead")
	}
	full := map[string]string{"id": "1", "lead_gen_id": "LG", "app_id": "A", "app_type": "PL", "offer_amt": "1", "status_histories": "[]"}
	deeplinkPayload(full)
	if !deeplinkHasDetail(full) || full["id"] != "1" {
		t.Fatal("a full lead push needs no read")
	}
}

func TestDeeplinkPayloadStatus(t *testing.T) {
	p := map[string]string{"id": "9", "lead_id": "5", "trans_id": "T", "old_status": "A", "new_status": "PL Disbursed", "new_status_label": "Đã giải ngân", "status": "old"}
	deeplinkPayload(p)
	if p["status"] != "PL Disbursed" || p["status_label"] != "Đã giải ngân" {
		t.Fatalf("status = %q / %q", p["status"], p["status_label"])
	}
}

func TestListStatusKey(t *testing.T) {
	if listStatusKey("") != "-" || listStatusKey("(trống)") != "-" || listStatusKey(" APPROVED ") != "APPROVED" {
		t.Fatal("list status key")
	}
}
