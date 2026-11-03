package server

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// The member list carries everything the Admin may choose to show as a column: the RD / UID numbers, role,
// manager, team → region → channel, identity status, and the join date. Which columns show, and in what order,
// is a unit setting the Admin edits under Cài đặt → Cột hiển thị.

// enrichMembers adds login-side data to member records (matched to logins by email).
func (s *Server) enrichMembers(ctx context.Context, tenant uuid.UUID, rows []dbgen.Publisher, items []map[string]any) {
	type login struct {
		member, user uuid.UUID
		status       string
	}
	logins := map[string]login{}
	if res, err := s.pool.Query(ctx, `SELECT u.email, tu.id, u.id, u.status FROM tenant_users tu JOIN users u ON u.id = tu.user_id WHERE tu.tenant_id = $1`, tenant); err == nil {
		for res.Next() {
			var email string
			var l login
			if res.Scan(&email, &l.member, &l.user, &l.status) == nil {
				logins[email] = l
			}
		}
		res.Close()
	}
	numbers, _ := s.lite.MemberNumbers(ctx, tenant)
	managers, _ := s.lite.Managers(ctx, tenant)
	names, _ := s.memberNames(ctx, tenant)
	kyc := s.lite.KYCStatuses(ctx, tenant)
	exempt := s.lite.kycExemptSet(ctx, tenant)
	roles := map[uuid.UUID][2]string{}
	if res, err := s.lite.db.QueryContext(ctx, `SELECT ur.tenant_user_id, r.code, r.name FROM user_roles ur JOIN roles r ON r.id = ur.role_id WHERE r.tenant_id = ?`, tenant.String()); err == nil {
		for res.Next() {
			var id, code, name string
			if res.Scan(&id, &code, &name) == nil {
				if m, err := uuid.Parse(id); err == nil {
					roles[m] = [2]string{code, name}
				}
			}
		}
		res.Close()
	}
	groups, _ := s.lite.Groups(ctx, tenant)
	byID, byCode := map[string]memberGroup{}, map[string]memberGroup{}
	ledBy := map[uuid.UUID][]memberGroup{} // groups a member heads, lowest level first
	for _, kind := range []string{"team", "region", "channel"} {
		for _, g := range groups {
			if id, err := uuid.Parse(g.ManagerID); err == nil && g.Kind == kind {
				ledBy[id] = append(ledBy[id], g)
			}
		}
	}
	for _, g := range groups {
		byID[g.ID], byCode[g.Code] = g, g
	}
	noTax := s.lite.noTaxMembers(ctx, tenant)
	for i, row := range rows {
		item := items[i]
		item["created_at"] = stamp(row.CreatedAt)
		item["no_tax"] = noTax[row.ID] // Không trừ thuế TNCN (member_tax.go)
		// the chain of groups the member sits in, bottom up — for a HOD, AM or TeamLead the lowest group they run
		start, ok := byCode[row.GroupCode]
		if l, has := logins[row.Email]; has {
			if led := ledBy[l.member]; len(led) > 0 {
				start, ok = led[0], true
			} else if !ok {
				// No group of their own: they sit in the group of the nearest manager who runs one (owner, 2026-10-24:
				// "user do AM quản lý k có team thì nó lại nhảy loạn xạ k ăn theo").
				seen := map[uuid.UUID]bool{l.member: true}
				for m, has := managers[l.member]; has && !seen[m]; m, has = managers[m] {
					seen[m] = true
					if led := ledBy[m]; len(led) > 0 {
						start, ok = led[0], true
						break
					}
				}
			}
		}
		groupStart, groupOK := start, ok
		chain := map[string]string{"team": "", "region": "", "channel": ""}
		for g := start; ok; g, ok = byID[g.ParentID] {
			if chain[g.Kind] != "" {
				break
			}
			chain[g.Kind] = g.Name
		}
		item["team"], item["region"], item["channel"] = chain["team"], chain["region"], chain["channel"]
		l, ok := logins[row.Email]
		item["kyc_status"] = "none"
		if !ok {
			continue
		}
		n := numbers[l.member]
		item["avatar_url"] = s.avatarURL(l.user)
		item["login_status"] = l.status
		item["rd_code"], item["uid_code"] = n.RD, n.UID
		item["role_code"], item["role"] = roles[l.member][0], roles[l.member][1]
		if m, ok := managers[l.member]; ok {
			item["manager_name"] = names[m].Name
		}
		// TeamLead, AM and HOD above the member, walked up the line (a member with no TeamLead sits straight under an AM).
		seen := map[uuid.UUID]bool{l.member: true}
		for m, ok := managers[l.member]; ok && !seen[m]; m, ok = managers[m] {
			seen[m] = true
			switch roles[m][0] {
			case "team_lead":
				if item["team_lead_name"] == nil {
					item["team_lead_name"] = names[m].Name
				}
			case "am":
				if item["am_name"] == nil {
					item["am_name"] = names[m].Name
				}
			case "hod":
				if item["hod_name"] == nil {
					item["hod_name"] = names[m].Name
				}
			}
		}
		// The group line fills in whom the manager line leaves out: a team's head is the TeamLead, a region's the AM,
		// a channel's the HOD.
		for g, ok := groupStart, groupOK; ok; g, ok = byID[g.ParentID] {
			id, err := uuid.Parse(g.ManagerID)
			if err != nil || id == l.member {
				continue
			}
			key := map[string]string{"team": "team_lead_name", "region": "am_name", "channel": "hod_name"}[g.Kind]
			if key != "" && item[key] == nil {
				item[key] = names[id].Name
			}
		}
		if st, ok := kyc[l.user]; ok {
			item["kyc_status"] = st
		}
		if exempt[l.user] && item["kyc_status"] != "approved" && item["kyc_status"] != "pending" {
			item["kyc_status"] = "exempt"
		}
	}
}

