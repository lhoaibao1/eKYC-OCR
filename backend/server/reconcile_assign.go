package server

import (
	"fmt"
	"net/http"
	"time"

	"github.com/3rdvn/affiliate-saas/backend/internal/integration"
	platformhttp "github.com/3rdvn/affiliate-saas/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
	"github.com/google/uuid"
)

func (s *Server) canAssignReconcile(r *http.Request) bool {
	return s.dataScope(r).All && s.can(r, "reconcile.assign") && s.can(r, "reconcile.read")
}
func (s *Server) reconcilePublishers(w http.ResponseWriter, r *http.Request) {
	if !s.featureGate(w, r, "doi_soat") {
		return
	}
	if !s.canAssignReconcile(r) {
		platformhttp.WriteError(w, r, 403, "forbidden", "thiếu quyền Gán Publisher trên Đối soát")
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	codes := s.publisherCodes(ctx, tenant)
	rows, err := s.pool.Query(ctx, `SELECT id,name FROM publishers WHERE tenant_id=$1 AND status<>'disabled' ORDER BY name,id`, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id uuid.UUID
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			writeInternal(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "name": name, "code": codes[id]})
	}
	if err := rows.Err(); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, 200, out)
}
func (s *Server) assignReconcilePublisher(w http.ResponseWriter, r *http.Request) {
	if !s.featureGate(w, r, "doi_soat") {
		return
	}
	if !s.canAssignReconcile(r) {
		platformhttp.WriteError(w, r, 403, "forbidden", "thiếu quyền Gán Publisher trên Đối soát")
		return
	}
	var body struct {
		Publisher uuid.UUID   `json:"publisher_id"`
		Cases     []uuid.UUID `json:"conversion_ids"`
	}
	if err := platformhttp.Decode(r, &body); err != nil || body.Publisher == uuid.Nil || len(body.Cases) == 0 || len(body.Cases) > 500 {
		badRequest(w, r, "chọn Publisher và 1–500 case chưa gán")
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	actor, _ := platformhttp.UserID(ctx)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)
	var name string
	if err := tx.QueryRow(ctx, `SELECT name FROM publishers WHERE id=$1 AND tenant_id=$2 AND status<>'disabled'`, body.Publisher, tenant).Scan(&name); err != nil {
		badRequest(w, r, "Publisher không thuộc đơn vị hoặc đã khóa")
		return
	}
	seen := map[uuid.UUID]bool{}
	updated := 0
	for _, id := range body.Cases {
		if seen[id] {
			continue
		}
		seen[id] = true
		var locked uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT id FROM conversions WHERE id=$1 AND tenant_id=$2 FOR UPDATE`, id, tenant).Scan(&locked); err != nil {
			platformhttp.WriteError(w, r, 404, "not_found", "case không thuộc đơn vị")
			return
		}
		row, err := q.GetConversion(ctx, dbgen.GetConversionParams{ID: id, TenantID: tenant})
		if err != nil {
			writeInternal(w, r, err)
			return
		}
		if row.PublisherID.Valid {
			if uuid.UUID(row.PublisherID.Bytes) == body.Publisher {
				continue
			}
			platformhttp.WriteError(w, r, 409, "assigned", "case đã có Publisher; tải lại dữ liệu")
			return
		}
		if row.Status != "approved" {
			badRequest(w, r, "chỉ gán case đã duyệt và chưa thanh toán")
			return
		}
		var booked bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM earnings WHERE conversion_id=$1) OR EXISTS(SELECT 1 FROM ledger_entries WHERE conversion_id=$1)`, id).Scan(&booked); err != nil {
			writeInternal(w, r, err)
			return
		}
		if booked {
			badRequest(w, r, "case đã ghi sổ; cần kiểm tra trước khi gán")
			return
		}
		camp, err := s.campaignRow(ctx, tenant, row.CampaignID)
		if err != nil {
			writeInternal(w, r, err)
			return
		}
		if _, err := tx.Exec(ctx, `UPDATE conversions SET status='pending' WHERE id=$1 AND publisher_id IS NULL`, id); err != nil {
			writeInternal(w, r, err)
			return
		}
		payout := row.AdvertiserPayout
		params := map[string]string{"_assigned_by": actor.String(), "_assigned_at": time.Now().UTC().Format(time.RFC3339)}
		if _, err := s.applyOrder(ctx, q, camp, integration.Normalized{ExternalOrderID: row.ExternalOrderID, Status: "approved", SaleAmount: row.SaleAmount, AdvertiserPayout: &payout, PublisherID: body.Publisher.String(), CustomerGroup: row.CustomerGroup, Params: params}); err != nil {
			badRequest(w, r, fmt.Sprintf("không gán được case %s: %v", id, err))
			return
		}
		if row.ApprovedAt.Valid {
			if _, err := tx.Exec(ctx, `UPDATE conversions SET approved_at=$2 WHERE id=$1`, id, row.ApprovedAt.Time); err != nil {
				writeInternal(w, r, err)
				return
			}
		}
		if row.ApprovedAt.Valid && s.autoEarnings(ctx, tenant) {
			assigned, err := q.GetConversion(ctx, dbgen.GetConversionParams{ID: id, TenantID: tenant})
			if err != nil {
				writeInternal(w, r, err)
				return
			}
			want := s.orderEarnings(ctx, tenant, id, row.CampaignID, row.ProjectID, body.Publisher, row.SaleAmount, assigned.PublisherCommission, metadataParams(assigned.Metadata), row.ApprovedAt.Time)
			if _, err := syncEarnings(ctx, tx, tenant, id, body.Publisher, assigned.AdvertiserPayout, want, true); err != nil {
				writeInternal(w, r, err)
				return
			}
		}
		updated++
	}
	if err := tx.Commit(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.financeAudit(ctx, tenant, "reconcile.publisher.assign", body.Publisher.String(), map[string]any{"cases": body.Cases, "updated": updated})
	platformhttp.WriteData(w, 200, map[string]any{"updated": updated, "publisher_id": body.Publisher, "publisher": name})
}
