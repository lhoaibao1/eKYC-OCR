package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestGenericPartnerAPIAndNormalization(t *testing.T) {
	pages := 0
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pages++
		if r.URL.Path != "/orders" || r.Header.Get("Authorization") != "Bearer test-key" || r.URL.Query().Get("account") != "my-account" || r.URL.Query().Get("since") != "2026-08-01" {
			t.Error("connection or query incorrect")
		}
		if r.URL.Query().Get("page") != fmt.Sprint(pages) {
			t.Error("wrong pagination")
		}
		if pages == 1 {
			fmt.Fprint(w, `{"data":{"orders":[{"id":6997817930567730686,"state":"accepted","value":12000,"reward":100,"campaign":"ours","customer":{"phone":"0912345678"},"api_key":"secret"},{"id":2,"state":"accepted","value":12000,"reward":100,"campaign":"other"}]},"total":3}`)
		} else {
			fmt.Fprint(w, `{"data":{"orders":[{"id":3,"state":"pending","value":0,"reward":0,"campaign":"ours"}]},"total":3}`)
		}
	}))
	defer ts.Close()
	cfg := partnerSyncConfig{Source: "json", API: genericSyncConfig{Endpoint: "/orders", RowsPath: "data.orders", TotalPath: "total", Query: map[string]string{"account": "{pub_id}", "since": "{since}"}, PageParam: "page", PageSize: 2, FilterField: "campaign", FilterValue: "ours", OrderField: "id", StatusField: "state", SaleField: "value", PayoutField: "reward", StatusMap: map[string]string{"accepted": "hold", "pending": "pending"}}}
	profile := advertiserProfile{APIURL: ts.URL, APIAuth: "header:authorization-bearer", APIPubID: "my-account"}
	rows, err := fetchGenericSync(context.Background(), ts.Client(), profile, "test-key", cfg, time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC), time.Now())
	if err != nil || len(rows) != 2 || pages != 2 {
		t.Fatalf("pagination/filter: %d %d %v", pages, len(rows), err)
	}
	normalized, err := normalizeGenericRows(rows, cfg.API)
	if err != nil || str(normalized[0]["transaction_id"]) != "6997817930567730686" {
		t.Fatalf("lost unique id: %v", err)
	}
	status, _ := atTransactionStatus(normalized[0])
	if status != "hold" {
		t.Fatal("unreconciled approval became payable")
	}
	params := normalized[0]["_params"].(map[string]string)
	if params["customer.phone"] != "0912345678" || params["api_key"] != "" {
		t.Fatal("nested fields or secret filtering failed")
	}
	fields := leadValues(defaultLeadFields(), map[string]string{"customer_phone": "customer.phone"}, mergeLeadParams("{}", params), false)
	if fields["customer_phone"] != "0912345678" {
		t.Fatal("API field cannot map to report column")
	}
	cfg.API.StatusMap["accepted"] = "approved"
	normalized, err = normalizeGenericRows(rows, cfg.API)
	status, _ = atTransactionStatus(normalized[0])
	if err != nil || status != "approved" {
		t.Fatal("explicit payable mapping not applied")
	}
	delete(cfg.API.StatusMap, "accepted")
	cfg.API.StrictStatus = true
	if _, err := normalizeGenericRows(rows, cfg.API); err == nil {
		t.Fatal("unknown status accepted in strict mode")
	}
	cfg.API.StrictStatus = false
	if out, added, err := normalizeGenericRowsAuto(rows, cfg.API); err != nil || len(out) != len(rows) || added["accepted"] == "" {
		t.Fatalf("auto status: %v %v", added, err)
	}
	cfg.API.StatusMap["accepted"] = "hold"
	if _, err := normalizeGenericRows(append(rows, rows[0]), cfg.API); err == nil {
		t.Fatal("duplicate unique ids accepted")
	}
	rows[0]["value"] = "bad"
	if _, err := normalizeGenericRows(rows, cfg.API); err == nil {
		t.Fatal("invalid money accepted")
	}
}

func TestGenericPartnerConnectionProtection(t *testing.T) {
	profile := advertiserProfile{APIURL: "https://api.partner.example/base"}
	for _, endpoint := range []string{"//other.example/orders", "https://other.example/orders", "orders", "/orders?token=secret", "/orders#hash"} {
		if _, err := genericSyncURL(profile, genericSyncConfig{Endpoint: endpoint}); err == nil {
			t.Fatalf("unsafe endpoint accepted: %s", endpoint)
		}
	}
	if err := validateGenericSync(genericSyncConfig{Query: map[string]string{"token": "value"}}, false); err == nil {
		t.Fatal("secret query saved")
	}
	redirectHits := 0
	sink := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { redirectHits++ }))
	defer sink.Close()
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, sink.URL, http.StatusFound) }))
	defer ts.Close()
	profile.APIURL, profile.APIAuth = ts.URL, "query:token"
	_, err := fetchGenericSync(context.Background(), ts.Client(), profile, "private-key", partnerSyncConfig{API: genericSyncConfig{Endpoint: "/orders"}}, time.Now(), time.Now())
	if err == nil || strings.Contains(err.Error(), "private-key") || redirectHits != 0 {
		t.Fatal("redirect forwarded authentication or leaked key")
	}
}

