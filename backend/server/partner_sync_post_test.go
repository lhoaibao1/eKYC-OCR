package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// Permate "Get List Conversion": POST, JSON body with the report window, paging in the body, X-API-Key header.
func TestGenericSyncPostBody(t *testing.T) {
	var bodies []map[string]any
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("X-API-Key") != "k" || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("request %s key=%q type=%q", r.Method, r.Header.Get("X-API-Key"), r.Header.Get("Content-Type"))
		}
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		bodies = append(bodies, b)
		page := int(b["page"].(float64))
		rows := []map[string]any{}
		for i := 0; i < 2 && (page-1)*2+i < 3; i++ {
			rows = append(rows, map[string]any{"conversion_id": fmt.Sprintf("C%d", (page-1)*2+i), "status": "1", "postback_time": "2026-09-23 10:42:11.795956", "var1": "NV01"})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": rows, "pagination": map[string]any{"page": page, "limit": 2, "total": 3}})
	}))
	defer srv.Close()
	cfg := partnerSyncConfig{Source: "json", API: genericSyncConfig{
		Endpoint: "/v1/report/external/partner/conversions", Method: "POST", RowsPath: "data", TotalPath: "pagination.total",
		PageParam: "page", LimitParam: "limit", PageSize: 2, QueryDateFormat: "ymd_hm",
		Body:       map[string]any{"start_date": "{since}", "end_date": "{until}", "timezone": "UTC+07:00", "offer_ids": []any{101}},
		OrderField: "conversion_id", StatusField: "status", TimeField: "postback_time", TimeFormat: "local_vn",
	}}
	if err := validateGenericSync(cfg.API, true); err != nil {
		t.Fatal(err)
	}
	profile := advertiserProfile{APIURL: srv.URL, APIAuth: "header:x-api-key"}
	since := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	rows, err := fetchGenericPages(context.Background(), srv.Client(), profile, "k", cfg, since, since.AddDate(0, 0, 30), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || len(bodies) != 2 {
		t.Fatalf("rows %d calls %d", len(rows), len(bodies))
	}
	if bodies[0]["start_date"] != "2026-09-01 00:00" || bodies[0]["timezone"] != "UTC+07:00" || bodies[1]["page"] != float64(2) || bodies[0]["limit"] != float64(2) {
		t.Fatalf("body %v", bodies[0])
	}
	if ids, _ := bodies[0]["offer_ids"].([]any); len(ids) != 1 || ids[0] != float64(101) {
		t.Fatalf("offer_ids %v", bodies[0]["offer_ids"])
	}
	norm, err := normalizeGenericRowsWith(rows, cfg.API, map[string]string{"1": "approved"})
	if err != nil {
		t.Fatal(err)
	}
	if got := norm[0]["transaction_time"]; got != "2026-09-23T03:42:11.795956Z" {
		t.Fatalf("time %v", got)
	}
}

// Dinos (Scaleo) report: POST with ?api-key=, page / perPage in the query, the offer filter nested in the body,
// rows under info.transactions, added_timestamp in Vietnam time.
func TestGenericSyncScaleo(t *testing.T) {
	var body map[string]any
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("api-key") != "k" || q.Get("page") != "1" || q.Get("perPage") != "100" {
			t.Errorf("query %v", q)
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		rows := []map[string]any{{"transaction_id": "T1", "conversion_status": "approved", "added_timestamp": "2026-08-28 21:45:04", "payout": 50000, "sub_id1": "RD260147", "offer": map[string]any{"id": 277}}}
		_ = json.NewEncoder(w).Encode(map[string]any{"info": map[string]any{"transactions": rows}})
	}))
	defer srv.Close()
	cfg := partnerSyncConfig{Source: "json", Merchant: "277", API: genericSyncConfig{
		Endpoint: "/affiliate/reports/conversions", Method: "POST", RowsPath: "info.transactions",
		PageParam: "page", LimitParam: "perPage", PageSize: 100,
		Body:       map[string]any{"rangeFrom": "{since}", "filters": map[string]any{"offers": "{merchant}"}},
		OrderField: "transaction_id", StatusField: "conversion_status", PayoutField: "payout", SaleField: "amount", SaleMissingZero: true,
		TimeField: "added_timestamp", TimeFormat: "local_vn",
	}}
	if err := validateGenericSync(cfg.API, true); err != nil {
		t.Fatal(err)
	}
	profile := advertiserProfile{APIURL: srv.URL, APIAuth: "query:api-key"}
	since := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	rows, err := fetchGenericPages(context.Background(), srv.Client(), profile, "k", cfg, since, since.AddDate(0, 0, 30), false)
	if err != nil {
		t.Fatal(err)
	}
	if f, _ := body["filters"].(map[string]any); f["offers"] != "277" || body["rangeFrom"] != "2026-09-01" {
		t.Fatalf("body %v", body)
	}
	cfg.API.StatusMap = map[string]string{"approved": "approved"}
	norm, err := normalizeGenericRows(rows, cfg.API)
	if err != nil {
		t.Fatal(err)
	}
	if norm[0]["transaction_time"] != "2026-08-28T14:45:04Z" || norm[0]["commission"] != int64(50000) || norm[0]["_params"].(map[string]string)["sub_id1"] != "RD260147" {
		t.Fatalf("row %v", norm[0])
	}
}

// A partner that drops the first connections is tried again (Dinos TLS handshake timeouts, 2026-10-07).
func TestGenericSyncRetriesConnection(t *testing.T) {
	old := retryPause
	retryPause = time.Millisecond
	defer func() { retryPause = old }()
	calls := 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls < 3 {
			hj, _ := w.(http.Hijacker)
			conn, _, _ := hj.Hijack()
			conn.Close()
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
	}))
	defer srv.Close()
	cfg := partnerSyncConfig{Source: "json", API: genericSyncConfig{Endpoint: "/r", Method: "POST", Body: map[string]any{"a": "{since}"}, RowsPath: "data", OrderField: "id", StatusField: "s"}}
	profile := advertiserProfile{APIURL: srv.URL, APIAuth: "header:x-api-key"}
	since := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	if _, err := fetchGenericPages(context.Background(), srv.Client(), profile, "k", cfg, since, since, false); err != nil || calls != 3 {
		t.Fatalf("err %v calls %d", err, calls)
	}
}
