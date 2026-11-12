package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Đối soát — thu từ đối tác (owner, 2026-10-30: "đối soát xịn lên all chức năng thanh toán + nghiệp vụ kế toán"),
// on doisoat.3rdvn.io.vn for the admin:
//   - Tiền về (báo có): a bank receipt from a partner — amount, day, bank reference, the statement file — spread over
//     that partner's cases (oldest first, or as typed); what is not spread yet stays "chưa phân bổ".
//   - Biên bản đối soát: a partner's cases of one approval month, frozen when made; draft → sent → confirmed (with
//     the partner's figure and the difference explained) → locked; invoice number / date / amount; the signed file.
//   - Chứng từ: files on a receipt or a statement, sealed on disk like lost-order proof (area "finance").
// Tables: migrations/0020_finance.sql. Paying people (đề nghị chi, duyệt, UNC) is đợt 2.

var areaFinance = fileArea{key: "finance", dir: (*Server).financeDir}

func (s *Server) financeDir() string { return filepath.Join(filepath.Dir(s.brandDir()), "finance") }

var financeOnce sync.Once

func (s *Server) ensureFinance(ctx context.Context) {
	s.ensurePartnerPayments(ctx)
	financeOnce.Do(func() {
		for _, q := range []string{
			`CREATE TABLE IF NOT EXISTS finance_receipts (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  advertiser_id uuid REFERENCES advertisers(id), amount bigint NOT NULL CHECK (amount > 0), received_on date NOT NULL,
  bank_ref text NOT NULL DEFAULT '', note text NOT NULL DEFAULT '', created_by uuid, created_at timestamptz NOT NULL DEFAULT now())`,
			`CREATE INDEX IF NOT EXISTS finance_receipts_tenant_idx ON finance_receipts (tenant_id, received_on DESC)`,
			`ALTER TABLE partner_payments ADD COLUMN IF NOT EXISTS receipt_id uuid REFERENCES finance_receipts(id) ON DELETE CASCADE`,
			`CREATE TABLE IF NOT EXISTS finance_statements (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  advertiser_id uuid NOT NULL REFERENCES advertisers(id), period text NOT NULL,
  status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'sent', 'confirmed', 'locked')),
  our_amount bigint NOT NULL DEFAULT 0, partner_amount bigint, diff_note text NOT NULL DEFAULT '',
  invoice_no text NOT NULL DEFAULT '', invoice_date date, invoice_amount bigint, created_by uuid,
  created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, advertiser_id, period))`,
			`CREATE TABLE IF NOT EXISTS finance_statement_items (
  statement_id uuid NOT NULL REFERENCES finance_statements(id) ON DELETE CASCADE,
  conversion_id uuid NOT NULL REFERENCES conversions(id) ON DELETE CASCADE, owed bigint NOT NULL DEFAULT 0,
  PRIMARY KEY (statement_id, conversion_id))`,
			`CREATE TABLE IF NOT EXISTS finance_files (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  owner_kind text NOT NULL, owner_id uuid NOT NULL, stored text NOT NULL, name text NOT NULL, mime text NOT NULL,
  size int NOT NULL, uploaded_by uuid, created_at timestamptz NOT NULL DEFAULT now())`,
			`CREATE INDEX IF NOT EXISTS finance_files_owner_idx ON finance_files (tenant_id, owner_kind, owner_id)`,
			`ALTER TABLE finance_statements ADD COLUMN IF NOT EXISTS vat_mode text NOT NULL DEFAULT 'none' CHECK (vat_mode IN ('none','exclusive','inclusive'))`,
			`ALTER TABLE finance_statements ADD COLUMN IF NOT EXISTS vat_rate_bps integer NOT NULL DEFAULT 0 CHECK (vat_rate_bps BETWEEN 0 AND 10000)`,
			// Hóa đơn (owner, 2026-11-01: "t có ký cá nhân và cty … thêm số hóa đơn để biết lưu mà sau này tìm … thuế vẫn
			// tính như nhau"): which contract the money is under — "vat" Có xuất VAT (invoice number kept) or "tncn"
			// Không VAT, trừ TNCN (personal). A label for finding it later; the VAT sums do not change.
			`ALTER TABLE finance_statements ADD COLUMN IF NOT EXISTS invoice_kind text NOT NULL DEFAULT 'vat' CHECK (invoice_kind IN ('vat','tncn'))`,
			`ALTER TABLE finance_receipts ADD COLUMN IF NOT EXISTS vat_amount bigint NOT NULL DEFAULT 0 CHECK (vat_amount >= 0 AND vat_amount <= amount)`,
			// When a statement was locked: the day the T+1 part of its cases falls due (payout_plan_setting.go).
			`ALTER TABLE finance_statements ADD COLUMN IF NOT EXISTS locked_at timestamptz`,
			`ALTER TABLE finance_statements ADD COLUMN IF NOT EXISTS statement_no text NOT NULL DEFAULT ''`,
			// Tiền về recorded from a statement belongs to it: Đã nhận = these receipts (finance_statement_actions.go).
			`ALTER TABLE finance_receipts ADD COLUMN IF NOT EXISTS statement_id uuid REFERENCES finance_statements(id) ON DELETE SET NULL`,
			`UPDATE finance_receipts r SET statement_id = st.id FROM finance_statements st JOIN advertisers a ON a.id = st.advertiser_id
WHERE r.statement_id IS NULL AND r.tenant_id = st.tenant_id AND r.advertiser_id = st.advertiser_id AND r.note = 'Biên bản ' || a.name || ' kỳ ' || st.period`,
			// Ngoại lệ (finance_exceptions.go): a case reconciled in another month, and money adjustments on a statement.
			`CREATE TABLE IF NOT EXISTS finance_case_period (
  tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE, conversion_id uuid NOT NULL REFERENCES conversions(id) ON DELETE CASCADE,
  period text NOT NULL, note text NOT NULL, created_by uuid, created_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY (tenant_id, conversion_id))`,
			// Every move of a case between months, to show and to roll back (owner, 2026-10-31: "chuyển kỳ k có lịch sử").
			`CREATE TABLE IF NOT EXISTS finance_case_moves (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  advertiser_id uuid NOT NULL, conversion_id uuid NOT NULL REFERENCES conversions(id) ON DELETE CASCADE,
  from_period text NOT NULL, from_override text NOT NULL DEFAULT '', to_period text NOT NULL, note text NOT NULL,
  created_by uuid, created_at timestamptz NOT NULL DEFAULT now(), undone_by uuid, undone_at timestamptz)`,
			`CREATE INDEX IF NOT EXISTS finance_case_moves_idx ON finance_case_moves (tenant_id, advertiser_id, created_at DESC)`,
			`CREATE TABLE IF NOT EXISTS finance_statement_adjustments (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  statement_id uuid NOT NULL REFERENCES finance_statements(id) ON DELETE CASCADE, conversion_id uuid REFERENCES conversions(id) ON DELETE SET NULL,
  amount bigint NOT NULL CHECK (amount <> 0), note text NOT NULL, created_by uuid, created_at timestamptz NOT NULL DEFAULT now())`,
			// Lệnh chi (payment_orders.go, migrations/0021).
			`CREATE TABLE IF NOT EXISTS payment_orders (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE, code text NOT NULL,
  status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'submitted', 'approved', 'rejected', 'paid', 'cancelled')),
  note text NOT NULL DEFAULT '', created_by uuid, created_at timestamptz NOT NULL DEFAULT now(), submitted_at timestamptz,
  decided_by uuid, decided_at timestamptz, decision_note text NOT NULL DEFAULT '', paid_by uuid, paid_at timestamptz, paid_on date,
  bank_ref text NOT NULL DEFAULT '', UNIQUE (tenant_id, code))`,
			`CREATE TABLE IF NOT EXISTS payment_order_lines (
  order_id uuid NOT NULL REFERENCES payment_orders(id) ON DELETE CASCADE, withdrawal_id uuid NOT NULL REFERENCES withdrawals(id),
  publisher_id uuid NOT NULL, amount bigint NOT NULL, tax bigint NOT NULL DEFAULT 0, bank_name text NOT NULL DEFAULT '',
  bank_account_number text NOT NULL DEFAULT '', bank_account_name text NOT NULL DEFAULT '', open boolean NOT NULL DEFAULT true,
  PRIMARY KEY (order_id, withdrawal_id))`,
			`CREATE UNIQUE INDEX IF NOT EXISTS payment_order_lines_open_idx ON payment_order_lines (withdrawal_id) WHERE open`,
		} {
			if _, err := s.pool.Exec(ctx, q); err != nil {
				s.log.Warn("finance tables", "err", err)
			}
		}
	})
}

