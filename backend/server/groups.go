package server

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/internal/platform/http"
)

// Channels, regions and teams (owner, 2026-09-29): a channel (Kênh) is run by a HOD, a region (Vùng) by an AM
// inside a channel, a team by a TeamLead inside a region. Groups carry the sales line: a region's AM reports to
// the channel's HOD, a team's TeamLead to the region's AM, and a team's members to its TeamLead. A member's
// group is the publisher's group_code (Postgres); the groups themselves live in SQLite with the access data.
// Admin and Sale Admin manage every group; a HOD or AM manages the groups under the ones they run.

type memberGroup struct {
	ID        string `json:"id"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	Kind      string `json:"kind"` // channel | region | team
	ManagerID string `json:"manager_id"`
	ParentID  string `json:"parent_id"`
	// filled in for responses
	ManagerName string `json:"manager_name,omitempty"`
	Members     int    `json:"members"`
}

var groupCodePattern = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_-]{0,23}$`)

// groupKinds: who runs each kind of group and which kind it sits in.
var groupKinds = map[string]struct{ role, parent string }{
	"channel": {"hod", ""},
	"region":  {"am", "channel"},
	"team":    {"team_lead", "region"},
}

// groupsInReach lists the groups a person may see and manage: all of them for unit-wide roles, else the ones
// run by someone in their reach and everything inside those.
func (s *Server) groupsInReach(r *http.Request, all []memberGroup) []memberGroup {
	d := s.dataScope(r)
	if d.All {
		return all
	}
	in := map[string]bool{}
	for changed := true; changed; {
		changed = false
		for _, g := range all {
			if in[g.ID] {
				continue
			}
			id, err := uuid.Parse(g.ManagerID)
			if (err == nil && d.Members[id]) || (g.ParentID != "" && in[g.ParentID]) {
				in[g.ID], changed = true, true
			}
		}
	}
	out := []memberGroup{}
	for _, g := range all {
		if in[g.ID] {
			out = append(out, g)
		}
	}
	return out
}

