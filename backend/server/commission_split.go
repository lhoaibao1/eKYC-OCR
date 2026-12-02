package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Commission split down the sales line (owner, 2026-10-07).
//
//   - An admin gives each person their own price on a campaign (owner: every AM / TeamLead, and later every
//     member, has a different price — never one price per role), on Tài chính → Khoán hoa hồng. The campaign's own
//     commission stays the Publisher price for people without one.
//   - A manager whose line has a price passes part of it down to each member directly under them, never more than
//     they get themselves: AM → TeamLead → member, as many levels as the line has.
//   - Under a manager with a price, a member gets what was set for them, and 0 until it is set.
//   - When an order is approved, its publisher earns their rate and each manager above earns the difference
//     between their rate and the rate of the level below. Rates are read at approval, whenever the order was made.
//   - A member sees their own rate, not the campaign's price.

type splitRate struct {
	Kind   string `json:"kind"`   // fixed (đồng per order) | percent (basis points of the order value)
	Amount int64  `json:"amount"` // đồng, or basis points (250 = 2.5 %)
	// First: on a campaign paid in two parts (Lịch chi, payout_plan_setting.go), the share of Amount paid in the
	// first part (kỳ 1, weekly); the rest goes in kỳ 2 (T+1). nil = the plan's own cap (owner, 2026-10-31: "AM/TL nó
	// set quyết định chi bao nhiêu % và nhận bao nhiêu % cho 2 kỳ chi của chiến dịch").
	First *int64 `json:"first,omitempty"`
}

func (r splitRate) valid() bool {
	if r.First != nil && (*r.First < 0 || *r.First > r.Amount) {
		return false
	}
	switch r.Kind {
	case "fixed":
		return r.Amount >= 0 && r.Amount <= 1_000_000_000
	case "percent":
		return r.Amount >= 0 && r.Amount <= 10000
	}
	return false
}

// of: what this rate pays for one order of the given value.
func (r splitRate) of(sale int64) int64 {
	if r.Kind == "percent" {
		return sale * r.Amount / 10000
	}
	return r.Amount
}

