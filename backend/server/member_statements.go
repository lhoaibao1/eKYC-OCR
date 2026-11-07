package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/mail"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Đối soát thành viên (owner, 2026-11-01: "phần chi cho cá nhân á, chưa có lập đối soát á m. lập đối soát xong chốt
// gửi mail cho nhân sự, nhưng t chọn gửi nha chứ k auto nào t bấm mới được gửi"): one statement per member and month —
// the commission of each of their cases in that month (own and manager shares, every part), Thuế TNCN and Thực nhận.
// Made as a draft, locked, and e-mailed to the member only when someone presses Gửi mail; nothing is sent by itself.
// Months follow the partner statements (finance.go): approval month, order month for order-date projects, or the month
// a case was moved to.

var memberPeriodRe = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`)

func (s *Server) ensureMemberStatements(ctx context.Context) {
	for _, q := range []string{
		`CREATE TABLE IF NOT EXISTS member_statements (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  publisher_id uuid NOT NULL REFERENCES publishers(id), period text NOT NULL,
  status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','locked')),
  cases int NOT NULL DEFAULT 0, gross bigint NOT NULL DEFAULT 0, tax_bps int NOT NULL DEFAULT 0 CHECK (tax_bps BETWEEN 0 AND 10000),
  tax bigint NOT NULL DEFAULT 0, net bigint NOT NULL DEFAULT 0, note text NOT NULL DEFAULT '',
  locked_at timestamptz, sent_at timestamptz, sent_to text NOT NULL DEFAULT '', send_count int NOT NULL DEFAULT 0,
  created_by uuid, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, publisher_id, period))`,
		`CREATE TABLE IF NOT EXISTS member_statement_items (
  statement_id uuid NOT NULL REFERENCES member_statements(id) ON DELETE CASCADE,
  conversion_id uuid NOT NULL REFERENCES conversions(id) ON DELETE CASCADE,
  amount bigint NOT NULL, kind text NOT NULL DEFAULT 'own', PRIMARY KEY (statement_id, conversion_id, kind))`,
		// Chốt → Lệnh chi (owner, 2026-11-03: "đâu nhất thiết phải gửi mail mới được chốt và chuyển qua đánh lệnh đi tiền"):
		// a locked statement goes straight onto a payment order (payment_orders.go); when the order is paid, this marks it.
		`ALTER TABLE member_statements ADD COLUMN IF NOT EXISTS paid_at timestamptz`,
		`ALTER TABLE member_statements ADD COLUMN IF NOT EXISTS paid_order uuid`,
		`ALTER TABLE member_statements ADD COLUMN IF NOT EXISTS paid_ref text NOT NULL DEFAULT ''`,
		`ALTER TABLE member_statement_items ADD COLUMN IF NOT EXISTS part1 bigint NOT NULL DEFAULT 0`,
		`ALTER TABLE member_statement_items ADD COLUMN IF NOT EXISTS part2 bigint NOT NULL DEFAULT 0`,
		`ALTER TABLE member_statement_items ADD COLUMN IF NOT EXISTS due1 date`,
		`ALTER TABLE member_statement_items ADD COLUMN IF NOT EXISTS due2 date`,
		// Sửa hoa hồng in the statement itself (owner, 2026-11-01: "cho phép sửa luôn trong bảng đối soát … set lại pdv
		// hàng loạt cho chiến dịch đó"): a rate typed for a case wins over the HUB's figure and survives a refresh.
		`CREATE TABLE IF NOT EXISTS member_statement_rates (
  statement_id uuid NOT NULL REFERENCES member_statements(id) ON DELETE CASCADE,
  conversion_id uuid NOT NULL REFERENCES conversions(id) ON DELETE CASCADE, kind text NOT NULL DEFAULT 'own',
  mode text NOT NULL CHECK (mode IN ('percent','fixed')), value bigint NOT NULL CHECK (value >= 0), note text NOT NULL DEFAULT '',
  set_by uuid, set_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY (statement_id, conversion_id, kind))`,
		// Cách chi per case (owner, 2026-11-01: "được phép sửa tay từng case … chi đủ hay tuần"): '' = the payout plan's
		// parts, full = all at once, split = kỳ 1 first_bps of the case's commission, the rest after the statement.
		// mode keep = the commission stays as the price tables give it, only the way it is paid changes.
		`ALTER TABLE member_statement_rates ADD COLUMN IF NOT EXISTS pay text NOT NULL DEFAULT ''`,
		`ALTER TABLE member_statement_rates ADD COLUMN IF NOT EXISTS first_bps int NOT NULL DEFAULT 0`,
		`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'member_statement_rates_mode_check' AND pg_get_constraintdef(oid) LIKE '%keep%') THEN
  ALTER TABLE member_statement_rates DROP CONSTRAINT IF EXISTS member_statement_rates_mode_check;
  ALTER TABLE member_statement_rates ADD CONSTRAINT member_statement_rates_mode_check CHECK (mode IN ('percent','fixed','keep'));
END IF; END $$`,
	} {
		if _, err := s.pool.Exec(ctx, q); err != nil {
			s.log.Warn("member statements schema", "err", err)
		}
	}
}

// memberCasesSQL: every approved / disbursed order of a month ($3) that has a Publisher.
const memberCasesSQL = `
SELECT c.id, COALESCE(c.external_order_id,''), upper(cp.slug), c.approved_at, COALESCE(c.sale_amount,0)::bigint,
  c.campaign_id, c.project_id, c.publisher_id, COALESCE(c.publisher_commission,0)::bigint, COALESCE(c.metadata,'{}'), COALESCE(c.approved_at, c.created_at)
FROM conversions c JOIN campaigns cp ON cp.id = c.campaign_id
LEFT JOIN finance_case_period m ON m.tenant_id = c.tenant_id AND m.conversion_id = c.id
WHERE c.tenant_id = $1 AND c.status IN ('approved','paid') AND c.publisher_id IS NOT NULL
  AND COALESCE(m.period, to_char((CASE WHEN c.project_id = ANY($2::uuid[]) THEN c.created_at ELSE COALESCE(c.approved_at, c.created_at) END) AT TIME ZONE 'Asia/Ho_Chi_Minh', 'YYYY-MM')) = $3