func (l *liteDB) ensureGroups(ctx context.Context) error {
	_, err := l.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS member_group (
  id TEXT PRIMARY KEY,
  tenant_id TEXT NOT NULL,
  code TEXT NOT NULL,
  name TEXT NOT NULL,
  kind TEXT NOT NULL,
  manager_member_id TEXT NOT NULL DEFAULT '',
  parent_id TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  UNIQUE (tenant_id, code)
);`)
	return err
}

func (l *liteDB) Groups(ctx context.Context, tenant uuid.UUID) ([]memberGroup, error) {
	if err := l.ensureGroups(ctx); err != nil {
		return nil, err
	}
	rows, err := l.db.QueryContext(ctx, `SELECT id, code, name, kind, manager_member_id, parent_id FROM member_group WHERE tenant_id = ? ORDER BY kind, name`, tenant.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []memberGroup{}
	for rows.Next() {
		var g memberGroup
		if err := rows.Scan(&g.ID, &g.Code, &g.Name, &g.Kind, &g.ManagerID, &g.ParentID); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (l *liteDB) Group(ctx context.Context, tenant uuid.UUID, id string) (memberGroup, bool, error) {
	if err := l.ensureGroups(ctx); err != nil {
		return memberGroup{}, false, err
	}
	var g memberGroup
	err := l.db.QueryRowContext(ctx, `SELECT id, code, name, kind, manager_member_id, parent_id FROM member_group WHERE tenant_id = ? AND (id = ? OR code = ?)`,
		tenant.String(), id, id).Scan(&g.ID, &g.Code, &g.Name, &g.Kind, &g.ManagerID, &g.ParentID)
	if errors.Is(err, sql.ErrNoRows) {
		return g, false, nil
	}
	return g, err == nil, err
}

func groupCodeFrom(name string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(fold(name)) {
		switch {
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == ' ' || r == '-' || r == '_':
			if b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
				b.WriteRune('-')
			}
		}
		if b.Len() >= 20 {
			break
		}
	}
	return strings.Trim(b.String(), "-")
}

// fold drops Vietnamese accents (Đ → D) so names can become codes.
func fold(s string) string {
	repl := strings.NewReplacer(
		"à", "a", "á", "a", "ả", "a", "ã", "a", "ạ", "a", "ă", "a", "ằ", "a", "ắ", "a", "ẳ", "a", "ẵ", "a", "ặ", "a", "â", "a", "ầ", "a", "ấ", "a", "ẩ", "a", "ẫ", "a", "ậ", "a",
		"è", "e", "é", "e", "ẻ", "e", "ẽ", "e", "ẹ", "e", "ê", "e", "ề", "e", "ế", "e", "ể", "e", "ễ", "e", "ệ", "e",
		"ì", "i", "í", "i", "ỉ", "i", "ĩ", "i", "ị", "i",
		"ò", "o", "ó", "o", "ỏ", "o", "õ", "o", "ọ", "o", "ô", "o", "ồ", "o", "ố", "o", "ổ", "o", "ỗ", "o", "ộ", "o", "ơ", "o", "ờ", "o", "ớ", "o", "ở", "o", "ỡ", "o", "ợ", "o",
		"ù", "u", "ú", "u", "ủ", "u", "ũ", "u", "ụ", "u", "ư", "u", "ừ", "u", "ứ", "u", "ử", "u", "ữ", "u", "ự", "u",
		"ỳ", "y", "ý", "y", "ỷ", "y", "ỹ", "y", "ỵ", "y", "đ", "d",
	)
	return repl.Replace(strings.ToLower(s))
}

// ---- API ----

func (s *Server) listGroups(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "members.read") && !s.can(r, "publishers.read") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	if s.selfScoped(r) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "outside your data scope")
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	groups, err := s.lite.Groups(ctx, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	groups = s.groupsInReach(r, groups)
	names, err := s.memberNames(ctx, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	counts := map[string]int{}
	rows, err := s.pool.Query(ctx, `SELECT group_code, count(*) FROM publishers WHERE tenant_id = $1 AND group_code <> '' GROUP BY group_code`, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	for rows.Next() {
		var code string
		var n int
		if rows.Scan(&code, &n) == nil {
			counts[code] = n
		}
	}
	rows.Close()
	for i := range groups {
		if id, err := uuid.Parse(groups[i].ManagerID); err == nil {
			groups[i].ManagerName = names[id].Name
		}
		groups[i].Members = counts[groups[i].Code]
	}
	platformhttp.WriteData(w, http.StatusOK, groups)
}

type groupBody struct {
	Name      string `json:"name"`
	Code      string `json:"code"`
	Kind      string `json:"kind"`
	ManagerID string `json:"manager_id"`
	ParentID  string `json:"parent_id"`
}

// validateGroup checks a group against the sales line and returns it cleaned.
func (s *Server) validateGroup(ctx context.Context, tenant uuid.UUID, id string, b groupBody) (memberGroup, string) {
	g := memberGroup{ID: id, Name: strings.Join(strings.Fields(b.Name), " "), Kind: b.Kind, ManagerID: strings.TrimSpace(b.ManagerID), ParentID: strings.TrimSpace(b.ParentID)}
	if g.Name == "" || utf8.RuneCountInString(g.Name) > 80 {
		return g, "group name is required (up to 80 characters)"
	}
	kind, ok := groupKinds[g.Kind]
	if !ok {
		return g, "group kind must be channel, region or team"
	}
	g.Code = strings.ToUpper(strings.TrimSpace(b.Code))
	if g.Code == "" {
		g.Code = groupCodeFrom(g.Name)
	}
	if !groupCodePattern.MatchString(g.Code) {
		return g, "group code must be letters, digits, - or _ (up to 24)"
	}
	if g.ManagerID != "" {
		mid, err := uuid.Parse(g.ManagerID)
		var n int
		if err == nil {
			_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM tenant_users WHERE id = $1 AND tenant_id = $2`, mid, tenant).Scan(&n)
		}
		if n == 0 || s.lite.memberRoleCode(ctx, mid) != kind.role {
			return g, "a channel is run by a HOD, a region by an AM and a team by a TeamLead"
		}
	}
	if kind.parent == "" {
		g.ParentID = ""
	} else if g.ParentID != "" {
		parent, ok, err := s.lite.Group(ctx, tenant, g.ParentID)
		if err != nil || !ok || parent.Kind != kind.parent {
			return g, "a region sits inside a channel and a team inside a region"
		}
		g.ParentID = parent.ID
	}
	return g, ""
}

// mayManageGroup: unit-wide roles manage every group. A HOD or AM manages groups inside the ones they run,
// and a HOD may open a channel for themselves.
func (s *Server) mayManageGroup(r *http.Request, tenant uuid.UUID, g memberGroup) bool {
	d := s.dataScope(r)
	if d.All {
		return true
	}
	me, _ := platformhttp.TenantUserID(r.Context())
	if g.Kind == "channel" {
		return g.ManagerID == me.String() && s.lite.memberRoleCode(r.Context(), me) == "hod"
	}
	all, err := s.lite.Groups(r.Context(), tenant)
	if err != nil {
		return false
	}
	for _, x := range s.groupsInReach(r, all) {
		if x.ID == g.ParentID {
			return true
		}
	}
	return false
}

