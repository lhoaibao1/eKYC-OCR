package server

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Bảng hoa hồng in the Đối soát app (owner, 2026-11-01: "kéo luôn bảng hoa hồng bên Hub về luôn, khi bên đó sửa hay gì
// là đều biết và update"). The HUB and the Đối soát app share one database, so this reads the HUB's own figures live:
// what the partner pays per campaign, the default member rate, and every person's price (Khoán hoa hồng) and split
// (Chia hoa hồng, set by their manager) with kỳ 1 and when it last changed. Each HUB change also rings the finance
// team in Thông báo (notifyPricingChanged).

type commissionRate struct {
	Kind   string `json:"kind"`   // percent | fixed
	Amount int64  `json:"amount"` // basis points or đồng
	First  *int64 `json:"first,omitempty"`
}

type commissionPerson struct {
	Name    string         `json:"name"`
	Email   string         `json:"email"`
	Source  string         `json:"source"` // khoan (admin's price) | chia (manager's split)
	Level   string         `json:"level"`
	Rate    commissionRate `json:"rate"`
	SetBy   string         `json:"set_by"`
	Updated time.Time      `json:"updated_at"`
}

type commissionCampaign struct {
	ID        uuid.UUID          `json:"id"`
	Code      string             `json:"code"`
	Name      string             `json:"name"`
	Status    string             `json:"status"`
	Project   string             `json:"project"`
	Partner   string             `json:"partner"`
	Pays      *commissionRate    `json:"partner_rate"` // what the partner pays the company
	Default   *commissionRate    `json:"member_rate"`  // the campaign's default member rate
	People    []commissionPerson `json:"people"`
	UpdatedAt *time.Time         `json:"updated_at"`
}

func specRate(raw json.RawMessage) *commissionRate {
	var v struct {
		Model   string `json:"model"`
		RateBps int64  `json:"rate_bps"`
		Fixed   int64  `json:"fixed_minor"`
	}
	if json.Unmarshal(raw, &v) != nil || v.Model == "" {
		return nil
	}
	if v.Model == "percent" {
		return &commissionRate{Kind: "percent", Amount: v.RateBps}
	}
	return &commissionRate{Kind: "fixed", Amount: v.Fixed}
}

// GET /reconcile/commission-table
func (s *Server) commissionTable(w http.ResponseWriter, r *http.Request) {
	if !s.featureGate(w, r, "doi_soat") {
		return
	}
	if !s.canRecordPartnerPay(r) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "chỉ admin xem bảng hoa hồng")
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	rows, err := s.pool.Query(ctx, `SELECT c.id, upper(c.slug), c.name, c.status, COALESCE(pr.name,''), COALESCE(a.name,''), c.commission::text
FROM campaigns c LEFT JOIN projects pr ON pr.id = c.project_id LEFT JOIN advertisers a ON a.id = pr.advertiser_id
WHERE c.tenant_id = $1 ORDER BY a.name, pr.name, c.slug`, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := []commissionCampaign{}
	index := map[string]int{}
	for rows.Next() {
		var c commissionCampaign
		var spec string
		if err := rows.Scan(&c.ID, &c.Code, &c.Name, &c.Status, &c.Project, &c.Partner, &spec); err != nil {
			rows.Close()
			writeInternal(w, r, err)
			return
		}
		var sp struct {
			Advertiser json.RawMessage `json:"advertiser"`
			Publisher  json.RawMessage `json:"publisher"`
		}
		_ = json.Unmarshal([]byte(spec), &sp)
		c.Pays, c.Default, c.People = specRate(sp.Advertiser), specRate(sp.Publisher), []commissionPerson{}
		index[c.ID.String()] = len(out)
		out = append(out, c)
	}
	rows.Close()
	names := s.tenantUserNames(ctx, tenant)
	add := func(source, q string) {
		lr, err := s.lite.db.QueryContext(ctx, q, tenant.String())
		if err != nil {
			return
		}
		defer lr.Close()
		for lr.Next() {
			var camp, member, level, kind, setBy string
			var amount, updated int64
			var first *int64
			if lr.Scan(&camp, &member, &level, &kind, &amount, &first, &setBy, &updated) != nil {
				continue
			}
			i, ok := index[camp]
			if !ok {
				continue
			}
			n := names[member]
			p := commissionPerson{Name: n[0], Email: n[1], Source: source, Level: level, Rate: commissionRate{Kind: kind, Amount: amount, First: first}, Updated: time.Unix(updated, 0)}
			if setBy != "" {
				p.SetBy = names[setBy][0]
			}
			out[i].People = append(out[i].People, p)
			if out[i].UpdatedAt == nil || p.Updated.After(*out[i].UpdatedAt) {
				t := p.Updated
				out[i].UpdatedAt = &t
			}
		}
	}
	if s.lite.ensureSplit(ctx) == nil {
		add("khoan", `SELECT campaign_id, tenant_user_id, level, kind, amount, first_amount, '', updated_at FROM member_price WHERE tenant_id = ?`)
		add("chia", `SELECT campaign_id, tenant_user_id, level, kind, amount, first_amount, COALESCE(set_by,''), updated_at FROM member_rate WHERE tenant_id = ?`)
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

// tenantUserNames: tenant_user id → [display name, email].
func (s *Server) tenantUserNames(ctx context.Context, tenant uuid.UUID) map[string][2]string {
	out := map[string][2]string{}
	rows, err := s.pool.Query(ctx, `SELECT tu.id::text, COALESCE(NULLIF(u.display_name,''), u.email), u.email FROM tenant_users tu JOIN users u ON u.id = tu.user_id WHERE tu.tenant_id = $1`, tenant)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, name, email string
		if rows.Scan(&id, &name, &email) == nil {
			out[id] = [2]string{name, email}
		}
	}
	return out
}

// notifyPricingChanged tells the finance team in the Đối soát app that the HUB's commissions moved.
func (s *Server) notifyPricingChanged(r *http.Request, campaigns []uuid.UUID) {
	ctx := r.Context()
	tenant := s.tenantOf(r)
	codes := []string{}
	seen := map[uuid.UUID]bool{}
	for _, c := range campaigns {
		if seen[c] {
			continue
		}
		seen[c] = true
		var code string
		if s.pool.QueryRow(ctx, `SELECT upper(slug) FROM campaigns WHERE id = $1 AND tenant_id = $2`, c, tenant).Scan(&code) == nil {
			codes = append(codes, code)
		}
	}
	if len(codes) == 0 {
		return
	}
	who := ""
	if uid, ok := platformhttp.UserID(ctx); ok {
		var name string
		if s.pool.QueryRow(ctx, `SELECT COALESCE(NULLIF(display_name,''), email) FROM users WHERE id = $1`, uid).Scan(&name) == nil {
			who = " bởi " + name
		}
	}
	s.dsNotify(tenant, s.dsFinanceTeam(ctx, tenant), "pricing", "HUB đổi hoa hồng: "+strings.Join(codes, ", "),
		"Bảng hoa hồng đã cập nhật"+who+"; hoa hồng chưa chi được tính lại.", "bang-hoa-hong")
}

// GET /reconcile/commission-people — Bảng hoa hồng by person (owner, 2026-11-01: "hoa hồng là cái mà t đã khoán xuống
// cho user và AM hay TL đã khoán, chứ không phải bảng giá chiến dịch"): each member of the line (AM → TeamLead →
// member) with the campaigns where they have their own rate — the admin's Khoán or their manager's Chia — and what
// they really get there (the HUB's own pricingFor), kỳ 1, who set it and when.
func (s *Server) commissionPeople(w http.ResponseWriter, r *http.Request) {
	if !s.featureGate(w, r, "doi_soat") {
		return
	}
	if !s.canRecordPartnerPay(r) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "chỉ admin xem bảng hoa hồng")
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	names, err := s.memberNames(ctx, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := s.lite.ensureSplit(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	codes := s.memberCodes(ctx, tenant)
	managers, _ := s.lite.Managers(ctx, tenant)
	camps, err := s.pricingCampaigns(ctx, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	campByID := map[string]pricingCampaignRow{}
	for _, c := range camps {
		campByID[c.id.String()] = c
	}
	type setRow struct {
		by      string
		updated int64
	}
	type key struct{ member, campaign, level string }
	priced := map[key]setRow{}
	collect := func(q string) {
		rows, err := s.lite.db.QueryContext(ctx, q, tenant.String())
		if err != nil {
			return
		}
		defer rows.Close()
		for rows.Next() {
			var m, c, lv, by string
			var at int64
			if rows.Scan(&m, &c, &lv, &by, &at) == nil {
				k := key{m, c, lv}
				if old, ok := priced[k]; !ok || at > old.updated {
					priced[k] = setRow{by, at}
				}
			}
		}
	}
	collect(`SELECT tenant_user_id, campaign_id, level, '', updated_at FROM member_price WHERE tenant_id = ?`)
	collect(`SELECT tenant_user_id, campaign_id, level, COALESCE(set_by,''), updated_at FROM member_rate WHERE tenant_id = ?`)
	type item struct {
		Code        string     `json:"campaign_code"`
		Name        string     `json:"campaign_name"`
		Status      string     `json:"status"`
		Level       string     `json:"level"`
		Source      string     `json:"source"` // price (Khoán by admin) | manager (Chia by the manager) | "" (campaign price)
		Effective   *splitRate `json:"effective"`
		ManagerRate *splitRate `json:"manager_rate"`
		SetBy       string     `json:"set_by"`
		Updated     time.Time  `json:"updated_at"`
	}
	type person struct {
		ID      uuid.UUID `json:"id"`
		Name    string    `json:"name"`
		Email   string    `json:"email"`
		Code    string    `json:"code"`
		Role    string    `json:"role"`
		Manager string    `json:"manager"`
		Items   []item    `json:"items"`
	}
	contexts := map[string]splitContext{}
	byMember := map[uuid.UUID][]key{}
	for k := range priced {
		if m, err := uuid.Parse(k.member); err == nil {
			byMember[m] = append(byMember[m], k)
		}
	}
	out := []person{}
	for m, nm := range names {
		role := s.lite.memberRoleCode(ctx, m)
		if role == "" || role == "admin" || role == "advertiser" {
			continue
		}
		p := person{ID: m, Name: nm.Name, Email: nm.Email, Code: codes[m], Role: role, Items: []item{}}
		if mgr, ok := managers[m]; ok {
			p.Manager = names[mgr].Name
		}
		for _, k := range byMember[m] {
			c, ok := campByID[k.campaign]
			if !ok {
				continue
			}
			ck := k.campaign + "|" + k.level
			sc, ok := contexts[ck]
			if !ok {
				sc = s.splitContext(ctx, tenant, c.id, k.level)
				contexts[ck] = sc
			}
			var own, split *splitRate
			if v, ok := s.lite.rateRows(ctx, "member_price", tenant, c.id, m)[k.level]; ok {
				own = &v
			}
			if v, ok := s.lite.rateRows(ctx, "member_rate", tenant, c.id, m)[k.level]; ok {
				split = &v
			}
			pl := pricingFor(sc, m, own, split)
			it := item{Code: c.code, Name: c.name, Status: c.status, Level: k.level, Source: pl.Source, Effective: pl.Effective, ManagerRate: pl.ManagerRate, Updated: time.Unix(priced[k].updated, 0)}
			if by := priced[k].by; by != "" {
				if id, err := uuid.Parse(by); err == nil {
					it.SetBy = names[id].Name
				}
			}
			p.Items = append(p.Items, it)
		}
		sort.Slice(p.Items, func(i, j int) bool { return p.Items[i].Code+p.Items[i].Level < p.Items[j].Code+p.Items[j].Level })
		out = append(out, p)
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
