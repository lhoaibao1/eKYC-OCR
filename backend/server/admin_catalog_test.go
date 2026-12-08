package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// With admin_catalog on (UAT = every item on) HUB refuses what Admin owns; off (Prod before the owner ticks it) the
// handler runs as before.
func TestAdminOwnedGate(t *testing.T) {
	s := &Server{}
	ran := false
	h := s.adminOwned(func(w http.ResponseWriter, r *http.Request) { ran = true; w.WriteHeader(http.StatusOK) })

	old := UATMode
	defer func() { UATMode = old }()
	UATMode = true
	w := httptest.NewRecorder()
	h(w, httptest.NewRequest(http.MethodPost, "/api/v1/campaigns", nil))
	if ran || w.Code != http.StatusConflict {
		t.Fatalf("on: ran=%v code=%d, want refused 409", ran, w.Code)
	}
}
