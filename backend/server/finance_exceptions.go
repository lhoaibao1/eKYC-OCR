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

// Ngoại lệ đối soát (owner, 2026-10-31: "tạo tháng 8 nhưng duyệt và ghi nhận lại là tháng 9 thì phải làm ntn? Có mục
// nào thêm case ngoại lệ do giải ngân sai ko?"):
//   - a case can be reconciled in another month than its own (finance_case_period, with the reason): the draft
//     statements of both months are rebuilt at once, a locked one is never touched;
//   - a statement can carry money adjustments (finance_statement_adjustments: + / − đồng with the reason, optionally
//     about one case), counted in what we claim (our_amount).

// rebuildStatement fills a statement with the partner's approved / paid cases of its month — a case moved to another
// month goes there — and works out what we claim. It returns how many cases it holds.
func (s *Server) rebuildStatement(ctx context.Context, tx pgx.Tx, tenant, id, adv uuid.UUID, period string) (int64, error) {
	if _, err := tx.Exec(ctx, `DELETE FROM finance_statement_items WHERE statement_id = $1`, id); err != nil {
		return 0, err
	}
	tag, err := tx.Exec(ctx, `INSERT INTO finance_statement_items (statement_id, conversion_id, owed)
SELECT $1, c.id, COALESCE(c.advertiser_payout, 0) FROM conversions c JOIN projects p ON p.id = c.project_id
LEFT JOIN finance_case_period m ON m.tenant_id = c.tenant_id AND m.conversion_id = c.id
WHERE c.tenant_id = $2 AND p.advertiser_id = $3 AND c.status IN ('approved', 'paid') AND NOT (c.project_id = ANY($6::uuid[]))
  AND COALESCE(m.period, to_char((CASE WHEN c.project_id = ANY($5::uuid[]) THEN c.created_at ELSE COALESCE(c.approved_at, c.created_at) END) AT TIME ZONE 'Asia/Ho_Chi_Minh', 'YYYY-MM')) = $4
  AND NOT EXISTS (SELECT 1 FROM finance_statement_items i2 JOIN finance_statements s2 ON s2.id = i2.statement_id
    WHERE i2.conversion_id = c.id AND s2.id <> $1 AND s2.status = 'locked')`, id, tenant, adv, period, s.orderDateProjects(ctx, tenant), s.referralProjects(ctx, tenant)) // Mời CTV orders are no partner's case
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), s.restateClaim(ctx, tx, id)
}

// restateClaim: what we claim on a statement = its cases + its adjustments.
func (s *Server) restateClaim(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	_, err := tx.Exec(ctx, `UPDATE finance_statements SET our_amount =
  (SELECT COALESCE(sum(owed), 0) FROM finance_statement_items WHERE statement_id = $1) +
  (SELECT COALESCE(sum(amount), 0) FROM finance_statement_adjustments WHERE statement_id = $1), updated_at = now() WHERE id = $1`, id)
	return err
}

func (s *Server) adjustmentSum(ctx context.Context, id uuid.UUID) int64 {
	var n int64
	_ = s.pool.QueryRow(ctx, `SELECT COALESCE(sum(amount), 0) FROM finance_statement_adjustments WHERE statement_id = $1`, id).Scan(&n)
	return n
}

type statementAdjustment struct {
	ID     uuid.UUID `json:"id"`
	Amount int64     `json:"amount"`
	Note   string    `json:"note"`
	Order  string    `json:"order"`
	At     time.Time `json:"created_at"`
}

func (s *Server) statementAdjustments(ctx context.Context, id uuid.UUID) []statementAdjustment {
	out := []statementAdjustment{}
	rows, err := s.pool.Query(ctx, `SELECT a.id, a.amount, a.note, COALESCE(c.external_order_id, ''), a.created_at FROM finance_statement_adjustments a
LEFT JOIN conversions c ON c.id = a.conversion_id WHERE a.statement_id = $1 ORDER BY a.created_at`, id)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var a statementAdjustment
		if rows.Scan(&a.ID, &a.Amount, &a.Note, &a.Order, &a.At) == nil {
			out = append(out, a)
		}
	}
	return out
}

