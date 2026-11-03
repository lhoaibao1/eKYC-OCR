package server

import (
	"encoding/json"
	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	"github.com/google/uuid"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEmberPersonaAddressesNameAndKnownGender(t *testing.T) {
	for _, tc := range []struct{ name, gender, mode, want string }{{"LƯƠNG, HOÀI BẢO", "Nam", "auto", "anh Bảo"}, {"Nguyễn Ngọc Lan", "Nữ", "auto", "chị Lan"}, {"Hoài Bảo", "", "auto", "Bảo"}, {"Hoài Bảo", "Nam", "name", "Bảo"}, {"Lan", "Nữ", "anh", "anh Lan"}, {"", "", "auto", "bạn"}, {"profile@example.test", "", "auto", "bạn"}} {
		got := emberPersonaFor(tc.name, tc.gender, tc.mode)
		if got.Address != tc.want {
			t.Fatalf("%q/%q/%q -> %q", tc.name, tc.gender, tc.mode, got.Address)
		}
		if strings.Contains(got.Greeting, "anh/chị") || strings.Contains(got.Greeting, "anh hoặc chị") {
			t.Fatal(got.Greeting)
		}
	}
}
func TestEmberPersonaReadsOnlyCurrentUserAndTenant(t *testing.T) {
	s := aiTestStore(t)
	tenant, member, user, other := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	if err := s.lite.ensureAccount(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []struct {
		query string
		args  []any
	}{
		{`CREATE TABLE kyc_request(user_id TEXT PRIMARY KEY,tenant_id TEXT,gender TEXT,id_number TEXT)`, nil},
		{`INSERT INTO user_profiles(user_id,display_name,bank_account_number) VALUES(?,?,?)`, []any{user.String(), "Hoài Bảo", "PRIVATE-BANK"}},
		{`INSERT INTO kyc_request VALUES(?,?,?,?)`, []any{user.String(), tenant.String(), "Nam", "PRIVATE-ID"}},
	} {
		if _, err := s.lite.db.Exec(stmt.query, stmt.args...); err != nil {
			t.Fatal(err)
		}
	}
	r := aiTestRequest(tenant, member, "/")
	r = r.WithContext(platformhttp.WithUser(r.Context(), user))
	got := s.aiPersona(r)
	if got.Address != "anh Bảo" {
		t.Fatal(got)
	}
	raw, _ := json.Marshal(got)
	if strings.Contains(string(raw), "PRIVATE") {
		t.Fatal("sensitive profile fields leaked")
	}
	stranger := r.WithContext(platformhttp.WithUser(r.Context(), other))
	if s.aiPersona(stranger).Name != "" || s.aiPersona(stranger).Gender != "unknown" {
		t.Fatal("another user's identity exposed")
	}
	cross := aiTestRequest(uuid.New(), member, "/")
	cross = cross.WithContext(platformhttp.WithUser(cross.Context(), user))
	if s.aiPersona(cross).Gender != "male" {
		t.Fatal("own global account identity lost when selecting another tenant")
	}
	r.Method = "PUT"
	r.Body = io.NopCloser(strings.NewReader(`{"address_mode":"chi","user_id":"` + other.String() + `"}`))
	w := httptest.NewRecorder()
	s.putAIPersona(w, r)
	// Unknown actor fields can either be rejected by Decode or ignored; they must never retarget the write.
	if w.Code != 200 && w.Code != 400 {
		t.Fatal(w.Code, w.Body.String())
	}
	var count int
	_ = s.lite.db.QueryRow(`SELECT count(*) FROM ai_persona_pref WHERE user_id=?`, other.String()).Scan(&count)
	if count != 0 {
		t.Fatal("preference changed for another actor")
	}
	r.Body = io.NopCloser(strings.NewReader(`{"address_mode":"chi"}`))
	w = httptest.NewRecorder()
	s.putAIPersona(w, r)
	if w.Code != 200 || s.aiPersona(r).Address != "chị Bảo" {
		t.Fatal(w.Code, w.Body.String())
	}
	if s.aiPersona(r).Gender != "male" {
		t.Fatal("address preference modified profile gender")
	}
}
