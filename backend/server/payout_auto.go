package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/3rdvn/affiliate-saas/backend/internal/ledger"
	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Payment slips the HUB prepares itself (owner, 2026-10-07: "thanh toán làm auto luôn tự lấy case và tạo hóa đơn, t
// chỉ có nhiệm vụ view và sửa"). Every hour, each member's commissions that are due (earning due_on, earning_plan.go)
// and not on a slip or held go on that member's open slip — one open slip per person — when the member:
//   - has passed identity (định danh) — or is exempt,
//   - has a bank account on file,
//   - reaches the minimum amount (Cài đặt thanh toán; 0 = no minimum).
// The admin opens a slip, takes lines off (they are held until released) or cancels it, and marks it paid once the
// money is sent. Members asking for a withdrawal themselves comes with the bank integration later.

const payoutSettingKey = "payout_settings"

type payoutSettings struct {
	MinAmount int64  `json:"min_amount"`
	TaxBps    *int64 `json:"tax_bps,omitempty"` // personal income tax withheld on a withdrawal; unset = 10%
}

// taxBps: the share withheld as personal income tax (thuế TNCN) when a member withdraws (owner, 2026-10-11: "khi user
// bắt đầu rút tiền sẽ khấu trừ 10% thuế tncn"), in basis points.
//
// Since 2026-10-19 the tax is written per person in the commission file ("ai trừ thì t ghi còn k thì k ghi") and taken
// off the credit; nothing more is withheld on a withdrawal.
func (ps payoutSettings) taxBps() int64 {
	return 0
}

// withholding: the tax kept back from a withdrawal of amount, rounded to the đồng.
func withholding(amount, bps int64) int64 {
	return (amount*bps + 5000) / 10000
}

func (s *Server) payoutSettings(ctx context.Context, tenant uuid.UUID) payoutSettings {
	var ps payoutSettings
	if raw, _ := s.lite.TenantSetting(ctx, tenant, payoutSettingKey); raw != "" {
		_ = json.Unmarshal([]byte(raw), &ps)
	}
	return ps
}

// runPayouts puts due commissions on payment slips; it returns how many slips were opened or grew.
func (s *Server) runPayouts(ctx context.Context, tenant uuid.UUID) (int, error) {
	today := time.Now().In(vnZone).Format("2006-01-02")
	rows, err := s.pool.Query(ctx, `SELECT e.id, e.publisher_id, e.amount
FROM earnings e
WHERE e.tenant_id = $1 AND e.status = 'payable' AND NOT e.on_hold AND e.amount > 0
  AND coalesce(e.due_on, current_date) <= $2::date
  AND NOT EXISTS (SELECT 1 FROM payout_lines l JOIN payouts p ON p.id = l.payout_id WHERE l.earning_id = e.id AND p.status <> 'cancelled')
ORDER BY e.publisher_id, e.due_on`, tenant, today)
	if err != nil {
		return 0, err
	}
	type line struct {
		id     uuid.UUID
		amount int64
	}
	due := map[uuid.UUID][]line{}
	for rows.Next() {
		var l line
		var pub uuid.UUID
		if rows.Scan(&l.id, &pub, &l.amount) == nil {
			due[pub] = append(due[pub], l)
		}
	}
	rows.Close()
	settings := s.payoutSettings(ctx, tenant)
	exempt := s.lite.kycExemptSet(ctx, tenant)
	slips := 0
	for pub, lines := range due {
		var status, bank, email string
		if err := s.pool.QueryRow(ctx, `SELECT p.status, coalesce(mp.bank_account_number, ''), p.email FROM publishers p LEFT JOIN member_profiles mp ON mp.publisher_id = p.id WHERE p.id = $1`, pub).Scan(&status, &bank, &email); err != nil {
			continue
		}
		identified := status == "approved"
		if !identified {
			var uid uuid.UUID
			if s.pool.QueryRow(ctx, `SELECT id FROM users WHERE lower(email) = lower($1)`, email).Scan(&uid) == nil {
				identified = exempt[uid]
			}
		}
		if !identified || bank == "" {
			continue
		}
		var sum int64
		for _, l := range lines {
			sum += l.amount
		}
		var open uuid.UUID
		var openAmount int64
		_ = s.pool.QueryRow(ctx, `SELECT id, amount FROM payouts WHERE tenant_id = $1 AND publisher_id = $2 AND status = 'draft' ORDER BY created_at LIMIT 1`, tenant, pub).Scan(&open, &openAmount)
		if open == uuid.Nil && sum < settings.MinAmount {
			continue
		}
		tx, err := s.pool.Begin(ctx)
		if err != nil {
			return slips, err
		}
		if open != uuid.Nil {
			// Review 2026-11-02: lock the draft and look again — markPayoutPaid / cancel may have closed it since it was read.
			var st string
			if err := tx.QueryRow(ctx, `SELECT status FROM payouts WHERE id = $1 FOR UPDATE`, open).Scan(&st); err != nil || st != "draft" {
				tx.Rollback(ctx)
				continue
			}
		}
		if open == uuid.Nil {
			if err := tx.QueryRow(ctx, `INSERT INTO payouts (tenant_id, publisher_id, status, amount, idempotency_key, auto) VALUES ($1, $2, 'draft', 0, $3, true) RETURNING id`,
				tenant, pub, "auto:"+pub.String()+":"+uuid.NewString()).Scan(&open); err != nil {
				tx.Rollback(ctx)
				return slips, err
			}
		}
		for _, l := range lines {
			if _, err := tx.Exec(ctx, `INSERT INTO payout_lines (tenant_id, payout_id, earning_id, amount) VALUES ($1, $2, $3, $4) ON CONFLICT (earning_id) DO UPDATE SET payout_id = excluded.payout_id, amount = excluded.amount
 WHERE (SELECT status FROM payouts WHERE id = payout_lines.payout_id) <> 'paid'`, tenant, open, l.id, l.amount); err != nil {
				tx.Rollback(ctx)
				return slips, err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE payouts SET amount = (SELECT coalesce(sum(amount), 0) FROM payout_lines WHERE payout_id = $1) WHERE id = $1 AND status = 'draft'`, open); err != nil {
			tx.Rollback(ctx)
			return slips, err
		}
		if err := tx.Commit(ctx); err != nil {
			return slips, err
		}
		slips++
	}
	return slips, nil
}

// RunPayoutLoop prepares slips every hour for every unit.
func (s *Server) RunPayoutLoop(ctx context.Context) {
	timer := time.NewTimer(3 * time.Minute)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		timer.Reset(time.Hour)
		rows, err := s.pool.Query(ctx, `SELECT id FROM tenants`)
		if err != nil {
			continue
		}
		var tenants []uuid.UUID
		for rows.Next() {
			var t uuid.UUID
			if rows.Scan(&t) == nil {
				tenants = append(tenants, t)
			}
		}
		rows.Close()
		for _, t := range tenants {
			if n, err := s.runPayouts(ctx, t); err != nil {
				slog.Warn("payout run", "err", err.Error())
			} else if n > 0 {
				slog.Info("payout run", "tenant", t, "slips", n)
			}
		}
	}
}

// GET /payouts — the slips, newest first, with the member's name and bank details for the transfer.
func (s *Server) listPayoutSlips(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "payments", "payments.manage") {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	rows, err := s.pool.Query(ctx, `SELECT p.id, p.publisher_id, pu.name, pu.email, p.amount, p.status, p.auto, p.note, p.created_at, p.paid_at, p.period, p.ref, p.gross, p.tax, p.source,
  coalesce(mp.bank_name, ''), coalesce(mp.bank_account_number, ''), coalesce(mp.bank_account_name, ''),
  (SELECT count(*) FROM payout_lines l WHERE l.payout_id = p.id)
FROM payouts p JOIN publishers pu ON pu.id = p.publisher_id LEFT JOIN member_profiles mp ON mp.publisher_id = p.publisher_id
WHERE p.tenant_id = $1 ORDER BY (p.status = 'draft') DESC, coalesce(p.paid_at, p.created_at) DESC LIMIT 2000`, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer rows.Close()
	scope := s.dataScope(r)
	out := []map[string]any{}
	for rows.Next() {
		var id, pub uuid.UUID
		var name, email, status, note, bankName, bankNo, bankHolder, period, ref, source string
		var amount, lines, gross, tax int64
		var auto bool
		var created time.Time
		var paid *time.Time
		if err := rows.Scan(&id, &pub, &name, &email, &amount, &status, &auto, &note, &created, &paid, &period, &ref, &gross, &tax, &source, &bankName, &bankNo, &bankHolder, &lines); err != nil {
			writeInternal(w, r, err)
			return
		}
		if !scope.Publisher(pub) {
			continue
		}
		out = append(out, map[string]any{"id": id, "publisher_id": pub, "name": name, "email": email, "amount": amount, "status": status, "auto": auto, "note": note,
			"created_at": created.UTC(), "paid_at": paid, "bank_name": bankName, "bank_account_number": bankNo, "bank_account_name": bankHolder, "lines": lines,
			"period": period, "ref": ref, "gross": gross, "tax": tax, "source": source})
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

// GET /payouts/{id} — the slip's lines: which order, which part, how much.
func (s *Server) getPayoutSlip(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "payments", "payments.manage") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx := r.Context()
	rows, err := s.pool.Query(ctx, `SELECT e.id, l.amount, e.part, e.kind, e.due_on, ca.name, c.external_order_id, c.created_at, c.approved_at
FROM payout_lines l JOIN earnings e ON e.id = l.earning_id JOIN conversions c ON c.id = e.conversion_id JOIN campaigns ca ON ca.id = c.campaign_id
JOIN payouts p ON p.id = l.payout_id WHERE l.payout_id = $1 AND p.tenant_id = $2 ORDER BY c.created_at`, id, s.tenantOf(r))
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var eid uuid.UUID
		var amount int64
		var part int16
		var kind, camp, order string
		var dueOn, ordered, approved *time.Time
		if err := rows.Scan(&eid, &amount, &part, &kind, &dueOn, &camp, &order, &ordered, &approved); err != nil {
			writeInternal(w, r, err)
			return
		}
		item := map[string]any{"earning_id": eid, "amount": amount, "part": part, "kind": kind, "campaign": camp, "order_id": order, "ordered_at": ordered, "approved_at": approved}
		if dueOn != nil {
			item["due_on"] = dueOn.Format("2006-01-02")
		}
		out = append(out, item)
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

var errSlipClosed = errors.New("payout slip is no longer a draft")

// editDraftSlip runs fn in a transaction with the slip row locked and still a draft (same lock order as
// markPayoutPaid: the slip first, then its earnings).
func (s *Server) editDraftSlip(ctx context.Context, tenant, id uuid.UUID, fn func(tx pgx.Tx) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var st string
	if err := tx.QueryRow(ctx, `SELECT status FROM payouts WHERE id = $1 AND tenant_id = $2 FOR UPDATE`, id, tenant).Scan(&st); err != nil {
		return err
	}
	if st != "draft" {
		return errSlipClosed
	}
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Server) draftSlip(w http.ResponseWriter, r *http.Request) (uuid.UUID, uuid.UUID, bool) {
	if !s.allow(w, r, "payments", "payments.manage") {
		return uuid.Nil, uuid.Nil, false
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return uuid.Nil, uuid.Nil, false
	}
	var status string
	var pub uuid.UUID
	if err := s.pool.QueryRow(r.Context(), `SELECT status, publisher_id FROM payouts WHERE id = $1 AND tenant_id = $2`, id, s.tenantOf(r)).Scan(&status, &pub); err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "payout not found")
		return uuid.Nil, uuid.Nil, false
	}
	if status != "draft" {
		platformhttp.WriteError(w, r, http.StatusConflict, "closed", "phiếu đã chi hoặc đã hủy, không sửa được")
		return uuid.Nil, uuid.Nil, false
	}
	return id, pub, true
}

// DELETE /payouts/{id}/lines/{earning} — take one commission off the slip; it is held (not put back by the next
// run) until released.
func (s *Server) removePayoutLine(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.draftSlip(w, r)
	if !ok {
		return
	}
	earning, err := uuid.Parse(chi.URLParam(r, "earning"))
	if err != nil {
		badRequest(w, r, "invalid line")
		return
	}
	ctx := r.Context()
	// Review 2026-11-02: one transaction with the slip locked; before, a slip paid in between was still edited, and the
	// commission was put on hold even when no line was removed.
	if err := s.editDraftSlip(ctx, s.tenantOf(r), id, func(tx pgx.Tx) error {
		var gone uuid.UUID
		err := tx.QueryRow(ctx, `DELETE FROM payout_lines WHERE payout_id = $1 AND earning_id = $2 RETURNING earning_id`, id, earning).Scan(&gone)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE earnings SET on_hold = true WHERE id = $1`, earning); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE payouts SET amount = (SELECT coalesce(sum(amount), 0) FROM payout_lines WHERE payout_id = $1) WHERE id = $1`, id)
		return err
	}); err != nil {
		if errors.Is(err, errSlipClosed) {
			platformhttp.WriteError(w, r, http.StatusConflict, "closed", "phiếu đã chi hoặc đã hủy, không sửa được")
			return
		}
		writeInternal(w, r, err)
		return
	}
	s.getPayoutSlip(w, r)
}

// POST /payouts/{id}/cancel — the slip goes; its commissions are held until released.
func (s *Server) cancelPayoutSlip(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.draftSlip(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	if err := s.editDraftSlip(ctx, s.tenantOf(r), id, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE earnings SET on_hold = true WHERE id IN (SELECT earning_id FROM payout_lines WHERE payout_id = $1)`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM payout_lines WHERE payout_id = $1`, id); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE payouts SET status = 'cancelled', amount = 0 WHERE id = $1 AND status = 'draft'`, id)
		return err
	}); err != nil {
		if errors.Is(err, errSlipClosed) {
			platformhttp.WriteError(w, r, http.StatusConflict, "closed", "phiếu đã chi hoặc đã hủy, không sửa được")
			return
		}
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"id": id, "status": "cancelled"})
}

