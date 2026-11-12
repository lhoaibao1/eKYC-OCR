package server

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/3rdvn/affiliate-saas/backend/internal/commission"
	"github.com/3rdvn/affiliate-saas/backend/internal/ledger"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// When each commission is paid to the member (owner, 2026-10-07).
//   - A project with a payout plan in its config file pays in two parts. FE Credit: the first 3 % of the order value
//     every week, the rest of each person's rate (their 3.5 % or 3.7 % minus 3 %) on the 20th of the month after the
//     approval month.
//   - Any other project pays when its partner pays us: the "pay by" date of the billing period (Doanh thu & đối soát)
//     that holds the approval date.
// Each part is one earning row with its due date; the payout run puts due earnings on payment slips.

// payoutPlan (config/projects/<CODE>.json "payout_plan", or Lịch chi in the Đối soát app — payout_plan_setting.go,
// which wins).
type payoutPlan struct {
	FirstBps int64  `json:"first_bps"` // the first part: up to this rate of the order value (300 = 3 %)
	First    string `json:"first"`     // "weekly": due the Monday after approval
	RestDay  int    `json:"rest_day"`  // the rest: due this day of the month after approval
	// Rest "statement" (owner, 2026-10-31: "1 tuần trả 3% và T+1 sẽ trả 0.7% còn lại", T+1 = after the monthly
	// reconciliation): the rest waits until the partner's statement holding the order is locked (Chốt biên bản).
	Rest string `json:"rest,omitempty"`
	// Mode of the first part: "" = up to first_bps of the order value; "share" = first_bps of each person's own
	// commission, the same share for the member and every manager of the line (owner, 2026-11-01: "chia như nhau và
	// phân đều cho đội nhóm các nhánh ai cũng có").
	Mode string `json:"mode,omitempty"`
}

type earnWant struct {
	Pub    uuid.UUID
	Part   int
	Amount int64
	Due    time.Time
}

// orderEarnings: every earning one approved order gives — the member's and each manager's, by part, with due dates.
// ownDefault is the member's commission at the campaign price, used when no price / split reaches them.
func (s *Server) orderEarnings(ctx context.Context, tenant, conv, campaign, project, owner uuid.UUID, sale, ownDefault int64, params map[string]string, approved time.Time) []earnWant {
	level := s.orderLevel(ctx, tenant, project, campaign, params)
	full := map[uuid.UUID]int64{}
	sc := s.splitContext(ctx, tenant, campaign, level)
	member := uuid.Nil
	// Mời CTV (tiered table): no Khoán / Chia — the referrer gets the whole tier, managers nothing (review 2026-11-07).
	if len(sc.prices) > 0 && !s.tieredCampaign(ctx, campaign) {
		member = s.publisherMember(ctx, tenant, owner)
	}
	var line []uuid.UUID
	own := (*int64)(nil)
	if member != uuid.Nil {
		line = splitLine(sc.managers, member)
		var shares []splitShare
		own, shares = sc.amounts(line, sale)
		if own != nil {
			full[owner] = *own
			for _, sh := range shares {
				if pub := s.memberPublisher(ctx, tenant, sh.Member); pub != uuid.Nil && pub != owner {
					full[pub] += sh.Amount
				}
			}
		}
	}
	if own == nil {
		full[owner] = ownDefault
		if t := s.tableOwn(ctx, campaign, level, sale); t != nil {
			full[owner] = *t
		}
	}
	plan := s.campaignPayoutPlan(ctx, tenant, campaign, project)
	day := approved.In(vnZone)
	if plan == nil || plan.FirstBps <= 0 {
		due := s.projectPayBy(ctx, tenant, project, day)
		out := make([]earnWant, 0, len(full))
		for pub, amount := range full {
			out = append(out, earnWant{Pub: pub, Part: 1, Amount: amount, Due: due})
		}
		return out
	}
	// The first part: everybody's rate capped at the plan's first rate, or the same share of everybody's commission.
	first := map[uuid.UUID]int64{}
	if plan.Mode == "share" {
		for pub, amount := range full {
			first[pub] = (amount*plan.FirstBps + 5000) / 10000
		}
	} else if own != nil {
		capped := sc.capped(plan.FirstBps)
		own1, shares1 := capped.amounts(line, sale)
		first[owner] = *own1
		for _, sh := range shares1 {
			if pub := s.memberPublisher(ctx, tenant, sh.Member); pub != uuid.Nil && pub != owner {
				first[pub] += sh.Amount
			}
		}
	} else {
		first[owner] = min(ownDefault, sale*plan.FirstBps/10000)
		if sale == 0 {
			first[owner] = ownDefault
		}
	}
	firstDue := day
	if plan.First == "weekly" {
		firstDue = nextMonday(day)
	}
	restDay := plan.RestDay
	if restDay < 1 || restDay > 28 {
		restDay = 20
	}
	restDue := time.Date(day.Year(), day.Month()+1, restDay, 0, 0, 0, 0, vnZone)
	if plan.Rest == "statement" {
		restDue = s.statementRestDue(ctx, conv)
	}
	var out []earnWant
	for pub, amount := range full {
		a1 := min(first[pub], amount)
		out = append(out, earnWant{Pub: pub, Part: 1, Amount: a1, Due: firstDue})
		if rest := amount - a1; rest > 0 {
			out = append(out, earnWant{Pub: pub, Part: 2, Amount: rest, Due: restDue})
		}
	}
	return out
}

