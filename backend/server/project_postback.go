package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Project = the campaign's configuration home (owner, 2026-10-01): its page edits the campaign, builds the
// postback link with the partner's macros, maps partner statuses, and maps lead macros to report fields.
// The postback token is kept sealed (SQLite) so the link can be shown again; only its hash authenticates.

func postbackTokenSetting(campaign uuid.UUID) string { return "postback_token:" + campaign.String() }

func (s *Server) keepPostbackToken(ctx context.Context, tenant, campaign uuid.UUID, token string) {
	if blob, err := s.sealSecret([]byte(token)); err == nil {
		_ = s.lite.SaveTenantSetting(ctx, tenant, postbackTokenSetting(campaign), base64.StdEncoding.EncodeToString(blob))
	}
}

func (s *Server) keptPostbackToken(ctx context.Context, tenant, campaign uuid.UUID) string {
	raw, _ := s.lite.TenantSetting(ctx, tenant, postbackTokenSetting(campaign))
	blob, err := base64.StdEncoding.DecodeString(raw)
	if raw == "" || err != nil {
		return ""
	}
	tok, err := s.openSecret(blob)
	if err != nil {
		return ""
	}
	return string(tok)
}

// getPostbackLink: GET /campaigns/{id}/postback-link — the saved token (empty for campaigns made before it was kept).
func (s *Server) getPostbackLink(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "postback", "postback.manage") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	if _, err := s.q.GetCampaign(r.Context(), dbgen.GetCampaignParams{ID: id, TenantID: tenantID}); isNotFound(err) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "campaign not found")
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"token": s.keptPostbackToken(r.Context(), tenantID, id), "base": s.domainBases(r)["postback"]})
}

// getIntegration: GET /projects/{id}/integration — partner field names and status values.
func (s *Server) getIntegration(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "projects", "projects.read") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	if _, err := s.q.GetProject(r.Context(), dbgen.GetProjectParams{ID: id, TenantID: tenantID}); err != nil {
		if isNotFound(err) {
			platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "project not found")
		} else {
			writeInternal(w, r, err)
		}
		return
	}
	parameters, err := s.postbackParameters(r.Context(), tenantID, id)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	partner := s.projectPartner(r.Context(), tenantID, id)
	out := map[string]any{"fields": map[string]string{}, "status": map[string]string{}, "parameters": parameters,
		"partner": partner, "partner_label": partnerLabels[partner], "builtin_status": partnerStatusDefaults[partner]}
	if row, err := s.q.GetIntegration(r.Context(), dbgen.GetIntegrationParams{ProjectID: id, TenantID: tenantID}); err == nil {
		var f, st map[string]string
		if json.Unmarshal([]byte(strings.TrimSpace(row.FieldMap)), &f) == nil && f != nil {
			out["fields"] = f
		}
		if json.Unmarshal([]byte(strings.TrimSpace(row.StatusMap)), &st) == nil && st != nil {
			out["status"] = st
		}
	}
	if f := s.projectConfigOK(r.Context(), tenantID, id); f != nil {
		fields := map[string]string{}
		if f.Postback != nil {
			for k, v := range f.Postback.Fields {
				fields[k] = v
			}
		}
		out["fields"], out["file"] = fields, f.file
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}