// POST /payouts/release/{publisher} — held commissions of a member go back to the next run.
func (s *Server) releaseHeld(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "payments", "payments.manage") {
		return
	}
	pub, err := uuid.Parse(chi.URLParam(r, "publisher"))
	if err != nil {
		badRequest(w, r, "invalid member")
		return
	}
	tag, err := s.pool.Exec(r.Context(), `UPDATE earnings SET on_hold = false WHERE tenant_id = $1 AND publisher_id = $2 AND on_hold`, s.tenantOf(r), pub)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"released": tag.RowsAffected()})
}

// POST /payouts/{id}/paid {note} — the money was sent: the commissions are settled, the ledger records the payment,
// orders whose every commission is paid become "paid", and the member is told.
func (s *Server) markPayoutPaid(w http.ResponseWriter, r *http.Request) {
	id, pub, ok := s.draftSlip(w, r)
	if !ok {
		return
	}
	var body struct {
		Note string `json:"note"`
	}
	_ = platformhttp.Decode(r, &body)
	ctx := r.Context()
	tenant := s.tenantOf(r)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	var amount int64
	if err := tx.QueryRow(ctx, `SELECT amount FROM payouts WHERE id = $1 AND status = 'draft' FOR UPDATE`, id).Scan(&amount); err != nil {
		platformhttp.WriteError(w, r, http.StatusConflict, "closed", "phiếu đã chi hoặc đã hủy")
		return
	}
	if amount <= 0 {
		platformhttp.WriteError(w, r, http.StatusUnprocessableEntity, "empty", "phiếu không còn khoản nào")
		return
	}
	lines, err := tx.Query(ctx, `SELECT e.id, e.conversion_id, l.amount FROM payout_lines l JOIN earnings e ON e.id = l.earning_id WHERE l.payout_id = $1 FOR UPDATE OF e`, id)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	type item struct {
		earning, conv uuid.UUID
		amount        int64
	}
	var items []item
	for lines.Next() {
		var it item
		if lines.Scan(&it.earning, &it.conv, &it.amount) == nil {
			items = append(items, it)
		}
	}
	lines.Close()
	for _, it := range items {
		if _, err := tx.Exec(ctx, `UPDATE earnings SET status = 'settled' WHERE id = $1 AND status = 'payable'`, it.earning); err != nil {
			writeInternal(w, r, err)
			return
		}
		if _, err := tx.Exec(ctx, `INSERT INTO ledger_entries (tenant_id, publisher_id, conversion_id, payout_id, kind, publisher_amount, network_amount, idempotency_key)
VALUES ($1, $2, $3, $4, $5, $6, 0, $7) ON CONFLICT DO NOTHING`, tenant, pub, it.conv, id, ledger.Payout, -it.amount, "payout:"+id.String()+":"+it.earning.String()); err != nil {
			writeInternal(w, r, err)
			return
		}
		// The order is "paid" once nothing of it is left to pay.
		if _, err := tx.Exec(ctx, `UPDATE conversions SET status = 'paid', updated_at = now() WHERE id = $1 AND status = 'approved'
AND NOT EXISTS (SELECT 1 FROM earnings WHERE conversion_id = $1 AND status = 'payable' AND amount > 0)`, it.conv); err != nil {
			writeInternal(w, r, err)
			return
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE payouts SET status = 'paid', paid_at = now(), note = $2 WHERE id = $1`, id, body.Note); err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	if u, name := s.userOfPublisher(ctx, tenant, pub); u != uuid.Nil {
		s.notifyUsers(tenant, "payout_created", []uuid.UUID{u}, map[string]string{"so_tien": vnd(amount), "ten": name, "link": s.appBase(r) + "/payment/commission"})
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"id": id, "status": "paid", "amount": amount})
}

// POST /payouts/run — prepare slips now instead of waiting for the hourly run.
func (s *Server) runPayoutsNow(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "payments", "payments.manage") {
		return
	}
	n, err := s.runPayouts(r.Context(), s.tenantOf(r))
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"slips": n})
}

// GET /payout-settings, PUT /payout-settings {min_amount}.
func (s *Server) getPayoutSettings(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "payments", "payments.manage") {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	var held, waiting int64
	_ = s.pool.QueryRow(ctx, `SELECT coalesce(sum(amount) FILTER (WHERE on_hold), 0), coalesce(sum(amount) FILTER (WHERE NOT on_hold AND coalesce(due_on, current_date) > current_date), 0) FROM earnings WHERE tenant_id = $1 AND status = 'payable'`, tenant).Scan(&held, &waiting)
	ps := s.payoutSettings(ctx, tenant)
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"settings": ps, "tax_bps": ps.taxBps(), "held": held, "not_due": waiting})
}

func (s *Server) putPayoutSettings(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "payments", "payments.manage") {
		return
	}
	body := s.payoutSettings(r.Context(), s.tenantOf(r)) // fields not sent keep their value
	if platformhttp.Decode(r, &body) != nil || body.MinAmount < 0 {
		badRequest(w, r, "Số tiền tối thiểu không hợp lệ")
		return
	}
	if body.TaxBps != nil && (*body.TaxBps < 0 || *body.TaxBps > 5000) {
		badRequest(w, r, "Tỷ lệ thuế TNCN từ 0 đến 50%")
		return
	}
	b, _ := json.Marshal(body)
	if err := s.lite.SaveTenantSetting(r.Context(), s.tenantOf(r), payoutSettingKey, string(b)); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.getPayoutSettings(w, r)
}
