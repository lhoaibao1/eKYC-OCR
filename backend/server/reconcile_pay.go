package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Ghi nhận thanh toán của đối tác (owner, 2026-10-30, on doisoat.3rdvn.io.vn: "t sẽ làm thanh toán bao nhiêu và còn
// bao nhiêu"): the admin enters what a partner paid, for one case or many at once; each case's remaining is what the
// partner owes (advertiser_payout) minus what was entered. Postgres partner_payments (migrations/0019). The HUB's
// Đối soát only shows it.

var partnerPaymentsOnce sync.Once

func (s *Server) ensurePartnerPayments(ctx context.Context) {
	partnerPaymentsOnce.Do(func() {
		for _, q := range []string{
			`CREATE TABLE IF NOT EXISTS partner_payments (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  conversion_id uuid NOT NULL REFERENCES conversions(id) ON DELETE CASCADE,
  amount bigint NOT NULL CHECK (amount > 0),
  paid_on date NOT NULL,
  note text NOT NULL DEFAULT '',
  created_by uuid,
  created_at timestamptz NOT NULL DEFAULT now())`,
			`CREATE INDEX IF NOT EXISTS partner_payments_conversion_idx ON partner_payments (tenant_id, conversion_id)`,
		} {
			if _, err := s.pool.Exec(ctx, q); err != nil {
				s.log.Warn("partner_payments", "err", err)
			}
		}
	})
}

func (s *Server) canRecordPartnerPay(r *http.Request) bool {
	return s.dataScope(r).All && (s.can(r, "payments.manage") || s.can(r, "settings.manage"))
}

// POST /tenant/reconcile/payments {paid_on: "2026-10-30", note, items: [{conversion_id, amount}]}
func (s *Server) recordPartnerPayments(w http.ResponseWriter, r *http.Request) {
	if !s.featureGate(w, r, "doi_soat_ketoan") {
		return
	}
	if !s.canRecordPartnerPay(r) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "chỉ admin ghi nhận thanh toán")
		return
	}
	var body struct {
		PaidOn string `json:"paid_on"`
		Note   string `json:"note"`
		Items  []struct {
			ConversionID uuid.UUID `json:"conversion_id"`
			Amount       int64     `json:"amount"`
		} `json:"items"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	day, err := time.ParseInLocation("2006-01-02", body.PaidOn, vnZone)
	if err != nil || day.After(time.Now().In(vnZone)) {
		badRequest(w, r, "ngày thanh toán không hợp lệ (không được ở tương lai)")
		return
	}
	note := strings.TrimSpace(body.Note)
	if utf8.RuneCountInString(note) > 300 {
		badRequest(w, r, "ghi chú tối đa 300 ký tự")
		return
	}
	if len(body.Items) == 0 || len(body.Items) > 1000 {
		badRequest(w, r, "chọn từ 1 đến 1000 case")
		return
	}
	ctx := r.Context()
	s.ensurePartnerPayments(ctx)
	tenant := s.tenantOf(r)
	actor, _ := platformhttp.UserID(ctx)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	var total int64
	for _, it := range body.Items {
		if it.Amount <= 0 {
			badRequest(w, r, "số tiền phải lớn hơn 0")
			return
		}
		var owed, got int64
		var status, order string
		err := tx.QueryRow(ctx, `SELECT COALESCE(c.advertiser_payout, 0), c.status, COALESCE(c.external_order_id, ''),
  (SELECT COALESCE(sum(amount), 0) FROM partner_payments WHERE conversion_id = c.id)::bigint
FROM conversions c WHERE c.tenant_id = $1 AND c.id = $2 AND c.status IN ('approved', 'paid') FOR UPDATE`, tenant, it.ConversionID).Scan(&owed, &status, &order, &got)
		if err != nil {
			badRequest(w, r, "có case không còn ở trạng thái đã duyệt / đã giải ngân, tải lại trang")
			return
		}
		if status == "paid" {
			got = max(got, owed)
		}
		if it.Amount > max(int64(0), owed-got) {
			badRequest(w, r, "case "+order+": số trả vượt số còn lại ("+groupThousands(max(int64(0), owed-got))+" đ"+")")
			return
		}
		if _, err := tx.Exec(ctx, `INSERT INTO partner_payments (tenant_id, conversion_id, amount, paid_on, note, created_by) VALUES ($1,$2,$3,$4,$5,$6)`,
			tenant, it.ConversionID, it.Amount, day, note, pgUUID(actor)); err != nil {
			writeInternal(w, r, err)
			return
		}
		total += it.Amount
	}
	if err := tx.Commit(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	meta, _ := json.Marshal(map[string]any{"cases": len(body.Items), "amount": total, "paid_on": body.PaidOn})
	_ = s.q.InsertTenantAudit(ctx, dbgen.InsertTenantAuditParams{
		TenantID: tenant, ActorUserID: pgUUID(actor), Action: "partner_payment.record", Target: body.PaidOn,
		Metadata: string(meta), RequestID: platformhttp.RequestID(ctx),
	})
	platformhttp.WriteData(w, http.StatusCreated, map[string]any{"cases": len(body.Items), "amount": total})
}

// GET /tenant/reconcile/payments — the latest payments entered (newest first).
func (s *Server) listPartnerPayments(w http.ResponseWriter, r *http.Request) {
	if !s.featureGate(w, r, "doi_soat_ketoan") {
		return
	}
	if !s.canRecordPartnerPay(r) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "chỉ admin xem lịch sử thanh toán")
		return
	}
	ctx := r.Context()
	s.ensurePartnerPayments(ctx)
	names, _ := s.memberNames(ctx, s.tenantOf(r))
	rows, err := s.pool.Query(ctx, `
SELECT pp.id, pp.conversion_id, COALESCE(c.external_order_id, ''), upper(cp.slug), COALESCE(a.name, ''), pp.amount, pp.paid_on, pp.note, pp.created_at,
  COALESCE((SELECT tu.id FROM tenant_users tu WHERE tu.tenant_id = pp.tenant_id AND tu.user_id = pp.created_by), '00000000-0000-0000-0000-000000000000'::uuid)
FROM partner_payments pp
JOIN conversions c ON c.id = pp.conversion_id
JOIN campaigns cp ON cp.id = c.campaign_id
JOIN projects pr ON pr.id = c.project_id
LEFT JOIN advertisers a ON a.id = pr.advertiser_id
WHERE pp.tenant_id = $1 ORDER BY pp.created_at DESC LIMIT 2000`, s.tenantOf(r))
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, conv, by uuid.UUID
		var order, code, partner, note string
		var amount int64
		var paidOn, at time.Time
		if err := rows.Scan(&id, &conv, &order, &code, &partner, &amount, &paidOn, &note, &at, &by); err != nil {
			writeInternal(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "conversion_id": conv, "order": order, "campaign_code": code, "partner": partner,
			"amount": amount, "paid_on": paidOn.Format("2006-01-02"), "note": note, "created_at": at, "by": names[by].Name})
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

// DELETE /tenant/reconcile/payments/{id} — undo a payment entered by mistake.
func (s *Server) deletePartnerPayment(w http.ResponseWriter, r *http.Request) {
	if !s.featureGate(w, r, "doi_soat_ketoan") {
		return
	}
	if !s.canRecordPartnerPay(r) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "chỉ admin sửa thanh toán")
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx := r.Context()
	s.ensurePartnerPayments(ctx)
	tenant := s.tenantOf(r)
	var amount int64
	if err := s.pool.QueryRow(ctx, `DELETE FROM partner_payments WHERE tenant_id = $1 AND id = $2 RETURNING amount`, tenant, id).Scan(&amount); err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "không còn khoản thanh toán này")
		return
	}
	actor, _ := platformhttp.UserID(ctx)
	meta, _ := json.Marshal(map[string]any{"amount": amount})
	_ = s.q.InsertTenantAudit(ctx, dbgen.InsertTenantAuditParams{
		TenantID: tenant, ActorUserID: pgUUID(actor), Action: "partner_payment.delete", Target: id.String(),
		Metadata: string(meta), RequestID: platformhttp.RequestID(ctx),
	})
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"deleted": id})
}
