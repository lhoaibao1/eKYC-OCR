package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Lệnh chi (owner, 2026-10-30, Đối soát đợt 2: "duyệt 2 bước", UNC, Techcombank). Members' withdrawal requests
// (wallet.go) are grouped into a payment order:
//   Nháp → Chờ duyệt (Kế toán trình) → Đã duyệt / Từ chối (Giám đốc; never the person who made it) → Đã chi.
// An approved order gives the Techcombank batch-transfer file and one UNC per person; when the money has gone, the
// accountant enters the bank reference (and attaches the bank's UNC) and every request on it is marked paid exactly
// as the wallet page does (signed payout slip, member told). A request on an open order cannot be cancelled by the
// member, nor paid / refused one by one, nor sent by the payout gateway. Who makes and who approves is set by name in
// Cài đặt đối soát (SQLite tenant setting finance_roles): the HUB's roles are fixed.

const financeRolesKey = "finance_roles"

type financeCompany struct {
	Name          string `json:"name"`
	TaxCode       string `json:"tax_code"`
	Address       string `json:"address"`
	BankName      string `json:"bank_name"`
	BankBranch    string `json:"bank_branch"`
	AccountNumber string `json:"account_number"`
	AccountName   string `json:"account_name"`
}

type financeRoles struct {
	Makers    []string       `json:"makers"`    // tenant_user ids: Kế toán (lập lệnh chi)
	Approvers []string       `json:"approvers"` // tenant_user ids: Giám đốc (duyệt)
	Company   financeCompany `json:"company"`   // the paying account, printed on UNC
}

func (s *Server) financeRoles(ctx context.Context, tenant uuid.UUID) financeRoles {
	var f financeRoles
	if raw, _ := s.lite.TenantSetting(ctx, tenant, financeRolesKey); raw != "" {
		_ = json.Unmarshal([]byte(raw), &f)
	}
	return f
}

// financeRights: may this person make orders / approve them. With nobody named, the unit's admins do both.
func (s *Server) financeRights(r *http.Request) (canMake, approve bool, me uuid.UUID) {
	me, _ = platformhttp.TenantUserID(r.Context())
	f := s.financeRoles(r.Context(), s.tenantOf(r))
	admin := s.canRecordPartnerPay(r)
	approve = slices.Contains(f.Approvers, me.String()) || (len(f.Approvers) == 0 && admin)
	// Owner, 2026-10-31 / 2026-11-03: the Giám đốc approves orders — even their own — and must see the button that makes
	// one; with only a named accountant allowed, the owner saw an empty Lệnh chi page. Whoever may approve may also make.
	canMake = slices.Contains(f.Makers, me.String()) || approve || (len(f.Makers) == 0 && admin)
	return canMake, approve, me
}

// orderStatementsReady: pools that already have payment_order_statement_lines.
var orderStatementsReady sync.Map

// ensureOrderStatements: the lines of a payment order that come from a locked member statement (Đối soát nhân sự)
// instead of a member's withdrawal request. Owner, 2026-11-03: "đâu nhất thiết phải gửi mail mới được chốt và chuyển qua
// đánh lệnh đi tiền" — a locked statement is picked in Lập lệnh chi directly; no mail, no request from the member.
// Kept apart from payment_order_lines so the withdrawal flow is untouched.
func (s *Server) ensureOrderStatements(ctx context.Context) {
	s.ensureFinance(ctx)
	s.ensureMemberStatements(ctx)
	if _, ok := orderStatementsReady.Load(s.pool); ok {
		return
	}
	for _, q := range []string{
		`CREATE TABLE IF NOT EXISTS payment_order_statement_lines (
  order_id uuid NOT NULL REFERENCES payment_orders(id) ON DELETE CASCADE, statement_id uuid NOT NULL REFERENCES member_statements(id),
  publisher_id uuid NOT NULL, amount bigint NOT NULL, tax bigint NOT NULL DEFAULT 0, bank_name text NOT NULL DEFAULT '',
  bank_account_number text NOT NULL DEFAULT '', bank_account_name text NOT NULL DEFAULT '', open boolean NOT NULL DEFAULT true,
  PRIMARY KEY (order_id, statement_id))`,
		`CREATE UNIQUE INDEX IF NOT EXISTS payment_order_statement_lines_open_idx ON payment_order_statement_lines (statement_id) WHERE open`,
		// Kỳ chi (owner, 2026-11-03: "tạo lệnh chi kỳ mấy tháng mấy"): the month of the statements an order pays, YYYY-MM.
		`ALTER TABLE payment_orders ADD COLUMN IF NOT EXISTS period text NOT NULL DEFAULT ''`,
	} {
		if _, err := s.pool.Exec(ctx, q); err != nil {
			s.log.Warn("order statement lines", "err", err)
			return
		}
	}
	orderStatementsReady.Store(s.pool, true)
}

