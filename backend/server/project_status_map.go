package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// One status map per project (owner, 2026-10-01: "tách ra"): partner status value → the unit's order status
// (Cài đặt → Trạng thái đơn). Postback and API sync both read it; neither keeps its own table any more.
// Older per-feature tables (sync api.status_map, integration status_map) seed it the first time it is read.

type projectStatusMap struct {
	GroupField string            `json:"group_field"` // e.g. FE Credit "eligibility": keys read "<group> · <status>", then "<group>", then "<status>"
	Map        map[string]string `json:"map"`
}

func projectStatusSetting(project uuid.UUID) string { return "project_status_map:" + project.String() }

func (s *Server) projectStatuses(ctx context.Context, tenant, project uuid.UUID) projectStatusMap {
	out := s.storedProjectStatuses(ctx, tenant, project)
	// The config file names the partner's group field; the web only maps each value to a unit status.
	if f := s.projectConfigOK(ctx, tenant, project); f != nil {
		out.GroupField = ""
		if f.Statuses != nil {
			out.GroupField = f.Statuses.GroupField
			// A partner value the web map does not cover yet takes the status its label names (owner, 2026-11-13:
			// VPBank UPL "0" fell to the default instead of "Pending (Permate status 0)"). The web map always wins.
			for _, v := range f.Statuses.Values {
				if _, ok := out.Map[v.Value]; ok || v.Value == "" {
					continue
				}
				if st := statusFromLabel(v.Label); st != "" {
					out.Map[v.Value] = st
				}
			}
		}
	}
	return out
}

// statusFromLabel: "Approved (Permate status 1)" → approved; only a label that starts with a clear word counts.
func statusFromLabel(label string) string {
	l := strings.ToLower(strings.TrimSpace(label))
	for _, w := range []struct{ prefix, status string }{
		{"approved", "approved"}, {"approve", "approved"}, {"đã duyệt", "approved"}, {"duyệt", "approved"},
		{"rejected", "rejected"}, {"reject", "rejected"}, {"từ chối", "rejected"},
		{"pending", "pending"}, {"chờ", "pending"},
	} {
		if strings.HasPrefix(l, w.prefix) {
			return w.status
		}
	}
	return ""
}

func (s *Server) storedProjectStatuses(ctx context.Context, tenant, project uuid.UUID) projectStatusMap {
	out := projectStatusMap{Map: map[string]string{}}
	if raw, _ := s.lite.TenantSetting(ctx, tenant, projectStatusSetting(project)); raw != "" {
		if json.Unmarshal([]byte(raw), &out) == nil {
			if out.Map == nil {
				out.Map = map[string]string{}
			}
			return out
		}
	}
	// First read: start from what the API sync and the postback set-up had.
	sync := s.partnerSync(ctx, tenant, project)
	out.GroupField = sync.API.GroupField
	for k, v := range sync.API.StatusMap {
		out.Map[k] = v
	}
	if row, err := s.q.GetIntegration(ctx, dbgen.GetIntegrationParams{ProjectID: project, TenantID: tenant}); err == nil {
		var st map[string]string
		if json.Unmarshal([]byte(row.StatusMap), &st) == nil {
			for k, v := range st {
				if _, ok := out.Map[k]; !ok {
					out.Map[k] = v
				}
			}
		}
	}
	return out
}

func (s *Server) saveProjectStatuses(ctx context.Context, tenant, project uuid.UUID, m projectStatusMap) error {
	b, _ := json.Marshal(m)
	return s.lite.SaveTenantSetting(ctx, tenant, projectStatusSetting(project), string(b))
}

