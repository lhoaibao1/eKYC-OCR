package server

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Nhập báo cáo — its own tab in the Đối soát app (owner, 2026-11-20: "import report kiểu đó lên là thua … khi import
// lên là nó là file raw có full các trường như link … click id này kia thì sao? sub/var? … Thêm 1 tab riêng trong Bi
// là import"). The partner's own report file (.xlsx / .csv, every column as they export it) goes through the very path
// the API sync uses (importTransaction): the sale from HUB's click id or the member code in the mapped sub/var column
// (else the click time), statuses through the project's status map, an order already in is updated (value, status),
// not added twice, every column is kept as the order's partner parameters, and Partner postbacks follow as for API
// orders. Steps: inspect (columns, suggested map, status values) → check (?commit=0) → import (?commit=1). The column
// map is remembered per project.

const reportImportMaxRows = 5000

// reportImportMap: which file column fills what (column keys as reportColumns gives them).
type reportImportMap struct {
	Order     string            `json:"order"`
	Status    string            `json:"status"`
	Sale      string            `json:"sale"`
	Payout    string            `json:"payout"`
	Time      string            `json:"time"`
	Click     string            `json:"click"`      // HUB click id ("" = search every column)
	Member    string            `json:"member"`     // the sub / var carrying the member code
	ClickTime string            `json:"click_time"` // when the customer clicked (finds the sale's click)
	VisitIP   string            `json:"visit_ip"`
	Lead      map[string]string `json:"lead"`     // report field key → column
	Statuses  map[string]string `json:"statuses"` // file status value → unit status
}

func reportImportSetting(project uuid.UUID) string { return "report_import_map:" + project.String() }

var reportKeyRe = regexp.MustCompile(`[^a-z0-9]+`)

// reportColumnKey: a column name as a parameter key ("Thời gian click" → "thoi_gian_click").
func reportColumnKey(name string) string {
	return strings.Trim(reportKeyRe.ReplaceAllString(strings.ToLower(asciiFold(name)), "_"), "_")
}

type reportColumn struct {
	Key     string   `json:"key"`
	Name    string   `json:"name"`
	Samples []string `json:"samples"`
}

// readReportFile: the header and the rows of an .xlsx (first sheet) or .csv, cells as text; Excel date-times as
// "YYYY-MM-DD HH:MM:SS" (Vietnam time).
func readReportFile(name string, data []byte) ([]reportColumn, []map[string]string, error) {
	var grid [][]string
	if strings.HasSuffix(strings.ToLower(name), ".csv") {
		data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
		sep := ','
		if first, _, _ := bytes.Cut(data, []byte("\n")); bytes.Count(first, []byte(";")) > bytes.Count(first, []byte(",")) {
			sep = ';'
		}
		rd := csv.NewReader(bytes.NewReader(data))
		rd.Comma, rd.FieldsPerRecord, rd.LazyQuotes = sep, -1, true
		all, err := rd.ReadAll()
		if err != nil {
			return nil, nil, errors.New("không đọc được file CSV")
		}
		grid = all
	} else {
		sheet, err := readXLSX(data, "")
		if err != nil {
			return nil, nil, err
		}
		width := 0
		for _, row := range sheet {
			for i := range row {
				width = max(width, i+1)
			}
		}
		for _, row := range sheet {
			line := make([]string, width)
			for i, v := range row {
				line[i] = v.Text
				if v.IsNum && v.Num > 20000 && v.Num < 80000 && v.Num != math.Trunc(v.Num) { // an Excel date-time
					days := math.Floor(v.Num)
					secs := math.Round((v.Num - days) * 86400)
					line[i] = time.Date(1899, 12, 30, 0, 0, 0, 0, vnZone).AddDate(0, 0, int(days)).Add(time.Duration(secs) * time.Second).Format("2006-01-02 15:04:05")
				} else if v.IsNum && v.Num == math.Trunc(v.Num) && math.Abs(v.Num) < 1e15 {
					line[i] = fmt.Sprintf("%.0f", v.Num)
				}
			}
			grid = append(grid, line)
		}
	}
	if len(grid) < 2 {
		return nil, nil, errors.New("file chưa có dòng nào (dòng đầu là tên cột)")
	}
	cols := []reportColumn{}
	keys := map[int]string{}
	used := map[string]int{}
	for i, name := range grid[0] {
		name = strings.TrimSpace(name)
		k := reportColumnKey(name)
		if k == "" {
			continue
		}
		if used[k]++; used[k] > 1 {
			k = fmt.Sprintf("%s_%d", k, used[k])
		}
		keys[i] = k
		cols = append(cols, reportColumn{Key: k, Name: name})
	}
	var rows []map[string]string
	for _, line := range grid[1:] {
		row := map[string]string{}
		for i, v := range line {
			if k, ok := keys[i]; ok {
				if v = strings.TrimSpace(v); v != "" {
					row[k] = v
				}
			}
		}
		if len(row) > 0 {
			rows = append(rows, row)
		}
	}
	for ci := range cols {
		seen := map[string]bool{}
		for _, row := range rows {
			if v := row[cols[ci].Key]; v != "" && !seen[v] {
				seen[v] = true
				cols[ci].Samples = append(cols[ci].Samples, trim(v, 60))
				if len(cols[ci].Samples) == 3 {
					break
				}
			}
		}
	}
	return cols, rows, nil
}

// reportTime: a date-time cell as "YYYY-MM-DD HH:MM:SS" (Vietnam time), "" when it is not one.
func reportTime(v string) string {
	v = strings.TrimSpace(v)
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02T15:04:05", "02/01/2006 15:04:05", "2/1/2006 15:04:05", "02/01/2006 15:04", "2006-01-02 15:04", "02/01/2006", "2006-01-02", "02-01-2006 15:04:05"} {
		if t, err := time.ParseInLocation(layout, v, vnZone); err == nil {
			return t.Format("2006-01-02 15:04:05")
		}
	}
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t.In(vnZone).Format("2006-01-02 15:04:05")
	}
	return ""
}

