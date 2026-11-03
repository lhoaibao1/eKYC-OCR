package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Lead & Deeplink (owner, 2026-10-02): partners that send loan leads through a deeplink journey (FE Credit via
// HTFN) get their own report with the partner's own fields, and stay out of the orders / lead reports. Which
// report a project feeds is a project setting in SQLite ("project_report:<id>" = "deeplink"); the leads
// themselves are conversions in Postgres with the partner's fields in metadata.params.

func projectReportSetting(project uuid.UUID) string { return "project_report:" + project.String() }

// deeplinkProjects: the projects whose leads belong to Lead & Deeplink.
func (s *Server) deeplinkProjects(ctx context.Context, tenant uuid.UUID) map[uuid.UUID]bool {
	out := map[uuid.UUID]bool{}
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT project_id FROM campaigns WHERE tenant_id = $1`, tenant)
	if err != nil {
		return out
	}
	var projects []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if rows.Scan(&id) == nil {
			projects = append(projects, id)
		}
	}
	rows.Close()
	for _, id := range projects {
		if s.projectReport(ctx, tenant, id) == "deeplink" {
			out[id] = true
		}
	}
	return out
}

// projectReport: "deeplink" or "orders" — from the project's config file, else the older SQLite setting.
func (s *Server) projectReport(ctx context.Context, tenant, project uuid.UUID) string {
	if f := s.projectConfigOK(ctx, tenant, project); f != nil {
		if f.Report == "deeplink" {
			return "deeplink"
		}
		return "orders"
	}
	if v, _ := s.lite.TenantSetting(ctx, tenant, projectReportSetting(project)); v == "deeplink" {
		return v
	}
	return "orders"
}

// GET /projects/{id}/report — {report: "orders" | "deeplink"}
func (s *Server) getProjectReport(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "projects", "projects.read") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	tenant, _ := platformhttp.TenantID(r.Context())
	out := map[string]any{"report": s.projectReport(r.Context(), tenant, id)}
	if f := s.projectConfigOK(r.Context(), tenant, id); f != nil {
		out["file"] = f.file
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

// PUT /projects/{id}/report {report}
func (s *Server) putProjectReport(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "projects", "projects.manage") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if tenant, _ := platformhttp.TenantID(r.Context()); s.fileOwned(w, r, tenant, id, "Loại báo cáo") {
		return
	}
	var body struct {
		Report string `json:"report"`
	}
	if err := platformhttp.Decode(r, &body); err != nil || (body.Report != "orders" && body.Report != "deeplink") {
		badRequest(w, r, "report must be orders or deeplink")
		return
	}
	tenant, _ := platformhttp.TenantID(r.Context())
	if err := s.lite.SaveTenantSetting(r.Context(), tenant, projectReportSetting(id), body.Report); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]string{"report": body.Report})
}

// deeplinkFields: FE Credit fields in the order of the HTFN document; the report shows these first, then any
// other field the partner sent.
var deeplinkFields = []string{"trans_id", "full_name", "phone_number", "nid", "dob", "email", "loan_amount", "tenor", "eligibility", "status", "status_label", "new_status", "new_status_label", "agent_code", "deeplink", "app_id", "offer_amt", "cash_amt", "remark", "created_at"}

// GET /deeplink-leads — leads of the Lead & Deeplink projects, newest first.
func (s *Server) listDeeplinkLeads(w http.ResponseWriter, r *http.Request) {
	// Its own permission (owner, 2026-10-09: members could not see it, and Phân quyền had nothing for it).
	if !s.allow(w, r, "leads", "fe_leads.read") {
		return
	}
	ctx := r.Context()
	tenant, _ := platformhttp.TenantID(ctx)
	projects := s.deeplinkProjects(ctx, tenant)
	ids := make([]uuid.UUID, 0, len(projects))
	for id := range projects {
		ids = append(ids, id)
	}
	out := make([]map[string]any, 0)
	if len(ids) == 0 {
		platformhttp.WriteData(w, http.StatusOK, out)
		return
	}
	rows, err := s.pool.Query(ctx, `SELECT c.id, c.campaign_id, c.project_id, c.publisher_id, c.external_order_id, c.status, c.advertiser_payout, c.publisher_commission, c.metadata, c.created_at, coalesce(p.name, '')
FROM conversions c LEFT JOIN publishers p ON p.id = c.publisher_id WHERE c.tenant_id = $1 AND c.project_id = ANY($2) ORDER BY c.created_at DESC LIMIT 5000`, tenant, ids)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer rows.Close()
	scope := s.dataScope(r)
	firstOfBase := map[string]string{}
	for _, st := range s.orderStatuses(ctx, tenant) {
		if _, ok := firstOfBase[st.Base]; !ok {
			firstOfBase[st.Base] = st.Key
		}
	}
	for rows.Next() {
		var id, camp, project uuid.UUID
		var pub pgtype.UUID
		var order, status, meta, pubName string
		var payout, comm int64
		var created time.Time
		if err := rows.Scan(&id, &camp, &project, &pub, &order, &status, &payout, &comm, &meta, &created, &pubName); err != nil {
			writeInternal(w, r, err)
			return
		}
		if !scope.Order(pub, project) {
			continue
		}
		var m struct {
			Params map[string]string `json:"params"`
		}
		_ = json.Unmarshal([]byte(meta), &m)
		row := map[string]any{"id": id, "campaign_id": camp, "project_id": project, "external_order_id": order, "status": status,
			"advertiser_payout": payout, "publisher_commission": comm, "created_at": created.UTC(), "publisher_name": pubName, "publisher_id": uuidText(pub)}
		// Every field the partner sent, under its own name (owner, 2026-10-02: all FE fields, titles untranslated).
		// The app's own bookkeeping (_biz_status, _orig_…, sync_source, sub_id) is left out.
		fe := map[string]string{}
		for k, v := range m.Params {
			if strings.HasPrefix(k, "_") || k == "sync_source" || k == "sub_id" {
				continue
			}
			if !scope.All && !(scope.Advertiser && s.can(r, "leads.manage")) && (k == "full_name" || k == "email") {
				v = maskValue(v)
			}
			fe[k] = v
		}
		row["fe"] = fe
		for _, f := range deeplinkFields {
			if v := fe[f]; v != "" {
				row[f] = v
			}
		}
		// A notification's new_status / new_status_label are stored as the lead's status / status_label too.
		if row["status_label"] == nil && row["new_status_label"] != nil {
			row["status_label"] = row["new_status_label"]
		}
		if m.Params["status"] != "" {
			row["fe_status"] = m.Params["status"]
		} else if m.Params["new_status"] != "" {
			row["fe_status"] = m.Params["new_status"]
		}
		biz := m.Params["_biz_status"]
		if biz == "" {
			biz = firstOfBase[status]
		}
		row["biz_status"] = biz
		// This report filters on the partner's own status (owner, 2026-10-02), not the unit's.
		row["status_key"] = row["fe_status"]
		if row["status_key"] == nil {
			row["status_key"] = "(trống)"
		}
		out = append(out, row)
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

// Reading FE Credit (owner, 2026-10-02, per the HTFN document "[HTFN] API FEOL HoangThien"):
//   - §4 GET <base>/api/feol/partners/notifications returns the unread status notifications (each read once by
//     HTFN's design; HTFN does not push them to us — FE's webhooks go to HTFN); the app reads them every minute,
//     at most deeplinkNotificationCalls calls a round.
//   - §3 GET <base>/api/feol/partners/leads/{id} is the only source of lead_gen_id, app_id, app_type, offer_amt,
//     cash_amt, status_histories, …; each lead is read once, and again only when a notification says it changed.
//   - §2 GET <base>/api/feol/partners/leads, first page only (100 newest), once a round: new leads (no notification
//     comes for them) and status changes.
// Calls go one at a time, deeplinkCallGap apart; a 429 / 5xx / network error ends the round.

const (
	deeplinkCallGap           = 3 * time.Second
	deeplinkNotificationCalls = 5
	deeplinkDetailPerRound    = 300
	deeplinkRecentGap         = 2 * time.Minute
)

// deeplinkDetailFields: fields only the lead detail (§3) has. A pushed payload missing any of them is not a full lead.
var deeplinkDetailFields = []string{"lead_gen_id", "app_id", "app_type", "offer_amt", "status_histories"}

var deeplinkCalls = struct {
	sync.Mutex
	prev   time.Time
	recent map[uuid.UUID]time.Time // conversion → last detail read
}{recent: map[uuid.UUID]time.Time{}}

// deeplinkPayload reshapes a notification (§4) so it reads like a lead: lead_id becomes id, the notification's own
// id / created_at are kept as notification_id / notified_at, new_status / new_status_label are the lead's current
// status / status_label, the inner "payload" object's fields are added, and JSON nulls are dropped.
func deeplinkPayload(p map[string]string) {
	for k, v := range p {
		if v == "null" {
			delete(p, k)
		}
	}
	if lead := p["lead_id"]; lead != "" {
		if v, ok := p["id"]; ok {
			p["notification_id"] = v
		}
		if v, ok := p["created_at"]; ok {
			p["notified_at"] = v
			delete(p, "created_at")
		}
		p["id"] = lead
		if v := p["new_status"]; v != "" {
			p["status"] = v
		}
		if v := p["new_status_label"]; v != "" {
			p["status_label"] = v
		}
	}
	if inner := strings.TrimSpace(p["payload"]); strings.HasPrefix(inner, "{") {
		var obj map[string]any
		dec := json.NewDecoder(strings.NewReader(inner))
		dec.UseNumber()
		if dec.Decode(&obj) == nil {
			for k, v := range leadDetailParams(obj) {
				if _, ok := p[k]; !ok {
					p[k] = v
				}
			}
			delete(p, "payload")
		}
	}
}

func deeplinkHasDetail(p map[string]string) bool {
	for _, k := range deeplinkDetailFields {
		if _, ok := p[k]; !ok {
			return false
		}
	}
	return true
}

// leadDetailParams: top-level fields as strings; lists and objects (status_histories, payload) kept as JSON text.
func leadDetailParams(obj map[string]any) map[string]string {
	out := map[string]string{}
	for k, v := range obj {
		if secretParam(k) || len(k) > 64 || strings.HasPrefix(k, "_") {
			continue
		}
		switch n := v.(type) {
		case nil:
		case string:
			out[k] = n
		case json.Number:
			out[k] = n.String()
		case bool:
			out[k] = strconv.FormatBool(n)
		default:
			b, _ := json.Marshal(n)
			out[k] = string(b)
		}
	}
	return out
}

type deeplinkSource struct {
	tenant, project uuid.UUID
	camp            dbgen.GetCampaignByTokenHashRow
	base            string // e.g. https://crm.hoangthienfinance.vn/api/feol/partners
	key             string
}

// errDeeplinkStop: the partner is busy or failing; the round ends without further calls.
var errDeeplinkStop = errors.New("deeplink partner unavailable")

// deeplinkSourceFor: the project's campaign and the partner's API (advertiser URL + key, the sync endpoint
// /api/feol/partners/leads). The periodic sync itself stays off.
func (s *Server) deeplinkSourceFor(ctx context.Context, tenant, project uuid.UUID) (deeplinkSource, error) {
	src := deeplinkSource{tenant: tenant, project: project}
	cfg, profile := s.partnerSyncView(ctx, tenant, project)
	if !strings.HasSuffix(strings.TrimRight(cfg.API.Endpoint, "/"), "/leads") || profile.APIAuth != "header:x-api-key" {
		return src, errors.New("chưa cấu hình API FE (đường dẫn /…/leads, x-api-key)")
	}
	u, err := genericSyncURL(profile, cfg.API)
	if err != nil {
		return src, err
	}
	src.base = strings.TrimSuffix(strings.TrimRight(u.String(), "/"), "/leads")
	prj, err := s.q.GetProject(ctx, dbgen.GetProjectParams{ID: project, TenantID: tenant})
	if err != nil {
		return src, err
	}
	if src.key, err = s.advertiserAPIKey(ctx, prj.AdvertiserID); err != nil {
		return src, errors.New("chưa có API key")
	}
	c := &src.camp
	err = s.pool.QueryRow(ctx, `SELECT id, tenant_id, project_id, name, slug, status, destination_url, attribution, eligibility, commission, starts_at, ends_at, conversion_cap, created_at, updated_at
FROM campaigns WHERE tenant_id = $1 AND project_id = $2 ORDER BY created_at LIMIT 1`, tenant, project).Scan(
		&c.ID, &c.TenantID, &c.ProjectID, &c.Name, &c.Slug, &c.Status, &c.DestinationUrl, &c.Attribution, &c.Eligibility, &c.Commission,
		&c.StartsAt, &c.EndsAt, &c.ConversionCap, &c.CreatedAt, &c.UpdatedAt)
	return src, err
}

// feolGet makes one call to the partner, at most one in flight across the app and deeplinkCallGap apart.
func feolGet(ctx context.Context, src deeplinkSource, path string) (map[string]any, int, error) {
	deeplinkCalls.Lock()
	defer deeplinkCalls.Unlock()
	if wait := deeplinkCallGap - time.Since(deeplinkCalls.prev); wait > 0 {
		select {
		case <-ctx.Done():
			return nil, 0, ctx.Err()
		case <-time.After(wait):
		}
	}
	defer func() { deeplinkCalls.prev = time.Now() }()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src.base+path, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "3RDVN-HUB FEOL/1.0")
	req.Header.Set("X-API-Key", src.key)
	client := &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, errDeeplinkStop
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 || resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusBadRequest {
		return nil, resp.StatusCode, errDeeplinkStop
	}
	var body map[string]any
	dec := json.NewDecoder(io.LimitReader(resp.Body, 8<<20))
	dec.UseNumber()
	if err := dec.Decode(&body); err != nil {
		return nil, resp.StatusCode, errors.New("partner answer is not JSON")
	}
	return body, resp.StatusCode, nil
}

// readLeadDetail reads one lead (§3) and records it like a pushed lead (status and every field). A 404 is noted so
// the lead is not asked for again.
func (s *Server) readLeadDetail(ctx context.Context, src deeplinkSource, conv uuid.UUID, leadID string) error {
	if _, err := strconv.ParseUint(leadID, 10, 64); err != nil {
		return nil
	}
	deeplinkCalls.Lock()
	if t, ok := deeplinkCalls.recent[conv]; ok && time.Since(t) < deeplinkRecentGap {
		deeplinkCalls.Unlock()
		return nil
	}
	deeplinkCalls.recent[conv] = time.Now()
	for k, t := range deeplinkCalls.recent {
		if time.Since(t) > time.Hour {
			delete(deeplinkCalls.recent, k)
		}
	}
	deeplinkCalls.Unlock()
	body, code, err := feolGet(ctx, src, "/leads/"+leadID)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	data, _ := body["data"].(map[string]any)
	if code != http.StatusOK || body["success"] != true || len(data) == 0 {
		return s.mergeDeeplinkParams(ctx, src.tenant, conv, map[string]string{"_detail_at": now, "_detail_error": strconv.Itoa(code)})
	}
	params := leadDetailParams(data)
	params["_detail_at"] = now
	out, err := s.ingestPostback(ctx, src.camp, params, `{"source":"feol lead detail","lead_id":`+leadID+`}`)
	if err != nil {
		return err
	}
	s.setLeadTime(ctx, src, params)
	if out.invalid || out.aerr != nil {
		// The order refused the change (e.g. a finished order): still keep the lead's fields for the report.
		return s.mergeDeeplinkParams(ctx, src.tenant, conv, params)
	}
	return nil
}

func (s *Server) mergeDeeplinkParams(ctx context.Context, tenant, conv uuid.UUID, params map[string]string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var meta string
	if err := tx.QueryRow(ctx, `SELECT metadata FROM conversions WHERE id = $1 AND tenant_id = $2 FOR UPDATE`, conv, tenant).Scan(&meta); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE conversions SET metadata = $3 WHERE id = $1 AND tenant_id = $2`, conv, tenant, mergeLeadParams(meta, params)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// listStatusKey: a lead-list status as kept in params._list_status. Leads FE has not given a status yet come with
// an empty one, which the report shows as "(trống)"; an empty value is not stored, so it is kept as "-".
func listStatusKey(v string) string {
	if v = strings.TrimSpace(v); v == "" || v == "(trống)" {
		return "-"
	}
	return v
}

// readDeeplinkRound: notifications first (§4), then the detail (§3) of every lead they name and of every lead not
// read yet.
func (s *Server) readDeeplinkRound(ctx context.Context, tenant, project uuid.UUID) (notes, details int, err error) {
	src, err := s.deeplinkSourceFor(ctx, tenant, project)
	if err != nil {
		return 0, 0, err
	}
	changed := map[string]bool{} // trans_id named by a notification
	fromList := 0
	defer func() {
		if fromList > 0 {
			s.log.Info("feol lead list", "project", project, "recorded", fromList)
		}
	}()
	for call := 0; call < deeplinkNotificationCalls; call++ {
		body, code, err := feolGet(ctx, src, "/notifications")
		if err != nil {
			return notes, details, err
		}
		items, _ := body["data"].([]any)
		if code != http.StatusOK || body["success"] != true || len(items) == 0 {
			break
		}
		for _, it := range items {
			obj, ok := it.(map[string]any)
			if !ok {
				continue
			}
			raw, _ := json.Marshal(obj)
			p := leadDetailParams(obj)
			deeplinkPayload(p)
			if _, err := s.ingestPostback(ctx, src.camp, p, string(raw)); err != nil {
				s.log.Warn("feol notification", "project", project, "err", err.Error())
				continue
			}
			notes++
			if p["trans_id"] != "" {
				changed[p["trans_id"]] = true
			}
		}
		if total, _ := strconv.Atoi(str(body["total"])); total <= len(items) {
			break
		}
	}
	// §2 the lead list, first page only (newest first, 100 rows), once a round (owner, 2026-10-05: new leads never
	// came, because HTFN notifies status changes only). New leads and leads whose status moved are recorded; the
	// others are left untouched.
	// Compared with the status the list itself showed last time (params._list_status), not the lead's current status:
	// the list and the lead detail word the status differently, so comparing with the current one re-read the same
	// ~33 leads every round (owner, 2026-10-11: "FE lead về đúng chậm").
	known := map[string]string{} // trans_id → status the list showed last time
	if rs, err := s.pool.Query(ctx, `SELECT external_order_id, COALESCE(metadata::jsonb #>> '{params,_list_status}', metadata::jsonb #>> '{params,status}', '') FROM conversions WHERE tenant_id = $1 AND campaign_id = $2`, tenant, src.camp.ID); err == nil {
		for rs.Next() {
			var order, st string
			if rs.Scan(&order, &st) == nil {
				known[order] = listStatusKey(st)
			}
		}
		rs.Close()
	}
	body, code, err := feolGet(ctx, src, "/leads?page=1&per_page=100")
	if err != nil {
		return notes, details, err
	}
	if items, _ := body["data"].([]any); code == http.StatusOK && body["success"] == true {
		for _, it := range items {
			obj, ok := it.(map[string]any)
			if !ok {
				continue
			}
			p := leadDetailParams(obj)
			if st, seen := known[p["trans_id"]]; p["trans_id"] == "" || (seen && st == listStatusKey(p["status"])) {
				continue
			}
			p["_list_status"] = listStatusKey(p["status"])
			out, err := s.ingestPostback(ctx, src.camp, p, `{"source":"feol lead list","trans_id":"`+p["trans_id"]+`"}`)
			if err != nil {
				s.log.Warn("feol lead list", "project", project, "err", err.Error())
				continue
			}
			if out.aerr != nil { // refused (e.g. an approved order's amount changed): remember the list status anyway
				_, _ = s.pool.Exec(ctx, `UPDATE conversions SET metadata = jsonb_set(metadata::jsonb, '{params,_list_status}', to_jsonb($4::text), true)::text
WHERE tenant_id = $1 AND campaign_id = $2 AND external_order_id = $3 AND jsonb_typeof(metadata::jsonb -> 'params') = 'object'`, tenant, src.camp.ID, p["trans_id"], p["_list_status"])
				continue
			}
			if out.invalid {
				// e.g. the list still shows an older status than the lead already has: remember it so the same lead
				// is not read again every minute.
				_, _ = s.pool.Exec(ctx, `UPDATE conversions SET metadata = jsonb_set(metadata::jsonb, '{params,_list_status}', to_jsonb($4::text), true)::text
WHERE tenant_id = $1 AND campaign_id = $2 AND external_order_id = $3 AND jsonb_typeof(metadata::jsonb -> 'params') = 'object'`, tenant, src.camp.ID, p["trans_id"], p["_list_status"])
				s.log.Warn("feol lead list refused", "trans_id", p["trans_id"], "status", p["status"], "eligibility", p["eligibility"],
					"offer_amt", p["offer_amt"], "topup_amt", p["topup_amt"], "cash_amt", p["cash_amt"])
				continue
			}
			s.setLeadTime(ctx, src, p)
			notes++
			fromList++
			if _, seen := known[p["trans_id"]]; seen {
				changed[p["trans_id"]] = true
			}
		}
	}
	rows, err := s.pool.Query(ctx, `SELECT id, external_order_id, COALESCE(metadata::jsonb #>> '{params,id}', ''), COALESCE(metadata::jsonb #> '{params}' ? '_detail_at', false)
FROM conversions WHERE tenant_id = $1 AND campaign_id = $2 ORDER BY created_at DESC`, tenant, src.camp.ID)
	if err != nil {
		return notes, details, err
	}
	type lead struct {
		conv uuid.UUID
		id   string
	}
	var todo []lead
	for rows.Next() {
		var conv uuid.UUID
		var order, id string
		var read bool
		if rows.Scan(&conv, &order, &id, &read) == nil && id != "" && (!read || changed[order]) {
			todo = append(todo, lead{conv, id})
		}
	}
	rows.Close()
	for i, l := range todo {
		if i >= deeplinkDetailPerRound {
			break
		}
		if err := s.readLeadDetail(ctx, src, l.conv, l.id); err != nil {
			return notes, details, err
		}
		details++
	}
	return notes, details, nil
}

// RunDeeplinkLoop reads the Lead FE Credit partners 5 minutes after each round ends, first 2 minutes after start.
func (s *Server) RunDeeplinkLoop(ctx context.Context) {
	wait := 2 * time.Minute
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		// owner, 2026-10-09: too slow at 30 minutes; 2026-10-11: still slow at 5. A round is now two calls (unread
		// notifications, the newest lead list) plus the leads that really changed, so once a minute is light.
		wait = time.Minute
		rows, err := s.pool.Query(ctx, `SELECT DISTINCT tenant_id FROM campaigns`)
		if err != nil {
			continue
		}
		var tenants []uuid.UUID
		for rows.Next() {
			var t uuid.UUID
			if rows.Scan(&t) == nil {
				tenants = append(tenants, t)
			}
		}
		rows.Close()
		type job struct{ tenant, project uuid.UUID }
		var jobs []job
		for _, t := range tenants {
			for p := range s.deeplinkProjects(ctx, t) {
				jobs = append(jobs, job{t, p})
			}
		}
		for _, j := range jobs {
			jctx, cancel := context.WithTimeout(ctx, 25*time.Minute)
			notes, details, err := s.readDeeplinkRound(jctx, j.tenant, j.project)
			if n := s.assignByMemberCode(jctx, j.tenant); n > 0 {
				s.log.Info("orders assigned by member code", "orders", n)
			}
			// A lead often turns "PL Disbursed" before FE gives its offer_amt / topup_amt: the order is approved at
			// 0 đ and the later amount is refused as a change to an approved order (owner, 2026-10-16: "giải ngân mà
			// hoa hồng k ghi nhận"). Orders still at 0 đ take the amount now (topup_amt if above 0, else
			// offer_amt) and their campaign is repriced, every round instead of only at start-up.
			s.fillZeroSales(jctx, j.tenant)
			cancel()
			if err != nil {
				s.log.Warn("feol round", "project", j.project, "notifications", notes, "details", details, "err", err.Error())
			} else {
				s.log.Info("feol round", "project", j.project, "notifications", notes, "details", details)
			}
		}
	}
}

// setLeadTime dates the order by when the lead was made at FE (its created_at), not when HUB read it, so the
// report lists the newest leads first (owner, 2026-10-05: "ngày gần nhất nó chìm nghỉm").
func (s *Server) setLeadTime(ctx context.Context, src deeplinkSource, p map[string]string) {
	at, err := time.Parse(time.RFC3339, strings.TrimSpace(p["created_at"]))
	if err != nil || p["trans_id"] == "" {
		return
	}
	_, _ = s.pool.Exec(ctx, `UPDATE conversions SET created_at = $4 WHERE tenant_id = $1 AND campaign_id = $2 AND external_order_id = $3 AND created_at <> $4`,
		src.tenant, src.camp.ID, p["trans_id"], at.UTC())
}
