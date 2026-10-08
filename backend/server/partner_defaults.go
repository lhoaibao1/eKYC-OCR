package server

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/google/uuid"

	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Built-in knowledge per partner (owner, 2026-10-01: "map sẵn, hơi đâu mà dò"). The project's partner is read from
// its Advertiser's name. Its status values are understood without any set-up; a value the project maps itself
// still wins.

var partnerStatusDefaults = map[string]map[string]string{
	// ACCESSTRADE: status 0 new / 1 approved / 2 rejected, and is_confirmed 0/1 (đã đối soát). The suggested
	// postback sends both as {status}_{is_confirmed}; approved counts only once reconciled, before that it is held.
	"accesstrade": {
		"0": "pending", "1": "hold", "2": "rejected",
		"0_0": "pending", "0_1": "pending", "1_0": "hold", "1_1": "approved", "2_0": "rejected", "2_1": "rejected",
	},
	"dinos":     {"approved": "approved", "pending": "pending", "rejected": "rejected", "trash": "rejected"},
	"hyperlead": {"pending": "pending", "approved": "hold", "rejected": "rejected"},
	"permate":   {"pending": "pending", "approved": "approved", "rejected": "rejected"},
	// HTFN (Hoàng Thiên, FE Credit deeplink): documented values; others are added once seen.
	"htfn": {"submitted": "pending", "approved": "hold"},
}

var partnerLabels = map[string]string{"accesstrade": "ACCESSTRADE", "dinos": "Dinos", "hyperlead": "HyperLead", "permate": "Permate", "htfn": "HTFN"}

// partnerOf: "accesstrade", "dinos", "hyperlead", "permate" or "".
func partnerOf(advertiserName string) string {
	n := strings.ToLower(advertiserName)
	for _, k := range []string{"accesstrade", "dinos", "hyperlead", "permate", "htfn"} {
		if strings.Contains(n, k) {
			return k
		}
	}
	if strings.Contains(n, "rio") {
		return "hyperlead"
	}
	return ""
}

func (s *Server) projectPartner(ctx context.Context, tenant, project uuid.UUID) string {
	p, err := s.q.GetProject(ctx, dbgen.GetProjectParams{ID: project, TenantID: tenant})
	if err != nil {
		return ""
	}
	a, err := s.q.GetAdvertiser(ctx, dbgen.GetAdvertiserParams{ID: p.AdvertiserID, TenantID: tenant})
	if err != nil {
		return ""
	}
	return partnerOf(a.Name)
}

// partnerMacroNames: the parameter names in the partner's macro list (for choosing report sources).
func partnerMacroNames(partner string) []string {
	raw := map[string]string{"accesstrade": accesstradePostbackCatalog, "dinos": dinosPostbackCatalog, "permate": permatePostbackCatalog}[partner]
	var c struct {
		Macros []struct {
			Name string `json:"name"`
		} `json:"macros"`
	}
	if raw == "" || json.Unmarshal([]byte(raw), &c) != nil {
		return nil
	}
	out := make([]string, 0, len(c.Macros))
	for _, m := range c.Macros {
		out = append(out, m.Name)
	}
	return out
}

// withPartnerStatuses: defaults < partner built-ins < the project's own map.
func withPartnerStatuses(base map[string]string, partner string, own map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range base {
		out[k] = v
	}
	for k, v := range partnerStatusDefaults[partner] {
		out[k] = v
	}
	for k, v := range own {
		out[strings.ToLower(k)] = v
	}
	return out
}