// financeGate: the admin who may enter money (canRecordPartnerPay), with the tables in place.
func (s *Server) financeGate(w http.ResponseWriter, r *http.Request) bool {
	if !s.featureGate(w, r, "doi_soat_ketoan") {
		return false
	}
	if !s.canRecordPartnerPay(r) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "chỉ admin làm đối soát")
		return false
	}
	s.ensureFinance(r.Context())
	return true
}

func (s *Server) financeAudit(ctx context.Context, tenant uuid.UUID, action, target string, meta map[string]any) {
	actor, _ := platformhttp.UserID(ctx)
	raw, _ := json.Marshal(meta)
	_ = s.q.InsertTenantAudit(ctx, dbgen.InsertTenantAuditParams{
		TenantID: tenant, ActorUserID: pgUUID(actor), Action: action, Target: target, Metadata: string(raw), RequestID: platformhttp.RequestID(ctx),
	})
}

// ---- Tiền về ----

type allocation struct {
	ConversionID uuid.UUID `json:"conversion_id"`
	Amount       int64     `json:"amount"`
}

// GET /tenant/finance/receipts
func (s *Server) listReceipts(w http.ResponseWriter, r *http.Request) {
	if !s.financeGate(w, r) {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	files := s.financeFileMap(ctx, tenant, "receipt")
	rows, err := s.pool.Query(ctx, `
SELECT f.id, f.advertiser_id, COALESCE(a.name, ''), f.amount,f.vat_amount, f.received_on, f.bank_ref, f.note, f.created_at,
  COALESCE((SELECT sum(amount) FROM partner_payments pp WHERE pp.receipt_id = f.id), 0)::bigint,
  (SELECT count(*) FROM partner_payments pp WHERE pp.receipt_id = f.id)
FROM finance_receipts f LEFT JOIN advertisers a ON a.id = f.advertiser_id
WHERE f.tenant_id = $1 ORDER BY f.received_on DESC, f.created_at DESC`, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id uuid.UUID
		var adv *uuid.UUID
		var partner, ref, note string
		var amount, vat, spread int64
		var cases int
		var on, at time.Time
		if err := rows.Scan(&id, &adv, &partner, &amount, &vat, &on, &ref, &note, &at, &spread, &cases); err != nil {
			writeInternal(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "advertiser_id": adv, "partner": partner, "amount": amount, "received_on": on.Format("2006-01-02"),
			"bank_ref": ref, "note": note, "created_at": at, "vat_amount": vat, "net_amount": amount - vat, "allocated": spread, "unallocated": amount - vat - spread, "cases": cases, "files": files[id]})
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

// POST /tenant/finance/receipts {advertiser_id, amount, received_on, bank_ref, note, allocations?, auto?}
func (s *Server) createReceipt(w http.ResponseWriter, r *http.Request) {
	if !s.financeGate(w, r) {
		return
	}
	var body struct {
		AdvertiserID uuid.UUID    `json:"advertiser_id"`
		Amount       int64        `json:"amount"`
		VatAmount    int64        `json:"vat_amount"`
		ReceivedOn   string       `json:"received_on"`
		BankRef      string       `json:"bank_ref"`
		Note         string       `json:"note"`
		Auto         bool         `json:"auto"`
		Allocations  []allocation `json:"allocations"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	day, err := time.ParseInLocation("2006-01-02", body.ReceivedOn, vnZone)
	if err != nil || day.After(time.Now().In(vnZone)) {
		badRequest(w, r, "ngày tiền về không hợp lệ (không được ở tương lai)")
		return
	}
	if body.Amount <= 0 || body.Amount > 9_000_000_000_000_000 || body.VatAmount < 0 || body.VatAmount > body.Amount {
		badRequest(w, r, "số tiền phải lớn hơn 0")
		return
	}
	ref, note := strings.TrimSpace(body.BankRef), strings.TrimSpace(body.Note)
	if utf8.RuneCountInString(ref) > 80 || utf8.RuneCountInString(note) > 300 {
		badRequest(w, r, "số tham chiếu tối đa 80 ký tự, ghi chú 300 ký tự")
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	var advName string
	if err := s.pool.QueryRow(ctx, `SELECT name FROM advertisers WHERE tenant_id = $1 AND id = $2`, tenant, body.AdvertiserID).Scan(&advName); err != nil {
		badRequest(w, r, "chọn đối tác")
		return
	}
	actor, _ := platformhttp.UserID(ctx)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	var id uuid.UUID
	if err := tx.QueryRow(ctx, `INSERT INTO finance_receipts (tenant_id, advertiser_id, amount, received_on, bank_ref, note, created_by,vat_amount)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`, tenant, body.AdvertiserID, body.Amount, day, ref, note, pgUUID(actor), body.VatAmount).Scan(&id); err != nil {
		writeInternal(w, r, err)
		return
	}
	allocs := body.Allocations
	if body.Auto {
		if allocs, err = s.oldestFirst(ctx, tx, tenant, body.AdvertiserID, body.Amount-body.VatAmount); err != nil {
			writeInternal(w, r, err)
			return
		}
	}
	spread, msg, err := s.allocate(ctx, tx, tenant, body.AdvertiserID, id, day, note, body.Amount-body.VatAmount, allocs)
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
	s.financeAudit(ctx, tenant, "finance.receipt.create", id.String(), map[string]any{"partner": advName, "amount": body.Amount, "allocated": spread})
	s.dsNotify(tenant, s.dsFinanceTeam(ctx, tenant), "receipt", "Tiền về "+groupThousands(body.Amount)+" đ từ "+advName, ref, "tien-ve")
	platformhttp.WriteData(w, http.StatusCreated, map[string]any{"id": id, "allocated": spread, "vat_amount": body.VatAmount, "unallocated": body.Amount - body.VatAmount - spread})
}

// POST /tenant/finance/receipts/{id}/allocate {allocations?, auto?} — spread what is left of a receipt.
func (s *Server) allocateReceipt(w http.ResponseWriter, r *http.Request) {
	if !s.financeGate(w, r) {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Auto        bool         `json:"auto"`
		Allocations []allocation `json:"allocations"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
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
	var adv uuid.UUID
	var amount, spread int64
	var day time.Time
	var note string
	if err := tx.QueryRow(ctx, `SELECT advertiser_id, amount-vat_amount, received_on, note, COALESCE((SELECT sum(amount) FROM partner_payments WHERE receipt_id = f.id), 0)::bigint
FROM finance_receipts f WHERE tenant_id = $1 AND id = $2 FOR UPDATE`, tenant, id).Scan(&adv, &amount, &day, &note, &spread); err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "không thấy khoản tiền về này")
		return
	}
	allocs := body.Allocations
	if body.Auto {
		if allocs, err = s.oldestFirst(ctx, tx, tenant, adv, amount-spread); err != nil {
			writeInternal(w, r, err)
			return
		}
	}
	more, msg, err := s.allocate(ctx, tx, tenant, adv, id, day, note, amount-spread, allocs)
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
	s.financeAudit(ctx, tenant, "finance.receipt.allocate", id.String(), map[string]any{"allocated": more})
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"allocated": spread + more, "unallocated": amount - spread - more})
}

