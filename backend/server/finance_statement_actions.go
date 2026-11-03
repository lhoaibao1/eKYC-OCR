package server

import (
	"context"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Two actions on a reconciliation statement (owner, 2026-10-31: "Đối soát đã chốt r muốn sửa thì sao. tại sao đối
// soát đã chốt mà tiền về thì lại k có mà phải nhập tay là sao? chỉ cần nhập mã tt là được chứ").

// POST /tenant/finance/statements/{id}/unlock {reason} — a locked statement goes back to "confirmed" so it can be
// corrected; the reason is required and kept in the audit log. Money already received stays where it is.
func (s *Server) unlockStatement(w http.ResponseWriter, r *http.Request) {
	if !s.financeGate(w, r) {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	reason := strings.TrimSpace(body.Reason)
	if reason == "" || utf8.RuneCountInString(reason) > 500 {
		badRequest(w, r, "ghi lý do mở chốt (tối đa 500 ký tự)")
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	tag, err := s.pool.Exec(ctx, `UPDATE finance_statements SET status = 'confirmed', locked_at = NULL, updated_at = now() WHERE tenant_id = $1 AND id = $2 AND status = 'locked'`, tenant, id)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		badRequest(w, r, "biên bản không ở trạng thái đã chốt, tải lại trang")
		return
	}
	s.holdStatementRest(ctx, tenant, id)
	s.financeAudit(ctx, tenant, "finance.statement.unlock", id.String(), map[string]any{"reason": reason})
	s.dsNotify(tenant, s.dsFinanceTeam(ctx, tenant), "statement_unlock", "Biên bản được mở chốt", reason, "bien-ban")
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"id": id, "status": "confirmed"})
}

// POST /tenant/finance/statements/{id}/receive {bank_ref, received_on?} — the partner paid this statement: a receipt
// for what is still open on it (VAT included, as confirmed) is recorded and spread over the statement's own cases. Only the bank
// reference is typed; the day defaults to today.
func (s *Server) receiveStatement(w http.ResponseWriter, r *http.Request) {
	if !s.financeGate(w, r) {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		BankRef    string `json:"bank_ref"`
		ReceivedOn string `json:"received_on"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	ref := strings.TrimSpace(body.BankRef)
	if ref == "" || utf8.RuneCountInString(ref) > 80 {
		badRequest(w, r, "nhập mã thanh toán (tối đa 80 ký tự)")
		return
	}
	day := time.Now().In(vnZone)
	day = time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, vnZone)
	if body.ReceivedOn != "" {
		d, err := time.ParseInLocation("2006-01-02", body.ReceivedOn, vnZone)
		if err != nil || d.After(day) {
			badRequest(w, r, "ngày tiền về không hợp lệ (không được ở tương lai)")
			return
		}
		day = d
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	var adv uuid.UUID
	var period, status, vatMode, partner string
	var ours int64
	var theirs *int64
	var vatRate int64
	if err := tx.QueryRow(ctx, `SELECT st.advertiser_id, st.period, st.status, st.our_amount, st.partner_amount, st.vat_mode, st.vat_rate_bps, COALESCE(a.name, '')
FROM finance_statements st LEFT JOIN advertisers a ON a.id = st.advertiser_id WHERE st.tenant_id = $1 AND st.id = $2 FOR UPDATE OF st`, tenant, id).
		Scan(&adv, &period, &status, &ours, &theirs, &vatMode, &vatRate, &partner); err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "không thấy biên bản")
		return
	}
	if status != "confirmed" && status != "locked" {
		badRequest(w, r, "chỉ ghi nhận tiền về cho biên bản đối tác đã xác nhận hoặc đã chốt")
		return
	}
	var dup int
	_ = tx.QueryRow(ctx, `SELECT count(*) FROM finance_receipts WHERE tenant_id = $1 AND advertiser_id = $2 AND lower(bank_ref) = lower($3)`, tenant, adv, ref).Scan(&dup)
	if dup > 0 {
		badRequest(w, r, "mã thanh toán "+ref+" đã được ghi nhận cho đối tác này")
		return
	}
	base := ours
	if theirs != nil {
		base = *theirs
	}
	tax := statementVAT(base, vatMode, vatRate)
	// What really came in on the statement's cases (money recorded) — a case's own status ("đã giải ngân") is not
	// money from the partner. What is left to receive is the statement's "Thực nhận sau VAT" (tax.Base) minus that —
	// never our own sum.
	got, err := s.statementReceived(ctx, tx, id)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	net := max(0, tax.Base-got)
	if net == 0 {
		badRequest(w, r, "biên bản này đã thu đủ số đối tác xác nhận")
		return
	}
	// The money that comes in is the "Thực nhận sau VAT" (owner, 2026-10-31: confirmed 8.229.000 VAT included →
	// 7.480.909 really received): no VAT is added on top of it. It is spread over the open cases, oldest first (what
	// cannot be spread — the partner confirmed more than the cases — stays on the receipt as not allocated).
	vat := int64(0)
	rows, err := tx.Query(ctx, `
SELECT c.id, GREATEST(0, i.owed - COALESCE((SELECT sum(amount) FROM partner_payments WHERE conversion_id = c.id), 0))::bigint
FROM finance_statement_items i JOIN conversions c ON c.id = i.conversion_id
WHERE i.statement_id = $1 AND c.status IN ('approved', 'paid') ORDER BY COALESCE(c.approved_at, c.created_at), c.id`, id)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	var allocs []allocation
	budget := net
	for rows.Next() && budget > 0 {
		var cid uuid.UUID
		var left int64
		if err := rows.Scan(&cid, &left); err != nil {
			rows.Close()
			writeInternal(w, r, err)
			return
		}
		if take := min(left, budget); take > 0 {
			allocs = append(allocs, allocation{ConversionID: cid, Amount: take})
			budget -= take
		}
	}
	rows.Close()
	actor, _ := platformhttp.UserID(ctx)
	note := "Biên bản " + partner + " kỳ " + period
	var receipt uuid.UUID
	if err := tx.QueryRow(ctx, `INSERT INTO finance_receipts (tenant_id, advertiser_id, amount, received_on, bank_ref, note, created_by, vat_amount, statement_id)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`, tenant, adv, net+vat, day, ref, note, pgUUID(actor), vat, id).Scan(&receipt); err != nil {
		writeInternal(w, r, err)
		return
	}
	spread, msg, err := s.allocate(ctx, tx, tenant, adv, receipt, day, note, net, allocs)
	if msg != "" {
		badRequest(w, r, msg)
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.financeAudit(ctx, tenant, "finance.statement.receive", id.String(), map[string]any{"receipt": receipt, "bank_ref": ref, "amount": net + vat, "allocated": spread})
	s.financeAudit(ctx, tenant, "finance.receipt.create", receipt.String(), map[string]any{"partner": partner, "amount": net + vat, "allocated": spread, "bank_ref": ref, "statement": partner + " kỳ " + period})
	s.dsNotify(tenant, s.dsFinanceTeam(ctx, tenant), "receipt", "Tiền về "+groupThousands(net+vat)+" đ: "+note, ref, "tien-ve")
	platformhttp.WriteData(w, http.StatusCreated, map[string]any{"receipt_id": receipt, "amount": net + vat, "vat_amount": vat, "allocated": spread, "unallocated": net - spread})
}

// statementReceived: the money received for a statement — the sum of the receipts recorded on it (owner, 2026-11-01:
// "t đã chốt rồi mà về tiền t xác nhận đúng 100% số tiền … liên quan gì đến các case có trạng thái"). How a receipt is
// spread over the cases does not change it.
func (s *Server) statementReceived(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, id uuid.UUID) (int64, error) {
	var got int64
	err := q.QueryRow(ctx, `SELECT COALESCE(sum(amount), 0)::bigint FROM finance_receipts WHERE statement_id = $1`, id).Scan(&got)
	return got, err
}