func (s *Server) withdrawalOnOrder(ctx context.Context, id uuid.UUID) bool {
	s.ensureFinance(ctx)
	var on bool
	_ = s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM payment_order_lines WHERE withdrawal_id = $1 AND open)`, id).Scan(&on)
	return on
}

// ---- Cài đặt đối soát ----

// GET /tenant/finance/settings
func (s *Server) getFinanceSettings(w http.ResponseWriter, r *http.Request) {
	if !s.financeGate(w, r) {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	names, _ := s.memberNames(ctx, tenant)
	people := []map[string]string{}
	for id, n := range names {
		people = append(people, map[string]string{"id": id.String(), "name": n.Name, "email": n.Email})
	}
	slices.SortFunc(people, func(a, b map[string]string) int { return strings.Compare(a["name"], b["name"]) })
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"roles": s.financeRoles(ctx, tenant), "people": people})
}

// PUT /tenant/finance/settings {makers, approvers, company}
func (s *Server) putFinanceSettings(w http.ResponseWriter, r *http.Request) {
	if !s.featureGate(w, r, "doi_soat_ketoan") {
		return
	}
	if !s.can(r, "settings.manage") || !s.dataScope(r).All {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "chỉ admin đổi cài đặt đối soát")
		return
	}
	var body financeRoles
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	names, _ := s.memberNames(ctx, tenant)
	clean := func(ids []string) ([]string, bool) {
		out := []string{}
		for _, v := range ids {
			id, err := uuid.Parse(v)
			if err != nil {
				return nil, false
			}
			if _, ok := names[id]; !ok {
				return nil, false
			}
			if !slices.Contains(out, id.String()) {
				out = append(out, id.String())
			}
		}
		return out, true
	}
	var ok1, ok2 bool
	body.Makers, ok1 = clean(body.Makers)
	body.Approvers, ok2 = clean(body.Approvers)
	if !ok1 || !ok2 {
		badRequest(w, r, "có người không còn trong đơn vị")
		return
	}
	c := &body.Company
	for _, f := range []*string{&c.Name, &c.TaxCode, &c.Address, &c.BankName, &c.BankBranch, &c.AccountNumber, &c.AccountName} {
		*f = strings.TrimSpace(*f)
		if utf8.RuneCountInString(*f) > 200 {
			badRequest(w, r, "mỗi ô tối đa 200 ký tự")
			return
		}
	}
	raw, _ := json.Marshal(body)
	if err := s.lite.SaveTenantSetting(ctx, tenant, financeRolesKey, string(raw)); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.financeAudit(ctx, tenant, "finance.settings", "", map[string]any{"makers": len(body.Makers), "approvers": len(body.Approvers)})
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"roles": body})
}

// ---- Lệnh chi ----

func (s *Server) orderGate(w http.ResponseWriter, r *http.Request) (canMake, approve bool, me uuid.UUID, ok bool) {
	if !s.featureGate(w, r, "doi_soat_ketoan") {
		return false, false, uuid.Nil, false
	}
	canMake, approve, me = s.financeRights(r)
	if !canMake && !approve {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "chỉ kế toán và người duyệt chi xem lệnh chi")
		return false, false, me, false
	}
	s.ensureFinance(r.Context())
	return canMake, approve, me, true
}

// GET /tenant/finance/payout-candidates — withdrawal requests waiting, not on an order, not with the payout gateway.
func (s *Server) payoutCandidates(w http.ResponseWriter, r *http.Request) {
	if _, _, _, ok := s.orderGate(w, r); !ok {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	s.ensurePayoutGatewayColumns(ctx)
	s.ensureOrderStatements(ctx)
	codes := s.publisherCodes(ctx, tenant)
	rows, err := s.pool.Query(ctx, `
SELECT w.id, w.publisher_id, p.name, w.amount, w.tax, w.bank_name, w.bank_account_number, w.bank_account_name, w.requested_at
FROM withdrawals w JOIN publishers p ON p.id = w.publisher_id
WHERE w.tenant_id = $1 AND w.status = 'pending' AND w.gateway_state IN ('', 'failed')
  AND NOT EXISTS (SELECT 1 FROM payment_order_lines l WHERE l.withdrawal_id = w.id AND l.open)
ORDER BY w.requested_at`, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, pub uuid.UUID
		var name, bn, bno, bh string
		var amount, tax int64
		var at time.Time
		if err := rows.Scan(&id, &pub, &name, &amount, &tax, &bn, &bno, &bh, &at); err != nil {
			writeInternal(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "publisher_id": pub, "name": name, "code": codes[pub], "amount": amount, "tax": tax, "net": amount - tax,
			"bank_name": bn, "bank_account_number": bno, "bank_account_name": bh, "requested_at": at, "bank_ready": bn != "" && bno != "" && bh != "", "kind": "withdrawal"})
	}
	rows.Close()
	// Locked member statements not yet on an order and not paid: their Thực nhận is what is paid (the bank is the member's profile).
	st, err := s.pool.Query(ctx, `
SELECT ms.id, ms.publisher_id, p.name, ms.gross, ms.tax, ms.period, COALESCE(ms.locked_at, ms.created_at),
  COALESCE(mp.bank_name, ''), COALESCE(mp.bank_account_number, ''), COALESCE(mp.bank_account_name, '')
FROM member_statements ms JOIN publishers p ON p.id = ms.publisher_id LEFT JOIN member_profiles mp ON mp.publisher_id = ms.publisher_id
WHERE ms.tenant_id = $1 AND ms.status = 'locked' AND ms.paid_at IS NULL AND ms.net > 0
  AND NOT EXISTS (SELECT 1 FROM payment_order_statement_lines l WHERE l.statement_id = ms.id AND l.open)
