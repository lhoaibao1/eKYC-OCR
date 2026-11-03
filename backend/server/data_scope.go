package server

import (
	"context"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Data scope: which members' data a signed-in person may see. Permissions say *what* someone can open (orders,
// clicks, commission…); the scope of their role says *whose*:
//
//	TENANT                      everything in the unit (Admin, Sale Admin)
//	DEPARTMENT / BRANCH / TEAM  themselves and everyone below them in the sales line, plus the members of the
//	                            channels and teams they run (HOD, AM, TeamLead)
//	SELF                        only their own member record (Publisher, DSA, TSA) — anything else is refused
//	ADVERTISER                  the projects of the advertiser (partner company) the person is linked to, and
//	                            everything recorded on them — orders, leads, clicks, lost-order tickets (owner,
//	                            2026-10-03: role Advertiser), plus their own member record
//
// Money and events are keyed by publisher (member record), so every list is filtered by publisher id.
// Without a role, or when the scope can't be worked out, a person sees nothing.

type dataScope struct {
	All        bool
	Members    map[uuid.UUID]bool // tenant_user ids in reach
	Publishers map[uuid.UUID]bool // member records in reach
	// ADVERTISER scope: the linked advertisers and their projects and campaigns.
	Advertiser  bool
	Advertisers map[uuid.UUID]bool
	Projects    map[uuid.UUID]bool
	Campaigns   map[uuid.UUID]bool
}

func (d dataScope) Publisher(id uuid.UUID) bool { return d.All || d.Publishers[id] }

// Order: an order or lead in reach — by its member, or (Advertiser) by its project.
func (d dataScope) Order(pub pgtype.UUID, project uuid.UUID) bool {
	return d.PublisherPG(pub) || d.Projects[project]
}

// Click: a click in reach — by its member, or (Advertiser) by its campaign.
func (d dataScope) Click(pub, campaign uuid.UUID) bool {
	return d.Publisher(pub) || d.Campaigns[campaign]
}

// Project / AdvertiserID / Campaign: whether a project, advertiser or campaign may be seen at all. Only the
// Advertiser scope narrows these; the other scopes narrow by member.
func (d dataScope) Project(id uuid.UUID) bool      { return !d.Advertiser || d.Projects[id] }
func (d dataScope) AdvertiserID(id uuid.UUID) bool { return !d.Advertiser || d.Advertisers[id] }
func (d dataScope) Campaign(id uuid.UUID) bool     { return !d.Advertiser || d.Campaigns[id] }

func (d dataScope) PublisherPG(id pgtype.UUID) bool {
	if d.All {
		return true
	}
	return id.Valid && d.Publishers[uuid.UUID(id.Bytes)]
}

func (d dataScope) Member(id uuid.UUID) bool { return d.All || d.Members[id] }

var scopeRank = map[string]int{"SELF": 1, "TEAM": 2, "BRANCH": 2, "DEPARTMENT": 3, "TENANT": 4}

func (s *Server) dataScope(r *http.Request) dataScope {
	ctx := r.Context()
	if platformhttp.PlatformRole(ctx) != "" {
		return dataScope{All: true}
	}
	tenant, _ := platformhttp.TenantID(ctx)
	member, ok := platformhttp.TenantUserID(ctx)
	if !ok || member == uuid.Nil {
		return dataScope{}
	}
	return s.dataScopeFor(ctx, tenant, member)
}

// dataScopeFor: what one member's roles let them see — also used for a Partner's API key (partner_api.go).
func (s *Server) dataScopeFor(ctx context.Context, tenant, member uuid.UUID) dataScope {
	scopes, err := s.lite.Scopes(ctx, member)
	if err != nil {
		return dataScope{}
	}
	widest, advertiser := "", false
	for _, sc := range scopes {
		if scopeRank[sc] > scopeRank[widest] {
			widest = sc
		}
		advertiser = advertiser || sc == "ADVERTISER"
	}
	if widest == "TENANT" {
		return dataScope{All: true}
	}
	if advertiser && widest == "" {
		return s.advertiserScope(ctx, tenant, member)
	}
	if widest == "" {
		return dataScope{}
	}
	d := dataScope{Members: map[uuid.UUID]bool{member: true}, Publishers: map[uuid.UUID]bool{}}
	codes := []string{}
	if widest != "SELF" {
		s.addReports(ctx, tenant, member, d.Members)
		// The heads of the groups inside the ones this person runs come in with their own people (owner, 2026-10-24:
		// "user do AM quản lý mà HOD k xem được" — the AMs run regions under the HOD's channel but report to nobody).
		for round := 0; round < 4; round++ {
			heads := s.lite.groupHeadsUnder(ctx, tenant, d.Members)
			grew := false
			for _, h := range heads {
				if !d.Members[h] {
					d.Members[h], grew = true, true
					s.addReports(ctx, tenant, h, d.Members)
				}
			}
			if !grew {
				break
			}
		}
		codes = s.lite.groupCodesRunBy(ctx, tenant, d.Members)
	}
	s.addPublishers(ctx, tenant, d, codes)
	return d
}

// addReports walks member_manager downwards from member (direct reports, their reports, …).
func (s *Server) addReports(ctx context.Context, tenant, member uuid.UUID, into map[uuid.UUID]bool) {
	queue := []uuid.UUID{member}
	for len(queue) > 0 && len(into) < 20000 {
		next := queue[0]
		queue = queue[1:]
		rows, err := s.lite.db.QueryContext(ctx, `SELECT tenant_user_id FROM member_manager WHERE tenant_id = ? AND manager_tenant_user_id = ?`, tenant.String(), next.String())
		if err != nil {
			return
		}
		for rows.Next() {
			var raw string
			if rows.Scan(&raw) != nil {
				continue
			}
			if id, err := uuid.Parse(raw); err == nil && !into[id] {
				into[id] = true
				queue = append(queue, id)
			}
		}
		rows.Close()
	}
}

// groupCodesRunBy lists the codes of the groups run by any of the members and of every group inside those
// (channel → regions → teams).
func (l *liteDB) groupCodesRunBy(ctx context.Context, tenant uuid.UUID, members map[uuid.UUID]bool) []string {
	if l.ensureGroups(ctx) != nil {
		return nil
	}
	rows, err := l.db.QueryContext(ctx, `SELECT id, code, manager_member_id, parent_id FROM member_group WHERE tenant_id = ?`, tenant.String())
	if err != nil {
		return nil
	}
	defer rows.Close()
	type g struct{ id, code, manager, parent string }
	var all []g
	for rows.Next() {
		var x g
		if rows.Scan(&x.id, &x.code, &x.manager, &x.parent) == nil {
			all = append(all, x)
		}
	}
	in := map[string]bool{}
	for changed := true; changed; {
		changed = false
		for _, x := range all {
			if in[x.id] {
				continue
			}
			id, err := uuid.Parse(x.manager)
			if (err == nil && members[id]) || (x.parent != "" && in[x.parent]) {
				in[x.id], changed = true, true
			}
		}
	}
	var codes []string
	for _, x := range all {
		if in[x.id] {
			codes = append(codes, x.code)
		}
	}
	return codes
}

// addPublishers fills in the member records of the members in reach (matched by login email) and of the
// teams they run (by group code).
func (s *Server) addPublishers(ctx context.Context, tenant uuid.UUID, d dataScope, codes []string) {
	members := make([]uuid.UUID, 0, len(d.Members))
	for id := range d.Members {
		members = append(members, id)
	}
	rows, err := s.pool.Query(ctx, `
SELECT p.id FROM publishers p
JOIN users u ON u.email = p.email
JOIN tenant_users tu ON tu.user_id = u.id AND tu.tenant_id = p.tenant_id
WHERE p.tenant_id = $1 AND tu.id = ANY($2)
UNION
SELECT p.id FROM publishers p WHERE p.tenant_id = $1 AND p.group_code <> '' AND p.group_code = ANY($3)`, tenant, members, codes)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		if rows.Scan(&id) == nil {
			d.Publishers[id] = true
		}
	}
}

