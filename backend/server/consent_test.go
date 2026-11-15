package server

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Consent records (Nghị định 356, owner 2026-11-15): nothing asked while the switch is off; once on, each purpose is
// asked until given, the terms again on a new text version, and a withdrawal asks again.
func TestConsent(t *testing.T) {
	l, err := openLite(filepath.Join(t.TempDir(), "consent.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{lite: l}
	consentTableOnce = sync.Once{}
	ctx := context.Background()
	uid := uuid.New()

	featureCache.Lock()
	featureCache.on, featureCache.at = []string{}, time.Now()
	featureCache.Unlock()
	if s.needConsent(ctx, uid, consentBank) {
		t.Fatal("asked while the switch is off")
	}
	featureCache.Lock()
	featureCache.on = []string{consentFeature}
	featureCache.Unlock()
	defer func() {
		featureCache.Lock()
		featureCache.at = time.Time{}
		featureCache.Unlock()
	}()
	for _, p := range []string{consentTerms, consentBiometric, consentBank} {
		if !s.needConsent(ctx, uid, p) {
			t.Fatalf("%s not asked", p)
		}
	}
	r := httptest.NewRequest("POST", "/", nil)
	r.Header.Set("User-Agent", "test-browser")
	if err := s.recordConsent(r, uid, consentTerms, "trang_dong_y"); err != nil {
		t.Fatal(err)
	}
	if err := s.recordConsent(r, uid, consentBank, "khai_ngan_hang"); err != nil {
		t.Fatal(err)
	}
	if s.needConsent(ctx, uid, consentTerms) || s.needConsent(ctx, uid, consentBank) || !s.needConsent(ctx, uid, consentBiometric) {
		t.Fatal("given consents still asked, or the missing one not")
	}
	var ua, version string
	_ = l.db.QueryRow(`SELECT user_agent, version FROM data_consent WHERE purpose = ?`, consentTerms).Scan(&ua, &version)
	if ua != "test-browser" || version != consentVersion {
		t.Fatalf("record %q %q", ua, version)
	}
	// A new version of the texts asks for the terms again (not for the bank details).
	old := consentVersion
	consentVersion = "01/01/2099"
	if !s.needConsent(ctx, uid, consentTerms) || s.needConsent(ctx, uid, consentBank) {
		t.Fatal("new version handling")
	}
	consentVersion = old
	// Withdrawn → asked again.
	_, _ = l.db.Exec(`UPDATE data_consent SET withdrawn_at = 1 WHERE purpose = ?`, consentBank)
	if !s.needConsent(ctx, uid, consentBank) {
		t.Fatal("withdrawn consent still counts")
	}
}
