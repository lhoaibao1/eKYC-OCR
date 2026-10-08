package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

// A row repeated on the next page (new orders shifted the pages) is kept once instead of failing the round, and a
// 429 is waited out and asked again.
func TestAccesstradePagesRepeatAndRateLimit(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 2 { // first try of page 2: rate limited
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		row := func(id string) map[string]any {
			return map[string]any{"conversion_id": id, "transaction_id": "T" + id, "merchant": "m", "status": 1}
		}
		var data []map[string]any
		if offset == 0 {
			for i := 0; i < 100; i++ {
				data = append(data, row(strconv.Itoa(i)))
			}
		} else {
			data = []map[string]any{row("99"), row("100")} // "99" again: the pages moved
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"total": 102, "data": data})
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	rows, err := fetchAccesstradeWithClient(ctx, srv.Client(), srv.URL, "k", "m", time.Now().Add(-time.Hour), time.Now(), time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 101 {
		t.Fatalf("rows %d, want 101 distinct", len(rows))
	}
	if calls != 3 {
		t.Fatalf("calls %d, want 3 (one retry after 429)", calls)
	}
}
