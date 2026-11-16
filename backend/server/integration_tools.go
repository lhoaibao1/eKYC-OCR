package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Tích hợp (owner, 2026-10-19: "hệ thống bên t lại k có test api cho đối tác cũng như tài liệu … không thấy công cụ
// này kia"): one place to see how every project receives its orders, try a partner's API without importing, run a
// postback without recording it, and hand the partner its own integration document (frontend /integration/*).

// ---- GET /order-sources: every project, how its orders arrive and whether that works ----

type integrationRow struct {
	ProjectID     string `json:"project_id"`
	Project       string `json:"project"`
	Advertiser    string `json:"advertiser"`
	Partner       string `json:"partner,omitempty"`
	CampaignID    string `json:"campaign_id,omitempty"`
	Campaign      string `json:"campaign,omitempty"`
	Code          string `json:"code,omitempty"`
	CampaignOn    bool   `json:"campaign_on"`
	ConfigFile    string `json:"config_file,omitempty"`
	PostbackLink  bool   `json:"postback_link"`                 // a postback link exists (the partner can push)
	PostbackOK7d  int    `json:"postback_ok_7d"`                // accepted postbacks, last 7 days
	PostbackErr7d int    `json:"postback_err_7d"`               // refused / unreadable, last 7 days
	PostbackTest  int    `json:"postback_test_7d"`              // the partner's "test" button, last 7 days
	PostbackLast  string `json:"postback_last_at,omitempty"`    // last postback of any kind
	PostbackError string `json:"postback_last_error,omitempty"` // the newest refusal's reason
	SyncSource    string `json:"sync_source,omitempty"`         // accesstrade | json | "" (no API)
	SyncOn        bool   `json:"sync_on"`
	SyncLastRun   string `json:"sync_last_run,omitempty"`
	SyncNote      string `json:"sync_note,omitempty"`
	Orders24h     int    `json:"orders_24h"`
	Orders7d      int    `json:"orders_7d"`
	LastOrder     string `json:"last_order_at,omitempty"`
}

func (s *Server) integrationsOverview(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "projects", "projects.manage") || !s.tenantWide(w, r) {
		return
	}
	ctx := r.Context()
	tenant, _ := platformhttp.TenantID(ctx)
	rows, err := s.pool.Query(ctx, `
SELECT p.id, p.name, coalesce(a.name, ''), c.id, coalesce(c.name, ''), coalesce(c.slug, ''), coalesce(c.status, '')
FROM projects p
LEFT JOIN advertisers a ON a.id = p.advertiser_id
LEFT JOIN campaigns c ON c.project_id = p.id AND c.tenant_id = p.tenant_id
WHERE p.tenant_id = $1
ORDER BY p.name`, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := []integrationRow{}
	index := map[uuid.UUID]int{} // campaign → row
	for rows.Next() {
		var project uuid.UUID
		var camp pgtype.UUID
		var x integrationRow
		var status string
		if err := rows.Scan(&project, &x.Project, &x.Advertiser, &camp, &x.Campaign, &x.Code, &status); err != nil {
			rows.Close()
			writeInternal(w, r, err)
			return
		}
		x.ProjectID = project.String()
		x.CampaignOn = status == "active"
		if camp.Valid {
			x.CampaignID = uuid.UUID(camp.Bytes).String()
			index[uuid.UUID(camp.Bytes)] = len(out)
		}
		out = append(out, x)
	}
	rows.Close()
	ev, err := s.pool.Query(ctx, `
SELECT campaign_id,
  count(*) FILTER (WHERE result = 'accepted'),
  count(*) FILTER (WHERE result NOT IN ('accepted', 'test')),
  count(*) FILTER (WHERE result = 'test'),
  max(created_at),
  coalesce((array_agg(error ORDER BY created_at DESC) FILTER (WHERE result NOT IN ('accepted', 'test')))[1], '')
FROM postback_events WHERE tenant_id = $1 AND created_at > now() - interval '7 days' GROUP BY campaign_id`, tenant)
	if err == nil {
		for ev.Next() {
			var camp uuid.UUID
			var ok, bad, test int
			var last time.Time
			var lastErr string
			if ev.Scan(&camp, &ok, &bad, &test, &last, &lastErr) == nil {
				if i, found := index[camp]; found {
					out[i].PostbackOK7d, out[i].PostbackErr7d, out[i].PostbackTest = ok, bad, test
					out[i].PostbackLast, out[i].PostbackError = last.UTC().Format(time.RFC3339), trim(lastErr, 200)
				}
			}
		}
		ev.Close()
	}
	or, err := s.pool.Query(ctx, `
SELECT campaign_id, count(*) FILTER (WHERE created_at > now() - interval '1 day'), count(*) FILTER (WHERE created_at > now() - interval '7 days'), max(created_at)
FROM conversions WHERE tenant_id = $1 GROUP BY campaign_id`, tenant)
	if err == nil {
		for or.Next() {
			var camp uuid.UUID
			var day, week int
			var last time.Time
			if or.Scan(&camp, &day, &week, &last) == nil {
				if i, found := index[camp]; found {
					out[i].Orders24h, out[i].Orders7d, out[i].LastOrder = day, week, last.UTC().Format(time.RFC3339)
				}
			}
		}
		or.Close()
	}
	for i := range out {
		project := uuid.MustParse(out[i].ProjectID)
		cfg, _ := s.partnerSyncView(ctx, tenant, project)
		out[i].Partner = s.projectPartner(ctx, tenant, project)
		if cfg.Source == "json" || cfg.Source == "accesstrade" || (cfg.Source == "" && cfg.Merchant != "") {
			out[i].SyncSource = cfg.Source
			if out[i].SyncSource == "" {
				out[i].SyncSource = "accesstrade"
			}
		}
		out[i].SyncOn, out[i].SyncLastRun, out[i].SyncNote = cfg.Enabled, cfg.LastRun, cfg.LastNote
		if f := s.projectConfigOK(ctx, tenant, project); f != nil {
			out[i].ConfigFile = f.Code + ".json"
		}
		if out[i].CampaignID != "" {
			out[i].PostbackLink = s.keptPostbackToken(ctx, tenant, uuid.MustParse(out[i].CampaignID)) != ""
		}
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

// ---- POST /projects/{id}/sync/test {days}: read the partner's API, import nothing ----

type syncTestRow struct {
	Time       string `json:"time,omitempty"`
	OrderID    string `json:"order_id"`
	RawStatus  string `json:"raw_status"`
	Status     string `json:"status"`
	Sale       int64  `json:"sale"`
	Payout     int64  `json:"payout"`
	MemberCode string `json:"member_code,omitempty"`
	Member     string `json:"member,omitempty"`
	Outcome    string `json:"outcome"` // new | change | same | locked | error
	Note       string `json:"note,omitempty"`
}

type syncTestResult struct {
	Source    string         `json:"source"`
	Endpoint  string         `json:"endpoint"`
	From      string         `json:"from"`
	To        string         `json:"to"`
	Ms        int64          `json:"ms"`
	Error     string         `json:"error,omitempty"`
	Fetched   int            `json:"fetched"`
	Statuses  map[string]int `json:"statuses"` // HUB status → orders
	Unmapped  []string       `json:"unmapped"` // partner statuses the project's map does not know yet
	New       int            `json:"new"`      // not in HUB yet
	Changed   int            `json:"changed"`  // in HUB with another status / amount
	Same      int            `json:"same"`     // in HUB, nothing to change
	Matched   int            `json:"matched"`  // a member was found
	Unknown   []string       `json:"unknown"`  // member codes the partner sent that match no member (up to 20)
	NoCode    int            `json:"no_code"`  // orders that carry no member code
	Rows      []syncTestRow  `json:"rows"`     // newest first, up to 30
	SyncOn    bool           `json:"sync_on"`
	LastRun   string         `json:"last_run,omitempty"`
	LastNote  string         `json:"last_note,omitempty"`
	MemberSub string         `json:"member_sub,omitempty"`
}

func (s *Server) testPartnerSync(w http.ResponseWriter, r *http.Request) {
	if uatOffline(w, r) { // owner, 2026-11-13: UAT never calls a partner with the real keys
		return
	}
	tenant, id, ok := s.syncProjectFor(w, r)
	if !ok {
		return
	}
	var body struct {
		Days int `json:"days"`
	}
	_ = platformhttp.Decode(r, &body)
	if body.Days < 1 {
		body.Days = 2
	}
	if body.Days > 7 {
		body.Days = 7
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 3*time.Minute)
	defer cancel()
	res, err := s.partnerSyncTest(ctx, tenant, id, body.Days)
	if err != nil {
		badRequest(w, r, err.Error())
		return
	}
	platformhttp.WriteData(w, http.StatusOK, res)
}

// partnerSyncTest reads the partner like the sync does (same key, same config, same status map) and tells, order by
// order, what the sync would do — without writing anything: no orders, no new statuses in the map, no last-run note.
func (s *Server) partnerSyncTest(ctx context.Context, tenant, project uuid.UUID, days int) (syncTestResult, error) {
	cfg, profile := s.partnerSyncView(ctx, tenant, project)
	res := syncTestResult{Statuses: map[string]int{}, Unmapped: []string{}, Unknown: []string{}, Rows: []syncTestRow{},
		SyncOn: cfg.Enabled, LastRun: cfg.LastRun, LastNote: cfg.LastNote, MemberSub: cfg.MemberSub}
	source := cfg.Source
	if source == "" && cfg.Merchant != "" {
		source = "accesstrade"
	}
	if source != "accesstrade" && source != "json" {
		return res, errors.New("Dự án này không lấy đơn qua API của đối tác (chỉ nhận postback)")
	}
	res.Source = source
	prj, err := s.q.GetProject(ctx, dbgen.GetProjectParams{ID: project, TenantID: tenant})
	if err != nil {
		return res, errors.New("project not found")
	}
	var campID uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT id FROM campaigns WHERE tenant_id = $1 AND project_id = $2 ORDER BY created_at LIMIT 1`, tenant, project).Scan(&campID); err != nil {
		return res, errors.New("Dự án chưa có chiến dịch")
	}
	key, err := s.advertiserAPIKey(ctx, prj.AdvertiserID)
	if err != nil {
		return res, errors.New("Nhà quảng cáo chưa có API key (Nhà quảng cáo → Kết nối)")
	}
	until := time.Now()
	since := until.AddDate(0, 0, -days)
	res.From, res.To = since.UTC().Format(time.RFC3339), until.UTC().Format(time.RFC3339)
	start := time.Now()
	var txs []atTransaction
	raw := map[string]string{} // order id → the partner's own status word
	if source == "accesstrade" {
		res.Endpoint = profile.APIURL + " · merchant " + cfg.Merchant
		endpoint, perr := url.Parse(profile.APIURL)
		if cfg.Merchant == "" {
			err = errors.New("Chưa có mã merchant ACCESSTRADE trong cấu hình")
		} else if perr != nil || endpoint.Scheme != "https" || !strings.EqualFold(endpoint.Hostname(), "api.accesstrade.vn") {
			err = errors.New("Nguồn ACCESSTRADE cần kết nối api.accesstrade.vn")
		} else {
			txs, err = fetchAccesstrade(ctx, key, cfg.Merchant, since, until)
		}
		if err == nil {
			for _, t := range txs {
				label := map[string]string{"0": "Chờ xử lý", "1": "Chấp nhận — chờ đối soát", "2": "Từ chối"}[str(t["status"])]
				if str(t["is_confirmed"]) == "1" {
					label += " · đã đối soát"
				}
				raw[str(t["conversion_id"])] = label
			}
			applyProjectStatuses(txs, s.projectStatuses(ctx, tenant, project).Map, s.statusBases(ctx, tenant))
		}
	} else {
		res.Endpoint = strings.TrimRight(profile.APIURL, "/") + cfg.API.Endpoint
		if err = validateGenericSync(cfg.API, true); err == nil {
			psm := s.projectStatuses(ctx, tenant, project)
			api := cfg.API
			api.Bases = s.statusBases(ctx, tenant)
			api.StatusMap, api.GroupField = map[string]string{}, psm.GroupField
			for k, v := range psm.Map { // a copy: the test never adds to the project's map
				api.StatusMap[k] = v
			}
			cfg.API = api
			var rows []map[string]any
			rows, err = fetchGenericSync(ctx, nil, profile, key, cfg, since, until)
			if err == nil {
				for _, row := range rows {
					label, _ := statusKeys(row, api)
					raw[str(jsonPath(row, api.OrderField))] = label
				}
				added := map[string]string{}
				txs, err = normalizeGenericRowsWith(rows, api, added)
				for k := range added {
					res.Unmapped = append(res.Unmapped, k)
				}
				sort.Strings(res.Unmapped)
			}
		}
	}
	res.Ms = time.Since(start).Milliseconds()
	if err != nil {
		res.Error = err.Error()
		return res, nil
	}
	txs = onlyRows(txs, cfg)
	res.Fetched = len(txs)
	codes, err := s.memberCodePublishers(ctx, tenant)
	if err != nil {
		return res, err
	}
	names := map[uuid.UUID]string{}
	if pr, err := s.pool.Query(ctx, `SELECT id, name FROM publishers WHERE tenant_id = $1`, tenant); err == nil {
		for pr.Next() {
			var id uuid.UUID
			var name string
			if pr.Scan(&id, &name) == nil {
				names[id] = name
			}
		}
		pr.Close()
	}
	unknown := map[string]bool{}
	for _, t := range txs {
		row := s.planTransaction(ctx, tenant, campID, cfg, t, codes)
		if source == "accesstrade" {
			row.RawStatus = raw[str(t["conversion_id"])]
		} else {
			row.RawStatus = raw[str(t["transaction_id"])]
		}
		if row.Member != "" {
			res.Matched++
			if id, err := uuid.Parse(row.Member); err == nil {
				row.Member = names[id]
			}
		} else if row.MemberCode == "" {
			res.NoCode++
		} else if !unknown[row.MemberCode] && len(unknown) < 20 {
			unknown[row.MemberCode] = true
			res.Unknown = append(res.Unknown, row.MemberCode)
		}
		res.Statuses[row.Status]++
		switch row.Outcome {
		case "new":
			res.New++
		case "change":
			res.Changed++
		case "same":
			res.Same++
		}
		res.Rows = append(res.Rows, row)
	}
	sort.SliceStable(res.Rows, func(i, j int) bool { return res.Rows[i].Time > res.Rows[j].Time })
	if len(res.Rows) > 30 {
		res.Rows = res.Rows[:30]
	}
	return res, nil
}

// planTransaction: what importTransaction would do with one partner order, read-only — the same order id, status,
// amounts and member matching, compared with what HUB has.
func (s *Server) planTransaction(ctx context.Context, tenant, campID uuid.UUID, cfg partnerSyncConfig, t atTransaction, codes map[string]uuid.UUID) syncTestRow {
	params := flatParams(t)
	if original, ok := t["_params"].(map[string]string); ok {
		params = map[string]string{}
		for k, v := range original {
			params[k] = v
		}
	}
	applyRewrites(params, cfg.Rewrites)
	row := syncTestRow{OrderID: str(t["transaction_id"]), MemberCode: params[cfg.MemberSub], Outcome: "error"}
	if tt := partnerTransactionTime(t); tt != nil {
		row.Time = tt.UTC().Format(time.RFC3339)
	}
	if row.OrderID == "" {
		row.OrderID = params["id"]
	}
	if cfg.Source != "json" && params["conversion_id"] != "" {
		row.OrderID = "at:" + params["conversion_id"]
		var previous string
		if s.pool.QueryRow(ctx, `SELECT external_order_id FROM conversions WHERE tenant_id=$1 AND campaign_id=$2 AND metadata::jsonb #>> '{params,conversion_id}'=$3`, tenant, campID, params["conversion_id"]).Scan(&previous) == nil {
			row.OrderID = previous
		}
	}
	status, err := atTransactionStatus(t)
	if err != nil {
		row.Note = err.Error()
		return row
	}
	row.Status = status
	if row.Sale, err = partnerAmount(t["transaction_value"]); err != nil {
		row.Note = err.Error()
		return row
	}
	if row.Payout, err = partnerAmount(t["commission"]); err != nil {
		row.Note = err.Error()
		return row
	}
	pub, _ := cfg.memberFor(params[cfg.MemberSub], codes)
	clickID := s.clickIDIn(ctx, tenant, campID, params, cfg.ClickSub)
	if clickID != "" {
		var p pgtype.UUID
		if s.pool.QueryRow(ctx, `SELECT publisher_id FROM clicks WHERE tenant_id = $1 AND public_id = $2`, tenant, clickID).Scan(&p) == nil && p.Valid {
			pub = uuid.UUID(p.Bytes)
		}
		if row.MemberCode == "" {
			row.MemberCode = clickID
		}
	}
	if pub == uuid.Nil && clickID == "" {
		pub = s.memberByClickTime(ctx, tenant, campID, params["click_time"])
	}
	if pub == uuid.Nil && clickID == "" { // same as the sync (partner_sync.go memberByVisit)
		pub = s.memberByVisit(ctx, tenant, campID, params["visit_time"], params["visit_ip"])
	}
	if row.OrderID == "" {
		row.Note = "Đơn không có mã"
		return row
	}
	existing, err := s.q.GetConversionByOrder(ctx, dbgen.GetConversionByOrderParams{TenantID: tenant, CampaignID: campID, ExternalOrderID: row.OrderID})
	switch {
	case isNotFound(err):
		row.Outcome = "new"
	case err != nil:
		row.Note = err.Error()
		return row
	default:
		if existing.PublisherID.Valid {
			stored := uuid.UUID(existing.PublisherID.Bytes)
			if pub != uuid.Nil && stored != pub {
				row.Note = "Thành viên khác với đơn đã ghi"
			}
			pub = stored
		}
		switch {
		case existing.Status == status && existing.SaleAmount == row.Sale:
			row.Outcome = "same"
		case existing.Status == "paid" || ((existing.Status == "rejected" || existing.Status == "cancelled") && status != existing.Status):
			row.Outcome, row.Note = "locked", "Đơn đã chốt ("+existing.Status+") mà đối tác đổi thành "+status+": cần kiểm tra đối soát"
		default:
			row.Outcome = "change"
			if existing.Status != status {
				row.Note = existing.Status + " → " + status
			} else {
				row.Note = "đổi giá trị đơn"
			}
		}
	}
	if pub != uuid.Nil {
		row.Member = pub.String()
	}
	return row
}

// ---- POST /campaigns/{id}/postback-test {params}: a real postback run, rolled back ----

func (s *Server) testPostback(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "postback", "postback.manage") || !s.tenantWide(w, r) {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx := r.Context()
	tenant, _ := platformhttp.TenantID(ctx)
	c, err := s.q.GetCampaign(ctx, dbgen.GetCampaignParams{ID: id, TenantID: tenant})
	if isNotFound(err) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "campaign not found")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	var body struct {
		Params map[string]string `json:"params"`
	}
	if platformhttp.Decode(r, &body) != nil || len(body.Params) == 0 || len(body.Params) > 100 {
		badRequest(w, r, "Nhập ít nhất một tham số postback")
		return
	}
	payload := map[string]string{}
	for k, v := range body.Params {
		if k = strings.TrimSpace(k); k != "" {
			payload[k] = strings.TrimSpace(v)
		}
	}
	camp := dbgen.GetCampaignByTokenHashRow(c)
	if s.deeplinkProjects(ctx, tenant)[camp.ProjectID] {
		deeplinkPayload(payload)
	}
	raw, _ := json.Marshal(payload)
	// What HUB has for this order before the run (the run itself is rolled back).
	out, err := s.ingestPostback(withDryRun(ctx), camp, payload, string(raw))
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	res := map[string]any{"http_status": http.StatusOK, "recorded": false}
	n := out.norm
	order := map[string]any{"external_order_id": n.ExternalOrderID, "status": n.Status, "sale_amount": n.SaleAmount, "click_id": n.ClickID}
	if n.AdvertiserPayout != nil {
		order["advertiser_payout"] = *n.AdvertiserPayout
	}
	if n.Params != nil && n.Params["_biz_status"] != "" {
		order["biz_status"] = n.Params["_biz_status"]
	}
	pub := n.PublisherID
	if n.ClickID != "" {
		var p pgtype.UUID
		if s.pool.QueryRow(ctx, `SELECT publisher_id FROM clicks WHERE tenant_id = $1 AND public_id = $2 AND campaign_id = $3`, tenant, n.ClickID, id).Scan(&p) == nil {
			order["click_found"] = true
			if p.Valid {
				pub = uuid.UUID(p.Bytes).String()
			}
		} else {
			order["click_found"] = false
		}
	}
	if pid, err := uuid.Parse(pub); err == nil {
		var name string
		if s.pool.QueryRow(ctx, `SELECT name FROM publishers WHERE tenant_id = $1 AND id = $2`, tenant, pid).Scan(&name) == nil {
			order["member"] = name
		}
	}
	if n.ExternalOrderID != "" {
		if ex, err := s.q.GetConversionByOrder(ctx, dbgen.GetConversionByOrderParams{TenantID: tenant, CampaignID: id, ExternalOrderID: n.ExternalOrderID}); err == nil {
			res["existing"] = map[string]any{"status": ex.Status, "sale_amount": ex.SaleAmount, "publisher_commission": ex.PublisherCommission, "created_at": ex.CreatedAt.Time.UTC()}
		}
	}
	res["order"] = order
	switch {
	case out.sync:
		res["outcome"], res["message"] = "sync", out.msg
	case out.test:
		res["outcome"], res["message"] = "test", out.msg
	case out.invalid:
		res["outcome"], res["http_status"], res["message"] = "invalid", http.StatusBadRequest, out.msg
		if out.msg == "" {
			res["message"] = "Postback thiếu mã đơn hoặc trạng thái không đọc được"
		}
	case out.aerr != nil:
		res["outcome"], res["http_status"], res["message"] = "refused", out.status, out.aerr.Error()
	default:
		res["outcome"] = "created"
		if res["existing"] != nil {
			res["outcome"] = "updated"
			if idem, _ := out.result["idempotent"].(bool); idem {
				res["outcome"] = "unchanged"
			}
		}
		res["publisher_commission"] = out.result["publisher_commission"]
	}
	platformhttp.WriteData(w, http.StatusOK, res)
}

// SyncTest: bin/api sync-test — the "Test API" button from the command line, printing only the summary (counts,
// statuses, unknown member codes; no customer data).
func (s *Server) SyncTest(ctx context.Context, tenantSlug, code string, days int) (string, error) {
	var tenant, project uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT t.id, c.project_id FROM campaigns c JOIN tenants t ON t.id = c.tenant_id WHERE t.slug = $1 AND upper(c.slug) = upper($2)`, tenantSlug, code).Scan(&tenant, &project); err != nil {
		return "", errors.New("campaign not found")
	}
	if days < 1 || days > 7 {
		days = 2
	}
	res, err := s.partnerSyncTest(ctx, tenant, project, days)
	if err != nil {
		return "", err
	}
	res.Rows = nil
	b, _ := json.MarshalIndent(res, "", "  ")
	return string(b) + "\n", nil
}
