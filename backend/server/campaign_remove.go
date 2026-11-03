package server

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Turning a campaign off and deleting it (owner, 2026-10-01). Off = status paused / ended (links stop, postbacks
// are refused, data stays). Delete only while nothing money-related exists: a campaign that has clicks or orders
// keeps its history and can only be turned off.

// setCampaignStatus: POST /campaigns/{id}/status {status}
func (s *Server) setCampaignStatus(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "campaigns", "campaigns.manage") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Status string `json:"status"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	switch body.Status {
	case "active", "paused", "ended", "draft":
	default:
		badRequest(w, r, "invalid campaign status")
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	tag, err := s.pool.Exec(r.Context(), `UPDATE campaigns SET status = $3, updated_at = now() WHERE id = $1 AND tenant_id = $2`, id, tenantID, body.Status)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "campaign not found")
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"id": id, "status": body.Status})
}

// campaignHasMoney: clicks or conversions exist, so the campaign must stay.
func (s *Server) campaignHasMoney(ctx context.Context, tenant, campaign uuid.UUID) (bool, error) {
	var has bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM clicks WHERE tenant_id = $1 AND campaign_id = $2) OR EXISTS (SELECT 1 FROM conversions WHERE tenant_id = $1 AND campaign_id = $2)`, tenant, campaign).Scan(&has)
	return has, err
}

// deleteProject: DELETE /projects/{id} — the project and its campaigns, when none has clicks or orders.
func (s *Server) deleteProject(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "projects", "projects.manage") || !s.can(r, "campaigns.manage") {
		if !s.can(r, "campaigns.manage") {
			platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		}
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx := r.Context()
	tenantID, _ := platformhttp.TenantID(ctx)
	rows, err := s.pool.Query(ctx, `SELECT id FROM campaigns WHERE tenant_id = $1 AND project_id = $2`, tenantID, id)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	var camps []uuid.UUID
	for rows.Next() {
		var c uuid.UUID
		if rows.Scan(&c) == nil {
			camps = append(camps, c)
		}
	}
	rows.Close()
	for _, c := range camps {
		has, err := s.campaignHasMoney(ctx, tenantID, c)
		if err != nil {
			writeInternal(w, r, err)
			return
		}
		if has {
			platformhttp.WriteError(w, r, http.StatusConflict, "has_data", "Chiến dịch đã có click hoặc đơn nên không xóa được (giữ lịch sử tiền). Hãy tắt chiến dịch thay vì xóa.")
			return
		}
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	for _, q := range []string{
		`DELETE FROM postback_events WHERE tenant_id = $1 AND campaign_id IN (SELECT id FROM campaigns WHERE tenant_id = $1 AND project_id = $2)`,
		`DELETE FROM campaigns WHERE tenant_id = $1 AND project_id = $2`,
		`DELETE FROM projects WHERE tenant_id = $1 AND id = $2`,
	} {
		if _, err := tx.Exec(ctx, q, tenantID, id); err != nil {
			writeInternal(w, r, err)
			return
		}
	}
	if err := tx.Commit(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	// Content and config kept in SQLite for these campaigns.
	for _, c := range camps {
		for _, q := range []string{`DELETE FROM campaign_offer WHERE campaign_id = ?`, `DELETE FROM campaign_content WHERE campaign_id = ?`, `DELETE FROM tracking_link WHERE campaign_id = ?`} {
			_, _ = s.lite.db.ExecContext(ctx, q, c.String())
		}
		for _, k := range []string{campaignFieldMapSetting(c), postbackTokenSetting(c)} {
			_, _ = s.lite.db.ExecContext(ctx, `DELETE FROM tenant_setting WHERE tenant_id = ? AND key = ?`, tenantID.String(), k)
		}
	}
	_ = s.auditTenant(r, "project.delete", id.String())
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"id": id, "deleted": true})
}