// statementFor locks a statement and reads what the exception handlers need.
func (s *Server) statementFor(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (status, period string, adv uuid.UUID, err error) {
	err = tx.QueryRow(ctx, `SELECT status, period, advertiser_id FROM finance_statements WHERE id = $1 AND tenant_id = $2 FOR UPDATE`, id, tenant).Scan(&status, &period, &adv)
	return
}

// partnerCase finds one approved / paid case of the partner by its order code or id.
func (s *Server) partnerCase(ctx context.Context, tx pgx.Tx, tenant, adv uuid.UUID, order string, id uuid.UUID) (uuid.UUID, string, error) {
	var conv uuid.UUID
	var code string
	err := tx.QueryRow(ctx, `SELECT c.id, COALESCE(c.external_order_id, '') FROM conversions c JOIN projects p ON p.id = c.project_id
WHERE c.tenant_id = $1 AND p.advertiser_id = $2 AND c.status IN ('approved', 'paid') AND (c.id = $3 OR ($4 <> '' AND c.external_order_id = $4)) LIMIT 1`,
		tenant, adv, id, strings.TrimSpace(order)).Scan(&conv, &code)
	return conv, code, err
}

// POST /finance/statements/{id}/move {order | conversion_id, period, note} — reconcile one case of this statement's
// partner in the given month (this statement's month to pull it in, another month to push it out). The draft
// statements of the months it leaves and joins are rebuilt; a statement already sent / confirmed / locked must go
// back to Nháp first.
func (s *Server) moveStatementCase(w http.ResponseWriter, r *http.Request) {
	if !s.financeGate(w, r) {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Order        string    `json:"order"`
		ConversionID uuid.UUID `json:"conversion_id"`
		Period       string    `json:"period"`
		Note         string    `json:"note"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	note := strings.TrimSpace(body.Note)
	if _, err := time.Parse("2006-01", body.Period); err != nil || note == "" || utf8.RuneCountInString(note) > 500 {
		badRequest(w, r, "chọn kỳ đối soát và ghi lý do (tối đa 500 ký tự)")
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	_, _, adv, err := s.statementFor(ctx, tx, tenant, id)
	if err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "không thấy biên bản")
		return
	}
	conv, code, err := s.partnerCase(ctx, tx, tenant, adv, body.Order, body.ConversionID)
	if err != nil {
		badRequest(w, r, "không thấy case đã duyệt "+strings.TrimSpace(body.Order)+" của đối tác này")
		return
	}
	// Every statement of this partner the case touches: where it is now, and the month it goes to.
	rows, err := tx.Query(ctx, `SELECT st.id, st.period, st.status FROM finance_statements st WHERE st.tenant_id = $1 AND st.advertiser_id = $2
  AND (st.period = $3 OR EXISTS (SELECT 1 FROM finance_statement_items i WHERE i.statement_id = st.id AND i.conversion_id = $4)) FOR UPDATE`, tenant, adv, body.Period, conv)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	type touched struct {
		id             uuid.UUID
		period, status string
	}
	var list []touched
	for rows.Next() {
		var t touched
		if rows.Scan(&t.id, &t.period, &t.status) == nil {
			list = append(list, t)
		}
	}
	rows.Close()
	for _, t := range list {
		if t.status != "draft" {
			badRequest(w, r, "biên bản kỳ "+t.period+" không còn ở Nháp — đưa về Nháp (hoặc mở chốt) trước khi chuyển case")
			return
		}
	}
	actor, _ := platformhttp.UserID(ctx)
	// The log row: the month the case was in and the pin it had, so the move can be rolled back.
	natural, override := s.casePeriods(ctx, tx, tenant, conv)
	from := natural
	if override != "" {
		from = override
	}
	if from == body.Period {
		badRequest(w, r, "case "+code+" đang ở kỳ "+body.Period+" rồi")
		return
	}
	if _, err := tx.Exec(ctx, `INSERT INTO finance_case_moves (tenant_id, advertiser_id, conversion_id, from_period, from_override, to_period, note, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		tenant, adv, conv, from, override, body.Period, note, pgUUID(actor)); err != nil {
		writeInternal(w, r, err)
		return
	}
	if _, err := tx.Exec(ctx, `INSERT INTO finance_case_period (tenant_id, conversion_id, period, note, created_by) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (tenant_id, conversion_id) DO UPDATE SET period = excluded.period, note = excluded.note, created_by = excluded.created_by, created_at = now()`,
		tenant, conv, body.Period, note, pgUUID(actor)); err != nil {
		writeInternal(w, r, err)
		return
	}
	for _, t := range list {
		if _, err := s.rebuildStatement(ctx, tx, tenant, t.id, adv, t.period); err != nil {
			writeInternal(w, r, err)
			return
		}
	}
	if err := tx.Commit(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.financeAudit(ctx, tenant, "finance.case.period", conv.String(), map[string]any{"order": code, "period": body.Period, "note": note})
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"conversion_id": conv, "order": code, "period": body.Period})
}

// POST /finance/statements/{id}/adjustments {amount, note, order?} — + / − money on a statement that is not locked
// (a case disbursed wrong, a partner correction…). DELETE …/adjustments/{adj} takes one back.
func (s *Server) addStatementAdjustment(w http.ResponseWriter, r *http.Request) {
	if !s.financeGate(w, r) {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Amount int64  `json:"amount"`
		Note   string `json:"note"`
		Order  string `json:"order"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	note := strings.TrimSpace(body.Note)
	if body.Amount == 0 || body.Amount > 1_000_000_000_000 || body.Amount < -1_000_000_000_000 || note == "" || utf8.RuneCountInString(note) > 500 {
		badRequest(w, r, "nhập số tiền điều chỉnh (khác 0) và lý do")
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	status, _, adv, err := s.statementFor(ctx, tx, tenant, id)
	if err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "không thấy biên bản")
		return
	}
	if status == "locked" || status == "confirmed" {
		badRequest(w, r, "biên bản đã xác nhận / đã chốt — đưa về Đã gửi hoặc mở chốt trước khi điều chỉnh")
		return
	}
	var conv *uuid.UUID
	if strings.TrimSpace(body.Order) != "" {
		c, _, err := s.partnerCase(ctx, tx, tenant, adv, body.Order, uuid.Nil)
		if err != nil {
			badRequest(w, r, "không thấy case "+strings.TrimSpace(body.Order)+" của đối tác này")
			return
		}
		conv = &c
	}
	actor, _ := platformhttp.UserID(ctx)
	var adj uuid.UUID
	if err := tx.QueryRow(ctx, `INSERT INTO finance_statement_adjustments (tenant_id, statement_id, conversion_id, amount, note, created_by) VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`,
		tenant, id, conv, body.Amount, note, pgUUID(actor)).Scan(&adj); err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := s.restateClaim(ctx, tx, id); err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.financeAudit(ctx, tenant, "finance.statement.adjust", id.String(), map[string]any{"amount": body.Amount, "note": note, "order": body.Order})
	platformhttp.WriteData(w, http.StatusCreated, map[string]any{"id": adj})
}

func (s *Server) deleteStatementAdjustment(w http.ResponseWriter, r *http.Request) {
	if !s.financeGate(w, r) {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	adj, ok := pathID(w, r, "adj")
	if !ok {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	status, _, _, err := s.statementFor(ctx, tx, tenant, id)
	if err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "không thấy biên bản")
		return
	}
	if status == "locked" || status == "confirmed" {
		badRequest(w, r, "biên bản đã xác nhận / đã chốt — không bỏ điều chỉnh được")
		return
	}
	tag, err := tx.Exec(ctx, `DELETE FROM finance_statement_adjustments WHERE id = $1 AND statement_id = $2`, adj, id)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "không còn dòng điều chỉnh này")
		return
	}
	if err := s.restateClaim(ctx, tx, id); err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.financeAudit(ctx, tenant, "finance.statement.adjust.delete", id.String(), map[string]any{"adjustment": adj})
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"deleted": adj})
}

// casePeriods: the month a case falls in by its own date, and the month it is pinned to ("" = none).
func (s *Server) casePeriods(ctx context.Context, tx pgx.Tx, tenant, conv uuid.UUID) (natural, override string) {
	_ = tx.QueryRow(ctx, `SELECT to_char((CASE WHEN c.project_id = ANY($3::uuid[]) THEN c.created_at ELSE COALESCE(c.approved_at, c.created_at) END) AT TIME ZONE 'Asia/Ho_Chi_Minh', 'YYYY-MM'),
  COALESCE((SELECT period FROM finance_case_period WHERE tenant_id = $1 AND conversion_id = c.id), '')
FROM conversions c WHERE c.tenant_id = $1 AND c.id = $2`, tenant, conv, s.orderDateProjects(ctx, tenant)).Scan(&natural, &override)
	return
}

type caseMove struct {
	ID       uuid.UUID  `json:"id"`
	Order    string     `json:"order"`
	From     string     `json:"from_period"`
	To       string     `json:"to_period"`
	Note     string     `json:"note"`
	By       string     `json:"by"`
	At       time.Time  `json:"created_at"`
	UndoneAt *time.Time `json:"undone_at"`
	Latest   bool       `json:"latest"` // the newest move of that case: the one that can be rolled back
}

// statementMoves: the moves of this partner's cases into or out of a month, newest first.
func (s *Server) statementMoves(ctx context.Context, tenant, adv uuid.UUID, period string) []caseMove {
	out := []caseMove{}
	names, _ := s.memberNames(ctx, tenant)
	rows, err := s.pool.Query(ctx, `SELECT m.id, COALESCE(c.external_order_id, ''), m.from_period, m.to_period, m.note,
  COALESCE((SELECT tu.id FROM tenant_users tu WHERE tu.tenant_id = m.tenant_id AND tu.user_id = m.created_by), '00000000-0000-0000-0000-000000000000'::uuid),
  m.created_at, m.undone_at,
  m.id = (SELECT m2.id FROM finance_case_moves m2 WHERE m2.tenant_id = m.tenant_id AND m2.conversion_id = m.conversion_id ORDER BY m2.created_at DESC LIMIT 1)
FROM finance_case_moves m JOIN conversions c ON c.id = m.conversion_id
WHERE m.tenant_id = $1 AND m.advertiser_id = $2 AND (m.from_period = $3 OR m.to_period = $3) ORDER BY m.created_at DESC LIMIT 500`, tenant, adv, period)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var m caseMove
		var by uuid.UUID
		if rows.Scan(&m.ID, &m.Order, &m.From, &m.To, &m.Note, &by, &m.At, &m.UndoneAt, &m.Latest) == nil {
			m.By = names[by].Name
			out = append(out, m)
		}
	}
	return out
}

// POST /finance/statements/{id}/moves/{move}/undo {note?} — roll a move back: the case goes to the month it was in
// before (its own month when it had no pin). Only the newest move of a case, and only while the draft statements it
// touches are still Nháp. The roll back is itself kept in the log.
func (s *Server) undoCaseMove(w http.ResponseWriter, r *http.Request) {
	if !s.financeGate(w, r) {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	move, ok := pathID(w, r, "move")
	if !ok {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	if _, _, _, err := s.statementFor(ctx, tx, tenant, id); err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "không thấy biên bản")
		return
	}
	var conv, adv uuid.UUID
	var from, fromOverride, to string
	var undone *time.Time
	var latest bool
	if err := tx.QueryRow(ctx, `SELECT m.conversion_id, m.advertiser_id, m.from_period, m.from_override, m.to_period, m.undone_at,
  m.id = (SELECT m2.id FROM finance_case_moves m2 WHERE m2.tenant_id = m.tenant_id AND m2.conversion_id = m.conversion_id ORDER BY m2.created_at DESC LIMIT 1)
FROM finance_case_moves m WHERE m.tenant_id = $1 AND m.id = $2 FOR UPDATE`, tenant, move).Scan(&conv, &adv, &from, &fromOverride, &to, &undone, &latest); err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "không thấy lần chuyển kỳ này")
		return
	}
	if undone != nil || !latest {
		badRequest(w, r, "chỉ hoàn tác được lần chuyển mới nhất của case, và chưa hoàn tác")
		return
	}
	rows, err := tx.Query(ctx, `SELECT st.id, st.period, st.status FROM finance_statements st WHERE st.tenant_id = $1 AND st.advertiser_id = $2
  AND (st.period IN ($3, $4) OR EXISTS (SELECT 1 FROM finance_statement_items i WHERE i.statement_id = st.id AND i.conversion_id = $5)) FOR UPDATE`, tenant, adv, from, to, conv)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	type touched struct {
		id             uuid.UUID
		period, status string
	}
	var list []touched
	for rows.Next() {
		var t touched
		if rows.Scan(&t.id, &t.period, &t.status) == nil {
			list = append(list, t)
		}
	}
	rows.Close()
	for _, t := range list {
		if t.status != "draft" {
			badRequest(w, r, "biên bản kỳ "+t.period+" không còn ở Nháp — đưa về Nháp (hoặc mở chốt) trước khi hoàn tác")
			return
		}
	}
	if fromOverride == "" {
		_, err = tx.Exec(ctx, `DELETE FROM finance_case_period WHERE tenant_id = $1 AND conversion_id = $2`, tenant, conv)
	} else {
		_, err = tx.Exec(ctx, `UPDATE finance_case_period SET period = $3 WHERE tenant_id = $1 AND conversion_id = $2`, tenant, conv, fromOverride)
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	actor, _ := platformhttp.UserID(ctx)
	if _, err := tx.Exec(ctx, `UPDATE finance_case_moves SET undone_at = now(), undone_by = $2 WHERE id = $1`, move, pgUUID(actor)); err != nil {
		writeInternal(w, r, err)
		return
	}
	for _, t := range list {
		if _, err := s.rebuildStatement(ctx, tx, tenant, t.id, adv, t.period); err != nil {
			writeInternal(w, r, err)
			return
		}
	}
	if err := tx.Commit(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.financeAudit(ctx, tenant, "finance.case.period.undo", conv.String(), map[string]any{"move": move, "back_to": from})
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"conversion_id": conv, "period": from})
}

// statementMovesOf: the moves of a statement's partner touching its month.
func (s *Server) statementMovesOf(ctx context.Context, tenant, id uuid.UUID) []caseMove {
	var adv uuid.UUID
	var period string
	if s.pool.QueryRow(ctx, `SELECT advertiser_id, period FROM finance_statements WHERE tenant_id = $1 AND id = $2`, tenant, id).Scan(&adv, &period) != nil {
		return []caseMove{}
	}
	return s.statementMoves(ctx, tenant, adv, period)
}
