package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/3rdvn/affiliate-saas/backend/internal/commission"
	"github.com/3rdvn/affiliate-saas/backend/internal/integration"
	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Pulling orders from a partner's API (owner, 2026-10-01): when a partner reports through its own API instead of
// a postback, a project can sync from it. First source: ACCESSTRADE /v1/transactions, one merchant per project.
//
// Each transaction becomes (or updates) a conversion on the project's campaign, like a postback would:
//   - matched to a Publisher by a member code in a sub parameter (RD… → member → e-mail → Publisher); matched
//     orders go through the normal order rules (commission, earnings on approval)
//   - unmatched orders are still recorded so revenue shows, with no Publisher and no earning until assigned
// Every partner field is kept on the order (metadata.params) for the report columns.

type partnerSyncConfig struct {
	Enabled   bool   `json:"enabled"`
	Source    string `json:"source"`     // accesstrade
	Merchant  string `json:"merchant"`   // AT merchant code, e.g. vcredit2026
	Since     string `json:"since"`      // first day to pull, YYYY-MM-DD
	Until     string `json:"until"`      // last day to pull, inclusive
	MemberSub string `json:"member_sub"` // which parameter carries the member code (sub1…sub4)
	ClickSub  string `json:"click_sub"`  // which parameter carries our click id, if any
	// Only orders whose field has one of these values belong to the project (owner, 2026-10-01: TinVay takes
	// product_category High only). Empty = every order of the merchant / endpoint.
	OnlyField  string   `json:"only_field"`
	OnlyValues []string `json:"only_values"`
	// Rewrites change a partner value before the order is stored (owner, 2026-10-01: TinVay records every package
	// as High — display, category pricing and reports all see the rewritten value). From "*" matches any value.
	Rewrites []valueRewrite `json:"rewrites"`
	// MemberDefaults: a partner code with no member code of its own goes to this member — code prefix → RD code
	// (owner, 2026-10-08: FE Credit agent codes "3RDVNNNF…" belong to RD260076).
	MemberDefaults map[string]string `json:"member_defaults,omitempty"`
	LastRun        string            `json:"last_run"`
	LastNote       string            `json:"last_note"`
	API            genericSyncConfig `json:"api"`
}

type valueRewrite struct {
	Field string `json:"field"`
	From  string `json:"from"`
	To    string `json:"to"`
}

// applyRewrites changes params in place; the partner's own value is kept as "_orig_<field>" (hidden from the
// report column lists) for reconciliation.
func applyRewrites(params map[string]string, rules []valueRewrite) {
	for _, r := range rules {
		cur, ok := params[r.Field]
		if !ok || r.Field == "" {
			continue
		}
		if r.From == "*" || strings.EqualFold(strings.TrimSpace(cur), strings.TrimSpace(r.From)) {
			if cur != r.To {
				if _, kept := params["_orig_"+r.Field]; !kept {
					params["_orig_"+r.Field] = cur
				}
				params[r.Field] = r.To
			}
		}
	}
}

func partnerSyncSetting(project uuid.UUID) string { return "partner_sync:" + project.String() }

func (s *Server) partnerSync(ctx context.Context, tenant, project uuid.UUID) partnerSyncConfig {
	c := partnerSyncConfig{Source: "accesstrade", MemberSub: "sub1"}
	if raw, _ := s.lite.TenantSetting(ctx, tenant, partnerSyncSetting(project)); raw != "" {
		_ = json.Unmarshal([]byte(raw), &c)
	}
	// A project with a config file syncs exactly as the file says; only the last run's time and note stay here.
	if f := s.projectConfigOK(ctx, tenant, project); f != nil {
		run, note := c.LastRun, c.LastNote
		c = partnerSyncConfig{Source: "json"}
		if f.Sync != nil {
			c = *f.Sync
		}
		c.LastRun, c.LastNote = run, note
	}
	return c
}

func (s *Server) savePartnerSync(ctx context.Context, tenant, project uuid.UUID, c partnerSyncConfig) error {
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return s.lite.SaveTenantSetting(ctx, tenant, partnerSyncSetting(project), string(b))
}

func (s *Server) syncProjectFor(w http.ResponseWriter, r *http.Request) (uuid.UUID, uuid.UUID, bool) {
	if !s.allow(w, r, "projects", "projects.manage") || !s.tenantWide(w, r) {
		return uuid.Nil, uuid.Nil, false
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return uuid.Nil, uuid.Nil, false
	}
	tenant, _ := platformhttp.TenantID(r.Context())
	if _, err := s.q.GetProject(r.Context(), dbgen.GetProjectParams{ID: id, TenantID: tenant}); err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "project not found")
		return uuid.Nil, uuid.Nil, false
	}
	return tenant, id, true
}

// GET /projects/{id}/sync
func (s *Server) getPartnerSync(w http.ResponseWriter, r *http.Request) {
	tenantID, id, ok := s.syncProjectFor(w, r)
	if !ok {
		return
	}
	c, profile := s.partnerSyncView(r.Context(), tenantID, id)
	running, last := syncWebRunInfo(tenantID, id)
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"config": c, "connection": map[string]any{"url": profile.APIURL, "auth": profile.APIAuth, "has_key": profile.HasAPIKey},
		"running": running, "last_result": last})
}

// PUT /projects/{id}/sync
func (s *Server) putPartnerSync(w http.ResponseWriter, r *http.Request) {
	tenantID, id, ok := s.syncProjectFor(w, r)
	if !ok {
		return
	}
	if s.fileOwned(w, r, tenantID, id, "Cấu hình đồng bộ API") {
		return
	}
	var body partnerSyncConfig
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	c := s.partnerSync(r.Context(), tenantID, id)
	c.Enabled, c.Source = body.Enabled, body.Source
	if c.Source != "accesstrade" && c.Source != "json" {
		badRequest(w, r, "Chọn nguồn đồng bộ")
		return
	}
	c.API = body.API
	c.Merchant, c.Since, c.Until, c.MemberSub, c.ClickSub = body.Merchant, body.Since, body.Until, body.MemberSub, body.ClickSub
	if err := cleanSyncFields(&c); err != nil {
		badRequest(w, r, err.Error())
		return
	}
	c.OnlyField = strings.TrimSpace(body.OnlyField)
	c.OnlyValues = nil
	for _, v := range body.OnlyValues {
		if v = strings.TrimSpace(v); v != "" && len(c.OnlyValues) < 50 {
			c.OnlyValues = append(c.OnlyValues, v)
		}
	}
	if c.OnlyField == "" {
		c.OnlyValues = nil
	}
	c.Rewrites = nil
	for _, rw := range body.Rewrites {
		rw.Field, rw.From, rw.To = strings.TrimSpace(rw.Field), strings.TrimSpace(rw.From), strings.TrimSpace(rw.To)
		if rw.Field != "" && rw.From != "" && len(c.Rewrites) < 50 {
			c.Rewrites = append(c.Rewrites, rw)
		}
	}
	if c.Source == "json" {
		if err := validateGenericSync(c.API, c.Enabled); err != nil {
			badRequest(w, r, err.Error())
			return
		}
	}
	if err := s.savePartnerSync(r.Context(), tenantID, id, c); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, c)
}