// suggestReportMap: a first map from the column names and the project's API sync settings (member / click subs).
func suggestReportMap(cols []reportColumn, sync partnerSyncConfig, fields []leadField) reportImportMap {
	m := reportImportMap{Lead: map[string]string{}, Statuses: map[string]string{}}
	has := map[string]bool{}
	for _, c := range cols {
		has[c.Key] = true
	}
	pick := func(cands ...string) string {
		for _, c := range cands {
			if has[c] {
				return c
			}
		}
		return ""
	}
	m.Order = pick("conversion_id", "ma_chuyen_doi", "ma_don", "ma_don_hang", "order_id", "transaction_id", "id")
	m.Status = pick("status", "trang_thai", "trang_thai_don", "partner_status")
	m.Sale = pick("sale_value", "transaction_value", "gia_tri_don", "gia_tri", "so_tien_giai_ngan", "amount")
	m.Payout = pick("commission", "hoa_hong", "total_revenue", "payout", "revenue")
	m.Time = pick("transaction_time", "thoi_gian_phat_sinh", "thoi_gian", "postback_time", "created_at", "ngay")
	m.ClickTime = pick("click_time", "thoi_gian_click", "visit_time")
	m.VisitIP = pick("visit_ip", "ip")
	m.Member = pick(reportColumnKey(sync.MemberSub), "sub1", "sub_id", "aff_sub", "var3")
	m.Click = pick(reportColumnKey(sync.ClickSub))
	for _, f := range fields {
		if c := pick(f.Key, reportColumnKey(f.Label)); c != "" {
			m.Lead[f.Key] = c
		}
	}
	return m
}