func (l *liteDB) ensureSplit(ctx context.Context) error {
	// Prices and splits are per level (owner, 2026-10-07: TinVay pays High / Medium / Low differently). level ""
	// covers every level of the campaign that has no price of its own. Tables made before levels are rebuilt.
	for _, t := range []string{"member_price", "member_rate"} {
		var cols int
		_ = l.db.QueryRowContext(ctx, `SELECT count(*) FROM pragma_table_info(?) WHERE name = 'level'`, t).Scan(&cols)
		var exists int
		_ = l.db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, t).Scan(&exists)
		if exists == 1 && cols == 0 {
			if _, err := l.db.ExecContext(ctx, `ALTER TABLE `+t+` RENAME TO `+t+`_nolevel`); err != nil {
				return err
			}
		}
	}
	if _, err := l.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS member_price (
  tenant_id TEXT NOT NULL,
  campaign_id TEXT NOT NULL,
  tenant_user_id TEXT NOT NULL,
  level TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL,
  amount INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (tenant_id, campaign_id, tenant_user_id, level)
);
CREATE TABLE IF NOT EXISTS member_rate (
  tenant_id TEXT NOT NULL,
  campaign_id TEXT NOT NULL,
  tenant_user_id TEXT NOT NULL,
  level TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL,
  amount INTEGER NOT NULL,
  set_by TEXT NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (tenant_id, campaign_id, tenant_user_id, level)
);`); err != nil {
		return err
	}
	for _, t := range []string{"member_price", "member_rate"} {
		var has int
		_ = l.db.QueryRowContext(ctx, `SELECT count(*) FROM pragma_table_info(?) WHERE name = 'first_amount'`, t).Scan(&has)
		if has == 0 {
			if _, err := l.db.ExecContext(ctx, `ALTER TABLE `+t+` ADD COLUMN first_amount INTEGER`); err != nil {
				return err
			}
		}
	}
	for _, t := range []string{"member_price", "member_rate"} {
		var old int
		_ = l.db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, t+"_nolevel").Scan(&old)
		if old == 0 {
			continue
		}
		cols := "tenant_id, campaign_id, tenant_user_id, kind, amount, updated_at"
		if t == "member_rate" {
			cols = "tenant_id, campaign_id, tenant_user_id, kind, amount, set_by, updated_at"
		}
		if _, err := l.db.ExecContext(ctx, `INSERT OR IGNORE INTO `+t+`(`+cols+`) SELECT `+cols+` FROM `+t+`_nolevel; DROP TABLE `+t+`_nolevel`); err != nil {
			return err
		}
	}
	return nil
}

// memberPrices: the admin's price for each person on a campaign, for one level (its own price, else the price for
// every level).
func (l *liteDB) memberPrices(ctx context.Context, tenant, campaign uuid.UUID, level string) map[uuid.UUID]splitRate {
	return l.rateTable(ctx, "member_price", tenant, campaign, level)
}

// memberRates: what each manager passed down to the people directly under them, for one level.
func (l *liteDB) memberRates(ctx context.Context, tenant, campaign uuid.UUID, level string) map[uuid.UUID]splitRate {
	return l.rateTable(ctx, "member_rate", tenant, campaign, level)
}

func (l *liteDB) rateTable(ctx context.Context, table string, tenant, campaign uuid.UUID, level string) map[uuid.UUID]splitRate {
	out := map[uuid.UUID]splitRate{}
	if l.ensureSplit(ctx) != nil {
		return out
	}
	// The level's own row wins over the all-levels row ('' sorts first, so the level row is read last).
	rows, err := l.db.QueryContext(ctx, `SELECT tenant_user_id, kind, amount, first_amount FROM `+table+` WHERE tenant_id = ? AND campaign_id = ? AND level IN ('', ?) ORDER BY level`, tenant.String(), campaign.String(), level)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var r splitRate
		if rows.Scan(&id, &r.Kind, &r.Amount, &r.First) == nil {
			if m, err := uuid.Parse(id); err == nil {
				out[m] = r
			}
		}
	}
	return out
}

// rateRows: the stored rows of one person on one campaign, by level (for the editing pages).
func (l *liteDB) rateRows(ctx context.Context, table string, tenant, campaign, member uuid.UUID) map[string]splitRate {
	out := map[string]splitRate{}
	if l.ensureSplit(ctx) != nil {
		return out
	}
	rows, err := l.db.QueryContext(ctx, `SELECT level, kind, amount, first_amount FROM `+table+` WHERE tenant_id = ? AND campaign_id = ? AND tenant_user_id = ?`, tenant.String(), campaign.String(), member.String())
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var lv string
		var r splitRate
		if rows.Scan(&lv, &r.Kind, &r.Amount, &r.First) == nil {
			out[lv] = r
		}
	}
	return out
}

// splitLine: one member and the managers above them, nearest first (cycles and runaway lines stop).
func splitLine(managers map[uuid.UUID]uuid.UUID, member uuid.UUID) []uuid.UUID {
	line := []uuid.UUID{member}
	seen := map[uuid.UUID]bool{member: true}
	for len(line) < 12 {
		m, ok := managers[line[len(line)-1]]
		if !ok || m == uuid.Nil || seen[m] {
			break
		}
		seen[m] = true
		line = append(line, m)
	}
	return line
}

type splitContext struct {
	managers map[uuid.UUID]uuid.UUID
	prices   map[uuid.UUID]splitRate // admin: each person's price
	members  map[uuid.UUID]splitRate // managers: what they passed down
}

// splitContext: everything needed to work out rates on one campaign, for one level ("" = no levels / all).
func (s *Server) splitContext(ctx context.Context, tenant, campaign uuid.UUID, level string) splitContext {
	managers, _ := s.lite.Managers(ctx, tenant)
	return splitContext{
		managers: managers,
		prices:   s.lite.memberPrices(ctx, tenant, campaign, level),
		members:  s.lite.memberRates(ctx, tenant, campaign, level),
	}
}

// lineRates: the rate of each person in the line (nil = the split does not reach them), worked out from the top:
// under someone with a rate a person has what that manager set for them (0 until set); otherwise the admin's price
// for that person, if any.
func (c splitContext) lineRates(line []uuid.UUID) []*splitRate {
	rates := make([]*splitRate, len(line))
	for i := len(line) - 1; i >= 0; i-- {
		if i+1 < len(line) && rates[i+1] != nil {
			r, ok := c.members[line[i]]
			if !ok {
				r = splitRate{Kind: rates[i+1].Kind}
			}
			rates[i] = &r
			continue
		}
		if r, ok := c.prices[line[i]]; ok {
			rr := r
			rates[i] = &rr
		}
	}
	return rates
}

type splitShare struct {
	Member uuid.UUID
	Amount int64
}

// amounts: what each person in the line earns on one order — the order's member their rate, every manager above
// the difference to the level below. own is nil when the split does not reach the member (campaign price applies).
func (c splitContext) amounts(line []uuid.UUID, sale int64) (own *int64, shares []splitShare) {
	rates := c.lineRates(line)
	if len(rates) == 0 || rates[0] == nil {
		return nil, nil
	}
	pay := make([]int64, len(line))
	for i := len(line) - 1; i >= 0; i-- {
		if rates[i] == nil {
			continue
		}
		pay[i] = rates[i].of(sale)
		// Nobody passes down more than they get, even after their own rate was lowered.
		if i+1 < len(line) && rates[i+1] != nil && pay[i] > pay[i+1] {
			pay[i] = pay[i+1]
		}
	}
	first := pay[0]
	for i := 1; i < len(line); i++ {
		if rates[i] == nil {
			break
		}
		if d := pay[i] - pay[i-1]; d > 0 {
			shares = append(shares, splitShare{Member: line[i], Amount: d})
		}
	}
	return &first, shares
}

// publisherMember / memberPublisher join a member record (publishers.id) and a login in the unit (tenant_users.id).
func (s *Server) publisherMember(ctx context.Context, tenant, publisher uuid.UUID) uuid.UUID {
	var member uuid.UUID
	_ = s.pool.QueryRow(ctx, `SELECT tu.id FROM publishers p JOIN users u ON lower(u.email) = lower(p.email) JOIN tenant_users tu ON tu.user_id = u.id AND tu.tenant_id = p.tenant_id WHERE p.tenant_id = $1 AND p.id = $2`, tenant, publisher).Scan(&member)
	return member
}

func (s *Server) memberPublisher(ctx context.Context, tenant, member uuid.UUID) uuid.UUID {
	var pub uuid.UUID
	_ = s.pool.QueryRow(ctx, `SELECT p.id FROM publishers p JOIN users u ON lower(u.email) = lower(p.email) JOIN tenant_users tu ON tu.user_id = u.id AND tu.tenant_id = p.tenant_id WHERE p.tenant_id = $1 AND tu.id = $2`, tenant, member).Scan(&pub)
	return pub
}

type publisherShare struct {
	Publisher uuid.UUID
	Amount    int64
}

// campaignLevel: one price level of a campaign (TinVay: High / Medium / Low), from the offer's commission table,
// with the Publisher price shown there. A campaign with fewer than two levels has the one level "".
type campaignLevel struct {
	Label   string     `json:"level"`
	Default *splitRate `json:"default"`
}

// offerTable: the campaign's Bảng hoa hồng rows (nil without a table).
func (s *Server) offerTable(ctx context.Context, campaign uuid.UUID) []offerRate {
	var raw string
	_ = s.lite.db.QueryRowContext(ctx, `SELECT commission_table FROM campaign_offer WHERE campaign_id = ?`, campaign.String()).Scan(&raw)
	var table []offerRate
	if json.Unmarshal([]byte(raw), &table) != nil {
		return nil
	}
	return table
}

// tieredCampaign: the campaign pays by order-value tiers (Mời CTV). Such a campaign has no Khoán / Chia: the
// referrer always gets the whole tier (review 2026-11-07), so prices and manager splits are skipped and refused.
func (s *Server) tieredCampaign(ctx context.Context, campaign uuid.UUID) bool {
	return tieredTable(s.offerTable(ctx, campaign))
}

func (s *Server) campaignLevels(ctx context.Context, campaign uuid.UUID) []campaignLevel {
	table := s.offerTable(ctx, campaign)
	var out []campaignLevel
	seen := map[string]bool{}
	for _, r := range table {
		label := strings.TrimSpace(r.Label)
		if label == "" || seen[strings.ToLower(label)] {
			continue
		}
		seen[strings.ToLower(label)] = true
		d := &splitRate{Kind: "fixed", Amount: r.AmountMinor}
		if r.Kind == "percent" {
			d = &splitRate{Kind: "percent", Amount: r.RateBps}
		}
		out = append(out, campaignLevel{Label: label, Default: d})
	}
	if len(out) < 2 {
		return []campaignLevel{{Label: ""}}
	}
	return out
}

// tableOwn: what a member without a price or split earns on one order — the campaign's Bảng hoa hồng (owner,
// 2026-10-27: the commission is set once, in the campaign's table by type; the old single "Trả Publisher" price only
// counts for a campaign with no table). The row of the order's level, else the first row; nil without a table.
//
// A tiered table (Mời CTV) pays the row whose label is the order's level (orderLevel picks it by the order value);
// an order whose value is in no tier any more (the table was changed) earns 0, never the first row.
func (s *Server) tableOwn(ctx context.Context, campaign uuid.UUID, level string, sale int64) *int64 {
	table := s.offerTable(ctx, campaign)
	if len(table) == 0 {
		return nil
	}
	if tieredTable(table) {
		v := int64(0)
		for _, r := range table {
			if level != "" && strings.EqualFold(strings.TrimSpace(r.Label), level) {
				rate := splitRate{Kind: "fixed", Amount: r.AmountMinor}
				if r.Kind == "percent" {
					rate = splitRate{Kind: "percent", Amount: r.RateBps}
				}
				v = rate.of(sale)
				break
			}
		}
		return &v
	}
	row := table[0]
	for _, r := range table {
		if level != "" && strings.EqualFold(strings.TrimSpace(r.Label), level) {
			row = r
			break
		}
	}
	rate := splitRate{Kind: "fixed", Amount: row.AmountMinor}
	if row.Kind == "percent" {
		rate = splitRate{Kind: "percent", Amount: row.RateBps}
	}
	v := rate.of(sale)
	return &v
}

// orderLevel: the level of one order — its value in the project's category field (Cài đặt doanh thu: "theo mã"),
// matched to a level name; "" when the campaign has no levels or the order names none.
//
// Mời CTV (tiered table): a level set by hand still wins; otherwise the row whose tier holds the order value kept in
// params _tier_value (the invited person's disbursed order); "" when no tier holds it.
func (s *Server) orderLevel(ctx context.Context, tenant, project, campaign uuid.UUID, params map[string]string) string {
	if table := s.offerTable(ctx, campaign); tieredTable(table) {
		if v := strings.TrimSpace(params["_level"]); v != "" {
			for _, r := range table {
				if strings.EqualFold(strings.TrimSpace(r.Label), v) {
					return strings.TrimSpace(r.Label)
				}
			}
		}
		v, _ := strconv.ParseInt(strings.TrimSpace(params["_tier_value"]), 10, 64)
		if t, ok := pickTier(table, v); ok {
			return strings.TrimSpace(t.Label)
		}
		return ""
	}
	levels := s.campaignLevels(ctx, campaign)
	if len(levels) < 2 {
		return ""
	}
	match := func(v string) string {
		v = strings.TrimSpace(v)
		for _, l := range levels {
			if v != "" && strings.EqualFold(l.Label, v) {
				return l.Label
			}
		}
		return ""
	}
	// Set by hand on the order (Xử lý lead / Đơn hàng → Mức hoa hồng) wins over anything else.
	if l := match(params["_level"]); l != "" {
		return l
	}
	field := s.projectBilling(ctx, tenant, project).CategoryField
	if field == "" {
		// The project's config file maps a partner field to Sản phẩm (lead_fields.product): that names the level
		// (owner, 2026-11-16: VPBank UPL event_id 3232 → ETB, 3225 → NTB, "map bonus theo sản phẩm").
		// A value that names no level keeps the first level, as before.
		if c := s.projectConfigOK(ctx, tenant, project); c != nil {
			if l := match(params[strings.TrimSpace(c.LeadFields["product"])]); l != "" {
				return l
			}
		}
	}
	if field == "" {
		// The partner sends nothing that tells the levels apart (Lotte DS NTB / Hiện hữu, Shinhan Normal / Đủ chứng
		// từ): the first level counts until someone sets the order's own (owner, 2026-10-10: "mặc định Normal"). It
		// used to be no level at all, so every member price by level was ignored.
		return levels[0].Label
	}
	return match(params[field])
}

// metadataParams reads the partner parameters kept on an order.
func metadataParams(meta string) map[string]string {
	var m struct {
		Params map[string]any `json:"params"`
	}
	_ = json.Unmarshal([]byte(meta), &m)
	out := map[string]string{}
	for k, v := range m.Params {
		out[k] = fmt.Sprint(v)
	}
	return out
}

// orderSplit: the order's own commission (nil = campaign price) and the managers' shares, as member records.
func (s *Server) orderSplit(ctx context.Context, tenant, campaign, publisher uuid.UUID, sale int64, level string) (*int64, []publisherShare) {
	if publisher == uuid.Nil {
		return nil, nil
	}
	if s.tieredCampaign(ctx, campaign) { // Mời CTV: the whole tier to the referrer, no manager shares
		return s.tableOwn(ctx, campaign, level, sale), nil
	}
	c := s.splitContext(ctx, tenant, campaign, level)
	member := uuid.Nil
	if len(c.prices) > 0 {
		member = s.publisherMember(ctx, tenant, publisher)
	}
	if member == uuid.Nil {
		return s.tableOwn(ctx, campaign, level, sale), nil
	}
	own, shares := c.amounts(splitLine(c.managers, member), sale)
	if own == nil {
		return s.tableOwn(ctx, campaign, level, sale), nil
	}
	out := make([]publisherShare, 0, len(shares))
	for _, sh := range shares {
		if pub := s.memberPublisher(ctx, tenant, sh.Member); pub != uuid.Nil && pub != publisher {
			out = append(out, publisherShare{Publisher: pub, Amount: sh.Amount})
		}
	}
	return own, out
}

// ownRate: the rate a member gets on a campaign level through the split (nil = the campaign's price).
func (s *Server) ownRate(ctx context.Context, tenant, campaign, member uuid.UUID, level string) *splitRate {
	c := s.splitContext(ctx, tenant, campaign, level)
	if len(c.prices) == 0 {
		return nil
	}
	return c.lineRates(splitLine(c.managers, member))[0]
}

type splitMemberView struct {
	ID    uuid.UUID  `json:"id"`
	Name  string     `json:"name"`
	Email string     `json:"email"`
	Code  string     `json:"code"`
	Role  string     `json:"role"`
	Rate  *splitRate `json:"rate"`
}

type splitCampaignView struct {
	ID       uuid.UUID         `json:"id"`
	Code     string            `json:"code"`
	Name     string            `json:"name"`
	Level    string            `json:"level"`
	MyRate   splitRate         `json:"my_rate"`
	FirstBps int64             `json:"first_bps"` // > 0: paid in two parts, kỳ 1 up to this rate (Lịch chi)
	Members  []splitMemberView `json:"members"`
}

// GET /commission-split — for a manager: each campaign (and level) where they have a rate, their rate, and the
// members directly under them with the rate set for each (null = not set yet, they get 0).
func (s *Server) getCommissionSplit(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "finance", "commission.split") {
		return
	}
	me, ok := platformhttp.TenantUserID(r.Context())
	if !ok {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "members only")
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	managers, err := s.lite.Managers(ctx, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	var direct []uuid.UUID
	for m, mgr := range managers {
		if mgr == me {
			direct = append(direct, m)
		}
	}
	names, _ := s.memberNames(ctx, tenant)
	codes := s.memberCodes(ctx, tenant)
	sort.Slice(direct, func(i, j int) bool { return names[direct[i]].Name < names[direct[j]].Name })
	camps, err := s.pricingCampaigns(ctx, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := []splitCampaignView{}
	for _, c := range camps {
		for _, lv := range s.campaignLevels(ctx, c.id) {
			sc := s.splitContext(ctx, tenant, c.id, lv.Label)
			if len(sc.prices) == 0 {
				continue
			}
			mine := sc.lineRates(splitLine(managers, me))[0]
			if mine == nil {
				continue
			}
			v := splitCampaignView{ID: c.id, Code: c.code, Name: c.name, Level: lv.Label, MyRate: *mine, FirstBps: s.campaignFirstBps(ctx, tenant, c.id), Members: []splitMemberView{}}
			for _, m := range direct {
				mv := splitMemberView{ID: m, Name: names[m].Name, Email: names[m].Email, Code: codes[m], Role: s.lite.memberRoleCode(ctx, m)}
				if rate, ok := sc.members[m]; ok {
					rr := rate
					mv.Rate = &rr
				}
				v.Members = append(v.Members, mv)
			}
			out = append(out, v)
		}
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"campaigns": out})
}

// PUT /commission-split/{campaign}/{member} {kind, amount, level} — set what a member directly under me gets;
// DELETE (?level=) takes it back (they get 0).
func (s *Server) putCommissionSplit(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "finance", "commission.split") {
		return
	}
	me, ok := platformhttp.TenantUserID(r.Context())
	if !ok {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "members only")
		return
	}
	campaign, err1 := uuid.Parse(chi.URLParam(r, "campaign"))
	member, err2 := uuid.Parse(chi.URLParam(r, "member"))
	if err1 != nil || err2 != nil {
		badRequest(w, r, "invalid id")
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	var rate *splitRate
	level := r.URL.Query().Get("level")
	if r.Method != http.MethodDelete {
		var body struct {
			splitRate
			Level string `json:"level"`
		}
		if platformhttp.Decode(r, &body) != nil {
			badRequest(w, r, "invalid json")
			return
		}
		rate, level = &body.splitRate, body.Level
	}
	if err := s.setMemberRate(ctx, tenant, campaign, level, me, member, me, r.Method == http.MethodDelete, rate); err != nil {
		var ve splitError
		if errors.As(err, &ve) {
			platformhttp.WriteError(w, r, ve.status, "validation", ve.msg)
			return
		}
		writeInternal(w, r, err)
		return
	}
	s.recomputeAfterPricing(tenant, []uuid.UUID{campaign})
	s.notifyPricingChanged(r, []uuid.UUID{campaign})
	s.getCommissionSplit(w, r)
}

// PUT /commission-split/bulk {campaign, level, members: [...], kind, amount, first} — one rate for several members
// directly under me at once (owner, 2026-10-31: "có khoán hàng loạt được"). Each member is checked on its own; the
// ones refused are named.
func (s *Server) putCommissionSplitBulk(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "finance", "commission.split") {
		return
	}
	me, ok := platformhttp.TenantUserID(r.Context())
	if !ok {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "members only")
		return
	}
	var body struct {
		splitRate
		Campaign uuid.UUID   `json:"campaign"`
		Level    string      `json:"level"`
		Members  []uuid.UUID `json:"members"`
		Remove   bool        `json:"remove"`
	}
	if platformhttp.Decode(r, &body) != nil || len(body.Members) == 0 || len(body.Members) > 500 {
		badRequest(w, r, "Chọn người để chia")
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	names, _ := s.memberNames(ctx, tenant)
	problems := []string{}
	for _, m := range body.Members {
		rate := body.splitRate
		if err := s.setMemberRate(ctx, tenant, body.Campaign, body.Level, me, m, me, body.Remove, &rate); err != nil {
			var ve splitError
			if errors.As(err, &ve) {
				problems = append(problems, names[m].Name+": "+ve.msg)
				continue
			}
			writeInternal(w, r, err)
			return
		}
	}
	s.recomputeAfterPricing(tenant, []uuid.UUID{body.Campaign})
	s.notifyPricingChanged(r, []uuid.UUID{body.Campaign})
	if len(problems) > 0 {
		platformhttp.WriteError(w, r, http.StatusUnprocessableEntity, "validation", "Chưa lưu được: "+strings.Join(problems, "; "))
		return
	}
	s.getCommissionSplit(w, r)
}

type splitError struct {
	status int
	msg    string
}

func (e splitError) Error() string { return e.msg }

// setMemberRate: what the manager "me" passes down to member on one campaign level. by is who did it: the manager,
// or an admin doing it for them on Khoán hoa hồng.
func (s *Server) setMemberRate(ctx context.Context, tenant, campaign uuid.UUID, level string, me, member, by uuid.UUID, remove bool, rate *splitRate) error {
	managers, err := s.lite.Managers(ctx, tenant)
	if err != nil {
		return err
	}
	if managers[member] != me {
		return splitError{http.StatusForbidden, "Chỉ chia cho thành viên trực tiếp dưới bạn"}
	}
	if err := s.lite.ensureSplit(ctx); err != nil {
		return err
	}
	if !remove && s.tieredCampaign(ctx, campaign) {
		return splitError{http.StatusUnprocessableEntity, "Chiến dịch Mời CTV không chia hoa hồng: người mời nhận đủ mức theo bảng"}
	}
	if remove {
		_, err := s.lite.db.ExecContext(ctx, `DELETE FROM member_rate WHERE tenant_id = ? AND campaign_id = ? AND tenant_user_id = ? AND level = ?`, tenant.String(), campaign.String(), member.String(), level)
		return err
	}
	sc := s.splitContext(ctx, tenant, campaign, level)
	var mine *splitRate
	if len(sc.prices) > 0 {
		mine = sc.lineRates(splitLine(managers, me))[0]
	}
	if mine == nil {
		return splitError{http.StatusUnprocessableEntity, "Bạn chưa có giá ở chiến dịch này"}
	}
	if rate == nil || !rate.valid() {
		return splitError{http.StatusBadRequest, "Mức chia không hợp lệ"}
	}
	body := *rate
	if body.Kind != mine.Kind {
		return splitError{http.StatusBadRequest, "Mức chia phải cùng đơn vị với mức của quản lý (" + rateUnit(mine.Kind) + ")"}
	}
	if body.Amount > mine.Amount {
		return splitError{http.StatusBadRequest, "Không chia cao hơn mức quản lý đang nhận (" + rateText(*mine) + ")"}
	}
	// Two pay parts: nobody gets more than their manager in either part.
	if bps := s.campaignFirstBps(ctx, tenant, campaign); bps > 0 && body.First != nil {
		m1 := mine.firstPart(bps)
		if *body.First > m1 {
			return splitError{http.StatusBadRequest, "Kỳ 1 không cao hơn kỳ 1 của quản lý (" + rateText(splitRate{Kind: mine.Kind, Amount: m1}) + ")"}
		}
		if body.Amount-*body.First > mine.Amount-m1 {
			return splitError{http.StatusBadRequest, "Kỳ 2 không cao hơn kỳ 2 của quản lý (" + rateText(splitRate{Kind: mine.Kind, Amount: mine.Amount - m1}) + ")"}
		}
	} else if bps == 0 {
		body.First = nil
	}
	_, err = s.lite.db.ExecContext(ctx, `INSERT INTO member_rate(tenant_id, campaign_id, tenant_user_id, level, kind, amount, first_amount, set_by, updated_at) VALUES (?,?,?,?,?,?,?,?,?)
