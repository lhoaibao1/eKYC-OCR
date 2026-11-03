package server

import (
	"context"
	"net/http"
	"sort"
	"strings"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Doanh số theo người / team / nhánh (owner, 2026-10-18: "dashboard + set theo team/nhánh và từng tab doanh số riêng
// của user/team/nhánh"). A team is a TeamLead and the members under them, a nhánh (branch) is an AM and everyone
// under them — the sales line in member_manager, the same one the member list shows (member_columns.go). A TeamLead's
// or AM's own orders count in their own team / branch.

// pubLine: the people above one member record (tenant_user ids; uuid.Nil when there is none).
type pubLine struct {
	Member, TeamLead, AM, HOD uuid.UUID
}

type salesLines struct {
	byPub    map[uuid.UUID]pubLine
	pubName  map[uuid.UUID]string
	rd       map[uuid.UUID]string // member record → RD code
	names    map[uuid.UUID]memberName
	roles    map[uuid.UUID]string // tenant_user → role code
	teamName map[uuid.UUID]string // TeamLead → their team's name (Kênh · Vùng · Team)
	areaName map[uuid.UUID]string // AM → their region's name
}

func (s *Server) salesLines(ctx context.Context, tenant uuid.UUID) (salesLines, error) {
	out := salesLines{byPub: map[uuid.UUID]pubLine{}, pubName: map[uuid.UUID]string{}, rd: map[uuid.UUID]string{}, roles: map[uuid.UUID]string{},
		teamName: map[uuid.UUID]string{}, areaName: map[uuid.UUID]string{}}
	rows, err := s.pool.Query(ctx, `SELECT p.id, p.name, coalesce(tu.id, '00000000-0000-0000-0000-000000000000'::uuid), p.group_code
FROM publishers p
LEFT JOIN users u ON u.email = p.email
LEFT JOIN tenant_users tu ON tu.user_id = u.id AND tu.tenant_id = p.tenant_id
WHERE p.tenant_id = $1`, tenant)
	if err != nil {
		return out, err
	}
	members := map[uuid.UUID]uuid.UUID{}
	groupOf := map[uuid.UUID]string{}
	for rows.Next() {
		var id, member uuid.UUID
		var name, group string
		if err := rows.Scan(&id, &name, &member, &group); err != nil {
			rows.Close()
			return out, err
		}
		out.pubName[id] = name
		members[id] = member
		groupOf[id] = group
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	managers, _ := s.lite.Managers(ctx, tenant)
	out.names, _ = s.memberNames(ctx, tenant)
	numbers, _ := s.lite.MemberNumbers(ctx, tenant)
	if res, err := s.lite.db.QueryContext(ctx, `SELECT ur.tenant_user_id, r.code FROM user_roles ur JOIN roles r ON r.id = ur.role_id WHERE r.tenant_id = ?`, tenant.String()); err == nil {
		for res.Next() {
			var id, code string
			if res.Scan(&id, &code) == nil {
				if m, err := uuid.Parse(id); err == nil {
					out.roles[m] = code
				}
			}
		}
		res.Close()
	}
	groups, _ := s.lite.Groups(ctx, tenant)
	byCode, byID, ledGroup := map[string]memberGroup{}, map[string]memberGroup{}, map[uuid.UUID]memberGroup{}
	{
		for _, g := range groups {
			byCode[strings.ToUpper(g.Code)], byID[g.ID] = g, g
			if id, err := uuid.Parse(g.ManagerID); err == nil {
				if cur, has := ledGroup[id]; !has || groupRank[g.Kind] < groupRank[cur.Kind] {
					ledGroup[id] = g // the lowest group a person runs
				}
			}
			if id, err := uuid.Parse(g.ManagerID); err == nil {
				switch g.Kind {
				case "team":
					out.teamName[id] = g.Name
				case "region":
					out.areaName[id] = g.Name
				}
			}
		}
	}
	for pub, member := range members {
		line := pubLine{Member: member}
		if member == uuid.Nil {
			out.byPub[pub] = line
			continue
		}
		out.rd[pub] = numbers[member].RD
		seen := map[uuid.UUID]bool{}
		for m, ok := member, true; ok && !seen[m]; m, ok = managers[m] {
			seen[m] = true
			switch out.roles[m] {
			case "team_lead":
				if line.TeamLead == uuid.Nil {
					line.TeamLead = m
				}
			case "am":
				if line.AM == uuid.Nil {
					line.AM = m
				}
			case "hod":
				if line.HOD == uuid.Nil {
					line.HOD = m
				}
			}
		}
		// Kênh · Vùng · Team fills what the manager line leaves open (owner, 2026-10-23: "mặc định chưa có team là auto
		// vào DRS-DN1"): the member's group — or the team they lead, or DRS-DN1 for someone with no line and no
		// group — gives the TeamLead, its region the AM, its channel the HOD.
		g, ok := byCode[strings.ToUpper(groupOf[pub])]
		if !ok {
			if t, led := ledGroup[member]; led {
				g, ok = t, true
			} else if len(seen) == 1 && out.roles[member] != "am" && out.roles[member] != "hod" {
				g, ok = byCode[defaultTeamCode]
			} else {
				// The group of the nearest manager who runs one (2026-10-24: people under an AM follow the AM).
				up := map[uuid.UUID]bool{member: true}
				for m, has := managers[member]; has && !up[m]; m, has = managers[m] {
					up[m] = true
					if t, led := ledGroup[m]; led {
						g, ok = t, true
						break
					}
				}
			}
		}
		for hops := 0; ok && hops < 4; hops++ {
			if m, err := uuid.Parse(g.ManagerID); err == nil {
				switch {
				case g.Kind == "team" && line.TeamLead == uuid.Nil:
					line.TeamLead = m
				case g.Kind == "region" && line.AM == uuid.Nil:
					line.AM = m
				case g.Kind == "channel" && line.HOD == uuid.Nil:
					line.HOD = m
				}
			}
			g, ok = byID[g.ParentID]
		}
		out.byPub[pub] = line
	}
	return out, nil
}

var groupRank = map[string]int{"team": 1, "region": 2, "channel": 3}

// defaultTeamCode: the team of members with no manager and no group.
const defaultTeamCode = "DRS-DN1"

// lineFilter: ?team=<TeamLead id> and ?branch=<AM id> keep the orders and clicks of that team / branch.
func lineFilter(r *http.Request, lines salesLines) func(pub uuid.UUID, hasPub bool) bool {
	team, _ := uuid.Parse(r.URL.Query().Get("team"))
	branch, _ := uuid.Parse(r.URL.Query().Get("branch"))
	if team == uuid.Nil && branch == uuid.Nil {
		return nil
	}
	return func(pub uuid.UUID, hasPub bool) bool {
		if !hasPub {
			return false
		}
		l := lines.byPub[pub]
		return (team == uuid.Nil || l.TeamLead == team) && (branch == uuid.Nil || l.AM == branch)
	}
}

type lineOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Sub  string `json:"sub,omitempty"`
}

// GET /dashboard/lines — the teams (TeamLeads) and branches (AMs) the viewer may filter by: everyone for unit-wide
// roles, else the ones in their own reach.
func (s *Server) dashboardLines(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "dashboard", "") {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	scope := s.dataScope(r)
	lines, err := s.salesLines(ctx, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	teams, branches := []lineOption{}, []lineOption{}
	amOf := map[uuid.UUID]uuid.UUID{} // TeamLead → their AM, from any member's line
	for _, l := range lines.byPub {
		if l.TeamLead != uuid.Nil && l.AM != uuid.Nil {
			amOf[l.TeamLead] = l.AM
		}
	}
	for m, role := range lines.roles {
		if !scope.Member(m) {
			continue
		}
		switch role {
		case "team_lead":
			sub := lines.teamName[m]
			if am := amOf[m]; am != uuid.Nil {
				sub = joinNonEmpty(sub, "AM "+lines.names[am].Name)
			}
			teams = append(teams, lineOption{ID: m.String(), Name: lines.names[m].Name, Sub: sub})
		case "am":
			branches = append(branches, lineOption{ID: m.String(), Name: lines.names[m].Name, Sub: lines.areaName[m]})
		}
	}
	byName := func(o []lineOption) { sort.Slice(o, func(i, j int) bool { return o[i].Name < o[j].Name }) }
	byName(teams)
	byName(branches)
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"teams": teams, "branches": branches})
}

func joinNonEmpty(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "":
		return a
	}
	return a + " · " + b
}