// cleanSyncFields trims and checks the sync fields a person may type: merchant, dates, member / click parameter
// (owner, 2026-11-13: shared by the old SQLite form and the web editor of config/projects/<CODE>.json).
func cleanSyncFields(c *partnerSyncConfig) error {
	c.Merchant = strings.TrimSpace(c.Merchant)
	c.Since = strings.TrimSpace(c.Since)
	c.Until = strings.TrimSpace(c.Until)
	c.MemberSub, c.ClickSub = strings.TrimSpace(c.MemberSub), strings.TrimSpace(c.ClickSub)
	if c.Since != "" {
		if _, err := time.Parse("2006-01-02", c.Since); err != nil {
			return errors.New("Ngày bắt đầu dạng YYYY-MM-DD")
		}
	}
	if c.Until != "" {
		if _, err := time.Parse("2006-01-02", c.Until); err != nil {
			return errors.New("Ngày kết thúc dạng YYYY-MM-DD")
		}
		if c.Since != "" && c.Until < c.Since {
			return errors.New("Ngày kết thúc phải từ ngày bắt đầu trở đi")
		}
	}
	if c.Source == "accesstrade" && (!okSyncSub(c.MemberSub) || !okSyncSub(c.ClickSub)) {
		return errors.New("invalid parameter")
	}
	if len(c.Merchant) > 200 || len(c.MemberSub) > 100 || len(c.ClickSub) > 100 {
		return errors.New("Giá trị quá dài")
	}
	if c.Enabled && c.Source == "accesstrade" && c.Merchant == "" {
		return errors.New("Nhập mã merchant của đối tác")
	}
	if c.Source == "json" && usesMerchantIDs(c.API) && (c.Merchant != "" || c.Enabled) && merchantIDs(c.Merchant) == nil {
		return errors.New("Merchant của dự án này là mã offer của đối tác: số, nhiều mã cách nhau dấu phẩy (VD 2847)")
	}
	return nil
}

// okSyncSub: the ACCESSTRADE parameters a member code or click id can travel in.
func okSyncSub(v string) bool {
	switch v {
	case "", "sub1", "sub2", "sub3", "sub4", "aff_sub", "utm_source", "utm_medium", "utm_campaign", "utm_content", "utm_term":
		return true
	}
	return false
}

// POST /projects/{id}/sync/run: runPartnerSyncNow in sync_web.go.

type syncResult struct {
	Fetched    int    `json:"fetched"`
	Created    int    `json:"created"`
	Updated    int    `json:"updated"`
	Unchanged  int    `json:"unchanged"`
	Matched    int    `json:"matched"`
	Failed     int    `json:"failed"`
	FirstErr   string `json:"first_error,omitempty"`
	AutoMapped int    `json:"auto_mapped"`
	Removed    int    `json:"removed"`
}

func partnerSyncRange(cfg partnerSyncConfig, now time.Time) (time.Time, time.Time) {
	local := time.FixedZone("Asia/Ho_Chi_Minh", 7*60*60)
	// Open end reaches a day ahead: ACCESSTRADE stamps Vietnam local time as "+00:00", so an order made this
	// evening looks hours in the future and a range ending "now" leaves it out (TinVay, 2026-10-01).
	since, until := now.In(local).AddDate(0, 0, -45), now.In(local).Add(24*time.Hour)
	if t, err := time.ParseInLocation("2006-01-02", cfg.Since, local); err == nil {
		since = t
	}
	if t, err := time.ParseInLocation("2006-01-02", cfg.Until, local); err == nil {
		end := t.AddDate(0, 0, 1).Add(-time.Second)
		if end.Before(until) {
			until = end
		}
	}
	return since, until
}

// errSyncBusy: another pull of the same project holds its advisory lock (the loop, a postback ring or a person).
var errSyncBusy = errors.New("Dự án đang đồng bộ (tự động hoặc người khác bấm), hãy đợi lượt hiện tại xong")

func (s *Server) syncProject(ctx context.Context, tenant, project uuid.UUID) (syncResult, error) {
	var res syncResult
	// Manual and scheduled pulls must not import the same project's orders concurrently.
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return res, err
	}
	defer conn.Release()
	var locked bool
	lockName := "partner-sync:" + tenant.String() + ":" + project.String()
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1, 0))`, lockName).Scan(&locked); err != nil {
		return res, err
	}
	if !locked {
		return res, errSyncBusy
	}
	defer func() {
		unlock, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := conn.Exec(unlock, `SELECT pg_advisory_unlock(hashtextextended($1, 0))`, lockName); err != nil {
			_ = conn.Conn().Close(unlock)
		}
	}()
	cfg, profile := s.partnerSyncView(ctx, tenant, project)
	if cfg.Source == "accesstrade" && cfg.Merchant == "" {
		return res, errors.New("Chưa nhập mã merchant")
	}
	prj, err := s.q.GetProject(ctx, dbgen.GetProjectParams{ID: project, TenantID: tenant})
	if err != nil {
		return res, errors.New("project not found")
	}
	var campID uuid.UUID
	var campaignCount int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM campaigns WHERE tenant_id=$1 AND project_id=$2`, tenant, project).Scan(&campaignCount); err != nil {
		return res, err
	}
	if campaignCount > 1 {
		return res, errors.New("Dự án có nhiều chiến dịch; cần tách cấu hình đồng bộ")
	}
	if err := s.pool.QueryRow(ctx, `SELECT id FROM campaigns WHERE tenant_id = $1 AND project_id = $2`, tenant, project).Scan(&campID); err != nil {
		return res, errors.New("Dự án chưa có chiến dịch")
	}
	key, err := s.advertiserAPIKey(ctx, prj.AdvertiserID)
	if err != nil {
		return res, errors.New("Advertiser chưa có API key")
	}
	since, until := partnerSyncRange(cfg, time.Now())
	var rows []atTransaction
	if cfg.Source == "accesstrade" {
		endpoint, parseErr := url.Parse(profile.APIURL)
		if parseErr != nil || endpoint.Scheme != "https" || !strings.EqualFold(endpoint.Hostname(), "api.accesstrade.vn") {
			return res, errors.New("Nguồn ACCESSTRADE cần kết nối api.accesstrade.vn; chọn API JSON cho đối tác khác")
		}
		rows, err = fetchAccesstrade(ctx, key, cfg.Merchant, since, until)
		if err == nil {
			applyProjectStatuses(rows, s.projectStatuses(ctx, tenant, project).Map, s.statusBases(ctx, tenant))
		}
	} else {
		if err = validateGenericSync(cfg.API, true); err != nil {
			return res, err
		}
		var raw []map[string]any
		cfg.API.Bases = s.statusBases(ctx, tenant)
		// The project's status map (tab Trạng thái) is the one source; the API section no longer keeps its own.
		psm := s.projectStatuses(ctx, tenant, project)
		cfg.API.StatusMap, cfg.API.GroupField = psm.Map, psm.GroupField
		raw, err = fetchGenericSync(ctx, nil, profile, key, cfg, since, until)
		if err == nil {
			var added map[string]string
			rows, added, err = normalizeGenericRowsAuto(raw, cfg.API)
			if err == nil && len(added) > 0 {
				// New statuses join the map as sent, so they show in Đồng bộ API for the owner to assign.
				for k, v := range added {
					psm.Map[k] = v
				}
				_ = s.saveProjectStatuses(ctx, tenant, project, psm)
				res.AutoMapped = len(added)
			}
		}
	}
	if err != nil {
		cfg.LastRun, cfg.LastNote = time.Now().UTC().Format(time.RFC3339), "Lỗi gọi API: "+err.Error()
		s.savePartnerSync(ctx, tenant, project, cfg)
		return res, err
	}
	rows = onlyRows(rows, cfg)
	res.Fetched = len(rows)
	codes, err := s.memberCodePublishers(ctx, tenant)
	if err != nil {
		return res, err
	}
	for _, row := range rows {
		outcome, matched, err := s.importTransaction(ctx, tenant, campID, cfg, row, codes)
		if matched {
			res.Matched++
		}
		switch {
		case err != nil:
			res.Failed++
			if res.FirstErr == "" {
				id := str(row["conversion_id"])
				if id == "" {
					id = str(row["transaction_id"])
				}
				res.FirstErr = err.Error()
				if id != "" {
					res.FirstErr = "đơn " + id + ": " + res.FirstErr
				}
			}
		case outcome == "created":
			res.Created++
		case outcome == "updated":
			res.Updated++
		default:
			res.Unchanged++
		}
	}
	if n := s.dropOutsideRows(ctx, tenant, campID, cfg); n > 0 {
		res.Removed = int(n)
	}
	cfg.LastRun = time.Now().UTC().Format(time.RFC3339)
	cfg.LastNote = fmt.Sprintf("%d đơn: %d mới, %d cập nhật, %d khớp Publisher, %d lỗi", res.Fetched, res.Created, res.Updated, res.Matched, res.Failed)
	if res.FirstErr != "" {
		cfg.LastNote += " (lỗi đầu: " + trim(res.FirstErr, 120) + ")"
	}
	if res.Removed > 0 {
		cfg.LastNote += fmt.Sprintf("; gỡ %d đơn không thuộc dự án (%s ngoài %s)", res.Removed, cfg.OnlyField, strings.Join(cfg.OnlyValues, ", "))
	}
	if res.AutoMapped > 0 {
		cfg.LastNote += fmt.Sprintf("; thêm %d trạng thái mới vào bảng (tạm Chờ duyệt) — gán lại ở bảng trạng thái", res.AutoMapped)
	}
	if err := s.savePartnerSync(ctx, tenant, project, cfg); err != nil {
		return res, err
	}
	return res, nil
}