ORDER BY ms.period, p.name`, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer st.Close()
	for st.Next() {
		var id, pub uuid.UUID
		var name, period, bn, bno, bh string
		var gross, tax int64
		var at time.Time
		if err := st.Scan(&id, &pub, &name, &gross, &tax, &period, &at, &bn, &bno, &bh); err != nil {
			writeInternal(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "publisher_id": pub, "name": name, "code": codes[pub], "amount": gross, "tax": tax, "net": gross - tax,
			"bank_name": bn, "bank_account_number": bno, "bank_account_name": bh, "requested_at": at, "bank_ready": bn != "" && bno != "" && bh != "",
			"kind": "statement", "period": period})
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

var orderStatusVI = map[string]string{"draft": "Nháp", "submitted": "Chờ duyệt", "approved": "Đã duyệt", "rejected": "Từ chối", "paid": "Đã chi", "cancelled": "Đã hủy"}

// GET /tenant/finance/orders
func (s *Server) listPaymentOrders(w http.ResponseWriter, r *http.Request) {
	canMake, approve, me, ok := s.orderGate(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	names, _ := s.memberNames(ctx, tenant)
	who := func(uid *uuid.UUID) string {
		if uid == nil {
			return ""
		}
		var tu uuid.UUID
		if s.pool.QueryRow(ctx, `SELECT id FROM tenant_users WHERE tenant_id = $1 AND user_id = $2`, tenant, *uid).Scan(&tu) != nil {
			return ""
		}
		return names[tu].Name
	}
	s.ensureOrderStatements(ctx)
	files := s.financeFileMap(ctx, tenant, "order")
	type stSum struct {
		n           int
		amount, tax int64
	}
	stLines := map[uuid.UUID]stSum{}
	if sr, err := s.pool.Query(ctx, `SELECT l.order_id, count(*), COALESCE(sum(l.amount), 0)::bigint, COALESCE(sum(l.tax), 0)::bigint FROM payment_order_statement_lines l JOIN payment_orders o ON o.id = l.order_id WHERE o.tenant_id = $1 GROUP BY l.order_id`, tenant); err == nil {
		for sr.Next() {
			var oid uuid.UUID
			var x stSum
			if sr.Scan(&oid, &x.n, &x.amount, &x.tax) == nil {
				stLines[oid] = x
			}
		}
		sr.Close()
	}
	rows, err := s.pool.Query(ctx, `
SELECT o.id, o.code, o.period, o.status, o.note, o.created_by, o.created_at, o.submitted_at, o.decided_by, o.decided_at, o.decision_note, o.paid_by, o.paid_at, o.paid_on, o.bank_ref,
  count(l.withdrawal_id), COALESCE(sum(l.amount), 0)::bigint, COALESCE(sum(l.tax), 0)::bigint
FROM payment_orders o LEFT JOIN payment_order_lines l ON l.order_id = o.id
WHERE o.tenant_id = $1 GROUP BY o.id ORDER BY o.created_at DESC LIMIT 500`, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer rows.Close()
	type orow struct {
		id                                        uuid.UUID
		code, period, status, note, decision, ref string
		by, decidedBy, paidBy                     *uuid.UUID
		at                                        time.Time
		submitted, decided, paid                  *time.Time
		paidOn                                    *time.Time
		n                                         int
		amount, tax                               int64
	}
	var list []orow
	for rows.Next() {
		var o orow
		if err := rows.Scan(&o.id, &o.code, &o.period, &o.status, &o.note, &o.by, &o.at, &o.submitted, &o.decidedBy, &o.decided, &o.decision, &o.paidBy, &o.paid, &o.paidOn, &o.ref, &o.n, &o.amount, &o.tax); err != nil {
			writeInternal(w, r, err)
			return
		}
		x := stLines[o.id]
		o.n, o.amount, o.tax = o.n+x.n, o.amount+x.amount, o.tax+x.tax
		list = append(list, o)
	}
	rows.Close()
	myUser, _ := platformhttp.UserID(ctx)
	out := []map[string]any{}
	for _, o := range list {
		mine := o.by != nil && *o.by == myUser
		item := map[string]any{"id": o.id, "code": o.code, "period": o.period, "status": o.status, "status_label": orderStatusVI[o.status], "note": o.note,
			"created_by": who(o.by), "created_at": o.at, "submitted_at": o.submitted, "decided_by": who(o.decidedBy), "decided_at": o.decided,
			"decision_note": o.decision, "paid_by": who(o.paidBy), "paid_at": o.paid, "bank_ref": o.ref, "lines": o.n,
			"amount": o.amount, "tax": o.tax, "net": o.amount - o.tax, "files": files[o.id],
			"can_submit": canMake && o.status == "draft", "can_cancel": canMake && (o.status == "draft" || o.status == "submitted" || o.status == "approved"),
			"can_decide": approve && o.status == "submitted", "own": mine,
			"can_pay": (canMake || approve) && o.status == "approved"}
		if o.paidOn != nil {
			item["paid_on"] = o.paidOn.Format("2006-01-02")
		}
		out = append(out, item)
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"orders": out, "can_make": canMake, "can_approve": approve, "me": me})
}

// GET /tenant/finance/orders/{id}/lines
func (s *Server) paymentOrderLines(w http.ResponseWriter, r *http.Request) {
	if _, _, _, ok := s.orderGate(w, r); !ok {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	lines, err := s.orderLines(r.Context(), s.tenantOf(r), id)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, lines)
}

type orderLine struct {
	WithdrawalID  uuid.UUID `json:"withdrawal_id"` // uuid.Nil for a line from a member statement
	StatementID   uuid.UUID `json:"statement_id"`  // uuid.Nil for a line from a withdrawal request
	Kind          string    `json:"kind"`          // withdrawal | statement
	Period        string    `json:"period"`        // the statement's month (statement lines)
	PublisherID   uuid.UUID `json:"publisher_id"`
	Name          string    `json:"name"`
	Code          string    `json:"code"`
	Amount        int64     `json:"amount"`
	Tax           int64     `json:"tax"`
	Net           int64     `json:"net"`
	BankName      string    `json:"bank_name"`
	AccountNumber string    `json:"bank_account_number"`
	AccountName   string    `json:"bank_account_name"`
	Status        string    `json:"withdrawal_status"`
	Open          bool      `json:"open"`
}

func (s *Server) orderLines(ctx context.Context, tenant, order uuid.UUID) ([]orderLine, error) {
	s.ensureOrderStatements(ctx)
	codes := s.publisherCodes(ctx, tenant)
	rows, err := s.pool.Query(ctx, `
