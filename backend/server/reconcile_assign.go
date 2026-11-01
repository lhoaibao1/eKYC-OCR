package server

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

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
		Reason    string      `json:"reason"` // required to move a case that already has a Publisher
	}
	if err := platformhttp.Decode(r, &body); err != nil || body.Publisher == uuid.Nil || len(body.Cases) == 0 || len(body.Cases) > 500 {
		badRequest(w, r, "chọn Publisher và 1–500 case")
		return
	}
	reason := strings.TrimSpace(body.Reason)
	if utf8.RuneCountInString(reason) > 500 {
		badRequest(w, r, "lý do tối đa 500 ký tự")
		return
	}
	ctx := r.Context()
	s.ensureCaseAssignments(ctx)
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
			from := uuid.UUID(row.PublisherID.Bytes)
			if from == body.Publisher {
				continue
			}
			// Gán lại (owner, 2026-11-01: "đơn bị trỏ sai với gán sai cho pub là khỏi có cơ hội gán lại luôn à? và
			// cũng không có lịch sử gán"): a case on the wrong Publisher moves with a reason, unless their commission
			// on it was already paid out; the commissions follow the new Publisher and the move is kept.
			if reason == "" {
				badRequest(w, r, "case đã có Publisher: ghi lý do gán lại")
				return
			}
			if row.Status != "approved" && row.Status != "paid" {
				badRequest(w, r, "chỉ gán lại case đã duyệt")
				return
			}
			var settled bool
			_ = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM earnings WHERE conversion_id=$1 AND status='settled')`, id).Scan(&settled)
			if settled {
				badRequest(w, r, "case "+row.ExternalOrderID+" đã chi hoa hồng, không gán lại được")
				return
			}
			if _, err := tx.Exec(ctx, `UPDATE conversions SET publisher_id=$2, updated_at=now() WHERE id=$1`, id, body.Publisher); err != nil {
				writeInternal(w, r, err)
				return
			}
			if row.ApprovedAt.Valid && s.autoEarnings(ctx, tenant) {
				want := s.orderEarnings(ctx, tenant, id, row.CampaignID, row.ProjectID, body.Publisher, row.SaleAmount, row.PublisherCommission, metadataParams(row.Metadata), row.ApprovedAt.Time)
				if _, err := syncEarnings(ctx, tx, tenant, id, body.Publisher, row.AdvertiserPayout, want, false); err != nil {
					writeInternal(w, r, err)
					return
				}
			}
			if _, err := tx.Exec(ctx, `INSERT INTO conversion_assignments (tenant_id, conversion_id, from_publisher, to_publisher, reason, assigned_by) VALUES ($1,$2,$3,$4,$5,$6)`,
				tenant, id, from, body.Publisher, reason, pgUUID(actor)); err != nil {
				writeInternal(w, r, err)
				return
			}
			updated++
			continue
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
		if _, err := tx.Exec(ctx, `INSERT INTO conversion_assignments (tenant_id, conversion_id, from_publisher, to_publisher, reason, assigned_by) VALUES ($1,$2,NULL,$3,$4,$5)`,
			tenant, id, body.Publisher, reason, pgUUID(actor)); err != nil {
			writeInternal(w, r, err)
			return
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

// conversion_assignments: every time a case was given a Publisher, or moved to another one, by whom and why.
func (s *Server) ensureCaseAssignments(ctx context.Context) {
	if _, err := s.pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS conversion_assignments (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  conversion_id uuid NOT NULL REFERENCES conversions(id) ON DELETE CASCADE, from_publisher uuid, to_publisher uuid NOT NULL,
  reason text NOT NULL DEFAULT '', assigned_by uuid, assigned_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		s.log.Warn("case assignments schema", "err", err)
	}
	_, _ = s.pool.Exec(ctx, `CREATE INDEX IF NOT EXISTS conversion_assignments_case_idx ON conversion_assignments (conversion_id, assigned_at)`)
}

// GET /reconcile/cases/{id}/assignments — Lịch sử gán Publisher of a case, oldest first.
func (s *Server) caseAssignments(w http.ResponseWriter, r *http.Request) {
	if !s.featureGate(w, r, "doi_soat") || !s.allow(w, r, "finance", "reconcile.read") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx := r.Context()
	s.ensureCaseAssignments(ctx)
	tenant := s.tenantOf(r)
	codes := s.publisherCodes(ctx, tenant)
	rows, err := s.pool.Query(ctx, `SELECT a.assigned_at, a.from_publisher, COALESCE(pf.name,''), a.to_publisher, COALESCE(pt.name,''), a.reason, COALESCE(NULLIF(u.display_name,''), u.email, '')
FROM conversion_assignments a LEFT JOIN publishers pf ON pf.id = a.from_publisher LEFT JOIN publishers pt ON pt.id = a.to_publisher LEFT JOIN users u ON u.id = a.assigned_by
WHERE a.tenant_id = $1 AND a.conversion_id = $2 ORDER BY a.assigned_at`, tenant, id)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var at time.Time
		var from *uuid.UUID
		var to uuid.UUID
		var fromName, toName, why, by string
		if rows.Scan(&at, &from, &fromName, &to, &toName, &why, &by) != nil {
			continue
		}
		item := map[string]any{"at": at, "to": toName, "to_code": codes[to], "reason": why, "by": by, "from": "", "from_code": ""}
		if from != nil {
			item["from"], item["from_code"] = fromName, codes[*from]
		}
		out = append(out, item)
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}