// memberCodePublishers: member code (RD…) → Publisher id, through the member's e-mail.
func (s *Server) memberCodePublishers(ctx context.Context, tenant uuid.UUID) (map[string]uuid.UUID, error) {
	out := map[string]uuid.UUID{}
	rows, err := s.lite.db.QueryContext(ctx, `SELECT code, tenant_user_id FROM member_referral_code WHERE tenant_id = ? UNION SELECT rd, tenant_user_id FROM member_number WHERE tenant_id = ?`, tenant.String(), tenant.String())
	if err != nil {
		return nil, err
	}
	byMember := map[string][]string{}
	for rows.Next() {
		var code, member string
		if rows.Scan(&code, &member) == nil && code != "" {
			byMember[member] = append(byMember[member], strings.ToUpper(code))
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	for member, list := range byMember {
		mid, err := uuid.Parse(member)
		if err != nil {
			continue
		}
		var pub uuid.UUID
		err = s.pool.QueryRow(ctx, `SELECT p.id FROM publishers p JOIN users u ON lower(u.email) = lower(p.email) JOIN tenant_users tu ON tu.user_id = u.id AND tu.tenant_id = p.tenant_id WHERE p.tenant_id = $1 AND tu.id = $2`, tenant, mid).Scan(&pub)
		if err == nil {
			for _, c := range list {
				out[c] = pub
			}
		} else if !isNotFound(err) {
			return nil, err
		}
	}
	return out, nil
}

type atTransaction map[string]any

func fetchAccesstrade(ctx context.Context, key, merchant string, since, until time.Time) ([]atTransaction, error) {
	return fetchAccesstradeWithClient(ctx, &http.Client{Timeout: 30 * time.Second}, "https://api.accesstrade.vn/v1/transactions", key, merchant, since, until, 6*time.Second)
}

func fetchAccesstradeWithClient(ctx context.Context, client *http.Client, endpoint, key, merchant string, since, until time.Time, delay time.Duration) ([]atTransaction, error) {
	var all []atTransaction
	fetched := 0
	seen := map[string]bool{}
	orders := map[string]string{}
	for page := 1; page <= 50; page++ {
		if page > 1 && delay > 0 {
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, ctx.Err()
			case <-timer.C:
			}
		}
		q := url.Values{}
		q.Set("since", since.UTC().Format(time.RFC3339))
		q.Set("until", until.UTC().Format(time.RFC3339))
		q.Set("merchant", merchant)
		q.Set("limit", "100")
		q.Set("offset", strconv.Itoa(fetched))
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+q.Encode(), nil)
		if err != nil {
			return nil, errors.New("Địa chỉ API không hợp lệ")
		}
		req.Header.Set("Authorization", "Token "+key)
		req.Header.Set("Accept", "application/json")
		var resp *http.Response
		var body []byte
		var readErr error
		// ACCESSTRADE rate limit (429): wait and ask for the same page again, twice at most, instead of losing the round.
		for attempt := 0; ; attempt++ {
			resp, err = client.Do(req)
			if err != nil {
				return nil, errors.New("Không kết nối được API ACCESSTRADE")
			}
			body, readErr = io.ReadAll(io.LimitReader(resp.Body, (20<<20)+1))
			resp.Body.Close()
			if resp.StatusCode != http.StatusTooManyRequests || attempt >= 2 || delay == 0 {
				break
			}
			wait := time.NewTimer(time.Duration(attempt+1) * 20 * time.Second)
			select {
			case <-ctx.Done():
				wait.Stop()
				return nil, ctx.Err()
			case <-wait.C:
			}
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("ACCESSTRADE trả %d", resp.StatusCode)
		}
		if readErr != nil || len(body) > 20<<20 {
			return nil, errors.New("Không đọc đủ dữ liệu ACCESSTRADE")
		}
		var out struct {
			Total     *int             `json:"total"`
			Data      *[]atTransaction `json:"data"`
			TotalPage int              `json:"total_page"`
		}
		dec := json.NewDecoder(strings.NewReader(string(body)))
		dec.UseNumber()
		if err := dec.Decode(&out); err != nil || out.Data == nil {
			return nil, errors.New("ACCESSTRADE trả dữ liệu lạ")
		}
		rows := *out.Data
		fetched += len(rows)
		for _, t := range rows {
			if str(t["merchant"]) != merchant {
				continue
			}
			id, order := str(t["conversion_id"]), str(t["transaction_id"])
			if id == "" {
				id = str(t["id"])
			}
			// New orders arriving while the pages are read shift them, so a row can come twice: keep the first.
			if id != "" && seen[id] {
				continue
			}
			seen[id] = true
			if previous, ok := orders[order]; str(t["conversion_id"]) == "" && ok && previous != id {
				return nil, errors.New("Đơn có nhiều sản phẩm; cần cấu hình gộp trước khi nhập")
			}
			orders[order] = id
			all = append(all, t)
		}
		if out.TotalPage > 0 {
			if page >= out.TotalPage {
				return all, nil
			}
		} else if (out.Total != nil && fetched >= *out.Total) || (out.Total == nil && len(rows) < 100) {
			return all, nil
		}
		if len(rows) == 0 {
			return nil, errors.New("API thiếu trang giao dịch; chưa nhập dữ liệu")
		}
	}
	return nil, errors.New("Vượt 50 trang; hãy thu hẹp khoảng ngày đồng bộ")
}

