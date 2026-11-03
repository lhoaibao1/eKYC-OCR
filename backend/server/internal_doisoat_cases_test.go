package server

import (
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestInternalDoisoatCasesCursorRoundTrip(t *testing.T) {
	at := time.Date(2026, 11, 3, 10, 20, 30, 123456000, time.UTC)
	id := uuid.New()
	gotAt, gotID, err := idCursorDecode(idCursorEncode(at, id))
	if err != nil || !gotAt.Equal(at) || gotID != id {
		t.Fatalf("round trip: %v %v %v", gotAt, gotID, err)
	}
}

func TestInternalDoisoatCasesTamperedCursor(t *testing.T) {
	at := time.Now()
	id := uuid.New()
	raw, _ := base64.RawURLEncoding.DecodeString(idCursorEncode(at, id))
	bad := []string{"", "!!!", "abc", base64.RawURLEncoding.EncodeToString([]byte("a|b|c")),
		base64.RawURLEncoding.EncodeToString([]byte(strings.Replace(string(raw), id.String()[:4], "ffff", 1)))}
	for _, c := range bad {
		if _, _, err := idCursorDecode(c); err == nil {
			t.Errorf("cursor %q accepted", c)
		}
	}
}

func TestInternalDoisoatCasesParse(t *testing.T) {
	p, msg := idCasesParse(httptest.NewRequest("GET", "/x", nil))
	if msg != "" || p.Limit != 200 || p.Since != nil || p.HasCursor {
		t.Fatalf("defaults: %+v %q", p, msg)
	}
	for _, q := range []string{"limit=0", "limit=501", "limit=-1", "limit=abc", "limit=", "updated_since=yesterday", "updated_since=2026-11-03", "cursor=zzz", "cursor="} {
		if _, msg := idCasesParse(httptest.NewRequest("GET", "/x?"+q, nil)); msg == "" {
			t.Errorf("%s accepted", q)
		}
	}
	p, msg = idCasesParse(httptest.NewRequest("GET", "/x?limit=500&updated_since=2026-11-03T07:00:00%2B07:00", nil))
	if msg != "" || p.Limit != 500 || p.Since == nil || !p.Since.Equal(time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("parse: %+v %q", p, msg)
	}
	c := idCursorEncode(time.Now(), uuid.New())
	if p, msg = idCasesParse(httptest.NewRequest("GET", "/x?cursor="+c, nil)); msg != "" || !p.HasCursor {
		t.Fatalf("cursor: %q", msg)
	}
}

func TestInternalDoisoatCasesMappingAndPaging(t *testing.T) {
	now := time.Date(2026, 11, 3, 1, 0, 0, 0, time.UTC)
	pub := uuid.New()
	ap := now.Add(-time.Hour)
	mk := func(i int) idCaseRow {
		return idCaseRow{ID: uuid.New(), Order: "O" + strings.Repeat("1", i), CampaignCode: "ABC", CampaignName: "Camp", ProjectName: "Proj",
			PublisherID: &pub, PublisherName: "Nguyen A", Status: "approved", SaleAmount: 1500000, AdvertiserPay: 250000,
			CreatedAt: now.Add(-48 * time.Hour), ApprovedAt: &ap, UpdatedAt: now.Add(time.Duration(i) * time.Second),
			Metadata: `{"params":{"_biz_status":"disbursed","manual":"1","email":"a@b.c","phone":"0900"}}`, AssignCount: 2}
	}
	page := idCasesPage([]idCaseRow{mk(1), mk(2), mk(3)}, 2, now)
	if page["next_cursor"] == nil || len(page["cases"].([]map[string]any)) != 2 {
		t.Fatalf("paging: %+v", page)
	}
	last := page["cases"].([]map[string]any)[1]
	at, id, err := idCursorDecode(page["next_cursor"].(string))
	if err != nil || id.String() != last["id"] || !at.Equal(now.Add(2*time.Second)) {
		t.Fatalf("next cursor does not point at last returned row")
	}
	if idCasesPage([]idCaseRow{mk(1)}, 2, now)["next_cursor"] != nil {
		t.Fatal("last page must have null cursor")
	}
	b, _ := json.Marshal(page)
	s := string(b)
	for _, bad := range []string{"@", "0900", "email", "phone", "bank", "token"} {
		if strings.Contains(strings.ToLower(s), bad) {
			t.Errorf("sensitive %q in output: %s", bad, s)
		}
	}
	var back struct{ Cases []map[string]any }
	_ = json.Unmarshal(b, &back)
	c := back.Cases[0]
	if c["sale_amount"].(float64) != 1500000 || c["advertiser_payout"].(float64) != 250000 || c["biz_status"] != "disbursed" || c["manual"] != true || c["publisher_name"] != "Nguyen A" {
		t.Fatalf("mapping: %+v", c)
	}
}