// oldestFirst: the partner's cases with something left, oldest approval first, until the money runs out.
func (s *Server) oldestFirst(ctx context.Context, tx pgx.Tx, tenant, adv uuid.UUID, money int64) ([]allocation, error) {
	rows, err := tx.Query(ctx, `
SELECT c.id, COALESCE(c.advertiser_payout, 0) - (SELECT COALESCE(sum(amount), 0) FROM partner_payments WHERE conversion_id = c.id)::bigint AS left_
FROM conversions c JOIN projects pr ON pr.id = c.project_id
WHERE c.tenant_id = $1 AND pr.advertiser_id = $2 AND c.status = 'approved' AND COALESCE(c.advertiser_payout, 0) > 0
ORDER BY CASE WHEN c.project_id=ANY($3::uuid[]) THEN c.created_at ELSE COALESCE(c.approved_at,c.created_at) END, c.id`, tenant, adv, s.orderDateProjects(ctx, tenant))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []allocation
	for rows.Next() && money > 0 {
		var id uuid.UUID
		var left int64
		if err := rows.Scan(&id, &left); err != nil {
			return nil, err
		}
		if left <= 0 {
			continue
		}
		take := min(left, money)
		out = append(out, allocation{ConversionID: id, Amount: take})
		money -= take
	}
	return out, rows.Err()
}