// memberColumnKeys are the columns the member table can show; memberColumnDefault is what shows until the
// Admin chooses.
var memberColumnKeys = map[string]bool{
	"rd_code": true, "uid_code": true, "name": true, "phone": true, "email": true, "id_number": true, "role": true,
	"manager_name": true, "team_lead_name": true, "am_name": true, "hod_name": true, "team": true, "region": true, "channel": true, "kyc_status": true, "status": true,
	"date_of_birth": true, "id_issue_date": true, "id_issue_place": true, "address": true, "tax_code": true,
	"bank_name": true, "bank_account_number": true, "bank_account_name": true, "created_at": true,
}

var memberColumnDefault = []string{"rd_code", "uid_code", "name", "phone", "email", "role", "manager_name", "team_lead_name", "am_name", "team", "kyc_status", "status", "created_at"}

var tableColumnDefaults = map[string][]string{"members": memberColumnDefault}
var tableColumnKeys = map[string]map[string]bool{"members": memberColumnKeys}

// Any other list in the app (orders, clicks, commission…) can have its columns chosen too: the page sends the ids
// of its own columns; an empty choice means "all, in the page's order".
var (
	tableKeyPattern  = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,79}$`)
	columnKeyPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,60}$`)
)

func (s *Server) getTableColumns(w http.ResponseWriter, r *http.Request) {
	table := chi.URLParam(r, "table")
	if !tableKeyPattern.MatchString(table) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "unknown table")
		return
	}
	def := tableColumnDefaults[table]
	if def == nil {
		def = []string{}
	}
	// Two choices per table (owner, 2026-10-03: "user nhìn 1 kiểu mà t nhìn 1 kiểu"): the managers' (whole-unit
	// scope) and the members'. An admin reads / sets either with ?for=admin|member; everyone else gets their own.
	audience := columnAudience(r, s)
	cols := def
	var savedAt int64 // when the choice was saved: columns added to the app after it still show (DataTable)
	load := func(key string) bool {
		raw, err := s.lite.TenantSetting(r.Context(), s.tenantOf(r), key)
		var saved []string
		if err == nil && raw != "" && json.Unmarshal([]byte(raw), &saved) == nil && len(saved) > 0 {
			cols = saved
			if at, _ := s.lite.TenantSetting(r.Context(), s.tenantOf(r), key+":at"); at != "" {
				savedAt, _ = strconv.ParseInt(at, 10, 64)
			}
			return true
		}
		return false
	}
	own := false
	if audience == "member" {
		own = load("columns:" + table + ":member")
	}
	if !own {
		load("columns:" + table) // the members' view falls back to the managers' until it is set
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"columns": cols, "default": def, "audience": audience, "own": own || audience == "admin", "saved_at": savedAt})
}

// columnAudience: "admin" for people who see the whole unit, else "member"; settings managers may ask for either.
func columnAudience(r *http.Request, s *Server) string {
	if q := r.URL.Query().Get("for"); (q == "admin" || q == "member") && s.can(r, "settings.manage") {
		return q
	}
	if s.dataScope(r).All {
		return "admin"
	}
	return "member"
}

func (s *Server) putTableColumns(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	table := chi.URLParam(r, "table")
	if !tableKeyPattern.MatchString(table) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "unknown table")
		return
	}
	keys := tableColumnKeys[table]
	var body struct {
		Columns []string `json:"columns"`
	}
	if err := platformhttp.Decode(r, &body); err != nil || len(body.Columns) > 60 {
		badRequest(w, r, "invalid json")
		return
	}
	seen := map[string]bool{}
	clean := []string{}
	for _, c := range body.Columns {
		ok := columnKeyPattern.MatchString(c)
		if keys != nil {
			ok = keys[c]
		}
		if ok && !seen[c] {
			seen[c] = true
			clean = append(clean, c)
		}
	}
	if len(clean) == 0 {
		badRequest(w, r, "choose at least one column")
		return
	}
	raw, _ := json.Marshal(clean)
	key := "columns:" + table
	if columnAudience(r, s) == "member" {
		key += ":member"
	}
	if err := s.lite.SaveTenantSetting(r.Context(), s.tenantOf(r), key, string(raw)); err != nil {
		writeInternal(w, r, err)
		return
	}
	_ = s.lite.SaveTenantSetting(r.Context(), s.tenantOf(r), key+":at", strconv.FormatInt(time.Now().Unix(), 10))
	s.getTableColumns(w, r)
}