// selfScoped reports whether the person's widest role only reaches their own record (Publisher, DSA, TSA).
func (s *Server) selfScoped(r *http.Request) bool {
	if platformhttp.PlatformRole(r.Context()) != "" {
		return false
	}
	member, ok := platformhttp.TenantUserID(r.Context())
	if !ok {
		return true
	}
	scopes, err := s.lite.Scopes(r.Context(), member)
	if err != nil {
		return true
	}
	for _, sc := range scopes {
		if scopeRank[sc] > scopeRank["SELF"] {
			return false
		}
	}
	return true
}

// tenantWide refuses unit-wide views (usage, audit, totals) to anyone whose scope is narrower than the unit.
func (s *Server) tenantWide(w http.ResponseWriter, r *http.Request) bool {
	if s.dataScope(r).All {
		return true
	}
	platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "outside your data scope")
	return false
}

// advertiserScope: an Advertiser user sees the projects of the advertiser linked to their member record (SQLite
// member_advertiser), every campaign on those projects, and their own member record.
func (s *Server) advertiserScope(ctx context.Context, tenant, member uuid.UUID) dataScope {
	d := dataScope{Members: map[uuid.UUID]bool{member: true}, Publishers: map[uuid.UUID]bool{}, Advertiser: true,
		Advertisers: map[uuid.UUID]bool{}, Projects: map[uuid.UUID]bool{}, Campaigns: map[uuid.UUID]bool{}}
	s.addPublishers(ctx, tenant, d, nil)
	for pub := range d.Publishers {
		if id, err := uuid.Parse(s.lite.memberAdvertiser(ctx, tenant, pub)); err == nil {
			d.Advertisers[id] = true
		}
	}
	if len(d.Advertisers) == 0 {
		return d
	}
	ids := make([]uuid.UUID, 0, len(d.Advertisers))
	for id := range d.Advertisers {
		ids = append(ids, id)
	}
	rows, err := s.pool.Query(ctx, `SELECT p.id, c.id FROM projects p LEFT JOIN campaigns c ON c.project_id = p.id AND c.tenant_id = p.tenant_id WHERE p.tenant_id = $1 AND p.advertiser_id = ANY($2)`, tenant, ids)
	if err != nil {
		return d
	}
	defer rows.Close()
	for rows.Next() {
		var project uuid.UUID
		var campaign pgtype.UUID
		if rows.Scan(&project, &campaign) == nil {
			d.Projects[project] = true
			if campaign.Valid {
				d.Campaigns[uuid.UUID(campaign.Bytes)] = true
			}
		}
	}
	return d
}