// allocate writes partner_payments rows for a receipt; msg is a validation problem to show.
func (s *Server) allocate(ctx context.Context, tx pgx.Tx, tenant, adv, receipt uuid.UUID, day time.Time, note string, budget int64, allocs []allocation) (int64, string, error) {
	var total int64
	for _, a := range allocs {
		if a.Amount <= 0 {
			return 0, "số phân bổ phải lớn hơn 0", nil
		}
		var owed, got int64
		var order, status string
		var caseAdv *uuid.UUID
		err := tx.QueryRow(ctx, `SELECT COALESCE(c.advertiser_payout, 0), COALESCE(c.external_order_id, ''), pr.advertiser_id,c.status,
  (SELECT COALESCE(sum(amount), 0) FROM partner_payments WHERE conversion_id = c.id)::bigint
FROM conversions c JOIN projects pr ON pr.id = c.project_id
WHERE c.tenant_id = $1 AND c.id = $2 AND c.status IN ('approved', 'paid') FOR UPDATE OF c`, tenant, a.ConversionID).Scan(&owed, &order, &caseAdv, &status, &got)
		if err != nil {
			return 0, "có case không còn ở trạng thái đã duyệt / đã giải ngân, tải lại trang", nil
		}
		if caseAdv == nil || *caseAdv != adv {
			return 0, "case " + order + " không thuộc đối tác của khoản tiền về này", nil
		}
		// "Đã giải ngân" (status paid) is the loan's state at the partner, not money received (owner, 2026-11-01:
		// HyperLead Th8 left 36 tr unallocated because its 75 disbursed cases counted as already paid).
		if a.Amount > max(0, owed-got) {
			return 0, "case " + order + ": số phân bổ vượt số còn lại (" + groupThousands(owed-got) + " đ)", nil
		}
		total += a.Amount
		if total > budget {
			return 0, "tổng phân bổ vượt số tiền về còn lại (" + groupThousands(budget) + " đ)", nil
		}
		if _, err := tx.Exec(ctx, `INSERT INTO partner_payments (tenant_id, conversion_id, amount, paid_on, note, receipt_id, created_by)
VALUES ($1,$2,$3,$4,$5,$6,(SELECT created_by FROM finance_receipts WHERE id = $6))`, tenant, a.ConversionID, a.Amount, day, note, receipt); err != nil {
			return 0, "", err
		}
	}
	return total, "", nil
}

// DELETE /tenant/finance/receipts/{id} — a receipt entered by mistake goes, with what it spread.
func (s *Server) deleteReceipt(w http.ResponseWriter, r *http.Request) {
	if !s.financeGate(w, r) {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	var amount int64
	if err := s.pool.QueryRow(ctx, `DELETE FROM finance_receipts WHERE tenant_id = $1 AND id = $2 RETURNING amount`, tenant, id).Scan(&amount); err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "không còn khoản tiền về này")
		return
	}
	s.dropFinanceFiles(ctx, tenant, "receipt", id)
	s.financeAudit(ctx, tenant, "finance.receipt.delete", id.String(), map[string]any{"amount": amount})
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"deleted": id})
}

// ---- Biên bản đối soát ----

var statementFlow = map[string][]string{"draft": {"sent"}, "sent": {"draft", "confirmed"}, "confirmed": {"sent", "locked"}, "locked": {}}

