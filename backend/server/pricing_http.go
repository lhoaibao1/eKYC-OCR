package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Khoán hoa hồng, by person (owner, 2026-10-07: "bấm vào từng user rồi phân", not one campaign at a time). The admin
// picks a member and sees every campaign with that member's price there: their own price, or — under a manager
// with a rate — the split the manager passes them, which the admin can set for the manager. One price can be
// applied to many campaigns at once.

type pricingMember struct {
	ID      uuid.UUID `json:"id"`
	Name    string    `json:"name"`
	Email   string    `json:"email"`
	Code    string    `json:"code"`
	Role    string    `json:"role"`
	Manager string    `json:"manager"`
	Priced  int       `json:"priced"` // campaigns with a price or a split for them
}

type pricingLevel struct {
	Level       string     `json:"level"`   // "" = the campaign has no levels
	Default     *splitRate `json:"default"` // the level's Publisher price on the offer page
	Price       *splitRate `json:"price"`   // the admin's price for this person (this level's own row)
	Split       *splitRate `json:"split"`   // what their manager passes them (this level's own row)
	ManagerRate *splitRate `json:"manager_rate"`
	Effective   *splitRate `json:"effective"`
	// "price" (admin's own price), "manager" (under a manager with a rate: the split, 0 until set) or "" (campaign price)
	Source string `json:"source"`
}

type pricingCampaign struct {
	FirstBps   int64          `json:"first_bps"` // > 0: paid in two parts (Lịch chi), kỳ 1 up to this rate
	ID         uuid.UUID      `json:"id"`
	Code       string         `json:"code"`
	Name       string         `json:"name"`
	Status     string         `json:"status"`
	Commission any            `json:"commission"` // the campaign's own (Publisher) price
	Levels     []pricingLevel `json:"levels"`
}

type pricingCampaignRow struct {
	id                       uuid.UUID
	code, name, status, comm string
}