ON CONFLICT(tenant_id, campaign_id, tenant_user_id, level) DO UPDATE SET kind = excluded.kind, amount = excluded.amount, first_amount = excluded.first_amount, set_by = excluded.set_by, updated_at = excluded.updated_at`,
		tenant.String(), campaign.String(), member.String(), level, body.Kind, body.Amount, body.First, by.String(), time.Now().Unix())
	return err
}

func rateUnit(kind string) string {
	if kind == "percent" {
		return "%"
	}
	return "đ / đơn"
}

func rateText(r splitRate) string {
	if r.Kind == "percent" {
		return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", float64(r.Amount)/100), "0"), ".") + " %"
	}
	return groupThousands(r.Amount) + " đ"
}

func groupThousands(n int64) string {
	s := fmt.Sprint(n)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

// GET /my-rates — the signed-in member's rates where the split reaches them: campaign id → level → rate ("" = the
// campaign has no levels), so the catalog shows their price instead of the campaign's.
func (s *Server) getMyRates(w http.ResponseWriter, r *http.Request) {
	out := map[string]map[string]splitRate{}
	me, ok := platformhttp.TenantUserID(r.Context())
	if !ok {
		platformhttp.WriteData(w, http.StatusOK, out)
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	if s.lite.ensureSplit(ctx) != nil {
		platformhttp.WriteData(w, http.StatusOK, out)
		return
	}
	rows, err := s.lite.db.QueryContext(ctx, `SELECT DISTINCT campaign_id FROM member_price WHERE tenant_id = ?`, tenant.String())
	if err != nil {
		platformhttp.WriteData(w, http.StatusOK, out)
		return
	}
	var ids []uuid.UUID
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			if c, err := uuid.Parse(id); err == nil {
				ids = append(ids, c)
			}
		}
	}
	rows.Close()
	hidden := s.hiddenCampaigns(r) // campaigns hidden from HUB (owner, 2026-12-02)
	for _, c := range ids {
		if _, h := hidden[c]; h {
			continue
		}
		for _, lv := range s.campaignLevels(ctx, c) {
			if rate := s.ownRate(ctx, tenant, c, me, lv.Label); rate != nil {
				if out[c.String()] == nil {
					out[c.String()] = map[string]splitRate{}
				}
				out[c.String()][lv.Label] = *rate
			}
		}
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

// ensureSplitEarnings applies migrations/0016 when missing: earnings become one per (order, person).
func (s *Server) ensureSplitEarnings(ctx context.Context) {
	for _, q := range []string{
		`ALTER TABLE earnings DROP CONSTRAINT IF EXISTS earnings_conversion_id_key`,
		`CREATE UNIQUE INDEX IF NOT EXISTS earnings_conversion_publisher_key ON earnings (conversion_id, publisher_id)`,
		`ALTER TABLE earnings ADD COLUMN IF NOT EXISTS kind text NOT NULL DEFAULT 'own'`,
		// Paid in parts with due dates (earning_plan.go, migrations/0017).
		`ALTER TABLE earnings ADD COLUMN IF NOT EXISTS part smallint NOT NULL DEFAULT 1`,
		`ALTER TABLE earnings ADD COLUMN IF NOT EXISTS due_on date`,
		`CREATE UNIQUE INDEX IF NOT EXISTS earnings_conversion_publisher_part_key ON earnings (conversion_id, publisher_id, part)`,
		`DROP INDEX IF EXISTS earnings_conversion_publisher_key`,
		`ALTER TABLE payouts ADD COLUMN IF NOT EXISTS paid_at timestamptz`,
		`ALTER TABLE payouts ADD COLUMN IF NOT EXISTS note text NOT NULL DEFAULT ''`,
		`ALTER TABLE payouts ADD COLUMN IF NOT EXISTS auto boolean NOT NULL DEFAULT false`,
		`ALTER TABLE earnings ADD COLUMN IF NOT EXISTS on_hold boolean NOT NULL DEFAULT false`,
		// Payouts recorded from the owner's Excel file (payout_import.go, migrations/0018).
		`ALTER TABLE payouts ADD COLUMN IF NOT EXISTS period text NOT NULL DEFAULT ''`,
		`ALTER TABLE payouts ADD COLUMN IF NOT EXISTS ref text NOT NULL DEFAULT ''`,
		`ALTER TABLE payouts ADD COLUMN IF NOT EXISTS gross bigint NOT NULL DEFAULT 0`,
		`ALTER TABLE payouts ADD COLUMN IF NOT EXISTS tax bigint NOT NULL DEFAULT 0`,
		`ALTER TABLE payouts ADD COLUMN IF NOT EXISTS source text NOT NULL DEFAULT ''`,
	} {
		_, _ = s.pool.Exec(ctx, q)
	}
}

// campaignFirstBps: the kỳ 1 cap of the campaign's project when it pays in two parts (Lịch chi), else 0.
func (s *Server) campaignFirstBps(ctx context.Context, tenant, campaign uuid.UUID) int64 {
	if p := s.projectPayoutPlan(ctx, tenant, s.campaignProject(ctx, tenant, campaign)); p != nil {
		return p.FirstBps
	}
	return 0
}