ORDER BY c.approved_at, c.id`

type memberCase struct {
	ID       uuid.UUID  `json:"conversion_id"`
	Order    string     `json:"order"`
	Campaign string     `json:"campaign_code"`
	Approved *time.Time `json:"approved_at"`
	Sale     int64      `json:"sale_amount"`
	Kind     string     `json:"kind"` // own | share (a manager's part of a member's case)
	Amount   int64      `json:"amount"`
	// Kỳ 1 (weekly part) and Kỳ 2 (the rest, after the monthly statement) with their due days, and whether the HUB
	// holds any of it as paid out (owner, 2026-11-01: "hiện rõ ràng như hệ số hoa hồng, tỉ lệ nhận").
	Part1   int64      `json:"part1"`
	Part2   int64      `json:"part2"`
	Due1    *time.Time `json:"due1"`
	Due2    *time.Time `json:"due2"`
	Settled bool       `json:"settled"`
	// Set by hand in the statement (Sửa hoa hồng): mode percent (basis points of the order value) or fixed (đồng).
	RateMode  string `json:"rate_mode,omitempty"`
	RateValue int64  `json:"rate_value,omitempty"`
	RateNote  string `json:"rate_note,omitempty"`
	Pay       string `json:"pay,omitempty"`
	FirstBps  int64  `json:"first_bps,omitempty"`
}

// memberEarnings: what each person gets on each order of the month, worked out from the Khoán / Chia hoa hồng tables
// as they are now — the HUB's own orderEarnings, never the commission booked on the order (owner, 2026-11-01: "đối
// soát là sẽ lấy phí dịch vụ theo giá trên bảng khoán hoa hồng"): a booked figure can be stale (an old campaign price,
// or held by a payment slip).
func (s *Server) memberEarnings(ctx context.Context, tenant uuid.UUID, period string) (map[uuid.UUID][]memberCase, error) {
	rows, err := s.pool.Query(ctx, memberCasesSQL, tenant, s.orderDateProjects(ctx, tenant), period)
	if err != nil {
		return nil, err
	}
	type order struct {
		c                      memberCase
		campaign, project, pub uuid.UUID
		own                    int64
		meta                   string
		at                     time.Time
	}
	var orders []order
	for rows.Next() {
		var o order
		if err := rows.Scan(&o.c.ID, &o.c.Order, &o.c.Campaign, &o.c.Approved, &o.c.Sale, &o.campaign, &o.project, &o.pub, &o.own, &o.meta, &o.at); err != nil {
			rows.Close()
			return nil, err
		}
		orders = append(orders, o)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	settled := map[[2]uuid.UUID]bool{}
	if sr, err := s.pool.Query(ctx, `SELECT DISTINCT conversion_id, publisher_id FROM earnings WHERE tenant_id = $1 AND status = 'settled'`, tenant); err == nil {
		for sr.Next() {
			var c, p uuid.UUID
			if sr.Scan(&c, &p) == nil {
				settled[[2]uuid.UUID{c, p}] = true
			}
		}
		sr.Close()
	}
	out := map[uuid.UUID][]memberCase{}
	for _, o := range orders {
		per := map[uuid.UUID]*memberCase{}
		var order []uuid.UUID
		for _, w := range s.orderEarnings(ctx, tenant, o.c.ID, o.campaign, o.project, o.pub, o.c.Sale, o.own, metadataParams(o.meta), o.at) {
			if w.Amount == 0 {
				continue
			}
			c, ok := per[w.Pub]
			if !ok {
				cp := o.c
				cp.Kind = "share"
				if w.Pub == o.pub {
					cp.Kind = "own"
				}
				cp.Settled = settled[[2]uuid.UUID{o.c.ID, w.Pub}]
				c = &cp
				per[w.Pub] = c
				order = append(order, w.Pub)
			}
			due := w.Due
			c.Amount += w.Amount
			if w.Part == 1 {
				c.Part1 += w.Amount
				c.Due1 = &due
			} else {
				c.Part2 += w.Amount
				c.Due2 = &due
			}
		}
		for _, pub := range order {
			out[pub] = append(out[pub], *per[pub])
		}
	}
	return out, nil
}

func memberTax(gross int64, bps int) (tax, net int64) {
	if gross <= 0 || bps <= 0 {
		return 0, gross
	}
	tax = (gross*int64(bps) + 5000) / 10000
	return tax, gross - tax
}

type memberStatementRow struct {
	ID        *uuid.UUID `json:"id"`
	Publisher uuid.UUID  `json:"publisher_id"`
	Name      string     `json:"name"`
	Code      string     `json:"code"`
	Email     string     `json:"email"`
	NoTax     bool       `json:"no_tax"`
	Status    string     `json:"status"` // none (not made yet) | draft | locked
	Cases     int        `json:"cases"`
	Gross     int64      `json:"gross"`
	TaxBps    int        `json:"tax_bps"`
	Tax       int64      `json:"tax"`
	Net       int64      `json:"net"`
	Note      string     `json:"note"`
	LockedAt  *time.Time `json:"locked_at"`
	SentAt    *time.Time `json:"sent_at"`
	SentTo    string     `json:"sent_to"`
	SendCount int        `json:"send_count"`
	PaidAt    *time.Time `json:"paid_at"`  // the payment order it was on has been paid
	OnOrder   bool       `json:"on_order"` // on a payment order that is not finished
	Changed   bool       `json:"changed"`  // a draft whose cases no longer match the source
}

// GET /finance/member-statements?period=YYYY-MM — every member with commission that month, with their statement.
func (s *Server) listMemberStatements(w http.ResponseWriter, r *http.Request) {
	if !s.financeGate(w, r) {
		return
	}
	ctx := r.Context()
	s.ensureMemberStatements(ctx)
	tenant := s.tenantOf(r)
	period := r.URL.Query().Get("period")
	if period == "" {
		period = time.Now().In(vnZone).AddDate(0, -1, 0).Format("2006-01")
	}
	if !memberPeriodRe.MatchString(period) {
		badRequest(w, r, "kỳ không hợp lệ")
		return
	}
	live, err := s.memberEarnings(ctx, tenant, period)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	saved := map[uuid.UUID]memberStatementRow{}
	rows, err := s.pool.Query(ctx, `SELECT id, publisher_id, status, cases, gross, tax_bps, tax, net, note, locked_at, sent_at, sent_to, send_count FROM member_statements WHERE tenant_id = $1 AND period = $2`, tenant, period)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	for rows.Next() {
		var m memberStatementRow
		var id uuid.UUID
		if err := rows.Scan(&id, &m.Publisher, &m.Status, &m.Cases, &m.Gross, &m.TaxBps, &m.Tax, &m.Net, &m.Note, &m.LockedAt, &m.SentAt, &m.SentTo, &m.SendCount); err != nil {
			rows.Close()
			writeInternal(w, r, err)
			return
		}
		m.ID = &id
		saved[m.Publisher] = m
	}
	rows.Close()
	pubs := map[uuid.UUID]bool{}
	for p := range live {
		pubs[p] = true
	}
	for p := range saved {
		pubs[p] = true
	}
	codes := s.memberCodes(ctx, tenant)
	noTax := s.lite.noTaxMembers(ctx, tenant)
	out := []memberStatementRow{}
	for p := range pubs {
		m, ok := saved[p]
		var gross int64
		for _, c := range live[p] {
			gross += c.Amount
		}
		if !ok {
			m = memberStatementRow{Publisher: p, Status: "none", Cases: len(live[p]), Gross: gross}
			if !noTax[p] {
				m.TaxBps = 1000
			}
			m.Tax, m.Net = memberTax(gross, m.TaxBps)
		} else if m.Status == "draft" {
			m.Changed = m.Cases != len(live[p]) || m.Gross != gross
		}
		_ = s.pool.QueryRow(ctx, `SELECT name, email FROM publishers WHERE id = $1 AND tenant_id = $2`, p, tenant).Scan(&m.Name, &m.Email)
		m.Code, m.NoTax = codes[p], noTax[p]
		out = append(out, m)
	}
	sortMemberRows(out)
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"period": period, "items": out, "uat": UATMode})
}

// GET /finance/member-statements/docs — every statement already made, newest month first, like the partner statements
// list (owner, 2026-11-01: "lập đối soát cho nhân sự làm y chang như đối tác").
func (s *Server) listMemberStatementDocs(w http.ResponseWriter, r *http.Request) {
	if !s.financeGate(w, r) {
		return
	}
	ctx := r.Context()
	s.ensureOrderStatements(ctx)
	tenant := s.tenantOf(r)
	rows, err := s.pool.Query(ctx, `SELECT ms.id, ms.publisher_id, p.name, p.email, ms.period, ms.status, ms.cases, ms.gross, ms.tax_bps, ms.tax, ms.net, ms.note, ms.locked_at, ms.sent_at, ms.sent_to, ms.send_count, ms.paid_at,
  EXISTS (SELECT 1 FROM payment_order_statement_lines l WHERE l.statement_id = ms.id AND l.open)
