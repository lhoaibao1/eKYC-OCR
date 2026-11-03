package server

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Hoa hồng TL / Hoa hồng AM on Đơn hàng (owner, 2026-10-29: "thêm 2 cột … Hoa hồng TL và Hoa hồng AM rồi m tự phân
// tích"). For each order, what the member's TeamLead and AM earn on it: the difference between their rate and the
// rate of the level below, from today's Khoán hoa hồng and splits — the same sums an approval books
// (commission_split.go amounts). Rejected / cancelled orders earn nobody anything. A campaign without prices gives
// nobody above the member a share, so both are 0.
//
// Who sees them: an Admin (whole unit), HOD and AM both columns; a TeamLead only their own column (not the AM's
// margin); a member neither.

// lineCutView: which of the two columns this person may see.
func (s *Server) lineCutView(r *http.Request) (tl, am bool) {
	if s.dataScope(r).All {
		return true, true
	}
	me, ok := platformhttp.TenantUserID(r.Context())
	if !ok {
		return false, false
	}
	switch s.lite.memberRoleCode(r.Context(), me) {
	case "am", "hod":
		return true, true
	case "team_lead":
		return true, false
	}
	return false, false
}

// attachLineCuts adds "tl_commission" / "am_commission" to the order rows of Đơn hàng.
func (s *Server) attachLineCuts(r *http.Request, tenant uuid.UUID, out []map[string]any) {
	showTL, showAM := s.lineCutView(r)
	if (!showTL && !showAM) || len(out) == 0 {
		return
	}
	ctx := r.Context()
	managers, _ := s.lite.Managers(ctx, tenant)
	type key struct {
		campaign uuid.UUID
		level    string
	}
	splits := map[key]splitContext{}
	members := map[uuid.UUID]uuid.UUID{} // publisher → tenant user
	roles := map[uuid.UUID]string{}
	leveled := map[uuid.UUID]bool{}
	priced := map[uuid.UUID]bool{}
	for _, item := range out {
		if c, ok := item["campaign_id"].(uuid.UUID); ok {
			if _, seen := priced[c]; !seen {
				priced[c] = len(s.lite.memberPrices(ctx, tenant, c, "")) > 0 || len(s.campaignLevels(ctx, c)) > 1
				leveled[c] = len(s.campaignLevels(ctx, c)) > 1
			}
		}
	}
	// The level of an order (TinVay High / Medium / Low) is in its partner fields; only those campaigns need them.
	meta := map[uuid.UUID]string{}
	var need []uuid.UUID
	for c, on := range leveled {
		if on {
			need = append(need, c)
		}
	}
	if len(need) > 0 {
		if res, err := s.pool.Query(ctx, `SELECT id, metadata FROM conversions WHERE tenant_id = $1 AND campaign_id = ANY($2)`, tenant, need); err == nil {
			for res.Next() {
				var id uuid.UUID
				var m string
				if res.Scan(&id, &m) == nil {
					meta[id] = m
				}
			}
			res.Close()
		}
	}
	roleOf := func(ctx context.Context, m uuid.UUID) string {
		if v, ok := roles[m]; ok {
			return v
		}
		roles[m] = s.lite.memberRoleCode(ctx, m)
		return roles[m]
	}
	for _, item := range out {
		var tl, am int64
		campaign, _ := item["campaign_id"].(uuid.UUID)
		project, _ := item["project_id"].(uuid.UUID)
		pub, _ := uuid.Parse(asString(item["publisher_id"]))
		status := asString(item["status"])
		sale, _ := item["sale_amount"].(int64)
		if pub != uuid.Nil && priced[campaign] && status != "rejected" && status != "cancelled" {
			level := ""
			if leveled[campaign] {
				id, _ := item["id"].(uuid.UUID)
				level = s.orderLevel(ctx, tenant, project, campaign, metadataParams(meta[id]))
			}
			k := key{campaign, level}
			sc, ok := splits[k]
			if !ok {
				sc = splitContext{managers: managers, prices: s.lite.memberPrices(ctx, tenant, campaign, level), members: s.lite.memberRates(ctx, tenant, campaign, level)}
				splits[k] = sc
			}
			member, ok := members[pub]
			if !ok {
				member = s.publisherMember(ctx, tenant, pub)
				members[pub] = member
			}
			if member != uuid.Nil && len(sc.prices) > 0 {
				_, shares := sc.amounts(splitLine(sc.managers, member), sale)
				for _, sh := range shares {
					switch roleOf(ctx, sh.Member) {
					case "team_lead":
						tl += sh.Amount
					case "am":
						am += sh.Amount
					}
				}
			}
		}
		if showTL {
			item["tl_commission"] = tl
		}
		if showAM {
			item["am_commission"] = am
		}
	}
}

func asString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}
