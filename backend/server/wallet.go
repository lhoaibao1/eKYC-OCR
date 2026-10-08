package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platformhttp "github.com/3rdvn/affiliate-saas/internal/platform/http"
)

// Số dư & rút tiền (owner, 2026-10-08): a member's available balance is what the owner's uploaded files credited
// them (wallet_credits, payout_import.go) minus what they have asked to withdraw (pending or paid). The member asks
// for a withdrawal to their bank account; an admin transfers the money and marks it paid, or refuses it (the amount
// goes back to the balance). Bank transfers themselves come later (banking integration).

func (s *Server) ensureWallet(ctx context.Context) {
	for _, q := range []string{
		`CREATE TABLE IF NOT EXISTS wallet_credits (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  publisher_id uuid NOT NULL REFERENCES publishers(id),
  period text NOT NULL,
  gross bigint NOT NULL DEFAULT 0,
  tax bigint NOT NULL DEFAULT 0,
  amount bigint NOT NULL CHECK (amount > 0),
  note text NOT NULL DEFAULT '',
  idempotency_key text NOT NULL,
  created_by uuid,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, idempotency_key))`,
		`CREATE INDEX IF NOT EXISTS wallet_credits_publisher_idx ON wallet_credits (tenant_id, publisher_id)`,
		`CREATE TABLE IF NOT EXISTS withdrawals (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  publisher_id uuid NOT NULL REFERENCES publishers(id),
  amount bigint NOT NULL CHECK (amount > 0),
  status text NOT NULL CHECK (status IN ('pending', 'paid', 'rejected', 'cancelled')),
  bank_name text NOT NULL DEFAULT '',
  bank_account_number text NOT NULL DEFAULT '',
  bank_account_name text NOT NULL DEFAULT '',
  note text NOT NULL DEFAULT '',
  requested_at timestamptz NOT NULL DEFAULT now(),
  decided_at timestamptz,
  decided_by uuid)`,
		`CREATE INDEX IF NOT EXISTS withdrawals_publisher_idx ON withdrawals (tenant_id, publisher_id)`,
	} {
		if _, err := s.pool.Exec(ctx, q); err != nil {
			slog.Warn("wallet tables", "err", err.Error())
		}
	}
}

type walletBalance struct {
	Credited  int64 `json:"credited"`  // everything the owner's files gave
	Pending   int64 `json:"pending"`   // asked for, not transferred yet
	Withdrawn int64 `json:"withdrawn"` // transferred
	Available int64 `json:"available"` // what can still be withdrawn
}

type queryRower interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func walletBalanceOf(ctx context.Context, db queryRower, tenant, pub uuid.UUID) (walletBalance, error) {
	var b walletBalance
	err := db.QueryRow(ctx, `SELECT
  coalesce((SELECT sum(amount) FROM wallet_credits WHERE tenant_id = $1 AND publisher_id = $2), 0)::bigint,
  coalesce((SELECT sum(amount) FROM withdrawals WHERE tenant_id = $1 AND publisher_id = $2 AND status = 'pending'), 0)::bigint,
  coalesce((SELECT sum(amount) FROM withdrawals WHERE tenant_id = $1 AND publisher_id = $2 AND status = 'paid'), 0)::bigint`, tenant, pub).
		Scan(&b.Credited, &b.Pending, &b.Withdrawn)
	b.Available = b.Credited - b.Pending - b.Withdrawn
	return b, err
}

type walletBank struct {
	Name    string `json:"bank_name"`
	Number  string `json:"bank_account_number"`
	Holder  string `json:"bank_account_name"`
	Ready   bool   `json:"ready"`
	KYCDone bool   `json:"kyc_done"`
}

func (b walletBank) label() string {
	return strings.Join(nonEmpty(strings.TrimSpace(b.Name), strings.TrimSpace(b.Number), strings.TrimSpace(b.Holder)), " · ")
}

