package server

import (
	"context"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// approvedTimeConfig (config/projects/<CODE>.json "approved_time"): the partner field with its approval time.
//
//	format "local_vn"   — "2026-08-31T23:59:59" or "2026-10-03 16:07:30", Vietnam time (ACCESSTRADE, Dinos)
//	format "unix_ms"    — milliseconds (SFinance conversion_modified_time)
//	format "fe_history" — FE Credit status_histories: received_at of the earliest entry whose status is one of Statuses
type approvedTimeConfig struct {
	Field    string   `json:"field"`
	Format   string   `json:"format"`
	Statuses []string `json:"statuses,omitempty"`
}

// partnerApprovedAt reads the approval time from an order's partner parameters. Field may list several fields
// ("confirmed_time,update_time"): the first one with a time that is not in the future wins — ACCESSTRADE puts the
// expected reconciliation date in confirmed_time before an order is reconciled.
func partnerApprovedAt(c *approvedTimeConfig, params map[string]string) (time.Time, bool) {
	if c == nil || c.Field == "" {
		return time.Time{}, false
	}
	now := time.Now().Add(time.Minute)
	for _, f := range strings.Split(c.Field, ",") {
		one := *c
		one.Field = strings.TrimSpace(f)
		if t, ok := partnerTimeOf(&one, params); ok && !t.After(now) {
			return t, true
		}
	}
	return time.Time{}, false
}

func partnerTimeOf(c *approvedTimeConfig, params map[string]string) (time.Time, bool) {
	v := strings.TrimSpace(params[c.Field])
	if v == "" {
		return time.Time{}, false
	}
	switch c.Format {
	case "unix_ms":
		ms, err := strconv.ParseInt(v, 10, 64)
		if err != nil || ms <= 0 {
			return time.Time{}, false
		}
		return time.UnixMilli(ms), true
	case "fe_history":
		// The stored history can be cut short (long parameters are trimmed), so each complete entry is read on
		// its own instead of parsing the whole list.
		var best time.Time
		for _, obj := range feHistoryEntry.FindAllString(v, -1) {
			st, at := feStatus.FindStringSubmatch(obj), feReceived.FindStringSubmatch(obj)
			if st == nil || at == nil {
				continue
			}
			ok := false
			for _, want := range c.Statuses {
				if strings.EqualFold(strings.TrimSpace(st[1]), want) {
					ok = true
				}
			}
			if !ok {
				continue
			}
			t, err := time.Parse(time.RFC3339, at[1])
			if err == nil && (best.IsZero() || t.Before(best)) {
				best = t
			}
		}
		return best, !best.IsZero()
	default: // local_vn
		for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02T15:04:05.999999", "2006-01-02 15:04:05.999999"} {
			if t, err := time.ParseInLocation(layout, v, vnZone); err == nil {
				return t, true
			}
		}
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// stampPartnerApproval sets approved_at of approved / paid orders to the partner's approval time, for one campaign
// or (campaign = uuid.Nil) all of a unit's. It returns how many orders changed.
func (s *Server) stampPartnerApproval(ctx context.Context, tenant, campaign uuid.UUID) int {
	rows, err := s.pool.Query(ctx, `SELECT c.id, c.project_id, c.metadata, c.approved_at FROM conversions c
WHERE c.tenant_id = $1 AND c.status IN ('approved', 'paid') AND ($2::uuid IS NULL OR c.campaign_id = $2)`, tenant, nullUUID(campaign))
	if err != nil {
		return 0
	}
	type upd struct {
		id uuid.UUID
		at time.Time
	}
	var todo []upd
	cfgs := map[uuid.UUID]*approvedTimeConfig{}
	for rows.Next() {
		var id, project uuid.UUID
		var meta string
		var cur *time.Time
		if rows.Scan(&id, &project, &meta, &cur) != nil {
			continue
		}
		cfg, seen := cfgs[project]
		if !seen {
			if f := s.projectConfigOK(ctx, tenant, project); f != nil {
				cfg = f.ApprovedTime
			}
			cfgs[project] = cfg
		}
		at, ok := partnerApprovedAt(cfg, metadataParams(meta))
		if !ok || (cur != nil && cur.Equal(at)) {
			continue
		}
		todo = append(todo, upd{id, at})
	}
	rows.Close()
	for _, u := range todo {
		if _, err := s.pool.Exec(ctx, `UPDATE conversions SET approved_at = $2 WHERE id = $1`, u.id, u.at); err != nil {
			slog.Warn("approved_at", "err", err.Error())
		}
	}
	return len(todo)
}

// One complete entry of an FE Credit status history, and its two fields (in any order).
var (
	feHistoryEntry = regexp.MustCompile(`\{[^{}]*\}`)
	feStatus       = regexp.MustCompile(`"status":"([^"]+)"`)
	feReceived     = regexp.MustCompile(`"received_at":"([^"]+)"`)
)

func nullUUID(id uuid.UUID) any {
	if id == uuid.Nil {
		return nil
	}
	return id
}
