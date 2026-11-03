package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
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
		// Personal income tax withheld from the withdrawal; the member receives amount − tax (owner, 2026-10-11).
		`ALTER TABLE withdrawals ADD COLUMN IF NOT EXISTS tax bigint NOT NULL DEFAULT 0`,
		// Số dư tạm (owner, 2026-10-23: "không phải cứ cộng tiền vào là được rút liền"): a credit can be withdrawn
		// from release_at on; NULL = at once (every credit made before this existed stays withdrawable).
		`ALTER TABLE wallet_credits ADD COLUMN IF NOT EXISTS release_at timestamptz`,
		// The member was told the held credit became withdrawable on its release day (RunWalletReleaseLoop).
		`ALTER TABLE wallet_credits ADD COLUMN IF NOT EXISTS release_noticed boolean NOT NULL DEFAULT false`,
	} {
		if _, err := s.pool.Exec(ctx, q); err != nil {
			slog.Warn("wallet tables", "err", err.Error())
		}
	}
}

type walletBalance struct {
	Credited    int64      `json:"credited"`     // everything the owner's files gave
	Held        int64      `json:"held"`         // số dư tạm: credited but not withdrawable before its release date
	NextRelease *time.Time `json:"next_release"` // the earliest release date of what is held
	Pending     int64      `json:"pending"`      // asked for, not transferred yet
	Withdrawn   int64      `json:"withdrawn"`    // transferred (before tax)
	Available   int64      `json:"available"`    // what can still be withdrawn
	Received    int64      `json:"received"`     // what reached the member's bank (withdrawn − tax)
	TaxWithheld int64      `json:"tax_withheld"` // personal income tax kept back from what was transferred
}

type queryRower interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func walletBalanceOf(ctx context.Context, db queryRower, tenant, pub uuid.UUID) (walletBalance, error) {
	var b walletBalance
	err := db.QueryRow(ctx, `SELECT
  coalesce((SELECT sum(amount) FROM wallet_credits WHERE tenant_id = $1 AND publisher_id = $2), 0)::bigint,
  coalesce((SELECT sum(amount) FROM wallet_credits WHERE tenant_id = $1 AND publisher_id = $2 AND release_at > now()), 0)::bigint,
  (SELECT min(release_at) FROM wallet_credits WHERE tenant_id = $1 AND publisher_id = $2 AND release_at > now()),
  coalesce((SELECT sum(amount) FROM withdrawals WHERE tenant_id = $1 AND publisher_id = $2 AND status = 'pending'), 0)::bigint,
  coalesce((SELECT sum(amount) FROM withdrawals WHERE tenant_id = $1 AND publisher_id = $2 AND status = 'paid'), 0)::bigint,
  coalesce((SELECT sum(tax) FROM withdrawals WHERE tenant_id = $1 AND publisher_id = $2 AND status = 'paid'), 0)::bigint`, tenant, pub).
		Scan(&b.Credited, &b.Held, &b.NextRelease, &b.Pending, &b.Withdrawn, &b.TaxWithheld)
	b.Available = b.Credited - b.Held - b.Pending - b.Withdrawn
	b.Received = b.Withdrawn - b.TaxWithheld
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
	ID        uuid.UUID  `json:"id"`
	Publisher uuid.UUID  `json:"publisher_id,omitempty"`
	Name      string     `json:"name,omitempty"`
	Code      string     `json:"code,omitempty"`
	Period    string     `json:"period"`
	Gross     int64      `json:"gross"`
	Tax       int64      `json:"tax"`
	Amount    int64      `json:"amount"`
	Note      string     `json:"note"`
	CreatedAt time.Time  `json:"created_at"`
	ReleaseAt *time.Time `json:"release_at"` // withdrawable from (nil = at once)
}