// walletBankOf: the member's bank account and whether they may withdraw (identified, or exempt from it).
func (s *Server) walletBankOf(ctx context.Context, tenant, pub uuid.UUID) walletBank {
	var b walletBank
	var status, email string
	_ = s.pool.QueryRow(ctx, `SELECT p.status, p.email, coalesce(mp.bank_name, ''), coalesce(mp.bank_account_number, ''), coalesce(mp.bank_account_name, '')
FROM publishers p LEFT JOIN member_profiles mp ON mp.publisher_id = p.id WHERE p.id = $1 AND p.tenant_id = $2`, pub, tenant).
		Scan(&status, &email, &b.Name, &b.Number, &b.Holder)
	b.Ready = strings.TrimSpace(b.Name) != "" && strings.TrimSpace(b.Number) != "" && strings.TrimSpace(b.Holder) != ""
	b.KYCDone = status == "approved"
	if !b.KYCDone {
		var uid uuid.UUID
		if s.pool.QueryRow(ctx, `SELECT id FROM users WHERE lower(email) = lower($1)`, email).Scan(&uid) == nil {
			b.KYCDone = s.lite.kycExemptSet(ctx, tenant)[uid]
		}
	}
	return b
}

// notifyPublisher sends a member event to the login of a member record.
func (s *Server) notifyPublisher(tenant, pub uuid.UUID, key string, vars map[string]string) {
	user, name := s.userOfPublisher(context.Background(), tenant, pub)
	if user == uuid.Nil {
		return
	}
	if vars["ten"] == "" {
		vars["ten"] = name
	}
	s.notifyUsers(tenant, key, []uuid.UUID{user}, vars)
}

type walletCreditView struct {
	ID        uuid.UUID `json:"id"`
	Publisher uuid.UUID `json:"publisher_id,omitempty"`
	Name      string    `json:"name,omitempty"`
	Code      string    `json:"code,omitempty"`
	Period    string    `json:"period"`
	Gross     int64     `json:"gross"`
	Tax       int64     `json:"tax"`
	Amount    int64     `json:"amount"`
	Note      string    `json:"note"`
	CreatedAt time.Time `json:"created_at"`
}

type withdrawalView struct {
	ID          uuid.UUID  `json:"id"`
	Publisher   uuid.UUID  `json:"publisher_id,omitempty"`
	Name        string     `json:"name,omitempty"`
	Code        string     `json:"code,omitempty"`
	Email       string     `json:"email,omitempty"`
	Amount      int64      `json:"amount"`
	Status      string     `json:"status"`
	Bank        string     `json:"bank"`
	Note        string     `json:"note"`
	RequestedAt time.Time  `json:"requested_at"`
	DecidedAt   *time.Time `json:"decided_at"`
	Available   *int64     `json:"available,omitempty"`
}

// ---- member ----

// GET /wallet — my balance, my credits by period, my withdrawals.
func (s *Server) getWallet(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "payments", "wallet.withdraw") {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	pub, ok := s.selfPublisher(ctx)
	if !ok {
		platformhttp.WriteData(w, http.StatusOK, map[string]any{"member": false})
		return
	}
	bal, err := walletBalanceOf(ctx, s.pool, tenant, pub)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	credits := []walletCreditView{}
	rows, err := s.pool.Query(ctx, `SELECT id, period, gross, tax, amount, note, created_at FROM wallet_credits WHERE tenant_id = $1 AND publisher_id = $2 ORDER BY created_at DESC`, tenant, pub)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	for rows.Next() {
		var c walletCreditView
		if rows.Scan(&c.ID, &c.Period, &c.Gross, &c.Tax, &c.Amount, &c.Note, &c.CreatedAt) == nil {
			credits = append(credits, c)
		}
	}
	rows.Close()
	outs, err := s.withdrawalList(ctx, tenant, &pub, nil)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"member": true, "balance": bal, "bank": s.walletBankOf(ctx, tenant, pub),
		"min_amount": s.payoutSettings(ctx, tenant).MinAmount, "credits": credits, "withdrawals": outs})
}

type withdrawRefusal struct{ msg string }

func (e withdrawRefusal) Error() string { return e.msg }