FROM member_statements ms JOIN publishers p ON p.id = ms.publisher_id WHERE ms.tenant_id = $1 ORDER BY ms.period DESC, p.name`, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer rows.Close()
	codes := s.memberCodes(ctx, tenant)
	type doc struct {
		memberStatementRow
		Period string `json:"period"`
	}
	out := []doc{}
	for rows.Next() {
		var d doc
		var id uuid.UUID
		if err := rows.Scan(&id, &d.Publisher, &d.Name, &d.Email, &d.Period, &d.Status, &d.Cases, &d.Gross, &d.TaxBps, &d.Tax, &d.Net, &d.Note, &d.LockedAt, &d.SentAt, &d.SentTo, &d.SendCount, &d.PaidAt, &d.OnOrder); err != nil {
			writeInternal(w, r, err)
			return
		}
		d.ID, d.Code = &id, codes[d.Publisher]
		out = append(out, d)
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"items": out, "uat": UATMode})
}

func sortMemberRows(list []memberStatementRow) {
	for i := 1; i < len(list); i++ {
		for j := i; j > 0 && strings.ToLower(list[j].Name) < strings.ToLower(list[j-1].Name); j-- {
			list[j], list[j-1] = list[j-1], list[j]
		}
	}
}

// POST /finance/member-statements {period, publisher_ids?} — make (or bring up to date) the drafts; locked ones stay.
func (s *Server) makeMemberStatements(w http.ResponseWriter, r *http.Request) {
	if !s.financeGate(w, r) {
		return
	}
	var body struct {
		Period string      `json:"period"`
		Pubs   []uuid.UUID `json:"publisher_ids"`
	}
	if err := platformhttp.Decode(r, &body); err != nil || !memberPeriodRe.MatchString(body.Period) {
		badRequest(w, r, "chọn kỳ đối soát")
		return
	}
	ctx := r.Context()
	s.ensureMemberStatements(ctx)
	tenant := s.tenantOf(r)
	actor, _ := platformhttp.UserID(ctx)
	made, err := s.buildMemberStatements(ctx, tenant, body.Period, body.Pubs, actor, true)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]int{"made": made})
}

// buildMemberStatements makes or brings up to date the drafts of a month from the Khoán / Chia tables (all people
// with commission, or only pubs); locked ones stay as they are.
func (s *Server) buildMemberStatements(ctx context.Context, tenant uuid.UUID, period string, pubs []uuid.UUID, actor uuid.UUID, audit bool) (int, error) {
	live, err := s.memberEarnings(ctx, tenant, period)
	if err != nil {
		return 0, err
	}
	want := map[uuid.UUID]bool{}
	for _, p := range pubs {
		want[p] = true
	}
	noTax := s.lite.noTaxMembers(ctx, tenant)
	made := 0
	for pub, cases := range live {
		if len(want) > 0 && !want[pub] {
			continue
		}
		var gross int64
		for _, c := range cases {
			gross += c.Amount
		}
		err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			var id uuid.UUID
			var status string
			var bps int
			err := tx.QueryRow(ctx, `SELECT id, status, tax_bps FROM member_statements WHERE tenant_id = $1 AND publisher_id = $2 AND period = $3 FOR UPDATE`, tenant, pub, period).Scan(&id, &status, &bps)
			if errors.Is(err, pgx.ErrNoRows) {
				bps = 1000
				if noTax[pub] {
					bps = 0
				}
				if err := tx.QueryRow(ctx, `INSERT INTO member_statements (tenant_id, publisher_id, period, tax_bps, created_by) VALUES ($1,$2,$3,$4,$5) RETURNING id, status`,
					tenant, pub, period, bps, pgUUID(actor)).Scan(&id, &status); err != nil {
					return err
				}
			} else if err != nil {
				return err
			}
			if status == "locked" {
				return nil
			}
			if _, err := tx.Exec(ctx, `DELETE FROM member_statement_items WHERE statement_id = $1`, id); err != nil {
				return err
			}
			for _, c := range cases {
				if _, err := tx.Exec(ctx, `INSERT INTO member_statement_items (statement_id, conversion_id, amount, kind, part1, part2, due1, due2) VALUES ($1,$2,$3,$4,$5,$6,$7::date,$8::date)
