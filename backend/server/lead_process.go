package server

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/3rdvn/affiliate-saas/backend/internal/integration"
	platformhttp "github.com/3rdvn/affiliate-saas/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Xử lý lead (owner, 2026-10-03): someone given the permission "leads.manage" — typically a user with the role
// Advertiser, for their own projects — sets a lead's status from the unit's list (Cài đặt → Trạng thái đơn).
// The change goes through the same order rules as a partner's report (applyOrder): approving earns the member
// their commission, a finished order cannot be changed back. Who did it, when and the note are kept on the lead.

// PUT /leads/{id}/status {status, note}
func (s *Server) processLead(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "leads.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	if !s.allow(w, r, "leads", "") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Status string `json:"status"`
		Note   string `json:"note"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	ctx := r.Context()
	tenant, _ := platformhttp.TenantID(ctx)
	who, _ := platformhttp.UserID(ctx)
	code, msg, out := s.setLeadStatus(ctx, tenant, s.dataScope(r), who, id, body.Status, body.Note)
	switch {
	case code == http.StatusInternalServerError:
		writeInternal(w, r, errors.New(msg))
	case code != http.StatusOK:
		platformhttp.WriteError(w, r, code, map[int]string{http.StatusNotFound: "not_found", http.StatusBadRequest: "bad_request", http.StatusUnprocessableEntity: "invalid_transition"}[code], msg)
	default:
		platformhttp.WriteData(w, http.StatusOK, out)
	}
}

// setLeadStatus does the work of processLead for one person (their data scope) — (status code, message, result).
func (s *Server) setLeadStatus(ctx context.Context, tenant uuid.UUID, scope dataScope, who, id uuid.UUID, status, note string) (int, string, map[string]any) {
	conv, err := s.q.GetConversion(ctx, dbgen.GetConversionParams{ID: id, TenantID: tenant})
	if err != nil || !scope.Order(conv.PublisherID, conv.ProjectID) {
		return http.StatusNotFound, "lead not found", nil
	}
	base, ok := s.statusBases(ctx, tenant)[status]
	if !ok || status == "" {
		return http.StatusBadRequest, "Chọn trạng thái trong Cài đặt → Trạng thái đơn", nil
	}
	note = strings.TrimSpace(note)
	if len(note) > 500 {
		return http.StatusBadRequest, "Ghi chú tối đa 500 ký tự", nil
	}
	params := map[string]string{"_biz_status": status, "_handled_by": who.String(), "_handled_at": time.Now().UTC().Format(time.RFC3339), "_handled_note": note}
	if base != conv.Status {
		camp, err := s.campaignRow(ctx, tenant, conv.CampaignID)
		if err != nil {
			return http.StatusInternalServerError, err.Error(), nil
		}
		payout := conv.AdvertiserPayout
		in := integration.Normalized{ExternalOrderID: conv.ExternalOrderID, Status: base, SaleAmount: conv.SaleAmount, AdvertiserPayout: &payout, CustomerGroup: conv.CustomerGroup, Params: params}
		tx, err := s.pool.Begin(ctx)
		if err != nil {
			return http.StatusInternalServerError, err.Error(), nil
		}
		defer tx.Rollback(ctx)
		if _, err := s.applyOrder(ctx, s.q.WithTx(tx), camp, in); err != nil {
			msg := err.Error()
			switch {
			case errors.Is(err, errOrderConflict):
				msg = "Đơn đã duyệt / đã trả, không đổi được trạng thái này"
			case errors.Is(err, errCap):
				msg = "Chiến dịch đã đủ số đơn duyệt"
			case msg == "illegal status transition":
				msg = "Không chuyển được từ trạng thái hiện tại sang trạng thái này"
			case msg == "campaign is not accepting conversions":
				msg = "Chiến dịch đang tắt hoặc hết hạn"
			}
			return http.StatusUnprocessableEntity, msg, nil
		}
		if err := tx.Commit(ctx); err != nil {
			return http.StatusInternalServerError, err.Error(), nil
		}
	}
	if err := s.mergeDeeplinkParams(ctx, tenant, id, params); err != nil {
		return http.StatusInternalServerError, err.Error(), nil
	}
	_ = s.q.InsertTenantAudit(ctx, dbgen.InsertTenantAuditParams{
		TenantID: tenant, ActorUserID: pgUUID(who), Action: "lead.status", Target: id.String(),
		Metadata: `{"status":"` + status + `"}`, RequestID: platformhttp.RequestID(ctx),
	})
	return http.StatusOK, "", map[string]any{"id": id, "status": base, "biz_status": status}
}

// campaignRow: a campaign in the shape the order rules take.
func (s *Server) campaignRow(ctx context.Context, tenant, campaign uuid.UUID) (dbgen.GetCampaignByTokenHashRow, error) {
	var c dbgen.GetCampaignByTokenHashRow
	err := s.pool.QueryRow(ctx, `SELECT id, tenant_id, project_id, name, slug, status, destination_url, attribution, eligibility, commission, starts_at, ends_at, conversion_cap, created_at, updated_at
FROM campaigns WHERE tenant_id = $1 AND id = $2`, tenant, campaign).Scan(
		&c.ID, &c.TenantID, &c.ProjectID, &c.Name, &c.Slug, &c.Status, &c.DestinationUrl, &c.Attribution, &c.Eligibility, &c.Commission,
		&c.StartsAt, &c.EndsAt, &c.ConversionCap, &c.CreatedAt, &c.UpdatedAt)
	return c, err
}