// POST /wallet/withdraw {amount} — ask to withdraw to my bank account.
func (s *Server) requestWithdraw(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "payments", "wallet.withdraw") {
		return
	}
	var body struct {
		Amount int64 `json:"amount"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "số tiền không hợp lệ")
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	pub, ok := s.selfPublisher(ctx)
	if !ok {
		platformhttp.WriteError(w, r, http.StatusForbidden, "no_member", "tài khoản này không có hồ sơ thành viên")
		return
	}
	id, bank, err := s.withdraw(ctx, tenant, pub, body.Amount)
	var refusal withdrawRefusal
	if errors.As(err, &refusal) {
		platformhttp.WriteError(w, r, http.StatusUnprocessableEntity, "refused", refusal.msg)
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	_, name := s.userOfPublisher(ctx, tenant, pub)
	s.notifyManagers(tenant, "mgr_withdraw_request", map[string]string{"ten": name, "so_tien": vnd(body.Amount), "ngan_hang": bank.label(), "link": s.appBase(r) + "/payment/payouts"})
	platformhttp.WriteData(w, http.StatusCreated, map[string]any{"id": id})
}

// withdraw records a withdrawal request after checking the member may make it; one at a time per member.
func (s *Server) withdraw(ctx context.Context, tenant, pub uuid.UUID, amount int64) (uuid.UUID, walletBank, error) {
	bank := s.walletBankOf(ctx, tenant, pub)
	switch {
	case !bank.KYCDone:
		return uuid.Nil, bank, withdrawRefusal{"Bạn cần hoàn tất định danh trước khi rút tiền"}
	case !bank.Ready:
		return uuid.Nil, bank, withdrawRefusal{"Bạn cần nhập đủ ngân hàng, số tài khoản và chủ tài khoản ở Tài khoản → Thanh toán"}
	case amount <= 0:
		return uuid.Nil, bank, withdrawRefusal{"Số tiền rút phải lớn hơn 0"}
	}
	if min := s.payoutSettings(ctx, tenant).MinAmount; min > 0 && amount < min {
		return uuid.Nil, bank, withdrawRefusal{"Số tiền rút tối thiểu là " + vnd(min)}
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return uuid.Nil, bank, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "wallet:"+pub.String()); err != nil {
		return uuid.Nil, bank, err
	}
	bal, err := walletBalanceOf(ctx, tx, tenant, pub)
	if err != nil {
		return uuid.Nil, bank, err
	}
	if amount > bal.Available {
		return uuid.Nil, bank, withdrawRefusal{"Số dư khả dụng chỉ còn " + vnd(bal.Available)}
	}
	var id uuid.UUID
	if err := tx.QueryRow(ctx, `INSERT INTO withdrawals (tenant_id, publisher_id, amount, status, bank_name, bank_account_number, bank_account_name)
VALUES ($1, $2, $3, 'pending', $4, $5, $6) RETURNING id`, tenant, pub, amount, bank.Name, bank.Number, bank.Holder).Scan(&id); err != nil {
		return uuid.Nil, bank, err
	}
	return id, bank, tx.Commit(ctx)
}

// POST /wallet/withdrawals/{id}/cancel — take back my request while it waits.
func (s *Server) cancelMyWithdrawal(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "payments", "wallet.withdraw") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx := r.Context()
	pub, ok := s.selfPublisher(ctx)
	if !ok {
		platformhttp.WriteError(w, r, http.StatusForbidden, "no_member", "tài khoản này không có hồ sơ thành viên")
		return
	}
	tag, err := s.pool.Exec(ctx, `UPDATE withdrawals SET status = 'cancelled', decided_at = now() WHERE id = $1 AND tenant_id = $2 AND publisher_id = $3 AND status = 'pending'`, id, s.tenantOf(r), pub)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		platformhttp.WriteError(w, r, http.StatusConflict, "closed", "yêu cầu đã được xử lý")
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---- admin ----

// withdrawalList: withdrawals of one member (pub) or of everyone in scope.
func (s *Server) withdrawalList(ctx context.Context, tenant uuid.UUID, pub *uuid.UUID, scope *dataScope) ([]withdrawalView, error) {
	q := `SELECT w.id, w.publisher_id, p.name, p.email, w.amount, w.status, w.bank_name, w.bank_account_number, w.bank_account_name, w.note, w.requested_at, w.decided_at
FROM withdrawals w JOIN publishers p ON p.id = w.publisher_id WHERE w.tenant_id = $1`
	args := []any{tenant}
	if pub != nil {
		q += ` AND w.publisher_id = $2`
		args = append(args, *pub)
	}
	rows, err := s.pool.Query(ctx, q+` ORDER BY (w.status = 'pending') DESC, w.requested_at DESC LIMIT 5000`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []withdrawalView{}
	for rows.Next() {
		var v withdrawalView
		var bn, bno, bh string
		if err := rows.Scan(&v.ID, &v.Publisher, &v.Name, &v.Email, &v.Amount, &v.Status, &bn, &bno, &bh, &v.Note, &v.RequestedAt, &v.DecidedAt); err != nil {
			return nil, err
		}
		if scope != nil && !scope.Publisher(v.Publisher) {
			continue
		}
		v.Bank = walletBank{Name: bn, Number: bno, Holder: bh}.label()
		out = append(out, v)
	}
	return out, rows.Err()
}

// GET /wallet-admin — every member's balance, the credits from the files, and the withdrawal requests.
func (s *Server) walletAdmin(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "payments", "payments.manage") {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	scope := s.dataScope(r)
	codes := s.publisherCodes(ctx, tenant)
	outs, err := s.withdrawalList(ctx, tenant, nil, &scope)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	for i := range outs {
		outs[i].Code = codes[outs[i].Publisher]
	}
	credits := []walletCreditView{}
	rows, err := s.pool.Query(ctx, `SELECT c.id, c.publisher_id, p.name, c.period, c.gross, c.tax, c.amount, c.note, c.created_at
FROM wallet_credits c JOIN publishers p ON p.id = c.publisher_id WHERE c.tenant_id = $1 ORDER BY c.created_at DESC, p.name LIMIT 20000`, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	for rows.Next() {
		var c walletCreditView
		if rows.Scan(&c.ID, &c.Publisher, &c.Name, &c.Period, &c.Gross, &c.Tax, &c.Amount, &c.Note, &c.CreatedAt) == nil && scope.Publisher(c.Publisher) {
			c.Code = codes[c.Publisher]
			credits = append(credits, c)
		}
	}
	rows.Close()
	type balanceRow struct {
		Publisher uuid.UUID `json:"publisher_id"`
		Name      string    `json:"name"`
		Code      string    `json:"code"`
		walletBalance
	}
	balances := []balanceRow{}
	rows, err = s.pool.Query(ctx, `SELECT p.id, p.name,
  coalesce((SELECT sum(amount) FROM wallet_credits c WHERE c.publisher_id = p.id), 0)::bigint,
  coalesce((SELECT sum(amount) FROM withdrawals x WHERE x.publisher_id = p.id AND x.status = 'pending'), 0)::bigint,
  coalesce((SELECT sum(amount) FROM withdrawals x WHERE x.publisher_id = p.id AND x.status = 'paid'), 0)::bigint
FROM publishers p WHERE p.tenant_id = $1 AND EXISTS (SELECT 1 FROM wallet_credits c WHERE c.publisher_id = p.id) ORDER BY p.name`, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	var total walletBalance
	for rows.Next() {
		var b balanceRow
		if rows.Scan(&b.Publisher, &b.Name, &b.Credited, &b.Pending, &b.Withdrawn) == nil && scope.Publisher(b.Publisher) {
			b.Available = b.Credited - b.Pending - b.Withdrawn
			b.Code = codes[b.Publisher]
			balances = append(balances, b)
			total.Credited += b.Credited
			total.Pending += b.Pending
			total.Withdrawn += b.Withdrawn
			total.Available += b.Available
		}
	}
	rows.Close()
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"total": total, "balances": balances, "credits": credits, "withdrawals": outs,
		"min_amount": s.payoutSettings(ctx, tenant).MinAmount})
}

// publisherCodes: member record → RD code.
func (s *Server) publisherCodes(ctx context.Context, tenant uuid.UUID) map[uuid.UUID]string {
	out := map[uuid.UUID]string{}
	numbers, _ := s.lite.MemberNumbers(ctx, tenant)
	rows, err := s.pool.Query(ctx, `SELECT p.id, tu.id FROM publishers p JOIN users u ON lower(u.email) = lower(p.email) JOIN tenant_users tu ON tu.user_id = u.id AND tu.tenant_id = p.tenant_id WHERE p.tenant_id = $1`, tenant)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var pub, member uuid.UUID
		if rows.Scan(&pub, &member) == nil {
			out[pub] = numbers[member].RD
		}
	}
	return out
}

// withdrawalFor loads a pending withdrawal the admin may act on.
func (s *Server) withdrawalFor(w http.ResponseWriter, r *http.Request) (withdrawalView, bool) {
	if !s.allow(w, r, "payments", "payments.manage") {
		return withdrawalView{}, false
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return withdrawalView{}, false
	}
	var v withdrawalView
	var bn, bno, bh string
	err := s.pool.QueryRow(r.Context(), `SELECT id, publisher_id, amount, status, bank_name, bank_account_number, bank_account_name FROM withdrawals WHERE id = $1 AND tenant_id = $2`, id, s.tenantOf(r)).
		Scan(&v.ID, &v.Publisher, &v.Amount, &v.Status, &bn, &bno, &bh)
	if err != nil || !s.dataScope(r).Publisher(v.Publisher) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "không thấy yêu cầu")
		return withdrawalView{}, false
	}
	if v.Status != "pending" {
		platformhttp.WriteError(w, r, http.StatusConflict, "closed", "yêu cầu đã được xử lý")
		return withdrawalView{}, false
	}
	v.Bank = walletBank{Name: bn, Number: bno, Holder: bh}.label()
	return v, true
}

func (s *Server) decideWithdrawal(w http.ResponseWriter, r *http.Request, status string) {
	v, ok := s.withdrawalFor(w, r)
	if !ok {
		return
	}
	var body struct {
		Note string `json:"note"`
	}
	_ = platformhttp.Decode(r, &body)
	body.Note = strings.TrimSpace(body.Note)
	if status == "rejected" && body.Note == "" {
		badRequest(w, r, "cần ghi lý do từ chối")
		return
	}
	ctx := r.Context()
	actor, _ := platformhttp.UserID(ctx)
	tag, err := s.pool.Exec(ctx, `UPDATE withdrawals SET status = $2, note = $3, decided_at = now(), decided_by = $4 WHERE id = $1 AND status = 'pending'`, v.ID, status, body.Note, pgUUID(actor))
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		platformhttp.WriteError(w, r, http.StatusConflict, "closed", "yêu cầu đã được xử lý")
		return
	}
	tenant := s.tenantOf(r)
	link := s.appBase(r) + "/payment/wallet"
	if status == "paid" {
		s.notifyPublisher(tenant, v.Publisher, "withdraw_paid", map[string]string{"so_tien": vnd(v.Amount), "ngan_hang": v.Bank, "link": link})
	} else {
		s.notifyPublisher(tenant, v.Publisher, "withdraw_rejected", map[string]string{"so_tien": vnd(v.Amount), "ly_do": body.Note, "link": link})
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]bool{"ok": true})
}

// POST /withdrawals/{id}/paid {note} — the money was transferred.
func (s *Server) markWithdrawalPaid(w http.ResponseWriter, r *http.Request) {
	s.decideWithdrawal(w, r, "paid")
}

// POST /withdrawals/{id}/reject {note} — refused; the amount returns to the balance.
func (s *Server) rejectWithdrawal(w http.ResponseWriter, r *http.Request) {
	s.decideWithdrawal(w, r, "rejected")
}

// DELETE /wallet-credits/{id} — take back a credit uploaded by mistake, while the balance still covers it.
func (s *Server) deleteWalletCredit(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "payments", "payments.manage") {
		return
	}
	id, ok := pathID(w, r, "id")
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
	var pub uuid.UUID
	var amount int64
	if err := tx.QueryRow(ctx, `SELECT publisher_id, amount FROM wallet_credits WHERE id = $1 AND tenant_id = $2`, id, tenant).Scan(&pub, &amount); err != nil || !s.dataScope(r).Publisher(pub) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "không thấy khoản này")
		return
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "wallet:"+pub.String()); err != nil {
		writeInternal(w, r, err)
		return
	}
	bal, err := walletBalanceOf(ctx, tx, tenant, pub)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if bal.Available < amount {
		platformhttp.WriteError(w, r, http.StatusConflict, "spent", "người này đã rút hoặc đang rút một phần — số dư chỉ còn "+vnd(bal.Available)+", không xóa được khoản "+vnd(amount))
		return
	}
	if _, err := tx.Exec(ctx, `DELETE FROM wallet_credits WHERE id = $1`, id); err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]bool{"ok": true})
}