SELECT * FROM (
  SELECT l.withdrawal_id, '00000000-0000-0000-0000-000000000000'::uuid AS sid, 'withdrawal' AS kind, '' AS period, l.publisher_id, COALESCE(p.name, '') AS name, l.amount, l.tax,
    l.bank_name, l.bank_account_number, l.bank_account_name, w.status, l.open
  FROM payment_order_lines l JOIN payment_orders o ON o.id = l.order_id AND o.tenant_id = $2
  JOIN withdrawals w ON w.id = l.withdrawal_id LEFT JOIN publishers p ON p.id = l.publisher_id
  WHERE l.order_id = $1
  UNION ALL
  SELECT '00000000-0000-0000-0000-000000000000'::uuid, l.statement_id, 'statement', ms.period, l.publisher_id, COALESCE(p.name, ''), l.amount, l.tax,
    l.bank_name, l.bank_account_number, l.bank_account_name, CASE WHEN ms.paid_at IS NOT NULL THEN 'paid' ELSE 'pending' END, l.open
  FROM payment_order_statement_lines l JOIN payment_orders o ON o.id = l.order_id AND o.tenant_id = $2
  JOIN member_statements ms ON ms.id = l.statement_id LEFT JOIN publishers p ON p.id = l.publisher_id
  WHERE l.order_id = $1
) x ORDER BY name, period`, order, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []orderLine{}
	for rows.Next() {
		var l orderLine
		if err := rows.Scan(&l.WithdrawalID, &l.StatementID, &l.Kind, &l.Period, &l.PublisherID, &l.Name, &l.Amount, &l.Tax, &l.BankName, &l.AccountNumber, &l.AccountName, &l.Status, &l.Open); err != nil {
			return nil, err
		}
		l.Net = l.Amount - l.Tax
		l.Code = codes[l.PublisherID]
		out = append(out, l)
	}
	return out, rows.Err()
}

// POST /tenant/finance/orders {withdrawal_ids, note} — Kế toán lập lệnh chi (nháp).
func (s *Server) createPaymentOrder(w http.ResponseWriter, r *http.Request) {
	canMake, _, _, ok := s.orderGate(w, r)
	if !ok {
		return
	}
	if !canMake {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "chỉ kế toán lập lệnh chi")
		return
	}
	var body struct {
		WithdrawalIDs []uuid.UUID `json:"withdrawal_ids"`
		StatementIDs  []uuid.UUID `json:"statement_ids"` // locked member statements (Đối soát nhân sự)
		Period        string      `json:"period"`        // YYYY-MM the order pays; required with statements, which must be of that month
		Note          string      `json:"note"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	note := strings.TrimSpace(body.Note)
	period := strings.TrimSpace(body.Period)
	if period != "" && !memberPeriodRe.MatchString(period) {
		badRequest(w, r, "kỳ chi phải dạng năm-tháng, ví dụ 2026-10")
		return
	}
	if len(body.StatementIDs) > 0 && period == "" {
		badRequest(w, r, "chọn kỳ chi (tháng / năm) cho các đối soát")
		return
	}
	if n := len(body.WithdrawalIDs) + len(body.StatementIDs); n == 0 || n > 500 || utf8.RuneCountInString(note) > 300 {
		badRequest(w, r, "chọn từ 1 đến 500 khoản (yêu cầu rút tiền hoặc đối soát đã chốt); ghi chú tối đa 300 ký tự")
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	actor, _ := platformhttp.UserID(ctx)
	s.ensurePayoutGatewayColumns(ctx)
	s.ensureOrderStatements(ctx)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	now := time.Now().In(vnZone)
	// Review 2026-11-02: two accountants creating at once both got count(*)+1. One lock per unit for the number, and
	// max(suffix)+1 so a deleted order cannot make it repeat.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "payorder:"+tenant.String()); err != nil {
		writeInternal(w, r, err)
		return
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT coalesce(max(substring(code from '[0-9]+$')::int), 0) FROM payment_orders WHERE tenant_id = $1 AND code LIKE $2`, tenant, fmt.Sprintf("LC-%s-%%", now.Format("200601"))).Scan(&n); err != nil {
		writeInternal(w, r, err)
		return
	}
	code := fmt.Sprintf("LC-%s-%03d", now.Format("200601"), n+1)
	var id uuid.UUID
	if err := tx.QueryRow(ctx, `INSERT INTO payment_orders (tenant_id, code, note, created_by, period) VALUES ($1,$2,$3,$4,$5) RETURNING id`, tenant, code, note, pgUUID(actor), period).Scan(&id); err != nil {
		writeInternal(w, r, err)
		return
	}
	// Lock the requests in id order (no deadlock between two overlapping orders), THEN test each in a later statement:
	// the gateway (sendWithdrawal) and the member's cancel take the same row lock first.
	ids := slices.Clone(body.WithdrawalIDs)
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	ids = slices.Compact(ids)
	if _, err := tx.Exec(ctx, `SELECT id FROM withdrawals WHERE tenant_id = $1 AND id = ANY($2) ORDER BY id FOR UPDATE`, tenant, ids); err != nil {
		writeInternal(w, r, err)
		return
	}
	sids := slices.Clone(body.StatementIDs)
	slices.SortFunc(sids, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	sids = slices.Compact(sids)
	if len(sids) > 0 {
		if _, err := tx.Exec(ctx, `SELECT id FROM member_statements WHERE tenant_id = $1 AND id = ANY($2) ORDER BY id FOR UPDATE`, tenant, sids); err != nil {
			writeInternal(w, r, err)
			return
		}
	}
	for _, wid := range ids {
		tag, err := tx.Exec(ctx, `INSERT INTO payment_order_lines (order_id, withdrawal_id, publisher_id, amount, tax, bank_name, bank_account_number, bank_account_name)
SELECT $1, w.id, w.publisher_id, w.amount, w.tax, w.bank_name, w.bank_account_number, w.bank_account_name FROM withdrawals w
WHERE w.id = $2 AND w.tenant_id = $3 AND w.status = 'pending' AND w.gateway_state IN ('', 'failed')
  AND NOT EXISTS (SELECT 1 FROM payment_order_lines l WHERE l.withdrawal_id = w.id AND l.open)`, id, wid, tenant)
		if err != nil {
			writeInternal(w, r, err)
			return
		}
		if tag.RowsAffected() == 0 {
			badRequest(w, r, "có yêu cầu rút tiền đã được xử lý hoặc đã nằm trong lệnh chi khác, tải lại trang")
			return
		}
	}
	for _, sid := range sids {
		tag, err := tx.Exec(ctx, `INSERT INTO payment_order_statement_lines (order_id, statement_id, publisher_id, amount, tax, bank_name, bank_account_number, bank_account_name)
SELECT $1, ms.id, ms.publisher_id, ms.gross, ms.tax, COALESCE(mp.bank_name, ''), COALESCE(mp.bank_account_number, ''), COALESCE(mp.bank_account_name, '')
FROM member_statements ms LEFT JOIN member_profiles mp ON mp.publisher_id = ms.publisher_id
WHERE ms.id = $2 AND ms.tenant_id = $3 AND ms.period = $4 AND ms.status = 'locked' AND ms.paid_at IS NULL AND ms.net > 0
  AND NOT EXISTS (SELECT 1 FROM payment_order_statement_lines l WHERE l.statement_id = ms.id AND l.open)`, id, sid, tenant, period)
		if err != nil {
			writeInternal(w, r, err)
			return
		}
		if tag.RowsAffected() == 0 {
			badRequest(w, r, "có đối soát chưa chốt, không thuộc kỳ đã chọn, đã chi hoặc đã nằm trong lệnh chi khác, tải lại trang")
			return
		}
	}
	if err := tx.Commit(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.financeAudit(ctx, tenant, "finance.order.create", code, map[string]any{"requests": len(ids), "statements": len(sids), "period": period})
	platformhttp.WriteData(w, http.StatusCreated, map[string]any{"id": id, "code": code})
}

// orderStep moves an order from one status to the next; the caller has checked who may.
func (s *Server) orderStep(ctx context.Context, tenant, id uuid.UUID, from []string, set string, args ...any) (string, error) {
	var code string
	q := `UPDATE payment_orders SET ` + set + ` WHERE tenant_id = $1 AND id = $2 AND status = ANY($3) RETURNING code`
	err := s.pool.QueryRow(ctx, q, append([]any{tenant, id, from}, args...)...).Scan(&code)
	return code, err
}

// orderStepTx is orderStep inside the caller's transaction.
func orderStepTx(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID, from []string, set string, args ...any) (string, error) {
	var code string
	q := `UPDATE payment_orders SET ` + set + ` WHERE tenant_id = $1 AND id = $2 AND status = ANY($3) RETURNING code`
	err := tx.QueryRow(ctx, q, append([]any{tenant, id, from}, args...)...).Scan(&code)
	return code, err
}

func (s *Server) orderDecide(w http.ResponseWriter, r *http.Request, action string) {
	canMake, approve, _, ok := s.orderGate(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Note string `json:"note"`
	}
	_ = platformhttp.Decode(r, &body)
	note := strings.TrimSpace(body.Note)
	if utf8.RuneCountInString(note) > 500 {
		badRequest(w, r, "ghi chú tối đa 500 ký tự")
		return
	}
	ctx := r.Context()
	s.ensureOrderStatements(ctx)
	tenant := s.tenantOf(r)
	actor, _ := platformhttp.UserID(ctx)
	var createdBy *uuid.UUID
	_ = s.pool.QueryRow(ctx, `SELECT created_by FROM payment_orders WHERE tenant_id = $1 AND id = $2`, tenant, id).Scan(&createdBy)
	var code string
	var err error
	switch action {
	case "submit":
		if !canMake {
			platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "chỉ kế toán trình duyệt")
			return
		}
		code, err = s.orderStep(ctx, tenant, id, []string{"draft"}, `status = 'submitted', submitted_at = now()`)
	case "approve", "reject":
		if !approve {
			platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "chỉ người duyệt chi được duyệt")
			return
		}
		// The Giám đốc may approve an order they made themselves (owner, 2026-10-31: "t là Giám đốc mà t k tự duyệt
		// lệnh được"); the audit log keeps that it was their own.
		if createdBy != nil && *createdBy == actor && action == "approve" {
			note = strings.TrimSpace("Tự duyệt lệnh mình lập. " + note)
		}
		if action == "reject" && note == "" {
			badRequest(w, r, "ghi lý do từ chối")
			return
		}
		status := map[string]string{"approve": "approved", "reject": "rejected"}[action]
		code, err = s.orderStep(ctx, tenant, id, []string{"submitted"}, `status = $4, decided_by = $5, decided_at = now(), decision_note = $6`, status, pgUUID(actor), note)
	case "cancel":
		if !canMake {
			platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "chỉ kế toán hủy lệnh chi")
			return
		}
		code, err = s.orderStep(ctx, tenant, id, []string{"draft", "submitted", "approved"}, `status = 'cancelled', decision_note = CASE WHEN $4 = '' THEN decision_note ELSE $4 END`, note)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		platformhttp.WriteError(w, r, http.StatusConflict, "state", "lệnh chi đã đổi trạng thái, tải lại trang")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if action == "reject" || action == "cancel" {
		_, _ = s.pool.Exec(ctx, `UPDATE payment_order_lines SET open = false WHERE order_id = $1`, id)
		_, _ = s.pool.Exec(ctx, `UPDATE payment_order_statement_lines SET open = false WHERE order_id = $1`, id)
	}
	s.financeAudit(ctx, tenant, "finance.order."+action, code, map[string]any{"note": note})
	switch action {
	case "submit":
		s.dsNotify(tenant, s.dsApprovers(ctx, tenant), "order_submitted", "Lệnh chi "+code+" chờ duyệt", "Kế toán vừa trình lệnh chi "+code+".", "lenh-chi")
	case "approve", "reject":
		title := map[string]string{"approve": "Lệnh chi " + code + " đã được duyệt", "reject": "Lệnh chi " + code + " bị từ chối"}[action]
		team := s.dsFinanceTeam(ctx, tenant)
		if createdBy != nil {
			team = append(team, *createdBy)
		}
		s.dsNotify(tenant, team, "order_"+action, title, note, "lenh-chi")
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"id": id, "code": code})
}

func (s *Server) submitPaymentOrder(w http.ResponseWriter, r *http.Request) {
	s.orderDecide(w, r, "submit")
}
func (s *Server) approvePaymentOrder(w http.ResponseWriter, r *http.Request) {
	s.orderDecide(w, r, "approve")
}
func (s *Server) rejectPaymentOrder(w http.ResponseWriter, r *http.Request) {
	s.orderDecide(w, r, "reject")
}
func (s *Server) cancelPaymentOrder(w http.ResponseWriter, r *http.Request) {
	s.orderDecide(w, r, "cancel")
}

// POST /tenant/finance/orders/{id}/paid {paid_on, bank_ref, note} — the money has gone: every request still waiting
// on the order is marked paid (wallet.go settleWithdrawal); one cancelled meanwhile is left out and reported.
func (s *Server) payPaymentOrder(w http.ResponseWriter, r *http.Request) {
	canMake, approve, _, ok := s.orderGate(w, r)
	if !ok {
		return
	}
	if !canMake && !approve {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "không có quyền")
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		PaidOn  string `json:"paid_on"`
		BankRef string `json:"bank_ref"`
		Note    string `json:"note"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	day, err := time.ParseInLocation("2006-01-02", body.PaidOn, vnZone)
	ref := strings.TrimSpace(body.BankRef)
	if err != nil || day.After(time.Now().In(vnZone)) || ref == "" || utf8.RuneCountInString(ref) > 80 {
		badRequest(w, r, "nhập ngày chuyển (không ở tương lai) và số tham chiếu ngân hàng")
		return
	}
	// Review 2026-11-02: the order turning 'paid', every request on it turning 'paid' and the lines closing are ONE
	// transaction (before: the order committed first, and a drop in the loop left it 'paid' with requests still
	// pending and no way to run it again). It also outlives a closed browser tab. Locks: the order row first, then
	// the requests in id order — the same order createPaymentOrder / the gateway use.
	ctx := context.WithoutCancel(r.Context())
	tenant := s.tenantOf(r)
	actor, _ := platformhttp.UserID(ctx)
	s.ensurePayoutGatewayColumns(ctx)
	s.ensureOrderStatements(ctx)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	code, err := orderStepTx(ctx, tx, tenant, id, []string{"approved"}, `status = 'paid', paid_by = $4, paid_at = now(), paid_on = $5, bank_ref = $6`, pgUUID(actor), day, ref)
	if errors.Is(err, pgx.ErrNoRows) {
		platformhttp.WriteError(w, r, http.StatusConflict, "state", "lệnh chi chưa được duyệt hoặc đã chi")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	lines, err := s.orderLines(ctx, tenant, id)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	// Same lock order as createPaymentOrder: requests first, then statements, each by id.
	slices.SortFunc(lines, func(a, b orderLine) int {
		if a.Kind != b.Kind {
			return strings.Compare(b.Kind, a.Kind) // "withdrawal" before "statement"
		}
		return strings.Compare(a.WithdrawalID.String()+a.StatementID.String(), b.WithdrawalID.String()+b.StatementID.String())
	})
	note := strings.TrimSpace(code + " · " + ref + " · " + strings.TrimSpace(body.Note))
	link := s.publicBase(ctx) + "/payment/wallet"
	type settled struct {
		v withdrawalView
	}
	var done []settled
	var skipped int
	var statementsDone []orderLine
	for _, l := range lines {
		if !l.Open {
			continue
		}
		if l.Kind == "statement" {
			// A member statement: mark it paid (row locked; it must still be locked and unpaid).
			var st string
			var paidAt *time.Time
			err := tx.QueryRow(ctx, `SELECT status, paid_at FROM member_statements WHERE id = $1 AND tenant_id = $2 FOR UPDATE`, l.StatementID, tenant).Scan(&st, &paidAt)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				writeInternal(w, r, err)
				return
			}
			if err != nil || st != "locked" || paidAt != nil {
				skipped++
				continue
			}
			if _, err := tx.Exec(ctx, `UPDATE member_statements SET paid_at = now(), paid_order = $2, paid_ref = $3, updated_at = now() WHERE id = $1`, l.StatementID, id, ref); err != nil {
				writeInternal(w, r, err)
				return
			}
			statementsDone = append(statementsDone, l)
			continue
		}
		v := withdrawalView{ID: l.WithdrawalID, Publisher: l.PublisherID, Amount: l.Amount, Tax: l.Tax, Net: l.Net,
			Bank: walletBank{Name: l.BankName, Number: l.AccountNumber, Holder: l.AccountName}.label()}
		ok, err := s.settleWithdrawalTx(ctx, tx, tenant, actor, v, "paid", note, true)
		if err != nil {
			writeInternal(w, r, err) // rolls everything back: the order stays 'approved' and can be paid again
			return
		}
		if ok {
			done = append(done, settled{v})
		} else {
			skipped++ // cancelled meanwhile, or the gateway has it
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE payment_order_lines SET open = false WHERE order_id = $1`, id); err != nil {
		writeInternal(w, r, err)
		return
	}
	if _, err := tx.Exec(ctx, `UPDATE payment_order_statement_lines SET open = false WHERE order_id = $1`, id); err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	paid := len(done) + len(statementsDone)
	for _, l := range statementsDone {
		s.signPayoutSlip(ctx, tenant, l.StatementID, s.memberCodeOf(ctx, tenant, l.PublisherID), l.Amount, l.Tax, l.Net, time.Now(), note)
		s.dsNotify(tenant, []uuid.UUID{s.publisherUser(ctx, tenant, l.PublisherID)}, "my_money", "Đã chi "+groupThousands(l.Net)+" đ cho bạn", "Lệnh chi "+code+" · đối soát "+l.Period+" · "+day.Format("02/01/2006"), "")
	}
	for _, d := range done {
		s.settleAfter(ctx, tenant, d.v, "paid", note, link)
		s.dsNotify(tenant, []uuid.UUID{s.publisherUser(ctx, tenant, d.v.Publisher)}, "my_money", "Đã chi "+groupThousands(d.v.Net)+" đ cho bạn", "Lệnh chi "+code+" · "+day.Format("02/01/2006"), "")
	}
	s.financeAudit(ctx, tenant, "finance.order.paid", code, map[string]any{"paid": paid, "skipped": skipped, "bank_ref": ref})
	s.dsNotify(tenant, s.dsFinanceTeam(ctx, tenant), "order_paid", "Lệnh chi "+code+" đã chi", fmt.Sprintf("%d khoản đã chuyển · %s", paid, ref), "lenh-chi")
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"code": code, "paid": paid, "skipped": skipped})
}

// GET /tenant/finance/orders/{id}/bank-file — the Techcombank batch-transfer file (Excel) of an approved order.
func (s *Server) paymentOrderBankFile(w http.ResponseWriter, r *http.Request) {
	if _, _, _, ok := s.orderGate(w, r); !ok {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	var code, status string
	if err := s.pool.QueryRow(ctx, `SELECT code, status FROM payment_orders WHERE tenant_id = $1 AND id = $2`, tenant, id).Scan(&code, &status); err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "không thấy lệnh chi")
		return
	}
	if status != "approved" && status != "paid" {
		badRequest(w, r, "lệnh chi phải được duyệt mới xuất file chuyển tiền")
		return
	}
	lines, err := s.orderLines(ctx, tenant, id)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	company := s.financeRoles(ctx, tenant).Company
	from := strings.Join(strings.Fields(company.AccountNumber), "")
	if from == "" || len(from) > 14 {
		badRequest(w, r, "nhập số tài khoản công ty (tối đa 14 số) ở Cài đặt → Lệnh chi & UNC trước khi xuất file Techcombank")
		return
	}
	batch, missing := techcombankBatchSheet(code, from, lines)
	sheets := []xlsxSheet{batch}
	if len(missing.Rows) > 1 {
		sheets = append(sheets, missing)
	}
	data, err := writeXLSX(sheets)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	s.financeAudit(ctx, tenant, "finance.order.bankfile", code, map[string]any{"lines": len(batch.Rows) - 1, "missing_codes": len(missing.Rows) - 1})
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	// Techcombank refuses file names with anything but letters, digits and "_" (owner, 2026-10-31: "Tên tệp chứa ký
	// tự không hợp lệ"); the time keeps every download a new name, so the browser adds no " (2)".
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, tcbFileName(code, time.Now())))
	_, _ = w.Write(data)
}

// Techcombank "chuyển tiền theo lô" (owner, 2026-10-31, files in Techcombank/: Payroll_Mixed.xlsx is the upload
// template, DomesticBeneficiaryBank.xlsx the bank codes — "tech nó lại lựa theo mã chứ k phải tên"): the exact 8
// columns of the Mixed template, header texts as Techcombank wrote them, one row per open line. The bank is the
// 8-digit Techcombank code of the member's bank (refdata/banks.json "tcb"); a bank without one is left empty and
// listed on the second sheet so the file is fixed before upload. Names and descriptions without diacritics.
var tcbHead = []string{
	"Reference number\r\nSố tham chiếu \r\n(Nhập ký tự số/chữ. Tránh các ký tự đặc biệt)",
	"From Account\r\nTài khoản chuyển tiền\r\n(Nhập tối đa 14 ký tự số) ",
	"Amount (VND)\r\nSố tiền\r\n(Chỉ nhập ký tự số)\r\n",
	"Beneficiary name\r\nTên người thụ hưởng\r\n(Nhập ký tự số và chữ)",
	"Beneficiary Account\r\nTài khoản đích\r\n(Nhập ký tự số và chữ)",
	"Description\r\nDiễn giải\r\n(Nhập tối đa 210 ký tự. Tránh các ký tự đặc biệt)",
	"Beneficiary Bank code\r\nMã ngân hàng hưởng\r\n(Nhập 8 ký tự số)",
	"Beneficiary Bank name\r\nTên ngân hàng hưởng\r\n(Không bắt buộc nhập)",
}

// bankTCB: the Techcombank code and short name of the bank a member wrote (short name, code or full name).
func bankTCB(name string) (code, short string) {
	n := strings.ToLower(strings.TrimSpace(name))
	if n == "" {
		return "", ""
	}
	for _, b := range bankList() {
		if strings.ToLower(b.ShortName) == n || strings.ToLower(b.Code) == n || strings.ToLower(b.Name) == n {
			short = strings.ToUpper(b.Code)
			if short == "MB" {
				short = "MBB" // as Techcombank writes it
			}
			return b.TCB, short
		}
	}
	return "", ""
}

// tcbText: only letters, digits and spaces, without diacritics, upper case optional, cut to n runes.
func tcbText(s string, n int, upper bool) string {
	s = asciiFold(s)
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == ' ':
			b.WriteRune(r)
		default:
			b.WriteRune(' ')
		}
	}
	out := strings.Join(strings.Fields(b.String()), " ")
	if upper {
		out = strings.ToUpper(out)
	}
	if len(out) > n {
		out = strings.TrimSpace(out[:n])
	}
	return out
}

func techcombankBatchSheet(code, fromAccount string, lines []orderLine) (xlsxSheet, xlsxSheet) {
	rows := [][]xlsxCell{}
	hr := make([]xlsxCell, len(tcbHead))
	for i, h := range tcbHead {
		hr[i] = xlsxCell{Text: h, Style: 1}
	}
	rows = append(rows, hr)
	missing := [][]xlsxCell{{{Text: "Số tham chiếu", Style: 1}, {Text: "Người thụ hưởng", Style: 1}, {Text: "Ngân hàng đã khai", Style: 1}, {Text: "Cần làm", Style: 1}}}
	ref := strings.ReplaceAll(tcbText(code, 64, true), " ", "") // the order code without separators, then the line
	n := 0
	for _, l := range lines {
		if !l.Open && l.Status != "paid" {
			continue
		}
		n++
		reference := fmt.Sprintf("%s%03d", ref, n)
		bank, short := bankTCB(l.BankName)
		name := tcbText(l.AccountName, 70, true)
		if bank == "" {
			missing = append(missing, []xlsxCell{{Text: reference}, {Text: name}, {Text: l.BankName}, {Text: "Điền mã 8 số theo danh sách Techcombank (DomesticBeneficiaryBank) vào cột G"}})
		}
		rows = append(rows, []xlsxCell{
			{Text: reference},
			{Text: fromAccount},
			{Text: strconv.FormatInt(l.Net, 10)},
			{Text: name},
			{Text: strings.TrimSpace(l.AccountNumber)},
			{Text: tcbText("3RDHub Vietnam TT hoa hong "+code+" "+l.Code, 210, false)},
			{Text: bank},
			{Text: short},
		})
	}
	return xlsxSheet{Name: "Payroll mix file", Widths: []float64{23, 23, 19, 40, 26, 40, 20, 20}, Rows: rows, Freeze: true},
		xlsxSheet{Name: "Thieu ma ngan hang", Widths: []float64{20, 36, 30, 70}, Rows: missing}
}

// tcbFileName: "LC202610001_TCB_20261031_105300.xlsx" — only letters, digits and "_".
func tcbFileName(code string, at time.Time) string {
	return strings.ReplaceAll(tcbText(code, 64, true), " ", "") + "_TCB_" + at.In(vnZone).Format("20060102_150405") + ".xlsx"
}