type withdrawalView struct {
	ID           uuid.UUID  `json:"id"`
	Publisher    uuid.UUID  `json:"publisher_id,omitempty"`
	Name         string     `json:"name,omitempty"`
	Code         string     `json:"code,omitempty"`
	Email        string     `json:"email,omitempty"`
	Amount       int64      `json:"amount"` // taken from the balance
	Tax          int64      `json:"tax"`    // personal income tax withheld
	Net          int64      `json:"net"`    // transferred to the member: amount − tax
	Status       string     `json:"status"`
	Bank         string     `json:"bank"`
	Note         string     `json:"note"`
	RequestedAt  time.Time  `json:"requested_at"`
	DecidedAt    *time.Time `json:"decided_at"`
	Available    *int64     `json:"available,omitempty"`
	Gateway      string     `json:"gateway,omitempty"`       // payout gateway that carried it (payout_gateway.go)
	GatewayState string     `json:"gateway_state,omitempty"` // processing | succeeded | failed
	GatewayError string     `json:"gateway_error,omitempty"`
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
	rows, err := s.pool.Query(ctx, `SELECT id, period, gross, tax, amount, note, created_at, release_at FROM wallet_credits WHERE tenant_id = $1 AND publisher_id = $2 ORDER BY created_at DESC`, tenant, pub)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	for rows.Next() {
		var c walletCreditView
		if rows.Scan(&c.ID, &c.Period, &c.Gross, &c.Tax, &c.Amount, &c.Note, &c.CreatedAt, &c.ReleaseAt) == nil {
			credits = append(credits, c)
		}
	}
	rows.Close()
	outs, err := s.withdrawalList(ctx, tenant, &pub, nil)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	plan, err := walletTaxPlanOf(ctx, s.pool, tenant, pub)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"member": true, "balance": bal, "bank": s.walletBankOf(ctx, tenant, pub),
		"min_amount": s.payoutSettings(ctx, tenant).MinAmount, "tax_plan": plan, "tax_due": plan.due(), "credits": credits, "withdrawals": outs})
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
	// A member the admin asked to sign the service agreement withdraws once they have signed (contracts.go).
	if held, err := s.contractHoldsWithdraw(ctx, tenant, pub); err != nil {
		writeInternal(w, r, err)
		return
	} else if held {
		platformhttp.WriteError(w, r, http.StatusUnprocessableEntity, "contract_unsigned", "Bạn cần ký hợp đồng dịch vụ trước khi rút tiền (Tài khoản → Hợp đồng).")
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
	settings := s.payoutSettings(ctx, tenant)
	if min := settings.MinAmount; min > 0 && amount < min {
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
	plan, err := walletTaxPlanOf(ctx, tx, tenant, pub)
	if err != nil {
		return uuid.Nil, bank, err
	}
	if amount > bal.Available {
		msg := "Số dư được rút chỉ còn " + vnd(bal.Available)
		if bal.Held > 0 && bal.NextRelease != nil {
			msg += " (" + vnd(bal.Held) + " là hoa hồng tạm tính, rút được từ " + bal.NextRelease.In(vnLocation()).Format("02/01/2006") + ")"
		}
		return uuid.Nil, bank, withdrawRefusal{msg}
	}
	var id uuid.UUID
	if err := tx.QueryRow(ctx, `INSERT INTO withdrawals (tenant_id, publisher_id, amount, tax, status, bank_name, bank_account_number, bank_account_name)
VALUES ($1, $2, $3, $7, 'pending', $4, $5, $6) RETURNING id`, tenant, pub, amount, bank.Name, bank.Number, bank.Holder, plan.taxOn(amount)).Scan(&id); err != nil {
		return uuid.Nil, bank, err
	}
	return id, bank, tx.Commit(ctx)
}

// POST /wallet/withdrawals/{id}/cancel — take back my request while it waits.
var errWithdrawalOnOrder = errors.New("withdrawal is on a payment order")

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
	// Hủy có lý do (owner, 2026-10-26: "Cancel có lý do nha"): the reason is kept on the request (shown in the
	// member's history and on Duyệt rút tiền) and the people who handle withdrawals are told.
	var body struct {
		Reason string `json:"reason"`
	}
	_ = platformhttp.Decode(r, &body)
	reason := strings.TrimSpace(body.Reason)
	if n := len([]rune(reason)); n < 3 || n > 300 {
		badRequest(w, r, "Ghi lý do hủy (3–300 ký tự)")
		return
	}
	s.ensurePayoutGatewayColumns(ctx)
	if s.withdrawalOnOrder(ctx, id) {
		platformhttp.WriteError(w, r, http.StatusConflict, "on_order", "yêu cầu đang được kế toán xử lý chi, không hủy được nữa")
		return
	}
	// Review 2026-11-02: lock the row, then look at the payment order in a later statement (see settleWithdrawalTx).
	var amount int64
	err := func() error {
		tx, err := s.pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx)
		var cur, gate string
		if err := tx.QueryRow(ctx, `SELECT status, gateway_state FROM withdrawals WHERE id = $1 AND tenant_id = $2 AND publisher_id = $3 FOR UPDATE`, id, s.tenantOf(r), pub).Scan(&cur, &gate); err != nil {
			return err
		}
		var on bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM payment_order_lines WHERE withdrawal_id = $1 AND open)`, id).Scan(&on); err != nil {
			return err
		}
		if on {
			return errWithdrawalOnOrder
		}
		if cur != "pending" || gate == "processing" {
			return pgx.ErrNoRows
		}
		if err := tx.QueryRow(ctx, `UPDATE withdrawals SET status = 'cancelled', note = $2, decided_at = now() WHERE id = $1 AND status = 'pending' RETURNING amount`, id, reason).Scan(&amount); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}()
	if errors.Is(err, errWithdrawalOnOrder) {
		platformhttp.WriteError(w, r, http.StatusConflict, "on_order", "yêu cầu đang được kế toán xử lý chi, không hủy được nữa")
		return
	}
	if errors.Is(err, pgx.ErrNoRows) {
		platformhttp.WriteError(w, r, http.StatusConflict, "closed", "yêu cầu đã được xử lý")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	var name string
	_ = s.pool.QueryRow(ctx, `SELECT name FROM publishers WHERE id = $1`, pub).Scan(&name)
	s.notifyManagers(s.tenantOf(r), "mgr_withdraw_cancelled", map[string]string{"ten": name, "so_tien": vnd(amount), "ly_do": reason, "link": s.publicBase(ctx) + "/payment/payouts"})
	platformhttp.WriteData(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---- admin ----

// withdrawalList: withdrawals of one member (pub) or of everyone in scope.
func (s *Server) withdrawalList(ctx context.Context, tenant uuid.UUID, pub *uuid.UUID, scope *dataScope) ([]withdrawalView, error) {
	s.ensurePayoutGatewayColumns(ctx)
	q := `SELECT w.id, w.publisher_id, p.name, p.email, w.amount, w.status, w.bank_name, w.bank_account_number, w.bank_account_name, w.note, w.requested_at, w.decided_at,
  w.gateway, w.gateway_state, w.gateway_error, w.tax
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
		if err := rows.Scan(&v.ID, &v.Publisher, &v.Name, &v.Email, &v.Amount, &v.Status, &bn, &bno, &bh, &v.Note, &v.RequestedAt, &v.DecidedAt, &v.Gateway, &v.GatewayState, &v.GatewayError, &v.Tax); err != nil {
			return nil, err
		}
		if scope != nil && !scope.Publisher(v.Publisher) {
			continue
		}
		v.Bank = walletBank{Name: bn, Number: bno, Holder: bh}.label()
		v.Net = v.Amount - v.Tax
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
	rows, err := s.pool.Query(ctx, `SELECT c.id, c.publisher_id, p.name, c.period, c.gross, c.tax, c.amount, c.note, c.created_at, c.release_at
FROM wallet_credits c JOIN publishers p ON p.id = c.publisher_id WHERE c.tenant_id = $1 ORDER BY c.created_at DESC, p.name LIMIT 20000`, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	for rows.Next() {
		var c walletCreditView
		if rows.Scan(&c.ID, &c.Publisher, &c.Name, &c.Period, &c.Gross, &c.Tax, &c.Amount, &c.Note, &c.CreatedAt, &c.ReleaseAt) == nil && scope.Publisher(c.Publisher) {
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
  coalesce((SELECT sum(amount) FROM wallet_credits c WHERE c.publisher_id = p.id AND c.release_at > now()), 0)::bigint,
  (SELECT min(release_at) FROM wallet_credits c WHERE c.publisher_id = p.id AND c.release_at > now()),
  coalesce((SELECT sum(amount) FROM withdrawals x WHERE x.publisher_id = p.id AND x.status = 'pending'), 0)::bigint,
  coalesce((SELECT sum(amount) FROM withdrawals x WHERE x.publisher_id = p.id AND x.status = 'paid'), 0)::bigint,
  coalesce((SELECT sum(tax) FROM withdrawals x WHERE x.publisher_id = p.id AND x.status = 'paid'), 0)::bigint
FROM publishers p WHERE p.tenant_id = $1 AND EXISTS (SELECT 1 FROM wallet_credits c WHERE c.publisher_id = p.id) ORDER BY p.name`, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	var total walletBalance
	for rows.Next() {
		var b balanceRow
		if rows.Scan(&b.Publisher, &b.Name, &b.Credited, &b.Held, &b.NextRelease, &b.Pending, &b.Withdrawn, &b.TaxWithheld) == nil && scope.Publisher(b.Publisher) {
			b.Available = b.Credited - b.Held - b.Pending - b.Withdrawn
			b.Received = b.Withdrawn - b.TaxWithheld
			b.Code = codes[b.Publisher]
			balances = append(balances, b)
			total.Credited += b.Credited
			total.Held += b.Held
			if b.NextRelease != nil && (total.NextRelease == nil || b.NextRelease.Before(*total.NextRelease)) {
				total.NextRelease = b.NextRelease
			}
			total.Pending += b.Pending
			total.Withdrawn += b.Withdrawn
			total.Available += b.Available
			total.TaxWithheld += b.TaxWithheld
			total.Received += b.Received
		}
	}
	rows.Close()
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"total": total, "balances": balances, "credits": credits, "withdrawals": outs,
		"min_amount": s.payoutSettings(ctx, tenant).MinAmount, "tax_bps": s.payoutSettings(ctx, tenant).taxBps()})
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
	err := s.pool.QueryRow(r.Context(), `SELECT id, publisher_id, amount, tax, status, bank_name, bank_account_number, bank_account_name FROM withdrawals WHERE id = $1 AND tenant_id = $2`, id, s.tenantOf(r)).
		Scan(&v.ID, &v.Publisher, &v.Amount, &v.Tax, &v.Status, &bn, &bno, &bh)
	v.Net = v.Amount - v.Tax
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
	// A request on a payment order (Đối soát → Lệnh chi) is paid or dropped through the order, not here.
	if s.withdrawalOnOrder(ctx, v.ID) {
		platformhttp.WriteError(w, r, http.StatusConflict, "on_order", "yêu cầu đang nằm trong một lệnh chi, xử lý ở Đối soát → Lệnh chi")
		return
	}
	done, err := s.settleWithdrawal(ctx, s.tenantOf(r), actor, v, status, body.Note, s.appBase(r)+"/payment/wallet")
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if !done {
		platformhttp.WriteError(w, r, http.StatusConflict, "closed", "yêu cầu đã được xử lý")
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]bool{"ok": true})
}

// settleWithdrawal marks a pending request paid (signed payout slip, member told) or rejected (amount back to the
// balance, member told why); false when it was no longer pending. Used by the wallet page and by payment orders.
func (s *Server) settleWithdrawal(ctx context.Context, tenant, actor uuid.UUID, v withdrawalView, status, note, link string) (bool, error) {
	s.ensurePayoutGatewayColumns(ctx)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	done, err := s.settleWithdrawalTx(ctx, tx, tenant, actor, v, status, note, false)
	if err != nil || !done {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	s.settleAfter(ctx, tenant, v, status, note, link)
	return true, nil
}

// settleWithdrawalTx is the money part of settleWithdrawal, inside the caller's transaction. Review 2026-11-02: the row
// is locked first (FOR UPDATE) and "is it on a payment order / being sent by the gateway" is read by a LATER statement,
// so a request that was just taken onto an order (createPaymentOrder) or claimed by the gateway (sendWithdrawal) can
// never also be settled here: they all queue on this row. viaOrder: the caller is paying the order itself.
func (s *Server) settleWithdrawalTx(ctx context.Context, tx pgx.Tx, tenant, actor uuid.UUID, v withdrawalView, status, note string, viaOrder bool) (bool, error) {
	var cur, gate string
	if err := tx.QueryRow(ctx, `SELECT status, gateway_state FROM withdrawals WHERE id = $1 AND tenant_id = $2 FOR UPDATE`, v.ID, tenant).Scan(&cur, &gate); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	if cur != "pending" || gate == "processing" {
		return false, nil
	}
	if !viaOrder {
		var on bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM payment_order_lines WHERE withdrawal_id = $1 AND open)`, v.ID).Scan(&on); err != nil {
			return false, err
		}
		if on {
			return false, nil
		}
	}
	tag, err := tx.Exec(ctx, `UPDATE withdrawals SET status = $2, note = $3, decided_at = now(), decided_by = $4 WHERE id = $1 AND status = 'pending'`, v.ID, status, note, pgUUID(actor))
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// settleAfter: what follows a committed settle (signed slip, member told). Best effort, outside the transaction.
func (s *Server) settleAfter(ctx context.Context, tenant uuid.UUID, v withdrawalView, status, note, link string) {
	if status == "paid" {
		s.signPayoutSlip(ctx, tenant, v.ID, s.memberCodeOf(ctx, tenant, v.Publisher), v.Amount, v.Tax, v.Net, time.Now(), note)
		s.notifyPublisher(tenant, v.Publisher, "withdraw_paid", map[string]string{"so_tien": vnd(v.Net), "ngan_hang": v.Bank, "link": link})
	} else {
		s.notifyPublisher(tenant, v.Publisher, "withdraw_rejected", map[string]string{"so_tien": vnd(v.Amount), "ly_do": note, "link": link})
	}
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
	var held bool
	if err := tx.QueryRow(ctx, `SELECT publisher_id, amount, coalesce(release_at > now(), false) FROM wallet_credits WHERE id = $1 AND tenant_id = $2`, id, tenant).Scan(&pub, &amount, &held); err != nil || !s.dataScope(r).Publisher(pub) {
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
	if !held && bal.Available < amount { // a credit still held was never withdrawable, so it can always be taken back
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

// POST /wallet-credits/release {id} or {period} — số dư tạm becomes withdrawable now (owner, 2026-10-23: "Mở rút ngay").
func (s *Server) releaseWalletCredits(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "payments", "payments.manage") {
		return
	}
	var body struct {
		ID     string `json:"id"`
		Period string `json:"period"`
	}
	if err := platformhttp.Decode(r, &body); err != nil || (body.ID == "" && strings.TrimSpace(body.Period) == "") {
		badRequest(w, r, "chọn khoản hoặc kỳ cần mở rút")
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	scope := s.dataScope(r)
	q := `SELECT id, publisher_id, period, amount FROM wallet_credits WHERE tenant_id = $1 AND release_at > now() AND `
	arg := any(strings.TrimSpace(body.Period))
	if body.ID != "" {
		id, err := uuid.Parse(body.ID)
		if err != nil {
			badRequest(w, r, "khoản không hợp lệ")
			return
		}
		q, arg = q+`id = $2`, id
	} else {
		q += `period = $2`
	}
	rows, err := s.pool.Query(ctx, q, tenant, arg)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	type held struct {
		id, pub uuid.UUID
		period  string
		amount  int64
	}
	var list []held
	for rows.Next() {
		var h held
		if rows.Scan(&h.id, &h.pub, &h.period, &h.amount) == nil && scope.Publisher(h.pub) {
			list = append(list, h)
		}
	}
	rows.Close()
	link := s.appBase(r) + "/payment/wallet"
	for _, h := range list {
		if _, err := s.pool.Exec(ctx, `UPDATE wallet_credits SET release_at = NULL WHERE id = $1 AND tenant_id = $2`, h.id, tenant); err != nil {
			writeInternal(w, r, err)
			return
		}
		s.notifyPublisher(tenant, h.pub, "wallet_credited", map[string]string{"ky": h.period, "so_tien": vnd(h.amount), "trang_thai": "đã được mở, rút được ngay", "link": link})
	}
	_ = s.auditTenant(r, "wallet.release", fmt.Sprintf("%s%s: %d", body.ID, body.Period, len(list)))
	platformhttp.WriteData(w, http.StatusOK, map[string]int{"released": len(list)})
}

// RunWalletReleaseLoop: when a held credit reaches its release day it is withdrawable by itself (the balance reads
// release_at); every few minutes the members whose credits just opened are told so, once.
func (s *Server) RunWalletReleaseLoop(ctx context.Context) {
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	for {
		s.noticeReleasedCredits(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Server) noticeReleasedCredits(ctx context.Context) {
	rows, err := s.pool.Query(ctx, `UPDATE wallet_credits SET release_noticed = true
WHERE release_at IS NOT NULL AND release_at <= now() AND NOT release_noticed RETURNING tenant_id, publisher_id, period, amount`)
	if err != nil {
		return
	}
	type opened struct {
		tenant, pub uuid.UUID
		period      string
		amount      int64
	}
	var list []opened
	for rows.Next() {
		var o opened
		if rows.Scan(&o.tenant, &o.pub, &o.period, &o.amount) == nil {
			list = append(list, o)
		}
	}
	rows.Close()
	if len(list) == 0 {
		return
	}
	link := s.publicBase(ctx) + "/payment/wallet"
	for _, o := range list {
		s.notifyPublisher(o.tenant, o.pub, "wallet_credited", map[string]string{"ky": o.period, "so_tien": vnd(o.amount), "trang_thai": "đã tới ngày cho rút, rút được ngay", "link": link})
	}
}

// Thuế TNCN on withdrawal (owner, 2026-10-23): a credit adds its whole Hoa hồng to the balance and carries its tax
// (Hoa hồng × the % written when loading). A withdrawal uses the credits oldest first and keeps back their tax for the
// part it takes, so the member sees on each withdrawal how much tax was taken off.
type taxSegment struct {
	Amount int64 `json:"amount"` // still in the balance from one credit
	Tax    int64 `json:"tax"`    // its tax, for the whole of Amount
}
type taxPlan []taxSegment

// walletTaxPlanOf: what is left of each credit, in the order withdrawals use them, after the withdrawals already
// asked or paid.
func walletTaxPlanOf(ctx context.Context, db interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, tenant, pub uuid.UUID) (taxPlan, error) {
	var used int64
	if err := db.QueryRow(ctx, `SELECT coalesce(sum(amount), 0)::bigint FROM withdrawals WHERE tenant_id = $1 AND publisher_id = $2 AND status IN ('pending', 'paid')`, tenant, pub).Scan(&used); err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `SELECT amount, tax FROM wallet_credits WHERE tenant_id = $1 AND publisher_id = $2 ORDER BY coalesce(release_at, created_at), created_at, id`, tenant, pub)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	plan := taxPlan{}
	for rows.Next() {
		var amount, tax int64
		if err := rows.Scan(&amount, &tax); err != nil {
			return nil, err
		}
		if amount <= 0 {
			continue
		}
		if tax > amount {
			tax = amount
		}
		if used >= amount {
			used -= amount
			continue
		}
		left := amount - used
		plan = append(plan, taxSegment{Amount: left, Tax: (tax*left + amount/2) / amount})
		used = 0
	}
	return plan, rows.Err()
}

// taxOn: the tax kept back from a withdrawal of amount.
func (p taxPlan) taxOn(amount int64) int64 {
	var tax int64
	for _, s := range p {
		if amount <= 0 {
			break
		}
		take := min(amount, s.Amount)
		tax += (s.Tax*take + s.Amount/2) / s.Amount
		amount -= take
	}
	return tax
}

// due: the tax still to be kept back on what is in the balance.
func (p taxPlan) due() int64 {
	var t int64
	for _, s := range p {
		t += s.Tax
	}
	return t
}