func (s *Server) saveGroup(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "publishers.manage") && !s.can(r, "members.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	var b groupBody
	if err := platformhttp.Decode(r, &b); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	id := chi.URLParam(r, "gid")
	var old memberGroup
	if id != "" {
		var ok bool
		var err error
		old, ok, err = s.lite.Group(ctx, tenant, id)
		if err != nil {
			writeInternal(w, r, err)
			return
		}
		if !ok {
			platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "group not found")
			return
		}
		id = old.ID
	} else {
		id = uuid.NewString()
	}
	g, msg := s.validateGroup(ctx, tenant, id, b)
	if msg != "" {
		badRequest(w, r, msg)
		return
	}
	if !s.mayManageGroup(r, tenant, g) || (old.ID != "" && !s.mayManageGroup(r, tenant, old)) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "you can only manage groups inside the ones you run")
		return
	}
	if err := s.lite.ensureGroups(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	var err error
	if old.ID == "" {
		_, err = s.lite.db.ExecContext(ctx, `INSERT INTO member_group(id, tenant_id, code, name, kind, manager_member_id, parent_id, created_at) VALUES (?,?,?,?,?,?,?,?)`,
			g.ID, tenant.String(), g.Code, g.Name, g.Kind, g.ManagerID, g.ParentID, time.Now().Unix())
	} else {
		if old.Kind != g.Kind {
			badRequest(w, r, "a group cannot change its kind")
			return
		}
		_, err = s.lite.db.ExecContext(ctx, `UPDATE member_group SET code = ?, name = ?, manager_member_id = ?, parent_id = ? WHERE id = ?`,
			g.Code, g.Name, g.ManagerID, g.ParentID, g.ID)
	}
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		platformhttp.WriteError(w, r, http.StatusConflict, "conflict", "group code already used")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if old.ID != "" && old.Code != g.Code { // members follow a renamed code
		_, _ = s.pool.Exec(ctx, `UPDATE publishers SET group_code = $1, updated_at = now() WHERE tenant_id = $2 AND group_code = $3`, g.Code, tenant, old.Code)
	}
	s.applyGroupLine(ctx, tenant, g)
	s.listGroups(w, r)
}

// applyGroupLine makes the sales line follow the group: the group's head reports to the head of the group it
// sits in (AM → HOD, TeamLead → AM), the heads of the groups inside it report to this head, and a team's
// members (Publisher / DSA / TSA) report to the team's TeamLead.
func (s *Server) applyGroupLine(ctx context.Context, tenant uuid.UUID, g memberGroup) {
	head, err := uuid.Parse(g.ManagerID)
	if err != nil {
		return
	}
	if g.ParentID != "" {
		if parent, ok, _ := s.lite.Group(ctx, tenant, g.ParentID); ok {
			if up, err := uuid.Parse(parent.ManagerID); err == nil {
				_ = s.lite.SetManager(ctx, tenant, head, up, "group")
			}
		}
	}
	if all, err := s.lite.Groups(ctx, tenant); err == nil {
		for _, child := range all {
			if child.ParentID == g.ID {
				if down, err := uuid.Parse(child.ManagerID); err == nil {
					_ = s.lite.SetManager(ctx, tenant, down, head, "group")
				}
			}
		}
	}
	if g.Kind != "team" {
		return
	}
	rows, err := s.pool.Query(ctx, `SELECT tu.id FROM publishers p JOIN users u ON u.email = p.email JOIN tenant_users tu ON tu.user_id = u.id AND tu.tenant_id = p.tenant_id WHERE p.tenant_id = $1 AND p.group_code = $2`, tenant, g.Code)
	if err != nil {
		return
	}
	var members []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if rows.Scan(&id) == nil {
			members = append(members, id)
		}
	}
	rows.Close()
	for _, m := range members {
		if managerRoleFor(s.lite.memberRoleCode(ctx, m)) == "team_lead" {
			_ = s.lite.SetManager(ctx, tenant, m, head, "group")
		}
	}
}

func (s *Server) deleteGroup(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "publishers.manage") && !s.can(r, "members.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	g, ok, err := s.lite.Group(ctx, tenant, chi.URLParam(r, "gid"))
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if !ok {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "group not found")
		return
	}
	if !s.mayManageGroup(r, tenant, g) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "you can only manage groups inside the ones you run")
		return
	}
	var members, teams int
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM publishers WHERE tenant_id = $1 AND group_code = $2`, tenant, g.Code).Scan(&members)
	_ = s.lite.db.QueryRowContext(ctx, `SELECT count(*) FROM member_group WHERE parent_id = ?`, g.ID).Scan(&teams)
	if members > 0 || teams > 0 {
		platformhttp.WriteError(w, r, http.StatusConflict, "conflict", "move the members and groups out of this group first")
		return
	}
	if _, err := s.lite.db.ExecContext(ctx, `DELETE FROM member_group WHERE id = ?`, g.ID); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.listGroups(w, r)
}
