package server

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Hạng mục phát hành (owner, 2026-10-30: "sẽ hiện từng hạng mục t muốn áp dụng hạng mục nào thì t áp dụng chứ k kéo
// quá hết"). A build carries every change, so each new feature has a switch: config/release-items.json lists them;
// UAT always runs with all of them on; Prod runs those turned on in the tenant setting release_items — set when the
// owner ticks them on Phát hành (scripts/promote-uat) or switches one on there later. A feature that is off is hidden
// in the app and its API answers 404.

const releaseItemsKey = "release_items"

// DoisoatApp: this process is the Đối soát app's own API (HUB_ROLE=doisoat, owner 2026-10-31: "tách" — Đối soát has
// its own build, UAT and Prod at doisoat.3rdvn.io.vn, released apart from HUB). Same code and database as HUB, but
// it runs no background job (HUB's API does those) and its features are always on: it is released as a whole.
var DoisoatApp = os.Getenv("HUB_ROLE") == "doisoat"

type releaseItem struct {
	Key     string `json:"key"`
	Title   string `json:"title"`
	Desktop string `json:"desktop"`
	Mobile  string `json:"mobile"`
}

// releaseItemsAt reads the registry of a source tree (the console reads UAT's, the API its own).
func releaseItemsAt(root string) []releaseItem {
	var out []releaseItem
	if raw, err := os.ReadFile(filepath.Join(root, "config", "release-items.json")); err == nil {
		_ = json.Unmarshal(raw, &out)
	}
	return out
}

var featureCache struct {
	sync.Mutex
	on []string
	at time.Time
}

// featuresOn: the switches on in this environment ("*" = all, on UAT).
func (s *Server) featuresOn(ctx context.Context) []string {
	if UATMode || DoisoatApp {
		return []string{"*"}
	}
	featureCache.Lock()
	defer featureCache.Unlock()
	if time.Since(featureCache.at) < 15*time.Second {
		return featureCache.on
	}
	var v struct {
		On []string `json:"on"`
	}
	if raw, _ := s.lite.TenantSetting(ctx, uuid.Nil, releaseItemsKey); raw != "" {
		_ = json.Unmarshal([]byte(raw), &v)
	}
	if v.On == nil {
		v.On = []string{}
	}
	featureCache.on, featureCache.at = v.On, time.Now()
	return v.On
}

func (s *Server) featureOn(ctx context.Context, key string) bool {
	on := s.featuresOn(ctx)
	return slices.Contains(on, "*") || slices.Contains(on, key)
}

// AdminPeopleSyncEnabled controls the HUB receiver in the release console.
func (s *Server) AdminPeopleSyncEnabled(ctx context.Context) bool {
	return s.featureOn(ctx, "dong_bo_nhan_su_admin")
}

// featureGate answers 404 for a switched-off feature.
func (s *Server) featureGate(w http.ResponseWriter, r *http.Request, key string) bool {
	if s.featureOn(r.Context(), key) {
		return true
	}
	platformhttp.WriteError(w, r, http.StatusNotFound, "not_released", "tính năng chưa mở trên bản này")
	return false
}

// GET /features — public: which switches are on (the web app hides what is off).
func (s *Server) getFeatures(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"on": s.featuresOn(r.Context())})
}