// capped: the same prices and splits as paid in the first part — each rate's own kỳ 1 share when an admin / manager
// set one (splitRate.First), else held to at most bps when it is a percent.
func (c splitContext) capped(bps int64) splitContext {
	cp := func(m map[uuid.UUID]splitRate) map[uuid.UUID]splitRate {
		out := make(map[uuid.UUID]splitRate, len(m))
		for k, r := range m {
			r.Amount = r.firstPart(bps)
			r.First = nil
			out[k] = r
		}
		return out
	}
	return splitContext{managers: c.managers, prices: cp(c.prices), members: cp(c.members)}
}

// firstPart: what of this rate is paid in kỳ 1 under a plan paying up to bps first.
func (r splitRate) firstPart(bps int64) int64 {
	if r.First != nil {
		return min(*r.First, r.Amount)
	}
	if r.Kind == "percent" && r.Amount > bps {
		return bps
	}
	return r.Amount
}

// nextMonday: the Monday after day (a Monday approval waits for the next week's run).
func nextMonday(day time.Time) time.Time {
	d := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, vnZone)
	n := (8 - int(d.Weekday())) % 7
	if n == 0 {
		n = 7
	}
	return d.AddDate(0, 0, n)
}

// projectPayBy: the day the partner pays for the billing period holding day — members are paid then.
func (s *Server) projectPayBy(ctx context.Context, tenant, project uuid.UUID, day time.Time) time.Time {
	b := s.projectBilling(ctx, tenant, project)
	if b.ReconcileDay < 1 {
		return time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, vnZone)
	}
	for _, p := range b.periodsOf(day) {
		if !day.Before(p.start) && day.Before(p.end) {
			if t, err := time.ParseInLocation("2006-01-02", p.PayBy, vnZone); err == nil {
				return t
			}
		}
	}
	return time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, vnZone)
}