// GET /projects/{id}/status-map
func (s *Server) getProjectStatusMap(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "projects", "projects.read") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx := r.Context()
	tenant, _ := platformhttp.TenantID(ctx)
	m := s.projectStatuses(ctx, tenant, id)
	partner := s.projectPartner(ctx, tenant, id)
	// Status values that already arrived by postback, as names to pick from.
	seen := map[string]bool{}
	if rows, err := s.pool.Query(ctx, `SELECT e.raw_body FROM postback_events e JOIN campaigns c ON c.id = e.campaign_id WHERE e.tenant_id = $1 AND c.project_id = $2 ORDER BY e.created_at DESC LIMIT 200`, tenant, id); err == nil {
		for rows.Next() {
			var raw string
			if rows.Scan(&raw) == nil {
				if v := postbackStatusValue(raw); v != "" && !strings.HasPrefix(v, "{") {
					seen[v] = true
				}
			}
		}
		rows.Close()
	}
	seenList := make([]string, 0, len(seen))
	for v := range seen {
		seenList = append(seenList, v)
	}
	sort.Strings(seenList)
	out := map[string]any{
		"group_field": m.GroupField, "map": m.Map, "seen": seenList,
		"partner_label": partnerLabels[partner], "builtin": partnerStatusDefaults[partner],
	}
	// With a config file the partner's values come from it (with their labels); values that arrived without being in
	// the file stay listed too, so nothing is hidden.
	if f := s.projectConfigOK(ctx, tenant, id); f != nil {
		values := []projectConfigStatus{}
		if f.Statuses != nil {
			values = f.Statuses.Values
		}
		out["file"], out["file_values"] = f.file, values
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

// PUT /projects/{id}/status-map {group_field, map}
func (s *Server) putProjectStatusMap(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "projects", "projects.manage") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body projectStatusMap
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	ctx := r.Context()
	tenant, _ := platformhttp.TenantID(ctx)
	bases := s.statusBases(ctx, tenant)
	clean := projectStatusMap{GroupField: strings.TrimSpace(body.GroupField), Map: map[string]string{}}
	// With a config file: the group field is the file's, and only the file's values (or ones already received) can
	// be mapped — a value is not typed by hand.
	var allowed map[string]bool
	if f := s.projectConfigOK(ctx, tenant, id); f != nil {
		clean.GroupField = ""
		allowed = map[string]bool{}
		if f.Statuses != nil {
			clean.GroupField = f.Statuses.GroupField
			for _, v := range f.Statuses.Values {
				allowed[v.Value] = true
			}
		}
		for k := range s.storedProjectStatuses(ctx, tenant, id).Map {
			allowed[k] = true
		}
	}
	for k, v := range body.Map {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		if allowed != nil && !allowed[k] {
			badRequest(w, r, "Trạng thái “"+k+"” không có trong file cấu hình của dự án")
			return
		}
		if _, ok := bases[v]; !ok {
			badRequest(w, r, "Trạng thái “"+k+"” chưa chọn trạng thái bên mình")
			return
		}
		clean.Map[k] = v
	}
	if len(clean.Map) > 300 || len(clean.GroupField) > 80 {
		badRequest(w, r, "Tối đa 300 trạng thái")
		return
	}
	if err := s.saveProjectStatuses(ctx, tenant, id, clean); err != nil {
		writeInternal(w, r, err)
		return
	}
	// Apply stored records before responding; partner outages must not make a saved map ineffective.
	applyCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	result, err := s.applyStoredProjectStatuses(applyCtx, tenant, id, true)
	if err != nil {
		result.Failed++
		result.detail(err.Error())
		slog.Warn("stored status application", "project", id, "err", err.Error())
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"group_field": clean.GroupField, "map": clean.Map, "application": result})
}

// resyncProject pulls one project again in the background, once at a time per project.
func (s *Server) resyncProject(tenant, project uuid.UUID) {
	if _, busy := s.resyncing.LoadOrStore(project, true); busy {
		return
	}
	defer s.resyncing.Delete(project)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if c, _ := s.partnerSyncView(ctx, tenant, project); !c.Enabled {
		return
	}
	if _, err := s.syncProject(ctx, tenant, project); err != nil {
		slog.Warn("partner sync after status map", "project", project, "err", err.Error())
	}
}

// postbackStatusValue: the "status" parameter of a stored postback body (query string or JSON).
func postbackStatusValue(raw string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "{") {
		var obj map[string]any
		if json.Unmarshal([]byte(raw), &obj) == nil {
			return strings.TrimSpace(str(obj["status"]))
		}
		return ""
	}
	for _, part := range strings.Split(raw, "&") {
		if k, v, ok := strings.Cut(part, "="); ok && k == "status" {
			if dec, err := url.QueryUnescape(v); err == nil {
				return strings.TrimSpace(dec)
			}
		}
	}
	return ""
}