ON CONFLICT (statement_id, conversion_id, kind) DO UPDATE SET amount = member_statement_items.amount + excluded.amount, part1 = member_statement_items.part1 + excluded.part1, part2 = member_statement_items.part2 + excluded.part2`,
					id, c.ID, c.Amount, c.Kind, c.Part1, c.Part2, c.Due1, c.Due2); err != nil {
					return err
				}
			}
			if gross, err = applyMemberRates(ctx, tx, id); err != nil {
				return err
			}
			tax, net := memberTax(gross, bps)
			_, err = tx.Exec(ctx, `UPDATE member_statements SET cases = $2, gross = $3, tax = $4, net = $5, updated_at = now() WHERE id = $1`, id, len(cases), gross, tax, net)
			if err == nil {
				made++
				if audit {
					s.financeAudit(ctx, tenant, "finance.member.make", id.String(), map[string]any{"period": period, "cases": len(cases), "gross": gross})
				}
			}
			return err
		})
		if err != nil {
			return made, err
		}
	}
	return made, nil
}

func (s *Server) memberStatement(ctx context.Context, tenant, id uuid.UUID) (memberStatementRow, string, error) {
	s.ensureOrderStatements(ctx)
	var m memberStatementRow
	var period string
	err := s.pool.QueryRow(ctx, `SELECT ms.id, ms.publisher_id, p.name, p.email, ms.period, ms.status, ms.cases, ms.gross, ms.tax_bps, ms.tax, ms.net, ms.note, ms.locked_at, ms.sent_at, ms.sent_to, ms.send_count, ms.paid_at,
  EXISTS (SELECT 1 FROM payment_order_statement_lines l WHERE l.statement_id = ms.id AND l.open)
FROM member_statements ms JOIN publishers p ON p.id = ms.publisher_id WHERE ms.tenant_id = $1 AND ms.id = $2`, tenant, id).
		Scan(&m.ID, &m.Publisher, &m.Name, &m.Email, &period, &m.Status, &m.Cases, &m.Gross, &m.TaxBps, &m.Tax, &m.Net, &m.Note, &m.LockedAt, &m.SentAt, &m.SentTo, &m.SendCount, &m.PaidAt, &m.OnOrder)
	return m, period, err
}

func (s *Server) memberStatementCases(ctx context.Context, id uuid.UUID) ([]memberCase, error) {
	rows, err := s.pool.Query(ctx, `SELECT c.id, COALESCE(c.external_order_id,''), upper(cp.slug), c.approved_at, COALESCE(c.sale_amount,0)::bigint, i.kind, i.amount,
  i.part1, i.part2, i.due1, i.due2,
  EXISTS (SELECT 1 FROM earnings e WHERE e.conversion_id = c.id AND e.publisher_id = ms.publisher_id AND e.status = 'settled'),
  COALESCE(o.mode, ''), COALESCE(o.value, 0), COALESCE(o.note, ''), COALESCE(o.pay, ''), COALESCE(o.first_bps, 0)
FROM member_statement_items i JOIN member_statements ms ON ms.id = i.statement_id
LEFT JOIN member_statement_rates o ON o.statement_id = i.statement_id AND o.conversion_id = i.conversion_id AND o.kind = i.kind
JOIN conversions c ON c.id = i.conversion_id JOIN campaigns cp ON cp.id = c.campaign_id
WHERE i.statement_id = $1 ORDER BY c.approved_at, c.id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []memberCase{}
	for rows.Next() {
		var c memberCase
		if err := rows.Scan(&c.ID, &c.Order, &c.Campaign, &c.Approved, &c.Sale, &c.Kind, &c.Amount, &c.Part1, &c.Part2, &c.Due1, &c.Due2, &c.Settled, &c.RateMode, &c.RateValue, &c.RateNote, &c.Pay, &c.FirstBps); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// GET /finance/member-statements/{id} — the statement, its cases and Lịch sử xử lý.
func (s *Server) getMemberStatement(w http.ResponseWriter, r *http.Request) {
	if !s.financeGate(w, r) {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx := r.Context()
	s.ensureMemberStatements(ctx)
	tenant := s.tenantOf(r)
	m, period, err := s.memberStatement(ctx, tenant, id)
	if err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "không thấy đối soát")
		return
	}
	// A draft always shows today's Khoán / Chia (owner, 2026-11-01: the Th8 draft made before a price change still
	// showed the old rate): it is worked out again each time it is opened.
	if m.Status == "draft" {
		actor, _ := platformhttp.UserID(ctx)
		if _, err := s.buildMemberStatements(ctx, tenant, period, []uuid.UUID{m.Publisher}, actor, false); err != nil {
			writeInternal(w, r, err)
			return
		}
		if m, period, err = s.memberStatement(ctx, tenant, id); err != nil {
			writeInternal(w, r, err)
			return
		}
	}
	m.Code = s.memberCodes(ctx, tenant)[m.Publisher]
	cases, err := s.memberStatementCases(ctx, id)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"statement": m, "period": period, "cases": cases, "history": s.memberStatementHistory(ctx, tenant, id)})
}