// groupHeadsUnder: the heads of every group inside the groups run by the members (not those groups' own heads).
func (l *liteDB) groupHeadsUnder(ctx context.Context, tenant uuid.UUID, members map[uuid.UUID]bool) []uuid.UUID {
	groups, err := l.Groups(ctx, tenant)
	if err != nil {
		return nil
	}
	in := map[string]bool{}
	for changed := true; changed; {
		changed = false
		for _, g := range groups {
			if in[g.ID] {
				continue
			}
			id, err := uuid.Parse(g.ManagerID)
			if (err == nil && members[id]) || (g.ParentID != "" && in[g.ParentID]) {
				in[g.ID], changed = true, true
			}
		}
	}
	var out []uuid.UUID
	for _, g := range groups {
		if id, err := uuid.Parse(g.ManagerID); err == nil && in[g.ID] && !members[id] {
			out = append(out, id)
		}
	}
	return out
}

// ScopeReport (CLI scope-report <tenant_user_id>): how many members and member records one person sees.
func (s *Server) ScopeReport(ctx context.Context, member uuid.UUID) (string, error) {
	var tenant uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT tenant_id FROM tenant_users WHERE id = $1`, member).Scan(&tenant); err != nil {
		return "", err
	}
	d := s.dataScopeFor(ctx, tenant, member)
	if d.All {
		return "sees everything", nil
	}
	return fmt.Sprintf("members %d · member records %d", len(d.Members), len(d.Publishers)), nil
}
