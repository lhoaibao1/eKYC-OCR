package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// owner, 2026-11-07: personal table columns — saved per person + unit, never seen by anyone else.

func myColsServer(t *testing.T) *Server {
	t.Helper()
	l, err := openLite(filepath.Join(t.TempDir(), "cols.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.db.Close() })
	return &Server{lite: l}
}

func myColsCall(s *Server, h http.HandlerFunc, method, table, body string, user, tenant uuid.UUID) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "/api/v1/tenant/my-columns/"+table, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	rc := chi.NewRouteContext()
	rc.URLParams.Add("table", table)
	ctx := context.WithValue(r.Context(), chi.RouteCtxKey, rc)
	ctx = platformhttp.WithTenant(platformhttp.WithUser(ctx, user), tenant, uuid.New())
	w := httptest.NewRecorder()
	h(w, r.WithContext(ctx))
	return w
}

func myColsGet(t *testing.T, s *Server, user, tenant uuid.UUID) map[string]myColumnsChoice {
	t.Helper()
	w := myColsCall(s, s.getMyColumns, http.MethodGet, "", "", user, tenant)
	if w.Code != http.StatusOK {
		t.Fatalf("get: %d %s", w.Code, w.Body)
	}
	var out struct {
		Data map[string]myColumnsChoice `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out.Data
}

func TestMyColumnsRoundTripAndIsolation(t *testing.T) {
	s := myColsServer(t)
	user, other, tenant := uuid.New(), uuid.New(), uuid.New()
	w := myColsCall(s, s.putMyColumns, http.MethodPut, "ds.cases",
		`{"order":["b","a","a","lead.phone","bad:key"],"hidden":["c","has space","c"]}`, user, tenant)
	if w.Code != http.StatusOK {
		t.Fatalf("put: %d %s", w.Code, w.Body)
	}
	got := myColsGet(t, s, user, tenant)["ds.cases"]
	if strings.Join(got.Order, ",") != "b,a,lead.phone" || strings.Join(got.Hidden, ",") != "c" || got.UpdatedAt == 0 {
		t.Fatalf("round trip: %+v", got)
	}
	// Upsert replaces.
	myColsCall(s, s.putMyColumns, http.MethodPut, "ds.cases", `{"order":["a"],"hidden":[]}`, user, tenant)
	if got := myColsGet(t, s, user, tenant)["ds.cases"]; strings.Join(got.Order, ",") != "a" || len(got.Hidden) != 0 {
		t.Fatalf("upsert: %+v", got)
	}
	if len(myColsGet(t, s, other, tenant)) != 0 {
		t.Fatal("another person sees my columns")
	}
	if len(myColsGet(t, s, user, uuid.New())) != 0 {
		t.Fatal("another unit sees my columns")
	}
	if w := myColsCall(s, s.deleteMyColumns, http.MethodDelete, "ds.cases", "", user, tenant); w.Code != http.StatusOK {
		t.Fatalf("delete: %d", w.Code)
	}
	if len(myColsGet(t, s, user, tenant)) != 0 {
		t.Fatal("delete left a row")
	}
}

func TestMyColumnsBadTableKey(t *testing.T) {
	s := myColsServer(t)
	for _, table := range []string{"Bad", "a:b", "-x", strings.Repeat("a", 81)} {
		if w := myColsCall(s, s.putMyColumns, http.MethodPut, table, `{"order":[],"hidden":[]}`, uuid.New(), uuid.New()); w.Code != http.StatusBadRequest {
			t.Fatalf("table %q: %d", table, w.Code)
		}
	}
}

func TestMyColumnsKeyCapAndEnsureTwice(t *testing.T) {
	s := myColsServer(t)
	ctx := context.Background()
	if err := s.lite.ensureMyColumns(ctx); err != nil {
		t.Fatal(err)
	}
	myColumnsReady.Delete(s.lite.db)
	if err := s.lite.ensureMyColumns(ctx); err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 100)
	for i := range keys {
		keys[i] = "k" + strings.Repeat("x", i%50) + string(rune('a'+i%26)) + string(rune('a'+i/26))
	}
	b, _ := json.Marshal(map[string][]string{"order": keys, "hidden": keys})
	user, tenant := uuid.New(), uuid.New()
	if w := myColsCall(s, s.putMyColumns, http.MethodPut, "ds.orders", string(b), user, tenant); w.Code != http.StatusOK {
		t.Fatalf("put: %d %s", w.Code, w.Body)
	}
	got := myColsGet(t, s, user, tenant)["ds.orders"]
	if len(got.Order) != myColumnsMaxKeys || len(got.Hidden) != myColumnsMaxKeys {
		t.Fatalf("cap: %d %d", len(got.Order), len(got.Hidden))
	}
}