// GET /tenant/finance/statements
func (s *Server) listStatements(w http.ResponseWriter, r *http.Request) {
	if !s.financeGate(w, r) {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	files := s.financeFileMap(ctx, tenant, "statement")
	rows, err := s.pool.Query(ctx, `
WITH live AS (SELECT pr.advertiser_id,COALESCE(m.period,to_char((CASE WHEN c.project_id=ANY($2::uuid[]) THEN c.created_at ELSE COALESCE(c.approved_at,c.created_at) END) AT TIME ZONE 'Asia/Ho_Chi_Minh','YYYY-MM')) period,count(*) cases,COALESCE(sum(c.advertiser_payout),0)::bigint amount FROM conversions c JOIN projects pr ON pr.id=c.project_id LEFT JOIN finance_case_period m ON m.tenant_id=c.tenant_id AND m.conversion_id=c.id WHERE c.tenant_id=$1 AND c.status IN ('approved','paid') AND NOT (c.project_id=ANY($3::uuid[])) GROUP BY 1,2)
SELECT st.id, st.advertiser_id, COALESCE(a.name, ''), st.period, st.status, st.our_amount, st.partner_amount, st.diff_note,
  st.invoice_no, st.invoice_date, st.invoice_amount, st.updated_at,st.vat_mode,st.vat_rate_bps,st.statement_no,st.invoice_kind,
  (SELECT count(*) FROM finance_statement_items i WHERE i.statement_id = st.id),
  COALESCE((SELECT sum(CASE WHEN c.status='paid' THEN GREATEST(i.owed,COALESCE((SELECT sum(pp.amount) FROM partner_payments pp WHERE pp.conversion_id=c.id),0)) ELSE COALESCE((SELECT sum(pp.amount) FROM partner_payments pp WHERE pp.conversion_id=c.id),0) END) FROM finance_statement_items i JOIN conversions c ON c.id=i.conversion_id WHERE i.statement_id=st.id),0)::bigint,COALESCE(live.cases,0),COALESCE(live.amount,0)
FROM finance_statements st LEFT JOIN advertisers a ON a.id = st.advertiser_id LEFT JOIN live ON live.advertiser_id=st.advertiser_id AND live.period=st.period
WHERE st.tenant_id = $1 ORDER BY st.period DESC, a.name`, tenant, s.orderDateProjects(ctx, tenant), s.referralProjects(ctx, tenant)) // Mời CTV: no partner
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, adv uuid.UUID
		var partner, period, status, diff, invNo, vatMode, stNo, invKind string
		var vatRate int64
		var ours, paid int64
		var theirs, invAmount *int64
		var invDate *time.Time
		var at time.Time
		var cases, currentCases int
		var currentAmount int64
		if err := rows.Scan(&id, &adv, &partner, &period, &status, &ours, &theirs, &diff, &invNo, &invDate, &invAmount, &at, &vatMode, &vatRate, &stNo, &invKind, &cases, &paid, &currentCases, &currentAmount); err != nil {
			writeInternal(w, r, err)
			return
		}
		item := map[string]any{"statement_no": stNo, "id": id, "advertiser_id": adv, "partner": partner, "period": period, "status": status, "our_amount": ours,
			"partner_amount": theirs, "diff_note": diff, "invoice_no": invNo, "invoice_amount": invAmount, "updated_at": at,
			"cases": cases, "paid": paid, "files": files[id], "vat_mode": vatMode, "vat_rate_bps": vatRate, "invoice_kind": invKind, "current_cases": currentCases, "current_amount": currentAmount, "needs_refresh": currentCases != cases || currentAmount+s.adjustmentSum(ctx, id) != ours}
		// VAT is worked out on what the partner confirmed, never on our own sum (owner, 2026-10-31: "Số tiền đối tác
		// xác nhận mới là số tiền tính thuế"); before they confirm there is nothing to tax yet.
		received, _ := s.statementReceived(ctx, s.pool, id)
		item["received"] = received // money really recorded on its cases, before VAT
		item["tax_base"], item["vat_amount"], item["invoice_total"] = nil, nil, nil
		if theirs != nil {
			tax := statementVAT(*theirs, vatMode, vatRate)
			item["tax_base"], item["vat_amount"], item["invoice_total"] = tax.Base, tax.VAT, tax.Total
		}
		if invDate != nil {
			item["invoice_date"] = invDate.Format("2006-01-02")
		}
		out = append(out, item)
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

// POST /tenant/finance/statements {advertiser_id, period} — freeze the partner's cases approved in that month.
func (s *Server) createStatement(w http.ResponseWriter, r *http.Request) {
	if !s.financeGate(w, r) {
		return
	}
	var body struct {
		AdvertiserID uuid.UUID `json:"advertiser_id"`
		Period       string    `json:"period"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	if _, err := time.ParseInLocation("2006-01", body.Period, vnZone); err != nil {
		badRequest(w, r, "kỳ phải dạng YYYY-MM")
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
	var id uuid.UUID
	err = tx.QueryRow(ctx, `INSERT INTO finance_statements (tenant_id, advertiser_id, period, created_by)
SELECT $1, a.id, $3, $4 FROM advertisers a WHERE a.tenant_id = $1 AND a.id = $2
ON CONFLICT (tenant_id, advertiser_id, period) DO NOTHING RETURNING id`, tenant, body.AdvertiserID, body.Period, pgUUID(actor)).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		badRequest(w, r, "đối tác này đã có biên bản kỳ "+body.Period+" (hoặc không có đối tác này)")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	n, err := s.rebuildStatement(ctx, tx, tenant, id, body.AdvertiserID, body.Period)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if n == 0 {
		badRequest(w, r, "đối tác này không có case nào duyệt trong kỳ "+body.Period)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.financeAudit(ctx, tenant, "finance.statement.create", id.String(), map[string]any{"period": body.Period, "cases": n})
	platformhttp.WriteData(w, http.StatusCreated, map[string]any{"id": id, "cases": n})
}

// GET /tenant/finance/statements/{id}/items — the frozen cases, with what has been paid on each since.
// PUT /tenant/finance/statements/{id} {status?, partner_amount?, diff_note?, invoice_no?, invoice_date?, invoice_amount?}
func (s *Server) updateStatement(w http.ResponseWriter, r *http.Request) {
	if !s.financeGate(w, r) {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Status          *string         `json:"status"`
		PartnerAmount   json.RawMessage `json:"partner_amount"`
		DiffNote        *string         `json:"diff_note"`
		InvoiceNo       *string         `json:"invoice_no"`
		StatementNo     *string         `json:"statement_no"`
		InvoiceDate     *string         `json:"invoice_date"`
		InvoiceAmount   json.RawMessage `json:"invoice_amount"`
		VatMode         *string         `json:"vat_mode"`
		VatRate         *int64          `json:"vat_rate_bps"`
		InvoiceKind     *string         `json:"invoice_kind"`
		ExpectedUpdated *time.Time      `json:"expected_updated_at"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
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
	var updated time.Time
	var vatMode string
	var vatRate int64
	var status, diff, invNo, stNo, invKind string
	var ours int64
	var theirs, invAmount *int64
	var invDate *time.Time
	if err := tx.QueryRow(ctx, `SELECT status, our_amount, partner_amount, diff_note, invoice_no, invoice_date, invoice_amount,vat_mode,vat_rate_bps,updated_at,statement_no,invoice_kind FROM finance_statements WHERE tenant_id = $1 AND id = $2 FOR UPDATE`,
		tenant, id).Scan(&status, &ours, &theirs, &diff, &invNo, &invDate, &invAmount, &vatMode, &vatRate, &updated, &stNo, &invKind); err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "không thấy biên bản")
		return
	}
	if body.ExpectedUpdated != nil && !body.ExpectedUpdated.Equal(updated) {
		platformhttp.WriteError(w, r, 409, "stale_statement", "Biên bản đã thay đổi ở phiên khác. Nạp lại bản mới trước khi lưu.")
		return
	}
	if status == "locked" {
		badRequest(w, r, "biên bản đã chốt, không sửa được")
		return
	}
	if len(body.PartnerAmount) > 0 {
		if err := json.Unmarshal(body.PartnerAmount, &theirs); err != nil || theirs != nil && *theirs < 0 {
			badRequest(w, r, "số đối tác xác nhận không hợp lệ")
			return
		}
	}

	if body.DiffNote != nil {
		diff = strings.TrimSpace(*body.DiffNote)
	}
	if body.InvoiceNo != nil {
		invNo = strings.TrimSpace(*body.InvoiceNo)
	}
	if body.InvoiceKind != nil {
		invKind = *body.InvoiceKind
	}
	if body.StatementNo != nil {
		stNo = strings.TrimSpace(*body.StatementNo)
	}
	if body.InvoiceDate != nil {
		if *body.InvoiceDate == "" {
			invDate = nil
		} else if d, err := time.ParseInLocation("2006-01-02", *body.InvoiceDate, vnZone); err == nil {
			invDate = &d
		} else {
			badRequest(w, r, "ngày hóa đơn không hợp lệ")
			return
		}
	}
	if len(body.InvoiceAmount) > 0 {
		if err := json.Unmarshal(body.InvoiceAmount, &invAmount); err != nil {
			badRequest(w, r, "tiền hóa đơn không hợp lệ")
			return
		}
	}

	if body.VatMode != nil {
		vatMode = *body.VatMode
	}
	if body.VatRate != nil {
		vatRate = *body.VatRate
	}
	if (vatMode != "none" && vatMode != "exclusive" && vatMode != "inclusive") || (invKind != "vat" && invKind != "tncn") || vatRate < 0 || vatRate > 10000 || (invAmount != nil && (*invAmount < 0 || *invAmount > 9_000_000_000_000_000)) || (theirs != nil && *theirs > 9_000_000_000_000_000) {
		badRequest(w, r, "số tiền hoặc cấu hình VAT không hợp lệ")
		return
	}
	if vatMode == "none" {
		vatRate = 0
	}
	base := ours
	if theirs != nil {
		base = *theirs
	}
	if statementVAT(base, vatMode, vatRate).Total > 9_000_000_000_000_000 {
		badRequest(w, r, "tổng gồm VAT vượt giới hạn hỗ trợ")
		return
	}
	next := status
	if body.Status != nil && *body.Status != status {
		allowed := false
		for _, s2 := range statementFlow[status] {
			allowed = allowed || s2 == *body.Status
		}
		if !allowed {
			badRequest(w, r, "không chuyển được biên bản từ "+status+" sang "+*body.Status)
			return
		}
		next = *body.Status
	}
	if next == "confirmed" || next == "locked" {
		if theirs == nil {
			badRequest(w, r, "nhập số đối tác xác nhận trước")
			return
		}
		if invAmount != nil && *invAmount != statementVAT(*theirs, vatMode, vatRate).Total && diff == "" {
			badRequest(w, r, "tiền hóa đơn khác tổng gồm VAT: ghi lý do chênh lệch")
			return
		}
		// Hóa đơn "Có xuất VAT" needs its invoice number; "Không VAT, trừ TNCN" has none (owner, 2026-11-01).
		if invKind == "vat" && strings.TrimSpace(invNo) == "" {
			badRequest(w, r, "hóa đơn có xuất VAT: nhập số hóa đơn")
			return
		}
		// Chênh lệch = the partner's confirmed figure − our claim (owner, 2026-10-31), whatever the VAT mode.
		if *theirs != ours && diff == "" {
			badRequest(w, r, "số đối tác xác nhận khác số của mình: ghi lý do chênh lệch")
			return
		}
	}
	if utf8.RuneCountInString(diff) > 1000 || utf8.RuneCountInString(invNo) > 60 || utf8.RuneCountInString(stNo) > 60 {
		badRequest(w, r, "lý do chênh lệch tối đa 1000 ký tự, số hóa đơn và số biên bản 60 ký tự")
		return
	}
	if _, err := tx.Exec(ctx, `UPDATE finance_statements SET status = $3, partner_amount = $4, diff_note = $5, invoice_no = $6, invoice_date = $7, invoice_amount = $8,vat_mode=$9,vat_rate_bps=$10, updated_at = now(),
  locked_at = CASE WHEN $3 = 'locked' THEN now() ELSE locked_at END, statement_no = $11, invoice_kind = $12
WHERE tenant_id = $1 AND id = $2`, tenant, id, next, theirs, diff, invNo, invDate, invAmount, vatMode, vatRate, stNo, invKind); err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.financeAudit(ctx, tenant, "finance.statement.update", id.String(), map[string]any{"from": status, "to": next, "vat_mode": vatMode, "vat_rate_bps": vatRate, "partner_amount": theirs, "invoice_amount": invAmount, "invoice_no": invNo, "invoice_kind": invKind})
	if next == "locked" && status != "locked" {
		s.releaseStatementRest(ctx, tenant, id)
	}
	if next != status && (next == "confirmed" || next == "locked") {
		var label string
		_ = s.pool.QueryRow(ctx, `SELECT COALESCE(a.name, '') || ' kỳ ' || st.period FROM finance_statements st LEFT JOIN advertisers a ON a.id = st.advertiser_id WHERE st.id = $1`, id).Scan(&label)
		title := map[string]string{"confirmed": "Đối tác đã xác nhận biên bản ", "locked": "Đã chốt biên bản "}[next] + label
		s.dsNotify(tenant, s.dsFinanceTeam(ctx, tenant), "statement_"+next, title, "", "bien-ban")
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"id": id, "status": next})
}

