package server

import (
	"context"

	"github.com/google/uuid"
)

// meLine is what the phone header shows under a person's name (owner, 2026-10-08, mobile UI "mẫu gộp"): their RD
// code, the TeamLead and AM above them (walked up the line, a member with no TeamLead sits straight under an AM),
// and how many people sit below them.
type meLine struct {
	RD           string `json:"rd_code"`
	TeamLeadName string `json:"team_lead_name"`
	AMName       string `json:"am_name"`
	TeamSize     int    `json:"team_size"`
	// The phone numbers for the support button (owner, 2026-10-24, design "Nút hỗ trợ": AM + TL of the person).
	TeamLeadPhone string `json:"team_lead_phone"`
	AMPhone       string `json:"am_phone"`
}

func (s *Server) memberLine(ctx context.Context, tenant, member uuid.UUID) meLine {
	var out meLine
	if numbers, err := s.lite.MemberNumbers(ctx, tenant); err == nil {
		out.RD = numbers[member].RD
	}
	managers, err := s.lite.Managers(ctx, tenant)
	if err != nil {
		return out
	}
	names, _ := s.memberNames(ctx, tenant)
	seen := map[uuid.UUID]bool{member: true}
	for m, ok := managers[member]; ok && !seen[m]; m, ok = managers[m] {
		seen[m] = true
		switch s.lite.memberRoleCode(ctx, m) {
		case "team_lead":
			if out.TeamLeadName == "" {
				out.TeamLeadName, out.TeamLeadPhone = names[m].Name, s.memberPhone(ctx, m)
			}
		case "am":
			if out.AMName == "" {
				out.AMName, out.AMPhone = names[m].Name, s.memberPhone(ctx, m)
			}
		}
	}
	out.TeamSize = len(below(managers, member))
	return out
}

// below lists everyone under member in the manager tree (direct and indirect), without member itself.
func below(managers map[uuid.UUID]uuid.UUID, member uuid.UUID) []uuid.UUID {
	children := map[uuid.UUID][]uuid.UUID{}
	for m, mgr := range managers {
		children[mgr] = append(children[mgr], m)
	}
	var out []uuid.UUID
	seen := map[uuid.UUID]bool{member: true}
	queue := []uuid.UUID{member}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, c := range children[cur] {
			if seen[c] {
				continue
			}
			seen[c] = true
			out = append(out, c)
			queue = append(queue, c)
		}
	}
	return out
}

// memberPhone: the phone a login saved on its profile (SQLite user_profiles), or "".
func (s *Server) memberPhone(ctx context.Context, member uuid.UUID) string {
	var user uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT user_id FROM tenant_users WHERE id = $1`, member).Scan(&user); err != nil {
		return ""
	}
	p, _, err := s.lite.Account(ctx, user)
	if err != nil {
		return ""
	}
	return p.Phone
}