func (s *Server) reportImportFile(w http.ResponseWriter, r *http.Request) (string, []reportColumn, []map[string]string, bool) {
	if !s.featureGate(w, r, "doi_soat") {
		return "", nil, nil, false
	}
	if !s.canManualCase(r) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "chỉ admin nhập báo cáo")
		return "", nil, nil, false
	}
	if err := r.ParseMultipartForm(30 << 20); err != nil {
		badRequest(w, r, "file quá lớn hoặc không đọc được")
		return "", nil, nil, false
	}
	file, head, err := r.FormFile("file")
	if err != nil {
		badRequest(w, r, "chưa chọn file")
		return "", nil, nil, false
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 30<<20))
	if err != nil {
		badRequest(w, r, "không đọc được file")
		return "", nil, nil, false
	}
	cols, rows, err := readReportFile(head.Filename, data)
	if err != nil {
		badRequest(w, r, err.Error())
		return "", nil, nil, false
	}
	if len(rows) > reportImportMaxRows {
		badRequest(w, r, fmt.Sprintf("tối đa %d dòng mỗi file", reportImportMaxRows))
		return "", nil, nil, false
	}
	return head.Filename, cols, rows, true
}

func (s *Server) reportImportCampaign(w http.ResponseWriter, r *http.Request, tenant uuid.UUID) (uuid.UUID, uuid.UUID, bool) {
	var camp, project uuid.UUID
	if err := s.pool.QueryRow(r.Context(), `SELECT id, project_id FROM campaigns WHERE tenant_id = $1 AND upper(slug) = upper($2)`, tenant, strings.TrimSpace(r.FormValue("campaign_code"))).Scan(&camp, &project); err != nil {
		badRequest(w, r, "chọn chiến dịch")
		return uuid.Nil, uuid.Nil, false
	}
	return camp, project, true
}

// POST /reconcile/import/inspect (multipart file, campaign_code) — the columns, the map to start from (the one saved
// for the project, else a suggestion), the status values in the file and the unit's statuses.
func (s *Server) inspectReportImport(w http.ResponseWriter, r *http.Request) {
	_, cols, rows, ok := s.reportImportFile(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	_, project, ok := s.reportImportCampaign(w, r, tenant)
	if !ok {
		return
	}
	fields := s.leadFields(ctx, tenant)
	m := suggestReportMap(cols, s.partnerSync(ctx, tenant, project), fields)
	if raw, _ := s.lite.TenantSetting(ctx, tenant, reportImportSetting(project)); raw != "" {
		var saved reportImportMap
		if json.Unmarshal([]byte(raw), &saved) == nil {
			has := map[string]bool{}
			for _, c := range cols {
				has[c.Key] = true
			}
			keep := func(dst *string, v string) {
				if v != "" && has[v] {
					*dst = v
				}
			}
			keep(&m.Order, saved.Order)
			keep(&m.Status, saved.Status)
			keep(&m.Sale, saved.Sale)
			keep(&m.Payout, saved.Payout)
			keep(&m.Time, saved.Time)
			keep(&m.Click, saved.Click)
			keep(&m.Member, saved.Member)
			keep(&m.ClickTime, saved.ClickTime)
			keep(&m.VisitIP, saved.VisitIP)
			for k, v := range saved.Lead {
				if has[v] {
					m.Lead[k] = v
				}
			}
		}
	}
	psm := s.projectStatuses(ctx, tenant, project)
	values := map[string]int{}
	if m.Status != "" {
		for _, row := range rows {
			values[row[m.Status]]++
		}
	}
	type statusValue struct {
		Value string `json:"value"`
		Count int    `json:"count"`
		To    string `json:"to"`
	}
	sv := []statusValue{}
	for v, n := range values {
		key := v
		if key == "" {
			key = "(trống)"
		}
		sv = append(sv, statusValue{Value: key, Count: n, To: lookupStatus(psm.Map, key)})
	}
	sort.Slice(sv, func(i, j int) bool { return sv[i].Count > sv[j].Count })
	cf := make([]map[string]string, 0, len(fields))
	for _, f := range fields {
		cf = append(cf, map[string]string{"key": f.Key, "label": f.Label})
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"columns": cols, "rows": len(rows), "map": m, "status_values": sv, "statuses": s.orderStatuses(ctx, tenant), "fields": cf})
}