func (s *Server) pricingCampaigns(ctx context.Context, tenant uuid.UUID) ([]pricingCampaignRow, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, upper(slug), name, status, commission::text FROM campaigns WHERE tenant_id = $1 ORDER BY (status = 'active') DESC, name`, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []pricingCampaignRow
	for rows.Next() {
		var c pricingCampaignRow
		if err := rows.Scan(&c.id, &c.code, &c.name, &c.status, &c.comm); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Mời CTV (tiered table) has no Khoán / Chia: left off Khoán hoa hồng, Chia hoa hồng and the commission table.
	kept := out[:0]
	for _, c := range out {
		if !s.tieredCampaign(ctx, c.id) {
			kept = append(kept, c)
		}
	}
	return kept, nil
}

// pricingFor: one person on one campaign level. price / split are the rows stored for exactly this level, so
// the form shows what was typed there; effective is what the person really gets.
func pricingFor(sc splitContext, member uuid.UUID, ownPrice, ownSplit *splitRate) pricingLevel {
	out := pricingLevel{Price: ownPrice}
	rates := sc.lineRates(splitLine(sc.managers, member))
	if rates[0] == nil {
		return out
	}
	out.Effective, out.Source = rates[0], "price"
	if len(rates) > 1 && rates[1] != nil {
		out.Source, out.ManagerRate, out.Split = "manager", rates[1], ownSplit
	}
	return out
}

func (s *Server) pricingAdmin(w http.ResponseWriter, r *http.Request) bool {
	return s.allow(w, r, "finance", "commission.pricing") && s.tenantWide(w, r)
}

// GET /pricing/members — everyone who can earn, with how many campaigns have a price or split for them.
func (s *Server) listPricingMembers(w http.ResponseWriter, r *http.Request) {
	if !s.pricingAdmin(w, r) {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	names, err := s.memberNames(ctx, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	codes := s.memberCodes(ctx, tenant)
	managers, _ := s.lite.Managers(ctx, tenant)
	priced := map[uuid.UUID]int{}
	if s.lite.ensureSplit(ctx) == nil {
		rows, err := s.lite.db.QueryContext(ctx, `SELECT tenant_user_id, count(DISTINCT campaign_id) FROM (SELECT tenant_user_id, campaign_id FROM member_price WHERE tenant_id = ? UNION SELECT tenant_user_id, campaign_id FROM member_rate WHERE tenant_id = ?) GROUP BY tenant_user_id`, tenant.String(), tenant.String())
		if err == nil {
			for rows.Next() {
				var id string
				var n int
				if rows.Scan(&id, &n) == nil {
					if m, err := uuid.Parse(id); err == nil {
						priced[m] = n
					}
				}
			}
			rows.Close()
		}
	}
	out := []pricingMember{}
	for m, nm := range names {
		role := s.lite.memberRoleCode(ctx, m)
		if role == "" || role == "admin" || role == "advertiser" {
			continue
		}
		pm := pricingMember{ID: m, Name: nm.Name, Email: nm.Email, Code: codes[m], Role: role, Priced: priced[m]}
		if mgr, ok := managers[m]; ok {
			pm.Manager = names[mgr].Name
		}
		out = append(out, pm)
	}
	sort.Slice(out, func(i, j int) bool {
		ri, rj := roleRank(out[i].Role), roleRank(out[j].Role)
		if ri != rj {
			return ri < rj
		}
		return out[i].Code < out[j].Code
	})
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) memberCodes(ctx context.Context, tenant uuid.UUID) map[uuid.UUID]string {
	codes := map[uuid.UUID]string{}
	rows, err := s.lite.db.QueryContext(ctx, `SELECT tenant_user_id, rd FROM member_number WHERE tenant_id = ?`, tenant.String())
	if err != nil {
		return codes
	}
	defer rows.Close()
	for rows.Next() {
		var m, rd string
		if rows.Scan(&m, &rd) == nil {
			if u, err := uuid.Parse(m); err == nil {
				codes[u] = rd
			}
		}
	}
	return codes
}

func roleRank(code string) int {
	switch code {
	case "hod":
		return 0
	case "am":
		return 1
	case "team_lead":
		return 2
	case "sale_admin":
		return 4
	}
	return 3
}

// pricingMemberFor checks {member} is a login of this unit.
func (s *Server) pricingMemberFor(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	member, err := uuid.Parse(chi.URLParam(r, "member"))
	if err != nil {
		badRequest(w, r, "invalid member")
		return uuid.Nil, false
	}
	var n int
	if err := s.pool.QueryRow(r.Context(), `SELECT count(*) FROM tenant_users WHERE tenant_id = $1 AND id = $2`, s.tenantOf(r), member).Scan(&n); err != nil || n == 0 {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "member not found")
		return uuid.Nil, false
	}
	return member, true
}

// GET /pricing/members/{member} — every campaign with this person's price there.
func (s *Server) getMemberPricing(w http.ResponseWriter, r *http.Request) {
	if !s.pricingAdmin(w, r) {
		return
	}
	member, ok := s.pricingMemberFor(w, r)
	if !ok {
		return
	}
	s.writeMemberPricing(w, r, member, nil)
}

func (s *Server) writeMemberPricing(w http.ResponseWriter, r *http.Request, member uuid.UUID, problems []string) {
	ctx := r.Context()
	tenant := s.tenantOf(r)
	camps, err := s.pricingCampaigns(ctx, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := make([]pricingCampaign, 0, len(camps))
	for _, c := range camps {
		row := pricingCampaign{ID: c.id, Code: c.code, Name: c.name, Status: c.status, Commission: json.RawMessage(c.comm), FirstBps: s.campaignFirstBps(ctx, tenant, c.id)}
		prices := s.lite.rateRows(ctx, "member_price", tenant, c.id, member)
		splits := s.lite.rateRows(ctx, "member_rate", tenant, c.id, member)
		for _, lv := range s.campaignLevels(ctx, c.id) {
			var p, sp *splitRate
			if v, ok := prices[lv.Label]; ok {
				p = &v
			}
			if v, ok := splits[lv.Label]; ok {
				sp = &v
			}
			pl := pricingFor(s.splitContext(ctx, tenant, c.id, lv.Label), member, p, sp)
			pl.Level, pl.Default = lv.Label, lv.Default
			row.Levels = append(row.Levels, pl)
		}
		out = append(out, row)
	}
	if problems == nil {
		problems = []string{}
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"campaigns": out, "problems": problems})
}

type pricingChange struct {
	Campaign uuid.UUID `json:"campaign"`
	Level    string    `json:"level"`
	Split    bool      `json:"split"`  // the manager's split for this person, set by the admin for them
	Remove   bool      `json:"remove"` // take the price / split away
	Kind     string    `json:"kind"`
	Amount   int64     `json:"amount"`
	First    *int64    `json:"first"` // kỳ 1 share on a campaign paid in two parts; nil = the plan's cap
}

// PUT /pricing/members/{member} {changes: [...]} — everything changed on the page, saved with one button (owner,
// 2026-10-07). Each change is applied on its own; the ones refused (a split above the manager's rate…) are named.
func (s *Server) putMemberPricing(w http.ResponseWriter, r *http.Request) {
	if !s.pricingAdmin(w, r) {
		return
	}
	member, ok := s.pricingMemberFor(w, r)
	if !ok {
		return
	}
	var body struct {
		Changes []pricingChange `json:"changes"`
	}
	if platformhttp.Decode(r, &body) != nil || len(body.Changes) == 0 || len(body.Changes) > 500 {
		badRequest(w, r, "Không có thay đổi để lưu")
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	problems, err := s.applyPricingChanges(ctx, tenant, member, body.Changes, "")
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	touched := make([]uuid.UUID, 0, len(body.Changes))
	for _, ch := range body.Changes {
		touched = append(touched, ch.Campaign)
	}
	s.recomputeAfterPricing(tenant, touched)
	s.notifyPricingChanged(r, touched)
	s.writeMemberPricing(w, r, member, problems)
}

// applyPricingChanges: one person's price / split changes, each on its own; who prefixes the problems (bulk).
func (s *Server) applyPricingChanges(ctx context.Context, tenant, member uuid.UUID, changes []pricingChange, who string) ([]string, error) {
	if err := s.lite.ensureSplit(ctx); err != nil {
		return nil, err
	}
	admin, _ := platformhttp.TenantUserID(ctx)
	managers, _ := s.lite.Managers(ctx, tenant)
	var problems []string
	for _, ch := range changes {
		var n int
		if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM campaigns WHERE tenant_id = $1 AND id = $2`, tenant, ch.Campaign).Scan(&n); err != nil || n == 0 {
			continue
		}
		name := s.campaignLabel(ctx, tenant, ch.Campaign)
		if ch.Level != "" {
			name += " · " + ch.Level
		}
		if !ch.Remove && s.tieredCampaign(ctx, ch.Campaign) {
			problems = append(problems, who+name+": chiến dịch Mời CTV không khoán giá — người mời nhận đủ mức theo bảng")
			continue
		}
		rate := &splitRate{Kind: ch.Kind, Amount: ch.Amount, First: ch.First}
		if !ch.Split && s.campaignFirstBps(ctx, tenant, ch.Campaign) == 0 {
			rate.First = nil
		}
		if !ch.Remove && !rate.valid() {
			problems = append(problems, who+name+": giá không hợp lệ")
			continue
		}
		if ch.Split {
			mgr, ok := managers[member]
			if !ok {
				problems = append(problems, who+name+": người này chưa có quản lý")
				continue
			}
			if err := s.setMemberRate(ctx, tenant, ch.Campaign, ch.Level, mgr, member, admin, ch.Remove, rate); err != nil {
				var ve splitError
				if errors.As(err, &ve) {
					problems = append(problems, who+name+": "+strings.Replace(ve.msg, "Bạn chưa có giá", "quản lý chưa có giá", 1))
					continue
				}
				return nil, err
			}
			continue
		}
		var err error
		if ch.Remove {
			_, err = s.lite.db.ExecContext(ctx, `DELETE FROM member_price WHERE tenant_id = ? AND campaign_id = ? AND tenant_user_id = ? AND level = ?`, tenant.String(), ch.Campaign.String(), member.String(), ch.Level)
		} else {
			_, err = s.lite.db.ExecContext(ctx, `INSERT INTO member_price(tenant_id, campaign_id, tenant_user_id, level, kind, amount, first_amount, updated_at) VALUES (?,?,?,?,?,?,?,?)
ON CONFLICT(tenant_id, campaign_id, tenant_user_id, level) DO UPDATE SET kind = excluded.kind, amount = excluded.amount, first_amount = excluded.first_amount, updated_at = excluded.updated_at`,
				tenant.String(), ch.Campaign.String(), member.String(), ch.Level, rate.Kind, rate.Amount, rate.First, time.Now().Unix())
		}
		if err != nil {
			return nil, err
		}
	}
	return problems, nil
}

