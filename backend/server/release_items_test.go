package server

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

// releaseAll switches every hạng mục on for a test server (tests run like Prod, where they start off).
func releaseAll(t *testing.T, s *Server) {
	t.Helper()
	if err := s.lite.SaveTenantSetting(context.Background(), uuid.Nil, releaseItemsKey, `{"on":["*"]}`); err != nil {
		t.Fatal(err)
	}
	featureCache.Lock()
	featureCache.at = time.Time{}
	featureCache.Unlock()
}

func TestReleaseItemsGate(t *testing.T) {
	s, _, _ := bootSignupServer(t)
	ctx := context.Background()
	featureCache.Lock()
	featureCache.at = time.Time{}
	featureCache.Unlock()
	_ = s.lite.SaveTenantSetting(ctx, uuid.Nil, releaseItemsKey, `{"on":["login_v2"]}`)
	if !s.featureOn(ctx, "login_v2") || s.featureOn(ctx, "doi_soat") {
		t.Fatal("only login_v2 should be on")
	}
	releaseAll(t, s)
	if !s.featureOn(ctx, "doi_soat") {
		t.Fatal("all should be on")
	}
}