// POST /reconcile/import/run?commit=0|1 (multipart file, campaign_code, map JSON)
func (s *Server) runReportImport(w http.ResponseWriter, r *http.Request) {
	name, _, rows, ok := s.reportImportFile(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	camp, project, ok := s.reportImportCampaign(w, r, tenant)
	if !ok {
		return
	}
	var m reportImportMap
	if err := json.Unmarshal([]byte(r.FormValue("map")), &m); err != nil || m.Order == "" {
		badRequest(w, r, "chọn cột Mã đơn")
		return
	}
	commit := r.URL.Query().Get("commit") == "1"
	// The project's sync settings, reading this file instead of the API.
	cfg := s.partnerSync(ctx, tenant, project)
	cfg.Source, cfg.MemberSub, cfg.ClickSub = "file", m.Member, m.Click
	psm := s.projectStatuses(ctx, tenant, project)
	for v, to := range m.Statuses {
		if strings.TrimSpace(to) != "" {
			psm.Map[v] = to
		}
	}
	api := genericSyncConfig{OrderField: m.Order, StatusField: m.Status, SaleField: m.Sale, SaleMissingZero: true, PayoutField: m.Payout,
		StatusMap: psm.Map, Bases: s.statusBases(ctx, tenant), StrictStatus: true}
	if m.Time != "" {
		api.TimeField, api.TimeFormat = "_time", "local_vn"
	}
	if m.Status == "" {
		api.StatusField = "_status"
	}
	cfg.API = api
	fmap := s.campaignFieldMap(ctx, tenant, camp)
	category := s.projectBilling(ctx, tenant, project).CategoryField
	codes, err := s.memberCodePublishers(ctx, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	pubCodes := s.publisherCodes(ctx, tenant)
	type result struct {
		Row    int    `json:"row"`
		Order  string `json:"order"`
		Status string `json:"status"`
		Sale   int64  `json:"sale_amount"`
		Member string `json:"member"`
		By     string `json:"matched_by"`
		Action string `json:"action"` // created | updated | unchanged | error (commit); new | update (check)
		Error  string `json:"error,omitempty"`
	}
	out := []result{}
	seen := map[string]int{}
	counts := map[string]int{}
	for i, raw := range rows {
		res := result{Row: i + 2, Order: raw[m.Order]}
		fail := func(msg string) {
			res.Action, res.Error = "error", msg
			counts["error"]++
			out = append(out, res)
		}
		if res.Order == "" {
			fail("thiếu mã đơn")
			continue
		}
		if prev, dup := seen[res.Order]; dup {
			fail(fmt.Sprintf("mã đơn lặp với dòng %d", prev))
			continue
		}
		seen[res.Order] = res.Row
		row := map[string]any{}
		for k, v := range raw {
			row[k] = v
		}
		if m.Status == "" {
			row["_status"] = "(trống)"
		}
		if m.Time != "" {
			if t := reportTime(raw[m.Time]); t != "" {
				row["_time"] = t
			} else {
				fail("thời gian không đọc được: " + raw[m.Time])
				continue
			}
		}
		// What the sync's matching reads under its own names; report fields under theirs (and the project's).
		if m.ClickTime != "" {
			if t := reportTime(raw[m.ClickTime]); t != "" {
				row["click_time"] = strings.Replace(t, " ", "T", 1)
				row["visit_time"] = t
			}
		}
		if m.VisitIP != "" {
			row["visit_ip"] = raw[m.VisitIP]
		}
		for key, col := range m.Lead {
			if v := raw[col]; v != "" {
				row[key] = v
				if alias := fmap[key]; alias != "" && raw[alias] == "" {
					row[alias] = v
				}
				if key == "product" && category != "" && raw[category] == "" {
					row[category] = v
				}
			}
		}
		norm, err := normalizeGenericRowsWith([]map[string]any{row}, cfg.API, map[string]string{})
		if err != nil {
			msg := err.Error()
			if strings.Contains(msg, "chưa được gán") {
				msg = "trạng thái \"" + raw[m.Status] + "\" chưa map sang trạng thái của mình"
			}
			fail(msg)
			continue
		}
		t := norm[0]
		params, _ := t["_params"].(map[string]string)
		res.Sale, _ = partnerAmount(t["transaction_value"])
		res.Status = statusOfRaw(str(t["status"]), str(t["is_confirmed"]), params["_biz_status"])
		pub, click, by := s.reportImportSale(ctx, tenant, camp, cfg, params, codes)
		res.By = by
		if pub != uuid.Nil {
			res.Member = pubCodes[pub]
		}
		_ = click
		if !commit {
			var n int
			_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM conversions WHERE tenant_id=$1 AND campaign_id=$2 AND external_order_id = ANY($3)`, tenant, camp, []string{res.Order, "at:" + res.Order}).Scan(&n)
			res.Action = map[bool]string{true: "update", false: "new"}[n > 0]
			counts[res.Action]++
			out = append(out, res)
			continue
		}
		outcome, _, err := s.importTransaction(ctx, tenant, camp, cfg, t, codes)
		if err != nil {
			fail(err.Error())
			continue
		}
		res.Action = outcome
		if res.Action == "" {
			res.Action = "unchanged"
		}
		counts[res.Action]++
		out = append(out, res)
	}
	if commit {
		if b, err := json.Marshal(m); err == nil {
			_ = s.lite.SaveTenantSetting(ctx, tenant, reportImportSetting(project), string(b))
		}
		if len(m.Statuses) > 0 {
			_ = s.saveProjectStatuses(ctx, tenant, project, psm)
		}
		s.financeAudit(ctx, tenant, "finance.report.import", camp.String(), map[string]any{"file": name, "rows": len(rows), "counts": counts})
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"rows": out, "counts": counts, "committed": commit})
}

// statusOfRaw: the AT-style raw status a normalized row carries, as a unit status word for the preview.
func statusOfRaw(raw, confirmed, biz string) string {
	if biz != "" {
		return biz
	}
	switch raw {
	case "2":
		return "rejected"
	case "1":
		if confirmed == "1" {
			return "approved"
		}
		return "hold"
	}
	return "pending"
}

// reportImportSale: who the sync would give the row to, and how (the preview's "Tìm sale theo").
func (s *Server) reportImportSale(ctx context.Context, tenant, campaign uuid.UUID, cfg partnerSyncConfig, params map[string]string, codes map[string]uuid.UUID) (uuid.UUID, string, string) {
	if click := s.clickIDIn(ctx, tenant, campaign, params, cfg.ClickSub); click != "" {
		var pub uuid.UUID
		_ = s.pool.QueryRow(ctx, `SELECT publisher_id FROM clicks WHERE tenant_id = $1 AND public_id = $2`, tenant, click).Scan(&pub)
		return pub, click, "click id"
	}
	if cfg.MemberSub != "" {
		if pub, ok := cfg.memberFor(params[cfg.MemberSub], codes); ok {
			return pub, "", "mã thành viên (" + cfg.MemberSub + ")"
		}
	}
	if pub := s.memberByClickTime(ctx, tenant, campaign, params["click_time"]); pub != uuid.Nil {
		return pub, "", "giờ click"
	}
	if pub := s.memberByVisit(ctx, tenant, campaign, params["visit_time"], params["visit_ip"]); pub != uuid.Nil {
		return pub, "", "giờ vào trang + IP"
	}
	return uuid.Nil, "", "Chưa xác định → Gán Publisher"
}