func TestGenericPartnerMissingAndRepeatedPages(t *testing.T) {
	if sourceSample("customer.phone", "0912345678") != "091****678" || sourceSample("amount", "2000000") != "2000000" || sourceSample("partner_status", "Chờ xử lý") != "Chờ xử lý" {
		t.Fatal("sample masking hides numeric/status meaning or exposes contact details")
	}
	for _, body := range []string{`{"message":"error"}`, `{"data":[],"total":2}`, `{"data":[{"id":1}],"total":2}`} {
		ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) }))
		_, err := fetchGenericSync(context.Background(), ts.Client(), advertiserProfile{APIURL: ts.URL, APIAuth: "header:x-api-key"}, "key", partnerSyncConfig{API: genericSyncConfig{Endpoint: "/orders", RowsPath: "data", TotalPath: "total", PageParam: "page", PageSize: 1}}, time.Now(), time.Now())
		ts.Close()
		if err == nil {
			t.Fatalf("incomplete response accepted: %s", body)
		}
	}
	// Dotted scalar paths retain long JSON identifiers and discard array/object blobs.
	params := scalarParams(map[string]any{"id": json.Number("6997817930567730686"), "nested": map[string]any{"token": "secret", "code": "RD1"}, "items": []any{1}})
	if params["id"] != "6997817930567730686" || params["nested.code"] != "RD1" || params["nested.token"] != "" || params["items"] != "" {
		t.Fatal("invalid scalar field projection")
	}
}

func TestGenericPartnerHyperLeadDatesAndStatus(t *testing.T) {
	zone := time.FixedZone("Vietnam", 7*60*60)
	since, until := partnerSyncRange(partnerSyncConfig{Since: "2026-08-01", Until: "2026-08-31"}, time.Date(2026, 10, 1, 0, 0, 0, 0, zone))
	success := "1"
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("publisher_id") != "quytt2003" || q.Get("date_from") != "01-08-2026 00:00:00" || q.Get("date_to") != "31-08-2026 23:59:59" || q.Get("token") != "test-key" || r.Header.Get("User-Agent") == "" {
			t.Error("HyperLead query contract incorrect")
		}
		fmt.Fprintf(w, `{"status":%s,"data":[{"transaction_id":"order-1","conversion_status":"approved","conversion_time":1786955424222,"conversion_publisher_payout":100,"offer_id":"shbfinance"}]}`, success)
	}))
	defer ts.Close()
	c := genericSyncConfig{Endpoint: "/v1/conversions", RowsPath: "data", Query: map[string]string{"publisher_id": "{pub_id}", "date_from": "{since}", "date_to": "{until}"}, QueryDateFormat: "dmy_hms", TimeField: "conversion_time", TimeFormat: "unix_ms", SuccessField: "status", SuccessValue: "1", OrderField: "transaction_id", StatusField: "conversion_status", PayoutField: "conversion_publisher_payout", StatusMap: map[string]string{"approved": "hold"}}
	profile := advertiserProfile{APIURL: ts.URL, APIAuth: "query:token", APIPubID: "quytt2003"}
	rows, err := fetchGenericSync(context.Background(), ts.Client(), profile, "test-key", partnerSyncConfig{API: c}, since, until)
	if err != nil || len(rows) != 1 {
		t.Fatalf("HyperLead fetch: %v", err)
	}
	normalized, err := normalizeGenericRows(rows, c)
	if err != nil || str(normalized[0]["transaction_time"]) != "2026-08-17T08:30:24.222Z" {
		t.Fatalf("millisecond source date lost: %v", err)
	}
	if status, _ := atTransactionStatus(normalized[0]); status != "hold" {
		t.Fatal("approval without reconciliation became payable")
	}
	success = "0"
	if _, err = fetchGenericSync(context.Background(), ts.Client(), profile, "test-key", partnerSyncConfig{API: c}, since, until); err == nil {
		t.Fatal("API failure accepted as success")
	}
}

func TestLookupStatus(t *testing.T) {
	if lookupStatus(map[string]string{"APPROVED": "hold"}, " approved ") != "hold" {
		t.Error("case-insensitive lookup")
	}
	out, added, err := normalizeGenericRowsAuto([]map[string]any{{"id": "1", "st": "Start loan onboarding"}}, genericSyncConfig{OrderField: "id", StatusField: "st", StatusMap: map[string]string{}})
	if err != nil || len(out) != 1 || added["Start loan onboarding"] != "pending" {
		t.Fatalf("%v %v", added, err)
	}
}

func TestGroupedStatusKeys(t *testing.T) {
	c := genericSyncConfig{OrderField: "id", StatusField: "status", GroupField: "eligibility", StrictStatus: true,
		StatusMap: map[string]string{"ELIGIBLE · PL Disbursed": "hold", "INELIGIBLE": "rejected", "Drop-off": "rejected"}}
	rows := []map[string]any{
		{"id": "1", "eligibility": "ELIGIBLE", "status": "PL Disbursed"},
		{"id": "2", "eligibility": "INELIGIBLE", "status": "App download"},
		{"id": "3", "eligibility": "ELIGIBLE", "status": "Drop-off"},
	}
	out, err := normalizeGenericRows(rows, c)
	if err != nil || len(out) != 3 {
		t.Fatal(err)
	}
	want := []string{"1", "2", "2"} // AT-style raw status: hold → 1, rejected → 2
	for i, o := range out {
		if str(o["status"]) != want[i] {
			t.Errorf("row %d status %v", i, o["status"])
		}
	}
	c.StatusMap = map[string]string{}
	c.StrictStatus = false
	_, added, _ := normalizeGenericRowsAuto(rows, c)
	if added["ELIGIBLE · PL Disbursed"] == "" || added["INELIGIBLE · App download"] == "" {
		t.Fatalf("composite keys not collected: %v", added)
	}
}

func TestEmptyStatusGetsOwnRow(t *testing.T) {
	_, added, err := normalizeGenericRowsAuto([]map[string]any{{"id": "1", "st": ""}}, genericSyncConfig{OrderField: "id", StatusField: "st", StatusMap: map[string]string{}})
	if err != nil || added["(trống)"] != "pending" {
		t.Fatalf("%v %v", added, err)
	}
}