type salesRow struct {
	Key        string   `json:"key"`
	Name       string   `json:"name"`
	Sub        string   `json:"sub,omitempty"`
	Members    int      `json:"members,omitempty"`
	Clicks     int64    `json:"clicks"`
	Orders     int64    `json:"orders"`
	Approved   int64    `json:"approved"`
	Sale       int64    `json:"sale"`
	Commission int64    `json:"commission"`
	Rate       *float64 `json:"approval_rate"`
	decided    int64
	approvedIn int64 // approved among the orders that came in (the rate)
}

// GET /dashboard/sales?by=member|team|branch (+ the dashboard's range and filters) — one row per member, team or
// branch, counted like the dashboard (by the day the order came in; sale and commission of approved orders).
func (s *Server) dashboardSales(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "dashboard", "") {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	d := parseDashRange(r)
	by := r.URL.Query().Get("by")
	if by != "team" && by != "branch" {
		by = "member"
	}
	lines, err := s.salesLines(ctx, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	orders, clicks, err := s.dashData(ctx, r, tenant, d.start, d.end)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	keyOf := func(pub uuid.UUID, has bool) uuid.UUID {
		if !has {
			return uuid.Nil
		}
		switch by {
		case "team":
			return lines.byPub[pub].TeamLead
		case "branch":
			return lines.byPub[pub].AM
		}
		return pub
	}
	rows := map[uuid.UUID]*salesRow{}
	row := func(k uuid.UUID) *salesRow {
		if rows[k] == nil {
			rows[k] = &salesRow{Key: k.String()}
		}
		return rows[k]
	}
	for _, c := range clicks {
		if d.index(c.at) >= 0 {
			row(keyOf(c.publisher, c.publisher != uuid.Nil)).Clicks++
		}
	}
	for _, o := range orders {
		cameIn, approvedIn := d.index(o.created) >= 0, o.ok() && d.index(o.approvedDay()) >= 0
		if !cameIn && !approvedIn {
			continue
		}
		x := row(keyOf(uuid.UUID(o.publisher.Bytes), o.publisher.Valid))
		if cameIn {
			x.Orders++
			if o.decided() {
				x.decided++
				if o.ok() {
					x.approvedIn++
				}
			}
		}
		if approvedIn {
			x.Approved++
			x.Sale += o.sale
			if o.publisher.Valid {
				x.Commission += o.commission
			}
		}
	}
	// Teams and branches show how many members they have (in the viewer's reach).
	if by != "member" {
		scope := s.dataScope(r)
		for pub, l := range lines.byPub {
			k := l.TeamLead
			if by == "branch" {
				k = l.AM
			}
			if x := rows[k]; x != nil && k != uuid.Nil && scope.Publisher(pub) {
				x.Members++
			}
		}
	}
	out := make([]salesRow, 0, len(rows))
	for k, x := range rows {
		switch {
		case k == uuid.Nil && by == "member":
			x.Name = "Chưa gán thành viên"
		case k == uuid.Nil && by == "team":
			x.Name, x.Sub = "Chưa thuộc team", "Thành viên không có TeamLead"
		case k == uuid.Nil:
			x.Name, x.Sub = "Chưa thuộc nhánh", "Thành viên không có AM"
		case by == "member":
			x.Name = lines.pubName[k]
			l := lines.byPub[k]
			x.Sub = lines.rd[k]
			if l.TeamLead != uuid.Nil && l.TeamLead != l.Member {
				x.Sub = joinNonEmpty(x.Sub, "TL "+lines.names[l.TeamLead].Name)
			} else if l.AM != uuid.Nil && l.AM != l.Member {
				x.Sub = joinNonEmpty(x.Sub, "AM "+lines.names[l.AM].Name)
			}
		case by == "team":
			x.Name, x.Sub = lines.names[k].Name, lines.teamName[k]
		default:
			x.Name, x.Sub = lines.names[k].Name, lines.areaName[k]
		}
		if x.decided > 0 {
			rate := float64(x.approvedIn) / float64(x.decided) * 100
			x.Rate = &rate
		}
		out = append(out, *x)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if (a.Key == uuid.Nil.String()) != (b.Key == uuid.Nil.String()) {
			return b.Key == uuid.Nil.String()
		}
		if a.Commission != b.Commission {
			return a.Commission > b.Commission
		}
		if a.Sale != b.Sale {
			return a.Sale > b.Sale
		}
		if a.Orders != b.Orders {
			return a.Orders > b.Orders
		}
		return a.Clicks > b.Clicks
	})
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"by": by, "rows": out})
}
