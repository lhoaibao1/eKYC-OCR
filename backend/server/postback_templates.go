package server

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"net/http"
)

//go:embed templates/accesstrade-postback.json
var accesstradePostbackCatalog string

// Macro lists partners sent (owner, 2026-10-01), with a suggested filling of the core postback fields.
//
//go:embed templates/dinos-postback.json
var dinosPostbackCatalog string

//go:embed templates/permate-postback.json
var permatePostbackCatalog string

var postbackCatalogs = map[string]string{"dinos": dinosPostbackCatalog, "permate": permatePostbackCatalog}

// getPostbackCatalog: GET /postback-templates/{source} — accesstrade (saved copy), dinos, permate.
func (s *Server) getPostbackCatalog(w http.ResponseWriter, r *http.Request) {
	src := chi.URLParam(r, "source")
	if src == "accesstrade" {
		s.getAccesstradePostbackCatalog(w, r)
		return
	}
	if !s.allow(w, r, "projects", "projects.read") {
		return
	}
	raw, ok := postbackCatalogs[src]
	if !ok {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "unknown catalogue")
		return
	}
	platformhttp.WriteData(w, http.StatusOK, json.RawMessage(raw))
}

const accesstradeCatalogSetting = "postback_macro_catalog:accesstrade"

// Install-wide reference data lives in SQLite. Existing saved catalogues are
// preserved; project integration mappings and live postback tokens are untouched.
func ensurePostbackCatalog(ctx context.Context, lite *liteDB) error {
	if err := lite.ensureTenantSetting(ctx); err != nil {
		return err
	}
	_, err := lite.db.ExecContext(ctx, `INSERT OR IGNORE INTO tenant_setting(tenant_id,key,value) VALUES(?,?,?)`, uuid.Nil.String(), accesstradeCatalogSetting, accesstradePostbackCatalog)
	return err
}
func (s *Server) getAccesstradePostbackCatalog(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "projects", "projects.read") {
		return
	}
	raw, err := s.lite.TenantSetting(r.Context(), uuid.Nil, accesstradeCatalogSetting)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	var catalog map[string]any
	if json.Unmarshal([]byte(raw), &catalog) != nil {
		writeInternal(w, r, errors.New("invalid saved postback macro catalogue"))
		return
	}
	// AT's postback has no sub parameters, so it cannot return our click id; orders reach their Publisher through
	// the API sync (member code in sub1). Status and reconciliation travel together as {status}_{is_confirmed}.
	catalog["suggest"] = map[string]any{
		"fields": map[string]string{"external_order_id": "{transaction_id}", "status": "{status}_{is_confirmed}", "sale_amount": "{product_price}", "advertiser_payout": "{reward}"},
		"status": map[string]string{},
	}
	if _, ok := catalog["note"]; !ok {
		catalog["note"] = "Trạng thái gửi dạng {status}_{is_confirmed}: 1_1 = đã duyệt (đã đối soát), 1_0 = tạm giữ, 0 = chờ, 2 = từ chối — đã map sẵn. Postback ACCESSTRADE không trả sub, nên đơn được gán Publisher qua Đồng bộ API (mã thành viên ở sub1)."
	}
	platformhttp.WriteData(w, http.StatusOK, catalog)
}