// DELETE /tenant/finance/statements/{id} — only a draft.
func (s *Server) deleteStatement(w http.ResponseWriter, r *http.Request) {
	if !s.financeGate(w, r) {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	tag, err := s.pool.Exec(ctx, `DELETE FROM finance_statements WHERE tenant_id = $1 AND id = $2 AND status = 'draft'`, tenant, id)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		badRequest(w, r, "chỉ xóa được biên bản nháp")
		return
	}
	s.dropFinanceFiles(ctx, tenant, "statement", id)
	s.financeAudit(ctx, tenant, "finance.statement.delete", id.String(), nil)
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"deleted": id})
}

// ---- Chứng từ ----

const financeFileMax = 10 << 20

var financeKinds = map[string]string{"receipt": "finance_receipts", "statement": "finance_statements", "order": "payment_orders"}

type financeFile struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	Mime string    `json:"mime"`
	Size int       `json:"size"`
}

func (s *Server) financeFileMap(ctx context.Context, tenant uuid.UUID, kind string) map[uuid.UUID][]financeFile {
	out := map[uuid.UUID][]financeFile{}
	rows, err := s.pool.Query(ctx, `SELECT owner_id, id, name, mime, size FROM finance_files WHERE tenant_id = $1 AND owner_kind = $2 ORDER BY created_at`, tenant, kind)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var owner uuid.UUID
		var f financeFile
		if rows.Scan(&owner, &f.ID, &f.Name, &f.Mime, &f.Size) == nil {
			out[owner] = append(out[owner], f)
		}
	}
	return out
}