// syncEarnings makes an order's earnings equal to want (by person and part): amounts and due dates updated, new
// rows added, rows no longer wanted reversed. Nothing is touched once any part was paid out. initial is the first
// recording at approval (ledger "earning" rows); later changes are ledger adjustments. Payment slips still open
// follow the new amounts. It returns whether anything changed.
func syncEarnings(ctx context.Context, db dbgen.DBTX, tenant, conv, owner uuid.UUID, payout int64, want []earnWant, initial bool) (bool, error) {
	type earn struct {
		id           uuid.UUID
		amount       int64
		status, kind string
		due          *time.Time
	}
	type key struct {
		pub  uuid.UUID
		part int
	}
	rows, err := db.Query(ctx, `SELECT id, publisher_id, part, amount, status, kind, due_on FROM earnings WHERE conversion_id = $1 FOR UPDATE`, conv)
	if err != nil {
		return false, err
	}
	have := map[key]earn{}
	for rows.Next() {
		var e earn
		var k key
		var part int16
		if err := rows.Scan(&e.id, &k.pub, &part, &e.amount, &e.status, &e.kind, &e.due); err != nil {
			rows.Close()
			return false, err
		}
		k.part = int(part)
		have[k] = e
	}
	rows.Close()
	for _, e := range have {
		if e.status == "settled" {
			return false, nil
		}
	}
	stamp := time.Now().UnixNano()
	note := func(pub uuid.UUID, part int, delta int64, fresh bool) error {
		if pub == owner && initial {
			return nil // the order's own ledger line already carries the member's commission
		}
		kind, idem := ledger.Adjustment, fmt.Sprintf("reprice:%s:%s:%d:%d", conv, pub, part, stamp)
		if fresh && initial {
			kind, idem = ledger.Earning, fmt.Sprintf("share:%s:%s:%d", conv, pub, part)
		}
		_, err := db.Exec(ctx, `INSERT INTO ledger_entries (tenant_id, publisher_id, conversion_id, kind, publisher_amount, network_amount, idempotency_key)
VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT DO NOTHING`, tenant, pub, conv, kind, delta, -delta, idem)
		return err
	}
	changed := false
	wanted := map[key]bool{}
	ownTotal := int64(0)
	total := int64(0)
	for _, w := range want {
		k := key{w.Pub, w.Part}
		wanted[k] = true
		total += w.Amount
		if w.Pub == owner {
			ownTotal += w.Amount
		}
		e, ok := have[k]
		kind := "share"
		if w.Pub == owner {
			kind = "own"
		}
		switch {
		case ok && e.status == "payable" && e.amount == w.Amount && e.due != nil && e.due.Format("2006-01-02") == day(w.Due):
			continue
		case ok && e.status == "payable":
			if _, err := db.Exec(ctx, `UPDATE earnings SET amount = $2, due_on = $3::date WHERE id = $1`, e.id, w.Amount, day(w.Due)); err != nil {
				return false, err
			}
			if e.amount != w.Amount {
				if err := note(w.Pub, w.Part, w.Amount-e.amount, false); err != nil {
					return false, err
				}
			}
		case ok: // reversed earlier, wanted again
			if _, err := db.Exec(ctx, `UPDATE earnings SET amount = $2, due_on = $3::date, status = 'payable' WHERE id = $1`, e.id, w.Amount, day(w.Due)); err != nil {
				return false, err
			}
			if err := note(w.Pub, w.Part, w.Amount, false); err != nil {
				return false, err
			}
		case w.Amount > 0 || w.Pub == owner:
			if _, err := db.Exec(ctx, `INSERT INTO earnings (tenant_id, conversion_id, publisher_id, part, amount, status, kind, due_on) VALUES ($1, $2, $3, $4, $5, 'payable', $6, $7::date)`,
				tenant, conv, w.Pub, w.Part, w.Amount, kind, day(w.Due)); err != nil {
				return false, err
			}
			if err := note(w.Pub, w.Part, w.Amount, true); err != nil {
				return false, err
			}
		default:
			continue
		}
		changed = true
	}
	for k, e := range have {
		if wanted[k] || e.status != "payable" {
			continue
		}
		if _, err := db.Exec(ctx, `UPDATE earnings SET status = 'reversed' WHERE id = $1`, e.id); err != nil {
			return false, err
		}
		if _, err := db.Exec(ctx, `DELETE FROM payout_lines WHERE earning_id = $1`, e.id); err != nil {
			return false, err
		}
		if err := note(k.pub, k.part, -e.amount, false); err != nil {
			return false, err
		}
		changed = true
	}
	if !changed {
		return false, nil
	}
	if _, err := db.Exec(ctx, `UPDATE conversions SET publisher_commission = $2, network_revenue = $3::bigint - $4::bigint WHERE id = $1`, conv, ownTotal, payout, total); err != nil {
		return false, err
	}
	// Open payment slips follow.
	if _, err := db.Exec(ctx, `UPDATE payout_lines l SET amount = e.amount FROM earnings e WHERE e.id = l.earning_id AND e.conversion_id = $1`, conv); err != nil {
		return false, err
	}
	if _, err := db.Exec(ctx, `UPDATE payouts p SET amount = coalesce((SELECT sum(amount) FROM payout_lines WHERE payout_id = p.id), 0)
WHERE p.status = 'draft' AND p.id IN (SELECT l.payout_id FROM payout_lines l JOIN earnings e ON e.id = l.earning_id WHERE e.conversion_id = $1)`, conv); err != nil {
		return false, err
	}
	return true, nil
}

// day: a due date as the calendar day in Vietnam (due_on is a date column).
func day(t time.Time) string { return t.In(vnZone).Format("2006-01-02") }

// campaignOwnDefault: the member's commission at the campaign price for one order.
func campaignOwnDefault(spec commission.Spec, sale int64, group, customer string) int64 {
	calc, err := commission.Calculate(spec, sale, group, customer)
	if err != nil {
		return 0
	}
	return calc.PublisherCommission
}