var memberStepLabel = map[string]string{
	"finance.member.make": "Lập / cập nhật đối soát", "finance.member.update": "Sửa thuế / ghi chú", "finance.member.lock": "Chốt",
	"finance.member.unlock": "Mở chốt", "finance.member.send": "Gửi mail", "finance.member.rate": "Sửa hoa hồng", "finance.member.send_failed": "Gửi mail không được",
}

func (s *Server) memberStatementHistory(ctx context.Context, tenant, id uuid.UUID) []orderStep {
	out := []orderStep{}
	rows, err := s.pool.Query(ctx, `SELECT a.created_at, a.action, COALESCE(NULLIF(u.display_name, ''), u.email, ''), a.metadata
FROM audit_logs a LEFT JOIN users u ON u.id = a.actor_user_id
WHERE a.tenant_id = $1 AND a.target = $2 AND a.action LIKE 'finance.member.%' ORDER BY a.created_at, a.id`, tenant, id.String())
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var st orderStep
		var meta string
		if rows.Scan(&st.At, &st.Action, &st.By, &meta) != nil {
			continue
		}
		if st.Label = memberStepLabel[st.Action]; st.Label == "" {
			continue
		}
		var m map[string]any
		_ = json.Unmarshal([]byte(meta), &m)
		num := func(k string) string {
			if v, ok := m[k].(float64); ok {
				return groupThousands(int64(v)) + " đ"
			}
			return ""
		}
		switch st.Action {
		case "finance.member.make":
			st.Detail = fmt.Sprintf("%v case · hoa hồng %s", m["cases"], num("gross"))
		case "finance.member.update":
			st.Detail = fmt.Sprintf("Thuế TNCN %v%%", m["tax_pct"])
		case "finance.member.lock":
			st.Detail = "Thực nhận " + num("net")
		case "finance.member.rate":
			what := fmt.Sprint(m["campaign"])
			if what == "" {
				what = "case đã chọn"
			}
			switch m["mode"] {
			case "percent":
				st.Detail = fmt.Sprintf("%s: %v%% giá trị đơn", what, m["value"].(float64)/100)
			case "fixed":
				st.Detail = fmt.Sprintf("%s: %s đ / case", what, groupThousands(int64(m["value"].(float64))))
			case "keep":
				st.Detail = what + ": hoa hồng theo bảng Khoán"
			default:
				st.Detail = what + ": về theo bảng Khoán"
			}
			switch m["pay"] {
			case "full":
				st.Detail += " · chi đủ một lần"
			case "split":
				st.Detail += fmt.Sprintf(" · kỳ 1 %v%% hoa hồng, còn lại sau đối soát", m["first_bps"].(float64)/100)
			}
			st.Detail += fmt.Sprintf(" · %v case", m["cases"])
			if n, _ := m["note"].(string); n != "" {
				st.Detail += " · " + n
			}
		case "finance.member.unlock":
			st.Detail, _ = m["reason"].(string)
		case "finance.member.send", "finance.member.send_failed":
			st.Detail, _ = m["to"].(string)
			if e, _ := m["error"].(string); e != "" {
				st.Detail += " · " + e
			}
			if u, _ := m["uat"].(bool); u {
				st.Detail += " · UAT: không gửi thật"
			}
		}
		out = append(out, st)
	}
	return out
}

// PUT /finance/member-statements/{id} {tax_bps, note} — draft only.
func (s *Server) updateMemberStatement(w http.ResponseWriter, r *http.Request) {
	if !s.financeGate(w, r) {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		TaxBps *int    `json:"tax_bps"`
		Note   *string `json:"note"`
	}
	if err := platformhttp.Decode(r, &body); err != nil || (body.TaxBps != nil && (*body.TaxBps < 0 || *body.TaxBps > 10000)) || (body.Note != nil && utf8.RuneCountInString(*body.Note) > 1000) {
		badRequest(w, r, "thuế TNCN từ 0 đến 100%, ghi chú tối đa 1000 ký tự")
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	m, _, err := s.memberStatement(ctx, tenant, id)
	if err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "không thấy đối soát")
		return
	}
	if m.Status != "draft" {
		badRequest(w, r, "đối soát đã chốt, mở chốt để sửa")
		return
	}
	if body.TaxBps != nil {
		m.TaxBps = *body.TaxBps
	}
	if body.Note != nil {
		m.Note = strings.TrimSpace(*body.Note)
	}
	m.Tax, m.Net = memberTax(m.Gross, m.TaxBps)
	if _, err := s.pool.Exec(ctx, `UPDATE member_statements SET tax_bps = $3, tax = $4, net = $5, note = $6, updated_at = now() WHERE tenant_id = $1 AND id = $2`, tenant, id, m.TaxBps, m.Tax, m.Net, m.Note); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.financeAudit(ctx, tenant, "finance.member.update", id.String(), map[string]any{"tax_pct": float64(m.TaxBps) / 100, "note": m.Note})
	w.WriteHeader(http.StatusNoContent)
}

// POST /finance/member-statements/lock {ids} and /unlock {ids, reason}
func (s *Server) lockMemberStatements(w http.ResponseWriter, r *http.Request) {
	s.setMemberLock(w, r, true)
}
func (s *Server) unlockMemberStatements(w http.ResponseWriter, r *http.Request) {
	s.setMemberLock(w, r, false)
}