// PUT /pricing/bulk {members: [...], changes: [...]} — Khoán hàng loạt (owner, 2026-10-31): the same prices for
// several people at once; the ones refused are named with the person.
func (s *Server) putPricingBulk(w http.ResponseWriter, r *http.Request) {
	if !s.pricingAdmin(w, r) {
		return
	}
	var body struct {
		Members []uuid.UUID     `json:"members"`
		Changes []pricingChange `json:"changes"`
	}
	if platformhttp.Decode(r, &body) != nil || len(body.Members) == 0 || len(body.Members) > 500 || len(body.Changes) == 0 || len(body.Changes) > 500 {
		badRequest(w, r, "Chọn người và giá để khoán")
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	names, _ := s.memberNames(ctx, tenant)
	all := []string{}
	for _, m := range body.Members {
		if _, ok := names[m]; !ok {
			continue
		}
		problems, err := s.applyPricingChanges(ctx, tenant, m, body.Changes, names[m].Name+" · ")
		if err != nil {
			writeInternal(w, r, err)
			return
		}
		all = append(all, problems...)
	}
	touched := make([]uuid.UUID, 0, len(body.Changes))
	for _, ch := range body.Changes {
		touched = append(touched, ch.Campaign)
	}
	s.recomputeAfterPricing(tenant, touched)
	s.notifyPricingChanged(r, touched)
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"members": len(body.Members), "problems": all})
}