// POST /tenant/finance/files?kind=receipt|statement&owner=<id> (multipart "file": PDF, image or Excel, ≤ 10 MB)
func (s *Server) uploadFinanceFile(w http.ResponseWriter, r *http.Request) {
	if !s.financeGate(w, r) {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	kind := r.URL.Query().Get("kind")
	table, ok := financeKinds[kind]
	owner, err := uuid.Parse(r.URL.Query().Get("owner"))
	if !ok || err != nil {
		badRequest(w, r, "thiếu chứng từ thuộc về đâu")
		return
	}
	var exists bool
	_ = s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM `+table+` WHERE tenant_id = $1 AND id = $2)`, tenant, owner).Scan(&exists)
	if !exists {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "không thấy chứng từ gốc")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, financeFileMax+64<<10)
	if err := r.ParseMultipartForm(financeFileMax); err != nil {
		badRequest(w, r, "file tối đa 10 MB")
		return
	}
	f, fh, err := r.FormFile("file")
	if err != nil {
		badRequest(w, r, "chưa chọn file")
		return
	}
	defer f.Close()
	buf, err := io.ReadAll(io.LimitReader(f, financeFileMax+1))
	if err != nil || len(buf) == 0 || len(buf) > financeFileMax {
		badRequest(w, r, "file tối đa 10 MB")
		return
	}
	mime := http.DetectContentType(buf)
	name := filepath.Base(fh.Filename)
	low := strings.ToLower(name)
	switch {
	case mime == "application/pdf", mime == "image/jpeg", mime == "image/png", mime == "image/webp":
	case mime == "application/zip" && (strings.HasSuffix(low, ".xlsx") || strings.HasSuffix(low, ".docx")):
		mime = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
		if strings.HasSuffix(low, ".xlsx") {
			mime = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
		}
	default:
		badRequest(w, r, "chỉ nhận PDF, ảnh (JPG, PNG) hoặc Excel / Word")
		return
	}
	aead, err := s.kycAEAD()
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	nonce := make([]byte, aead.NonceSize())
	var raw [16]byte
	if _, err := rand.Read(nonce); err != nil {
		writeInternal(w, r, err)
		return
	}
	if _, err := rand.Read(raw[:]); err != nil {
		writeInternal(w, r, err)
		return
	}
	stored := hex.EncodeToString(raw[:]) + ".enc"
	if err := s.putFile(ctx, areaFinance, stored, aead.Seal(nonce, nonce, buf, []byte(stored)), 0o600); err != nil {
		writeInternal(w, r, err)
		return
	}
	actor, _ := platformhttp.UserID(ctx)
	var id uuid.UUID
	if utf8.RuneCountInString(name) > 120 {
		name = string([]rune(name)[:120])
	}
	if err := s.pool.QueryRow(ctx, `INSERT INTO finance_files (tenant_id, owner_kind, owner_id, stored, name, mime, size, uploaded_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`,
		tenant, kind, owner, stored, name, mime, len(buf), pgUUID(actor)).Scan(&id); err != nil {
		s.deleteFile(ctx, areaFinance, stored)
		writeInternal(w, r, err)
		return
	}
	if kind == "receipt" { // a step of the receipt's Lịch sử xử lý (receipt_history.go)
		s.financeAudit(ctx, tenant, "finance.receipt.file", owner.String(), map[string]any{"name": name})
	}
	if kind == "order" { // a step of the order's Lịch sử xử lý (payment_order_history.go)
		var code string
		_ = s.pool.QueryRow(ctx, `SELECT code FROM payment_orders WHERE tenant_id = $1 AND id = $2`, tenant, owner).Scan(&code)
		s.financeAudit(ctx, tenant, "finance.order.file", code, map[string]any{"name": name})
	}
	platformhttp.WriteData(w, http.StatusCreated, financeFile{ID: id, Name: name, Mime: mime, Size: len(buf)})
}

// GET /tenant/finance/files/{id}
func (s *Server) getFinanceFile(w http.ResponseWriter, r *http.Request) {
	if !s.financeGate(w, r) {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var stored, name, mime string
	if err := s.pool.QueryRow(r.Context(), `SELECT stored, name, mime FROM finance_files WHERE tenant_id = $1 AND id = $2`, s.tenantOf(r), id).Scan(&stored, &name, &mime); err != nil || strings.ContainsAny(stored, `/\`) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "không thấy file")
		return
	}
	sealed, _, err := s.getFile(r.Context(), areaFinance, stored)
	if err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "không thấy file")
		return
	}
	aead, err := s.kycAEAD()
	if err != nil || len(sealed) < aead.NonceSize() {
		writeInternal(w, r, errors.New("file hỏng"))
		return
	}
	plain, err := aead.Open(nil, sealed[:aead.NonceSize()], sealed[aead.NonceSize():], []byte(stored))
	if err != nil {
		writeInternal(w, r, errors.New("file hỏng"))
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Content-Disposition", `inline; filename*=UTF-8''`+url.PathEscape(name))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(plain)
}

// DELETE /tenant/finance/files/{id}
func (s *Server) deleteFinanceFile(w http.ResponseWriter, r *http.Request) {
	if !s.financeGate(w, r) {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx := r.Context()
	var stored string
	if err := s.pool.QueryRow(ctx, `DELETE FROM finance_files WHERE tenant_id = $1 AND id = $2 RETURNING stored`, s.tenantOf(r), id).Scan(&stored); err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "không thấy file")
		return
	}
	s.deleteFile(ctx, areaFinance, stored)
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"deleted": id})
}

func (s *Server) dropFinanceFiles(ctx context.Context, tenant uuid.UUID, kind string, owner uuid.UUID) {
	rows, err := s.pool.Query(ctx, `DELETE FROM finance_files WHERE tenant_id = $1 AND owner_kind = $2 AND owner_id = $3 RETURNING stored`, tenant, kind, owner)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var stored string
		if rows.Scan(&stored) == nil {
			s.deleteFile(ctx, areaFinance, stored)
		}
	}
}