func (s *Server) setMemberLock(w http.ResponseWriter, r *http.Request, lock bool) {
	if !s.financeGate(w, r) {
		return
	}
	var body struct {
		IDs    []uuid.UUID `json:"ids"`
		Reason string      `json:"reason"`
	}
	if err := platformhttp.Decode(r, &body); err != nil || len(body.IDs) == 0 || len(body.IDs) > 1000 {
		badRequest(w, r, "chọn đối soát")
		return
	}
	reason := strings.TrimSpace(body.Reason)
	if !lock && (reason == "" || utf8.RuneCountInString(reason) > 500) {
		badRequest(w, r, "ghi lý do mở chốt")
		return
	}
	ctx := r.Context()
	s.ensureOrderStatements(ctx)
	tenant := s.tenantOf(r)
	done := 0
	for _, id := range body.IDs {
		var net int64
		var err error
		if lock {
			err = s.pool.QueryRow(ctx, `UPDATE member_statements SET status = 'locked', locked_at = now(), updated_at = now() WHERE tenant_id = $1 AND id = $2 AND status = 'draft' AND cases > 0 RETURNING net`, tenant, id).Scan(&net)
		} else {
			// A statement on a payment order, or already paid, stays locked (its amount is what the order pays).
			err = func() error {
				tx, err := s.pool.Begin(ctx)
				if err != nil {
					return err
				}
				defer tx.Rollback(ctx)
				var st string
				var paid *time.Time
				if err := tx.QueryRow(ctx, `SELECT status, paid_at FROM member_statements WHERE tenant_id = $1 AND id = $2 FOR UPDATE`, tenant, id).Scan(&st, &paid); err != nil {
					return err
				}
				var on bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM payment_order_statement_lines WHERE statement_id = $1 AND open)`, id).Scan(&on); err != nil {
					return err
				}
				if st != "locked" || paid != nil || on {
					return pgx.ErrNoRows
				}
				if err := tx.QueryRow(ctx, `UPDATE member_statements SET status = 'draft', locked_at = NULL, updated_at = now() WHERE tenant_id = $1 AND id = $2 RETURNING net`, tenant, id).Scan(&net); err != nil {
					return err
				}
				return tx.Commit(ctx)
			}()
		}
		if err != nil {
			continue
		}
		done++
		if lock {
			s.financeAudit(ctx, tenant, "finance.member.lock", id.String(), map[string]any{"net": net})
		} else {
			s.financeAudit(ctx, tenant, "finance.member.unlock", id.String(), map[string]any{"reason": reason})
		}
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]int{"done": done})
}

// POST /finance/member-statements/send {ids} — e-mails each locked statement to its member, only on this press.
// UAT never e-mails real people (uat.go): there the send is recorded as tried, marked "UAT: không gửi thật".
func (s *Server) sendMemberStatements(w http.ResponseWriter, r *http.Request) {
	if !s.financeGate(w, r) {
		return
	}
	var body struct {
		IDs []uuid.UUID `json:"ids"`
	}
	if err := platformhttp.Decode(r, &body); err != nil || len(body.IDs) == 0 || len(body.IDs) > 500 {
		badRequest(w, r, "chọn đối soát để gửi")
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	cfg, err := s.smtpConfig(ctx)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	cfg = s.smtpFor(ctx, "member_statement", cfg)
	if !UATMode && !cfg.ready() {
		badRequest(w, r, "chưa cài đặt gửi email (Cài đặt → Email)")
		return
	}
	frame := s.mailFrame(ctx)
	type result struct {
		ID    uuid.UUID `json:"id"`
		Name  string    `json:"name"`
		To    string    `json:"to"`
		OK    bool      `json:"ok"`
		Error string    `json:"error,omitempty"`
	}
	out := []result{}
	for _, id := range body.IDs {
		m, period, err := s.memberStatement(ctx, tenant, id)
		if err != nil {
			continue
		}
		res := result{ID: id, Name: m.Name, To: m.Email}
		switch {
		case m.Status != "locked":
			res.Error = "chưa chốt"
		case func() bool { _, e := mail.ParseAddress(m.Email); return e != nil }():
			res.Error = "thành viên chưa có email đúng"
		default:
			cases, err := s.memberStatementCases(ctx, id)
			if err != nil {
				res.Error = "không đọc được case"
				break
			}
			msg := memberStatementMail(frame, m, period, cases)
			sendErr := sendMail(ctx, cfg, msg)
			if UATMode {
				sendErr = nil
			}
			if sendErr != nil {
				res.Error = "gửi không được: " + sendErr.Error()
			} else {
				res.OK = true
			}
		}
		if res.OK {
			_, _ = s.pool.Exec(ctx, `UPDATE member_statements SET sent_at = now(), sent_to = $3, send_count = send_count + 1 WHERE tenant_id = $1 AND id = $2`, tenant, id, m.Email)
			s.financeAudit(ctx, tenant, "finance.member.send", id.String(), map[string]any{"to": m.Email, "uat": UATMode})
		} else {
			s.financeAudit(ctx, tenant, "finance.member.send_failed", id.String(), map[string]any{"to": m.Email, "error": res.Error})
		}
		out = append(out, res)
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"results": out, "uat": UATMode})
}

// GET /finance/member-statements/{id}/mail — the e-mail exactly as it would be sent, to look at before sending.
func (s *Server) previewMemberMail(w http.ResponseWriter, r *http.Request) {
	if !s.financeGate(w, r) {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	m, period, err := s.memberStatement(ctx, tenant, id)
	if err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "không thấy đối soát")
		return
	}
	cases, err := s.memberStatementCases(ctx, id)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	msg := memberStatementMail(s.mailFrame(ctx), m, period, cases)
	platformhttp.WriteData(w, http.StatusOK, map[string]string{"to": msg.To, "subject": msg.Subject, "html": msg.HTML})
}

func memberStatementMail(f mailFrame, m memberStatementRow, period string, cases []memberCase) mailMessage {
	e := html.EscapeString
	d := f.Design
	month := period[5:] + "/" + period[:4]
	money := func(n int64) string { return groupThousands(n) + " đ" }
	subject := fmt.Sprintf("Đối soát hoa hồng tháng %s — %s", month, m.Name)
	var b strings.Builder
	fmt.Fprintf(&b, `<!doctype html><html><body style="margin:0;background:%s;font-family:Arial,Helvetica,sans-serif;color:%s">`, d.Background, d.Text)
	fmt.Fprintf(&b, `<table role="presentation" width="100%%" cellpadding="0" cellspacing="0" style="background:%s;padding:28px 12px"><tr><td align="center">`, d.Background)
	fmt.Fprintf(&b, `<table role="presentation" width="100%%" cellpadding="0" cellspacing="0" style="max-width:680px;background:%s;border-radius:12px;padding:28px">`, d.Card)
	if f.LogoSrc != "" {
		fmt.Fprintf(&b, `<tr><td style="padding-bottom:18px"><img src="%s" width="%d" alt="%s" style="display:block;width:%dpx;height:auto;border:0"></td></tr>`, e(f.LogoSrc), d.LogoWidth, e(f.Brand), d.LogoWidth)
	}
	fmt.Fprintf(&b, `<tr><td style="font-size:20px;font-weight:700;color:%s;padding-bottom:10px">Đối soát hoa hồng tháng %s</td></tr>`, d.Heading, month)
	fmt.Fprintf(&b, `<tr><td style="font-size:14px;line-height:1.6;padding-bottom:16px">Chào %s,<br>%s gửi bạn bảng đối soát hoa hồng tháng %s đã chốt. Bạn kiểm tra giúp, có sai sót vui lòng phản hồi lại email này.</td></tr>`, e(m.Name), e(f.Brand), month)
	row := func(k, v string, bold bool) string {
		w := "400"
		if bold {
			w = "700"
		}
		return fmt.Sprintf(`<tr><td style="padding:6px 10px;border-bottom:1px solid #eee">%s</td><td align="right" style="padding:6px 10px;border-bottom:1px solid #eee;font-weight:%s">%s</td></tr>`, e(k), w, e(v))
	}
	b.WriteString(`<tr><td style="padding-bottom:18px"><table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="font-size:14px;border:1px solid #eee;border-radius:8px">`)
	b.WriteString(row("Kỳ", month, false) + row("Số case", fmt.Sprint(m.Cases), false) + row("Tổng hoa hồng", money(m.Gross), false))
	b.WriteString(row("Thuế TNCN ("+strconv.FormatFloat(float64(m.TaxBps)/100, 'f', -1, 64)+"%)", money(m.Tax), false))
	b.WriteString(row("Thực nhận", money(m.Net), true))
	b.WriteString(`</table></td></tr>`)
	if note := strings.TrimSpace(m.Note); note != "" {
		fmt.Fprintf(&b, `<tr><td style="font-size:13px;padding-bottom:14px"><b>Ghi chú:</b> %s</td></tr>`, strings.ReplaceAll(e(note), "\n", "<br>"))
	}
	b.WriteString(`<tr><td><table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="font-size:12px;border-collapse:collapse">`)
	b.WriteString(`<tr style="background:#f5f5f5"><th align="left" style="padding:6px">Mã đơn</th><th align="left" style="padding:6px">Chiến dịch</th><th align="left" style="padding:6px">Ngày duyệt</th><th align="left" style="padding:6px">Loại</th><th align="right" style="padding:6px">Giá trị đơn</th><th align="right" style="padding:6px">Tỷ lệ</th><th align="right" style="padding:6px">Hoa hồng</th></tr>`)
	for i, c := range cases {
		if i == 300 {
			fmt.Fprintf(&b, `<tr><td colspan="7" style="padding:6px;color:#888">… và %d case khác</td></tr>`, len(cases)-300)
			break
		}
		day := ""
		if c.Approved != nil {
			day = c.Approved.In(vnZone).Format("02/01/2006")
		}
		kind := "Của bạn"
		if c.Kind == "share" {
			kind = "Quản lý"
		}
		rate := "—"
		if c.Sale > 0 {
			rate = strconv.FormatFloat(float64(c.Amount)*100/float64(c.Sale), 'f', 2, 64) + "%"
		}
		td := `<td style="padding:5px 6px;border-bottom:1px solid #f0f0f0">%s</td>`
		tr := `<td align="right" style="padding:5px 6px;border-bottom:1px solid #f0f0f0">%s</td>`
		fmt.Fprintf(&b, "<tr>"+td+td+td+td+tr+tr+tr+"</tr>", e(c.Order), e(c.Campaign), day, kind, e(money(c.Sale)), rate, e(money(c.Amount)))
	}
	b.WriteString(`</table></td></tr>`)
	if sig := strings.TrimSpace(fillVars(d.Signature, map[string]string{"thuong_hieu": f.Brand, "ten": m.Name, "email": m.Email})); sig != "" {
		fmt.Fprintf(&b, `<tr><td style="font-size:13px;line-height:1.6;padding-top:18px">%s</td></tr>`, strings.ReplaceAll(e(sig), "\n", "<br>"))
	}
	b.WriteString(`</table></td></tr></table></body></html>`)
	text := fmt.Sprintf("Đối soát hoa hồng tháng %s\nSố case: %d\nTổng hoa hồng: %s\nThuế TNCN: %s\nThực nhận: %s\n", month, m.Cases, money(m.Gross), money(m.Tax), money(m.Net))
	return mailMessage{To: m.Email, Subject: subject, Text: text, HTML: b.String()}
}

// applyMemberRates puts the hand-set rates of a statement on its items and returns the new total.
func applyMemberRates(ctx context.Context, tx pgx.Tx, id uuid.UUID) (int64, error) {
	// New amount first, then its two parts: all at once, kỳ 1 a share of it, or the plan's own split kept in proportion.
	if _, err := tx.Exec(ctx, `UPDATE member_statement_items i SET amount = n.amount, part1 = n.p1, part2 = n.amount - n.p1
FROM (SELECT i2.statement_id, i2.conversion_id, i2.kind, v.amount,
    CASE o.pay WHEN 'full' THEN v.amount WHEN 'split' THEN (v.amount * o.first_bps + 5000) / 10000
      ELSE CASE WHEN i2.amount > 0 THEN (v.amount * i2.part1 + i2.amount / 2) / i2.amount ELSE v.amount END END AS p1
  FROM member_statement_items i2 JOIN member_statement_rates o ON o.statement_id = i2.statement_id AND o.conversion_id = i2.conversion_id AND o.kind = i2.kind
  JOIN conversions c ON c.id = i2.conversion_id
  CROSS JOIN LATERAL (SELECT CASE o.mode WHEN 'percent' THEN (COALESCE(c.sale_amount,0) * o.value + 5000) / 10000 WHEN 'fixed' THEN o.value ELSE i2.amount END AS amount) v
  WHERE i2.statement_id = $1) n
WHERE i.statement_id = n.statement_id AND i.conversion_id = n.conversion_id AND i.kind = n.kind`, id); err != nil {
		return 0, err
	}
	var gross int64
	err := tx.QueryRow(ctx, `SELECT COALESCE(sum(amount), 0)::bigint FROM member_statement_items WHERE statement_id = $1`, id).Scan(&gross)
	return gross, err
}

// POST /finance/member-statements/{id}/rates {campaign?, conversion_ids?, mode: percent|fixed|reset, value, note}
// — Sửa hoa hồng for a whole campaign of the statement or the chosen cases, draft only. "reset" goes back to the
// HUB's figures on the next Cập nhật case trong kỳ.
func (s *Server) setMemberRates(w http.ResponseWriter, r *http.Request) {
	if !s.financeGate(w, r) {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Campaign string      `json:"campaign"`
		Cases    []uuid.UUID `json:"conversion_ids"`
		Mode     string      `json:"mode"` // percent | fixed | keep | reset
		Value    int64       `json:"value"`
		Pay      string      `json:"pay"`       // '' (lịch chi) | full | split
		FirstBps int64       `json:"first_bps"` // split: kỳ 1 share of the case's commission
		Note     string      `json:"note"`
	}
	if err := platformhttp.Decode(r, &body); err != nil || (body.Campaign == "" && len(body.Cases) == 0) {
		badRequest(w, r, "chọn chiến dịch hoặc case")
		return
	}
	note := strings.TrimSpace(body.Note)
	switch {
	case body.Mode != "percent" && body.Mode != "fixed" && body.Mode != "keep" && body.Mode != "reset",
		body.Pay != "" && body.Pay != "full" && body.Pay != "split", body.Pay == "split" && (body.FirstBps < 0 || body.FirstBps > 10000):
		badRequest(w, r, "chọn cách tính hoa hồng và cách chi")
		return
	case body.Mode == "percent" && (body.Value < 0 || body.Value > 10000), body.Mode == "fixed" && (body.Value < 0 || body.Value > 1_000_000_000_000):
		badRequest(w, r, "mức hoa hồng không hợp lệ")
		return
	case utf8.RuneCountInString(note) > 500:
		badRequest(w, r, "lý do tối đa 500 ký tự")
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	s.ensureMemberStatements(ctx)
	actor, _ := platformhttp.UserID(ctx)
	var touched int64
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var status string
		var bps int
		if err := tx.QueryRow(ctx, `SELECT status, tax_bps FROM member_statements WHERE tenant_id = $1 AND id = $2 FOR UPDATE`, tenant, id).Scan(&status, &bps); err != nil {
			return errMemberNotFound
		}
		if status != "draft" {
			return errMemberLocked
		}
		target := `SELECT i.conversion_id, i.kind FROM member_statement_items i JOIN conversions c ON c.id = i.conversion_id JOIN campaigns cp ON cp.id = c.campaign_id
WHERE i.statement_id = $1 AND (($2 <> '' AND upper(cp.slug) = upper($2)) OR i.conversion_id = ANY($3::uuid[]))`
		var tag interface{ RowsAffected() int64 }
		var err error
		if body.Mode == "reset" {
			tag, err = tx.Exec(ctx, `DELETE FROM member_statement_rates o USING (`+target+`) t WHERE o.statement_id = $1 AND o.conversion_id = t.conversion_id AND o.kind = t.kind`, id, body.Campaign, body.Cases)
		} else {
			tag, err = tx.Exec(ctx, `INSERT INTO member_statement_rates (statement_id, conversion_id, kind, mode, value, note, set_by, pay, first_bps)
SELECT $1, t.conversion_id, t.kind, $4, $5, $6, $7, $8, $9 FROM (`+target+`) t
ON CONFLICT (statement_id, conversion_id, kind) DO UPDATE SET mode = excluded.mode, value = excluded.value, note = excluded.note, set_by = excluded.set_by, set_at = now(), pay = excluded.pay, first_bps = excluded.first_bps`,
				id, body.Campaign, body.Cases, body.Mode, body.Value, note, pgUUID(actor), body.Pay, body.FirstBps)
		}
		if err != nil {
			return err
		}
		touched = tag.RowsAffected()
		gross, err := applyMemberRates(ctx, tx, id)
		if err != nil {
			return err
		}
		tax, net := memberTax(gross, bps)
		_, err = tx.Exec(ctx, `UPDATE member_statements SET gross = $2, tax = $3, net = $4, updated_at = now() WHERE id = $1`, id, gross, tax, net)
		return err
	})
	switch {
	case errors.Is(err, errMemberNotFound):
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "không thấy đối soát")
		return
	case errors.Is(err, errMemberLocked):
		badRequest(w, r, "đối soát đã chốt, mở chốt để sửa hoa hồng")
		return
	case err != nil:
		writeInternal(w, r, err)
		return
	}
	// Worked out again from the price tables with every hand-set case on top, so "keep" and "reset" are exact at once.
	{
		if m, period, err := s.memberStatement(ctx, tenant, id); err == nil {
			_, _ = s.buildMemberStatements(ctx, tenant, period, []uuid.UUID{m.Publisher}, actor, false)
		}
	}
	s.financeAudit(ctx, tenant, "finance.member.rate", id.String(), map[string]any{"campaign": body.Campaign, "cases": touched, "mode": body.Mode, "value": body.Value, "pay": body.Pay, "first_bps": body.FirstBps, "note": note})
	platformhttp.WriteData(w, http.StatusOK, map[string]int64{"cases": touched})
}

var (
	errMemberNotFound = errors.New("not found")
	errMemberLocked   = errors.New("locked")
)