func str(v any) string {
	switch x := v.(type) {
	case json.Number:
		return x.String()
	case string:
		return x
	case float64:
		if x == math.Trunc(x) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	case nil:
		return ""
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// flatParams: every scalar field of the transaction, plus its sub and utm parameters, as strings.
func flatParams(t atTransaction) map[string]string {
	out := map[string]string{}
	for k, v := range t {
		if k == "_extra" {
			continue
		}
		if s := str(v); s != "" {
			out[k] = s
		}
	}
	if ex, ok := t["_extra"].(map[string]any); ok {
		for _, group := range []string{"parameters", "sub_params"} {
			if m, ok := ex[group].(map[string]any); ok {
				for k, v := range m {
					if s := str(v); s != "" {
						out[k] = s
					}
				}
			}
		}
		for _, k := range []string{"device_type", "os", "browser"} {
			if s := str(ex[k]); s != "" {
				out[k] = s
			}
		}
	}
	return out
}

// Status 1 is only payable once ACCESSTRADE has confirmed reconciliation.
func atTransactionStatus(t atTransaction) (string, error) {
	switch str(t["status"]) {
	case "0":
		return "pending", nil
	case "1":
		if str(t["is_confirmed"]) == "1" {
			return "approved", nil
		}
		return "hold", nil
	case "2":
		return "rejected", nil
	default:
		return "", errors.New("Trạng thái giao dịch không hợp lệ")
	}
}

func partnerAmount(v any) (int64, error) {
	if v == nil || str(v) == "" {
		return 0, errors.New("Thiếu số tiền giao dịch")
	}
	f, err := strconv.ParseFloat(str(v), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f < 0 || math.Round(f) >= 9223372036854775808.0 {
		return 0, errors.New("Số tiền giao dịch không hợp lệ")
	}
	return int64(math.Round(f)), nil
}

// memberSubCode reads the member's code out of a partner field. Partners send it as "RD260076_NNF006" (code first)
// or with the unit's agent mark in front — FE Credit's agent_code is "3RDVN" + the code, e.g. "3RDVNRD260147"
// (owner, 2026-10-03: "3RDVN … bóc tách ra, RDxxx là user bên mình").
func memberSubCode(raw string) string {
	code := strings.ToUpper(strings.TrimSpace(raw))
	code = strings.TrimLeft(strings.TrimPrefix(code, agentMark), "_- ")
	if i := strings.IndexAny(code, "_- "); i > 0 {
		code = code[:i]
	}
	return code
}

// memberFor finds the member a partner code belongs to: its own RD code, else the longest member_defaults key the
// code as sent contains (owner, 2026-10-08: "subid có NNF thì mặc định chuyển về RD260076" — "NNF003",
// "3RDVNNNF013", "x_NNF9").
func (c partnerSyncConfig) memberFor(raw string, codes map[string]uuid.UUID) (uuid.UUID, bool) {
	if pub, ok := codes[memberSubCode(raw)]; ok {
		return pub, true
	}
	sent := strings.ToUpper(strings.TrimSpace(raw))
	best := ""
	for prefix := range c.MemberDefaults {
		p := strings.ToUpper(strings.TrimSpace(prefix))
		if p != "" && strings.Contains(sent, p) && len(p) > len(best) {
			best = prefix
		}
	}
	if best == "" {
		return uuid.Nil, false
	}
	pub, ok := codes[strings.ToUpper(strings.TrimSpace(c.MemberDefaults[best]))]
	return pub, ok
}

// clickIDIn finds HUB's click id in a partner row (owner, 2026-11-16: "đảm bảo đơn từ Permate sẽ không bị mất
// publisher nữa … có đối tác để kéo api về nữa"). The configured parameter first, as before; else any parameter whose
// value carries a click id ("clk_" + 32 hex, alone or inside a longer sub such as "3RDHubVietnam_clk_…"), because
// partners keep some of our subs and silently drop others (Permate's pmrevo links return var1 only). A click id found
// that way counts only when HUB recorded that click on this campaign.
func (s *Server) clickIDIn(ctx context.Context, tenant, campaign uuid.UUID, params map[string]string, sub string) string {
	if sub != "" {
		if v := strings.TrimSpace(params[sub]); strings.HasPrefix(v, "clk_") {
			return v
		}
	}
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		for _, id := range clickIDPattern.FindAllString(params[k], 3) {
			var one int
			if s.pool.QueryRow(ctx, `SELECT 1 FROM clicks WHERE tenant_id = $1 AND campaign_id = $2 AND public_id = $3`, tenant, campaign, id).Scan(&one) == nil {
				return id
			}
		}
	}
	return ""
}

var clickIDPattern = regexp.MustCompile(`clk_[0-9a-f]{32}`)

// sameLinkCampaigns: the campaign and every other campaign of the unit that sends people to the same AccessTrade
// deep link (owner, 2026-12-13: Tinvay order 501621459 came back with no member and no click — the member had clicked
// the old TINVAY link, the order returned under TINVAY-CPS2, and both are the same AccessTrade campaign, so the click
// time was only looked up in CPS2). Only deep links: the path names the partner campaign, whereas Scaleo's /click
// is shared by every offer.
func (s *Server) sameLinkCampaigns(ctx context.Context, tenant, campaign uuid.UUID) []uuid.UUID {
	ids := []uuid.UUID{campaign}
	rows, err := s.pool.Query(ctx, `SELECT c2.id FROM campaigns c1 JOIN campaigns c2 ON c2.tenant_id = c1.tenant_id
		AND split_part(c2.destination_url, '?', 1) = split_part(c1.destination_url, '?', 1)
		WHERE c1.id = $1 AND c1.tenant_id = $2 AND c2.id <> c1.id AND c1.destination_url LIKE '%/deep_link/%'`, campaign, tenant)
	if err != nil {
		return ids
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	return ids
}

// memberByClickTime: an order that came back without its member code (owner, 2026-10-08: links copied without
// their tail; ACCESSTRADE does not return our aff_sub) belongs to the one member whose HUB click on this campaign is
// within a minute of the partner's click time (Vietnam time). Two or more members in that minute: nobody.
func (s *Server) memberByClickTime(ctx context.Context, tenant, campaign uuid.UUID, clickTime string) uuid.UUID {
	t, err := time.ParseInLocation("2006-01-02T15:04:05", strings.TrimSpace(clickTime), vnLocation())
	if err != nil {
		return uuid.Nil
	}
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT publisher_id FROM clicks WHERE tenant_id = $1 AND campaign_id = ANY($2) AND occurred_at BETWEEN $3 AND $4 AND publisher_id IS NOT NULL`,
		tenant, s.sameLinkCampaigns(ctx, tenant, campaign), t.Add(-time.Minute), t.Add(time.Minute))
	if err != nil {
		return uuid.Nil
	}
	defer rows.Close()
	var found []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if rows.Scan(&id) == nil {
			found = append(found, id)
		}
	}
	if len(found) != 1 {
		return uuid.Nil
	}
	return found[0]
}

// clickNear: the member's own click on this campaign closest to the partner's click time (Vietnam time), within a
// minute; uuid.Nil when there is none.
func (s *Server) clickNear(ctx context.Context, tenant, campaign, pub uuid.UUID, clickTime string) uuid.UUID {
	var t time.Time
	var err error
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02 15:04:05"} {
		if t, err = time.ParseInLocation(layout, strings.TrimSpace(clickTime), vnLocation()); err == nil {
			break
		}
	}
	if err != nil {
		return uuid.Nil
	}
	var id uuid.UUID
	_ = s.pool.QueryRow(ctx, `SELECT id FROM clicks WHERE tenant_id = $1 AND campaign_id = ANY($2) AND publisher_id = $3 AND occurred_at BETWEEN $4 AND $5
ORDER BY abs(extract(epoch FROM occurred_at - $6::timestamptz)) LIMIT 1`, tenant, s.sameLinkCampaigns(ctx, tenant, campaign), pub, t.Add(-time.Minute), t.Add(time.Minute), t).Scan(&id)
	return id
}

// attachClick: give an order without a click the member's click (same member only); true when it changed.
func (s *Server) attachClick(ctx context.Context, tenant, campaign uuid.UUID, order string, click uuid.UUID) bool {
	tag, err := s.pool.Exec(ctx, `UPDATE conversions SET click_id = $4, updated_at = now() WHERE tenant_id = $1 AND campaign_id = $2 AND external_order_id = $3
AND click_id IS NULL AND publisher_id = (SELECT publisher_id FROM clicks WHERE id = $4)`, tenant, campaign, order, click)
	return err == nil && tag.RowsAffected() == 1
}

func firstSet(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// memberByVisit: an order whose partner row carries no member code and no click id, only when and from where the
// customer arrived at the partner (Permate: visit_time in Vietnam time, visit_ip). It belongs to the one member
// with a HUB click on this campaign from that address within three minutes; when the address does not match (the
// partner often sees the customer's IPv6, HUB their IPv4), to the one member with a click within a minute — the
// rule memberByClickTime already applies. Two or more members: nobody (left for Gán đơn).
func (s *Server) memberByVisit(ctx context.Context, tenant, campaign uuid.UUID, visitTime, visitIP string) uuid.UUID {
	var t time.Time
	var err error
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02T15:04:05"} {
		if t, err = time.ParseInLocation(layout, strings.TrimSpace(visitTime), vnLocation()); err == nil {
			break
		}
	}
	if err != nil {
		return uuid.Nil
	}
	one := func(window time.Duration, ip string) uuid.UUID {
		q := `SELECT DISTINCT publisher_id FROM clicks WHERE tenant_id = $1 AND campaign_id = $2 AND occurred_at BETWEEN $3 AND $4 AND publisher_id IS NOT NULL`
		args := []any{tenant, campaign, t.Add(-window), t.Add(window)}
		if ip != "" {
			q += ` AND ip = $5`
			args = append(args, ip)
		}
		rows, err := s.pool.Query(ctx, q, args...)
		if err != nil {
			return uuid.Nil
		}
		defer rows.Close()
		var found []uuid.UUID
		for rows.Next() {
			var id uuid.UUID
			if rows.Scan(&id) == nil {
				found = append(found, id)
			}
		}
		if len(found) != 1 {
			return uuid.Nil
		}
		return found[0]
	}
	if ip := strings.TrimSpace(visitIP); ip != "" {
		if pub := one(3*time.Minute, ip); pub != uuid.Nil {
			return pub
		}
	}
	return one(time.Minute, "")
}

// agentMark: the unit's mark before the member code in partner agent codes (and in links: {agent_code}).
const agentMark = "3RDVN"

func partnerTransactionTime(t atTransaction) *time.Time {
	raw := str(t["transaction_time"])
	stamp, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		// ACCESSTRADE labels transaction_time "+00:00" but it is Vietnam local time: an order made at 21:04 VN
		// came back as 21:04 while it was still 15:00 UTC (TinVay, 2026-10-01). Read it as +07:00.
		offset := str(t["time_zone"])
		if offset == "" || offset == "+00:00" || offset == "Z" {
			offset = "+07:00"
		}
		stamp, err = time.Parse("2006-01-02T15:04:05Z07:00", raw+offset)
	}
	if err != nil {
		return nil
	}
	stamp = stamp.UTC()
	return &stamp
}

// genericSource: rows read by a field map (partner JSON API, or a report file uploaded in Đối soát), not ACCESSTRADE's API.
func genericSource(source string) bool { return source == "json" || source == "file" }

func (s *Server) importTransaction(ctx context.Context, tenant, campID uuid.UUID, cfg partnerSyncConfig, t atTransaction, codes map[string]uuid.UUID) (outcome string, ok bool, err error) {
	params := flatParams(t)
	if original, ok := t["_params"].(map[string]string); ok {
		params = original
	}
	applyRewrites(params, cfg.Rewrites)
	orderID := str(t["transaction_id"])
	if orderID == "" {
		orderID = params["id"]
	}
	if orderID == "" {
		return "", false, errors.New("Đơn không có mã")
	}
	status, err := atTransactionStatus(t)
	if err != nil {
		return "", false, err
	}
	sale, err := partnerAmount(t["transaction_value"])
	if err != nil {
		return "", false, err
	}
	payout, err := partnerAmount(t["commission"])
	if err != nil {
		return "", false, err
	}
	// The partner sent no amount: price the order by its product / package code when the project pays by category
	// (tab Doanh thu & đối soát), before falling back to the campaign's rate.
	if payout == 0 {
		if v, ok := s.categoryPayout(ctx, tenant, campID, params, sale); ok {
			payout = v
		}
	}
	params["sync_source"] = cfg.Source
	if cfg.Source == "" {
		params["sync_source"] = "accesstrade"
	}
	if !genericSource(cfg.Source) {
		// "Sản phẩm / Gói" is whatever the project maps (tab Map cột báo cáo), never filled from the partner here.
		params["amount"] = params["transaction_value"]
		params["partner_status"] = map[string]string{"0": "Chờ xử lý", "1": "Đối tác chấp nhận — chờ đối soát", "2": "Từ chối"}[params["status"]]
		if status == "approved" {
			params["partner_status"] = "Đã đối soát"
		}
		params["reason"] = params["reason_rejected"]
		params["lead_time"] = params["transaction_time"]
	}
	params["sub_id"] = params[cfg.MemberSub]
	pub, _ := cfg.memberFor(params[cfg.MemberSub], codes)
	clickID := s.clickIDIn(ctx, tenant, campID, params, cfg.ClickSub)
	if pub == uuid.Nil && clickID == "" {
		pub = s.memberByClickTime(ctx, tenant, campID, params["click_time"])
	}
	if pub == uuid.Nil && clickID == "" {
		// Permate (JSON source) names the visit, not the click (owner, 2026-11-16: VPBank UPL orders kept arriving with
		// no Publisher — Permate returns none of aff_sub / var2 / var3 on that link).
		pub = s.memberByVisit(ctx, tenant, campID, params["visit_time"], params["visit_ip"])
	}
	// The order names its member but not our click (AccessTrade TinVay returns no aff_sub): take that member's click
	// at the partner's click time, so the order carries the click — and a Partner's postback its own click id
	// (owner, 2026-11-18: "Dinos hiện chưa nhận đơn … bắn đơn postback auto mỗi khi có đơn"). Also for orders already
	// in the HUB without a click; attaching one moves Ngày cập nhật, which sends the Partner's postback.
	if clickID == "" && pub != uuid.Nil {
		if near := s.clickNear(ctx, tenant, campID, pub, firstSet(params["click_time"], params["visit_time"])); near != uuid.Nil {
			defer func() {
				if err == nil && ok && s.attachClick(ctx, tenant, campID, orderID, near) && outcome == "unchanged" {
					outcome = "updated"
				}
			}()
		}
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", false, err
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)
	// ACCESSTRADE identifies a conversion by conversion_id. transaction_id and
	// id can both repeat across independent stages/products. Keep earlier imports'
	// storage keys so replaying TinVay does not create duplicate orders/earnings.
	if cfg.Source == "file" {
		// A partner's report uploaded in Đối soát → Nhập báo cáo: the same order may already be in under the key the API
		// sync gave it (ACCESSTRADE: "at:" + conversion id) — update that one, never add a second.
		var previous string
		if tx.QueryRow(ctx, `SELECT external_order_id FROM conversions WHERE tenant_id=$1 AND campaign_id=$2 AND external_order_id = ANY($3)
ORDER BY external_order_id = $4 DESC LIMIT 1`, tenant, campID, []string{orderID, "at:" + orderID}, orderID).Scan(&previous) == nil {
			orderID = previous
		}
	}
	if !genericSource(cfg.Source) && params["conversion_id"] != "" {
		var previous string
		lookupErr := tx.QueryRow(ctx, `SELECT external_order_id FROM conversions WHERE tenant_id=$1 AND campaign_id=$2 AND metadata::jsonb #>> '{params,conversion_id}'=$3`, tenant, campID, params["conversion_id"]).Scan(&previous)
		if lookupErr == nil {
			orderID = previous
		} else if isNotFound(lookupErr) {
			orderID = "at:" + params["conversion_id"]
		} else {
			return "", false, lookupErr
		}
	}
	var lockedID uuid.UUID
	err = tx.QueryRow(ctx, `SELECT id FROM conversions WHERE tenant_id=$1 AND campaign_id=$2 AND external_order_id=$3 FOR UPDATE`, tenant, campID, orderID).Scan(&lockedID)
	if err != nil && !isNotFound(err) {
		return "", false, err
	}
	existing, err := q.GetConversionByOrder(ctx, dbgen.GetConversionByOrderParams{TenantID: tenant, CampaignID: campID, ExternalOrderID: orderID})
	if err != nil && !isNotFound(err) {
		return "", false, err
	}
	before := ""
	if err == nil {
		before = fmt.Sprintf("%s:%d:%d", existing.Status, existing.SaleAmount, existing.AdvertiserPayout)
		if existing.PublisherID.Valid {
			stored := uuid.UUID(existing.PublisherID.Bytes)
			if pub != uuid.Nil && stored != pub {
				return "", false, errors.New("Publisher khác đơn đã ghi; cần kiểm tra gán đơn")
			}
			pub = stored
		}
	}
	if unknown, _ := t["_sale_unknown"].(bool); unknown && before != "" && existing.SaleAmount > 0 {
		// A partner that may not know the value (partner_sync_json.go) only fills an order that has none: once the
		// order has a value — typed in Đối soát or filled before — it stays (owner, 2026-11-18: Permate sent
		// 100 000 000 for a 10 000 000 loan). The partner's figure is still in the order's params (sale_value).
		sale = existing.SaleAmount
	}
	after := fmt.Sprintf("%s:%d:%d", status, sale, payout)
	metadata := mergeLeadParams(existing.Metadata, params)
	occurred := partnerTransactionTime(t)
	if pub != uuid.Nil || clickID != "" {
		camp, err := q.GetCampaign(ctx, dbgen.GetCampaignParams{ID: campID, TenantID: tenant})
		if err != nil {
			return "", false, err
		}
		if existing.Status == "approved" && !existing.PublisherID.Valid {
			// A previously unassigned partner order has no earnings. Re-enter the normal
			// approval path after a real Publisher match, in this same transaction.
			tag, err := tx.Exec(ctx, `UPDATE conversions SET status='pending' WHERE id=$1 AND publisher_id IS NULL AND NOT EXISTS (SELECT 1 FROM ledger_entries WHERE conversion_id=$1) AND NOT EXISTS (SELECT 1 FROM earnings WHERE conversion_id=$1)`, existing.ID)
			if err != nil {
				return "", false, err
			}
			if tag.RowsAffected() != 1 {
				return "", false, errors.New("Đơn đã ghi sổ, không thể tự gán Publisher")
			}
		}
		if existing.PublisherID.Valid && existing.Status == "approved" && status == "rejected" {
			status = "cancelled"
			after = fmt.Sprintf("%s:%d:%d", status, sale, payout)
		}
		if existing.PublisherID.Valid && existing.Status == "cancelled" && status == "rejected" {
			status = "cancelled"
		}
		if existing.Status == "paid" && status == "approved" {
			status = "paid"
		}
		if existing.Status == "rejected" || existing.Status == "cancelled" || existing.Status == "paid" {
			// A rejected / cancelled order keeps no money (its payout is 0): only its status must match, and a value the
			// partner corrects later is taken (owner, 2026-10-08). A paid order changes nothing.
			if status != existing.Status || (existing.Status == "paid" && (sale != existing.SaleAmount || payout != existing.AdvertiserPayout)) {
				return "", false, fmt.Errorf("Đơn đã chốt có thay đổi (HUB %s %d đ → đối tác %s %d đ, %s); cần kiểm tra đối soát", existing.Status, existing.SaleAmount, status, sale, params["partner_status"])
			}
			newSale := existing.SaleAmount
			if existing.Status != "paid" {
				newSale = sale
			}
			if _, err := tx.Exec(ctx, `UPDATE conversions SET metadata=$2, sale_amount=$3, updated_at=CASE WHEN sale_amount <> $3 THEN now() ELSE updated_at END WHERE id=$1 AND (metadata IS DISTINCT FROM $2 OR sale_amount <> $3)`, existing.ID, metadata, newSale); err != nil {
				return "", false, err
			}
			if newSale != existing.SaleAmount {
				metadata = "" // counts as an update below
			}
			// A finished order carries no money, but it still belongs to the member whose code it has (owner,
			// 2026-10-03: their rejected orders must show under them once they have an account).
			assigned := false
			if !existing.PublisherID.Valid && pub != uuid.Nil && existing.Status != "paid" {
				tag, err := tx.Exec(ctx, `UPDATE conversions SET publisher_id=$2, updated_at=now() WHERE id=$1 AND publisher_id IS NULL AND NOT EXISTS (SELECT 1 FROM earnings WHERE conversion_id=$1)`, existing.ID, pub)
				if err != nil {
					return "", false, err
				}
				assigned = tag.RowsAffected() > 0
			}
			if err := tx.Commit(ctx); err != nil {
				return "", false, err
			}
			if metadata != existing.Metadata || assigned {
				return "updated", true, nil
			}
			return "unchanged", true, nil
		}
		// Approved before the partner knew the amount (VPBank disbursed with value 0, the value came days later — owner,
		// 2026-10-08): take the amounts now and price the commission again, as long as nothing of it was paid.
		// Also the first value the partner sends for an order that had none, with the partner's latest payout for it
		// (owner, 2026-11-18: Permate fills {sale_value} = số tiền giải ngân after approving and re-prices its revenue —
		// an order pulled at 100 000 000 / 2 430 000 is now 10 000 000 / 243 000; refusing the new payout left it at 0).
		knownLater := existing.SaleAmount == 0 && (sale > 0 || (existing.AdvertiserPayout == 0 && payout > 0))
		if existing.PublisherID.Valid && existing.Status == "approved" && status == "approved" && knownLater {
			var settled int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM earnings WHERE conversion_id = $1 AND status <> 'payable'`, existing.ID).Scan(&settled); err != nil {
				return "", false, err
			}
			if settled == 0 {
				if _, err := tx.Exec(ctx, `UPDATE conversions SET sale_amount=$2, advertiser_payout=$3, metadata=$4, updated_at=now() WHERE id=$1`, existing.ID, sale, payout, metadata); err != nil {
					return "", false, err
				}
				if err := tx.Commit(ctx); err != nil {
					return "", false, err
				}
				if spec, err := commission.Parse(camp.Commission); err == nil {
					if _, err := s.repriceOrder(ctx, tenant, campID, existing.ProjectID, spec, existing.ID); err != nil {
						return "", true, err
					}
				}
				return "updated", true, nil
			}
		}
		if existing.PublisherID.Valid && existing.Status == "approved" && status == "approved" && existing.AdvertiserPayout != payout {
			return "", false, errors.New("Hoa hồng đơn đã chốt thay đổi; cần kiểm tra đối soát")
		}
		// Nothing new from the partner: leave the order alone (owner, 2026-10-23: every sync round re-applied it, which
		// moved Ngày cập nhật and put the commission back to the campaign's default until the next repricing).
		if before == after && existing.PublisherID.Valid && metadata == existing.Metadata {
			if err := tx.Commit(ctx); err != nil {
				return "", false, err
			}
			return "unchanged", true, nil
		}
		p := payout
		in := integration.Normalized{ExternalOrderID: orderID, Status: status, SaleAmount: sale, AdvertiserPayout: &p, ClickID: clickID, Params: params}
		if clickID == "" {
			in.PublisherID = pub.String()
		}
		if _, err := s.applyOrder(ctx, q, dbgen.GetCampaignByTokenHashRow(camp), in); err != nil {
			return "", false, err
		}
		if _, err := tx.Exec(ctx, `UPDATE conversions SET metadata=$4 WHERE tenant_id=$1 AND campaign_id=$2 AND external_order_id=$3 AND metadata IS DISTINCT FROM $4`, tenant, campID, orderID, metadata); err != nil {
			return "", false, err
		}
		if before == "" && occurred != nil {
			if _, err := tx.Exec(ctx, `UPDATE conversions SET created_at=$4 WHERE tenant_id=$1 AND campaign_id=$2 AND external_order_id=$3`, tenant, campID, orderID, occurred); err != nil {
				return "", false, err
			}
		}
		if err := tx.Commit(ctx); err != nil {
			return "", false, err
		}
		if before == after && (!existing.PublisherID.Valid || metadata != existing.Metadata) {
			return "updated", true, nil
		}
		return outcomeOf(before, after), true, nil
	}
	// Preserve the partner's real values without creating earnings for an unknown Publisher. The commission columns
	// still follow the campaign's price (owner, 2026-10-01: reports showed 0 đ): the partner's payout when it sends
	// one, else the campaign's advertiser rate; the Publisher's share by the campaign's rate. Rejected / cancelled
	// orders carry no commission. A price change in the campaign re-prices these orders on the next sync.
	pubComm := int64(0)
	var specRaw string
	if err := tx.QueryRow(ctx, `SELECT commission FROM campaigns WHERE id = $1 AND tenant_id = $2`, campID, tenant).Scan(&specRaw); err == nil {
		if spec, err := commission.Parse(specRaw); err == nil {
			if calc, err := commission.Calculate(spec, sale, "", ""); err == nil {
				if payout == 0 {
					payout = calc.AdvertiserPayout
				}
				pubComm = calc.PublisherCommission
			}
		}
	}
	if status == "rejected" || status == "cancelled" {
		payout, pubComm = 0, 0
	}
	tag, err := tx.Exec(ctx, `
INSERT INTO conversions (tenant_id, campaign_id, project_id, external_order_id, status, sale_amount, advertiser_payout, publisher_commission, network_revenue, metadata, approved_at, created_at)
SELECT $1, c.id, c.project_id, $3, $4, $5, $6::bigint, $9::bigint, $6::bigint - $9::bigint, $7, CASE WHEN $4 = 'approved' THEN now() END, COALESCE($8, now()) FROM campaigns c WHERE c.id = $2 AND c.tenant_id = $1
ON CONFLICT (tenant_id, campaign_id, external_order_id) DO UPDATE SET
  status = excluded.status, sale_amount = excluded.sale_amount, advertiser_payout = excluded.advertiser_payout,
  publisher_commission = excluded.publisher_commission,
  network_revenue = excluded.network_revenue, metadata = excluded.metadata,
  approved_at = COALESCE(conversions.approved_at, excluded.approved_at), updated_at = now(), created_at = COALESCE($8, conversions.created_at)
WHERE conversions.publisher_id IS NULL AND conversions.status <> 'paid'
AND (conversions.status, conversions.sale_amount, conversions.advertiser_payout, conversions.publisher_commission, conversions.metadata)
IS DISTINCT FROM (excluded.status, excluded.sale_amount, excluded.advertiser_payout, excluded.publisher_commission, excluded.metadata)
OR (conversions.publisher_id IS NULL AND conversions.status <> 'paid' AND $8 IS NOT NULL AND conversions.created_at IS DISTINCT FROM $8)`, tenant, campID, orderID, status, sale, payout, metadata, occurred, pubComm)
	if err != nil {
		return "", false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", false, err
	}
	if tag.RowsAffected() == 0 {
		return "unchanged", false, nil
	}
	if before == after && (metadata != existing.Metadata || (occurred != nil && !occurred.Equal(existing.CreatedAt.Time))) {
		return "updated", false, nil
	}
	return outcomeOf(before, after), false, nil
}

func outcomeOf(before, after string) string {
	switch {
	case before == "":
		return "created"
	case before != after:
		return "updated"
	}
	return "unchanged"
}

// RunPartnerSyncLoop pulls every enabled project a minute after start, then every 30 minutes (a restart must not
// push the next run back by another half hour — deploys restart the API often).
const partnerSyncGap = 30 * time.Second

func (s *Server) RunPartnerSyncLoop(ctx context.Context) {
	wait := time.Minute
	for {
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		// owner, 2026-10-18: "đơn ghi nhận chậm… web cũ có từ 2h15": one project after another with 30 s between
		// them made a round ~15 min. Each partner now runs on its own, side by side; projects of the same partner
		// still go one at a time with the gap (four ACCESSTRADE merchants back to back hit its rate limit), and the
		// next round starts 2 minutes after this one ends.
		wait = 2 * time.Minute
		// Every project: its sync is on in its config file, or (no file yet) in its SQLite setting.
		rows, err := s.pool.Query(ctx, `SELECT DISTINCT c.tenant_id, c.project_id, p.advertiser_id FROM campaigns c JOIN projects p ON p.id = c.project_id`)
		if err != nil {
			continue
		}
		type job struct{ tenant, project uuid.UUID }
		groups := map[uuid.UUID][]job{}
		for rows.Next() {
			var j job
			var adv uuid.UUID
			if rows.Scan(&j.tenant, &j.project, &adv) == nil {
				groups[adv] = append(groups[adv], j)
			}
		}
		rows.Close()
		var wg sync.WaitGroup
		for _, jobs := range groups {
			wg.Add(1)
			go func(jobs []job) {
				defer wg.Done()
				defer recoverPanic("partner sync")
				ran := false
				for _, j := range jobs {
					jctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
					if config, _ := s.partnerSyncView(jctx, j.tenant, j.project); !config.Enabled {
						cancel()
						continue
					}
					if ran {
						select {
						case <-ctx.Done():
							cancel()
							return
						case <-time.After(partnerSyncGap):
						}
					}
					ran = true
					if _, err := s.syncProject(jctx, j.tenant, j.project); err != nil {
						slog.Warn("partner sync", "project", j.project, "err", err.Error())
					}
					cancel()
				}
			}(jobs)
		}
		wg.Wait()
	}
}

// applyProjectStatuses lets the project's status map (tab Trạng thái) decide ACCESSTRADE statuses too: the key is
// "<status>_<is_confirmed>" (1_1 = duyệt + đã đối soát), then "<status>". Unmapped rows keep the built-in reading.
func applyProjectStatuses(rows []atTransaction, m map[string]string, bases map[string]string) {
	if len(m) == 0 {
		return
	}
	for _, t := range rows {
		st, conf := str(t["status"]), str(t["is_confirmed"])
		v := lookupStatus(m, st+"_"+conf)
		if v == "" {
			v = lookupStatus(m, st)
		}
		base, ok := bases[v]
		if !ok {
			continue
		}
		// Preserve partner values before translating the money state. Offline remapping needs the original status.
		params, exists := t["_params"].(map[string]string)
		if !exists {
			params = flatParams(t)
			t["_params"] = params
		}
		params["_biz_status"] = ""
		if !baseStatuses[v] {
			params["_biz_status"] = v
		}
		switch base {
		case "pending":
			t["status"], t["is_confirmed"] = "0", "0"
		case "hold":
			t["status"], t["is_confirmed"] = "1", "0"
		case "approved":
			t["status"], t["is_confirmed"] = "1", "1"
		case "rejected", "cancelled":
			t["status"] = "2"
		}
		if !baseStatuses[v] {
			t["_biz_status"] = v
		}
	}
}

// rowParams: the flat partner fields of a fetched row (both sources).
func rowParams(t atTransaction) map[string]string {
	if p, ok := t["_params"].(map[string]string); ok {
		return p
	}
	return flatParams(t)
}

// onlyRows keeps the orders that belong to the project (OnlyField / OnlyValues, compared ignoring case).
func onlyRows(rows []atTransaction, cfg partnerSyncConfig) []atTransaction {
	if cfg.OnlyField == "" || len(cfg.OnlyValues) == 0 {
		return rows
	}
	keep := make([]atTransaction, 0, len(rows))
	for _, t := range rows {
		v := strings.TrimSpace(rowParams(t)[cfg.OnlyField])
		for _, want := range cfg.OnlyValues {
			if strings.EqualFold(v, want) {
				keep = append(keep, t)
				break
			}
		}
	}
	return keep
}

// dropOutsideRows removes orders the project no longer takes (outside OnlyField / OnlyValues) — only those still
// unassigned, not paid and with no ledger line; they remain at the partner and come back if the filter is lifted.
func (s *Server) dropOutsideRows(ctx context.Context, tenant, campaign uuid.UUID, cfg partnerSyncConfig) int64 {
	if cfg.OnlyField == "" || len(cfg.OnlyValues) == 0 {
		return 0
	}
	lower := make([]string, 0, len(cfg.OnlyValues))
	for _, v := range cfg.OnlyValues {
		lower = append(lower, strings.ToLower(strings.TrimSpace(v)))
	}
	tag, err := s.pool.Exec(ctx, `
DELETE FROM conversions c
WHERE c.tenant_id = $1 AND c.campaign_id = $2 AND c.publisher_id IS NULL AND c.status <> 'paid'
  AND (c.metadata::jsonb -> 'params') ? $3
  AND lower(trim(c.metadata::jsonb -> 'params' ->> $3)) <> ALL($4)
  AND NOT EXISTS (SELECT 1 FROM ledger_entries l WHERE l.conversion_id = c.id)
  AND NOT EXISTS (SELECT 1 FROM earnings e WHERE e.conversion_id = c.id)`, tenant, campaign, cfg.OnlyField, lower)
	if err != nil {
		slog.Warn("partner sync: drop outside rows", "err", err.Error())
		return 0
	}
	return tag.RowsAffected()
}
