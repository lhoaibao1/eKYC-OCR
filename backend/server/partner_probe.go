package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// PartnerProbe: bin/api partner-probe — reads a project's partner API once with the advertiser's stored key, as the
// sync would (even while the project's sync is off), optionally against another host of the same partner, and
// returns only counts per offer and status (no customer data). For finding a partner's real host and offer ids.
func (s *Server) PartnerProbe(ctx context.Context, tenantSlug, code, apiURL string, days int) (string, error) {
	var tenant, project uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT t.id, c.project_id FROM campaigns c JOIN tenants t ON t.id = c.tenant_id WHERE t.slug = $1 AND upper(c.slug) = upper($2)`, tenantSlug, code).Scan(&tenant, &project); err != nil {
		return "", errors.New("campaign not found")
	}
	cfg, profile := s.partnerSyncView(ctx, tenant, project)
	if cfg.Source != "json" {
		return "", errors.New("only JSON partner APIs")
	}
	if apiURL != "" {
		profile.APIURL = apiURL
	}
	prj, err := s.q.GetProject(ctx, dbgen.GetProjectParams{ID: project, TenantID: tenant})
	if err != nil {
		return "", err
	}
	key, err := s.advertiserAPIKey(ctx, prj.AdvertiserID)
	if err != nil {
		return "", errors.New("advertiser has no API key")
	}
	until := time.Now()
	since := until.AddDate(0, 0, -days)
	// PROBE_NO_OFFERS=1 (owner, 2026-11-13: VPBank UPL had orders at Permate but the sync read 0 — its offer_ids were
	// empty): ask without the offer filter so the answer shows every offer id of the account.
	if os.Getenv("PROBE_NO_OFFERS") == "1" {
		body := map[string]any{}
		for k, v := range cfg.API.Body {
			if k != "offer_ids" {
				body[k] = v
			}
		}
		cfg.API.Body = body
	}
	rows, err := fetchGenericPages(ctx, nil, profile, key, cfg, since, until, false)
	if err != nil {
		return "", err
	}
	if len(rows) == 0 && cfg.API.Method == "POST" {
		// Nothing came back: show the shape of the raw answer (keys and totals only) to tell "none" from "read wrong".
		body := map[string]any{}
		for k, v := range cfg.API.Body {
			body[k] = v
		}
		body["start_date"], body["end_date"], body["page"], body["limit"] = since.In(vnZone).Format("2006-01-02 15:04"), until.In(vnZone).Format("2006-01-02 15:04"), 1, 1
		payload, _ := json.Marshal(body)
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(profile.APIURL, "/")+cfg.API.Endpoint, bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("x-api-key", key)
		if resp, err := http.DefaultClient.Do(req); err == nil {
			var raw map[string]any
			_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&raw)
			resp.Body.Close()
			keys := []string{}
			for k, v := range raw {
				switch t := v.(type) {
				case []any:
					keys = append(keys, fmt.Sprintf("%s[%d]", k, len(t)))
				case map[string]any:
					sub, _ := json.Marshal(t)
					keys = append(keys, k+"="+trim(string(sub), 200))
				default:
					keys = append(keys, fmt.Sprintf("%s=%v", k, v))
				}
			}
			sort.Strings(keys)
			return fmt.Sprintf("%s via %s: 0 rows in %d days; raw answer HTTP %d: %s\n", code, profile.APIURL, days, resp.StatusCode, strings.Join(keys, ", ")), nil
		}
	}
	count := map[string]int{}
	// PROBE_FIELDS=1: the field names of one order and the values of its sub / var / click fields (where the member
	// code and click id travel), never names or phone numbers.
	fields := ""
	if os.Getenv("PROBE_FIELDS") == "1" && len(rows) > 0 {
		if m := rows[0]; m != nil {
			names := make([]string, 0, len(m))
			for k, v := range m {
				lk := strings.ToLower(k)
				if lk == "unique_id" || lk == "event_id" || strings.Contains(lk, "sub") || strings.HasPrefix(lk, "var") || strings.Contains(lk, "click") || strings.Contains(lk, "offer") {
					names = append(names, fmt.Sprintf("%s=%v", k, v))
				} else {
					names = append(names, k)
				}
			}
			sort.Strings(names)
			fields = "fields: " + strings.Join(names, ", ") + "\n"
			for _, r := range rows {
				// var1–var3, the click id and the money fields too (owner, 2026-11-16: VPBank UPL orders kept coming in
				// with no member and no value — which links still lack the member code, and what Permate pays).
				fields += fmt.Sprintf("  conversion_id=%v visit_time=%v ip=%v status=%v var1=%v var2=%v var3=%v unique_id=%v revenue=%v total_revenue=%v sale=%v\n", r["conversion_id"], r["visit_time"], ipPrefix(fmt.Sprint(r["visit_ip"])), r[cfg.API.StatusField], r["var1"], r["var2"], r["var3"], r["unique_id"], r["revenue"], r["total_revenue"], r["sale_value"])
			}
		}
	}
	for _, r := range rows {
		k := fmt.Sprintf("offer %v (%v) · %v", jsonPath(r, "offer_id"), jsonPath(r, "offer_name"), jsonPath(r, cfg.API.StatusField))
		count[k]++
	}
	keys := make([]string, 0, len(count))
	for k := range count {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	fmt.Fprintf(&b, "%s via %s: %d rows in %d days\n", code, profile.APIURL, len(rows), days)
	b.WriteString(fields)
	for _, k := range keys {
		fmt.Fprintf(&b, "  %4d  %s\n", count[k], k)
	}
	return b.String(), nil
}

// ipPrefix keeps the first two parts of an IPv4 address (enough to match a click, not to identify a person).
func ipPrefix(ip string) string {
	p := strings.Split(ip, ".")
	if len(p) < 2 {
		return "?"
	}
	return p[0] + "." + p[1] + ".x.x"
}
