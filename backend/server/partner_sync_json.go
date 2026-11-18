package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/3rdvn/affiliate-saas/backend/internal/integration"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
	"github.com/google/uuid"
)

// Paths are dotted JSON object keys. The advertiser owns the host/authentication;
// each project owns the transaction endpoint, filtering, pagination and field meanings.
type genericSyncConfig struct {
	Endpoint        string            `json:"endpoint"`
	RowsPath        string            `json:"rows_path"`
	TotalPath       string            `json:"total_path"`
	Query           map[string]string `json:"query"`
	PageParam       string            `json:"page_param"`
	LimitParam      string            `json:"limit_param"`
	PageSize        int               `json:"page_size"`
	FilterField     string            `json:"filter_field"`
	FilterValue     string            `json:"filter_value"`
	OrderField      string            `json:"order_field"`
	StatusField     string            `json:"status_field"`
	SaleField       string            `json:"sale_field"`
	SaleMissingZero bool              `json:"sale_missing_zero"`
	PayoutField     string            `json:"payout_field"`
	TimeField       string            `json:"time_field"`
	TimeFormat      string            `json:"time_format"`
	QueryDateFormat string            `json:"query_date_format"`
	SuccessField    string            `json:"success_field"`
	SuccessValue    string            `json:"success_value"`
	StatusMap       map[string]string `json:"status_map"`
	// ValueStatus: partner status → unit status for an order that already carries a value (owner, 2026-10-24, Ecomobi
	// for TNEX: everything not reconciled is "pending", but a pending conversion with a disbursed value is "thành
	// công, chưa hậu kiểm" → e.g. {"pending": "da_giai_ngan"}).
	ValueStatus map[string]string `json:"value_status,omitempty"`
	// MaxDays: the partner answers at most this many days per call (Permate ~30); longer ranges are read in pieces.
	MaxDays int `json:"max_days,omitempty"`
	// Method POST sends Body as JSON (Permate, owner 2026-10-02: "Get List Conversion" is POST with start_date,
	// end_date, timezone, page, limit, offer_ids in the body). Text values take the same {since} {until} {page}
	// {limit} … placeholders as Query; the page / limit parameters go into the body too.
	Method string         `json:"method,omitempty"`
	Body   map[string]any `json:"body,omitempty"`
	// A status not in the map is added to it as the partner sends it, held as pending until the owner assigns it
	// (owner, 2026-10-01: add every status, the owner decides approved / rejected). StrictStatus stops instead.
	StrictStatus bool `json:"strict_status"`
	// GroupField splits statuses into groups (FE Credit: eligibility ELIGIBLE / INELIGIBLE). The map is read as
	// "<group> · <status>", then "<group>", then "<status>".
	GroupField string `json:"group_field"`
	// Bases: business status key → money state (set from Cài đặt → Trạng thái đơn before normalizing).
	Bases map[string]string `json:"-"`
}

// statusKey: the map key for one row, and the keys tried in order.
func statusKeys(row map[string]any, c genericSyncConfig) (string, []string) {
	st := strings.TrimSpace(str(jsonPath(row, c.StatusField)))
	if c.GroupField == "" {
		return st, []string{st}
	}
	g := strings.TrimSpace(str(jsonPath(row, c.GroupField)))
	if g == "" {
		return st, []string{st}
	}
	if st == "" {
		return g, []string{g}
	}
	full := g + " · " + st
	return full, []string{full, g, st}
}

// lookupStatus: exact key first, then the same words ignoring case and spaces at the ends.
func lookupStatus(m map[string]string, v string) string {
	if s, ok := m[v]; ok {
		return s
	}
	t := strings.ToLower(strings.TrimSpace(v))
	for k, s := range m {
		if strings.ToLower(strings.TrimSpace(k)) == t {
			return s
		}
	}
	return ""
}

func (s *Server) partnerSyncView(ctx context.Context, tenant, project uuid.UUID) (partnerSyncConfig, advertiserProfile) {
	c := s.partnerSync(ctx, tenant, project)
	p, err := s.q.GetProject(ctx, dbgen.GetProjectParams{TenantID: tenant, ID: project})
	if err != nil {
		return c, advertiserProfile{}
	}
	profile := s.advertiserProfiles(ctx, tenant)[p.AdvertiserID.String()]
	u, _ := url.Parse(profile.APIURL)
	// Old UI wrote an ACCESSTRADE configuration even on unrelated advertisers.
	// Expose an unconfigured JSON source rather than attempting that import.
	if c.Source == "accesstrade" && (u == nil || !strings.EqualFold(u.Hostname(), "api.accesstrade.vn")) {
		c.Source, c.Enabled = "json", false
	}
	if c.Source == "json" && c.API.Endpoint == "" && u != nil && u.Path != "" && u.Path != "/" && !strings.Contains(strings.ToLower(u.Path), "offer") {
		c.API.Endpoint = u.EscapedPath()
	}
	return c, profile
}

func validateGenericSync(c genericSyncConfig, importing bool) error {
	if c.TimeFormat != "" && c.TimeFormat != "unix_ms" && c.TimeFormat != "unix" && c.TimeFormat != "local_vn" {
		return errors.New("Định dạng thời gian không hợp lệ")
	}
	if c.QueryDateFormat != "" && c.QueryDateFormat != "dmy_hms" && c.QueryDateFormat != "ymd_hm" {
		return errors.New("Định dạng ngày truy vấn không hợp lệ")
	}
	if (c.SuccessField == "") != (c.SuccessValue == "") {
		return errors.New("Điền cả trường và giá trị xác nhận API thành công")
	}
	if c.Method != "" && c.Method != "GET" && c.Method != "POST" {
		return errors.New("Phương thức API chỉ GET hoặc POST")
	}
	if len(c.Body) > 32 {
		return errors.New("Tối đa 32 tham số body")
	}
	for k := range c.Body {
		if secretParam(k) || len(k) > 64 {
			return errors.New("Tham số body không hợp lệ; API key dùng từ nhà quảng cáo")
		}
	}
	if len(c.Query) > 32 || len(c.StatusMap) > 300 {
		return errors.New("Tối đa 32 tham số / trạng thái")
	}
	for k, v := range c.Query {
		if secretParam(k) || len(k) > 64 || len(v) > 500 {
			return errors.New("Tham số API không hợp lệ; API key dùng từ nhà quảng cáo")
		}
	}
	for _, v := range []string{c.RowsPath, c.TotalPath, c.FilterField, c.OrderField, c.StatusField, c.SaleField, c.PayoutField, c.TimeField, c.SuccessField} {
		if len(v) > 64 || secretParam(v) {
			return errors.New("Đường dẫn trường không hợp lệ")
		}
	}
	if c.PageSize < 0 || c.PageSize > 1000 || secretParam(c.PageParam) || secretParam(c.LimitParam) {
		return errors.New("Phân trang không hợp lệ")
	}
	if importing && (c.Endpoint == "" || c.OrderField == "" || c.StatusField == "") {
		return errors.New("Cần API lấy giao dịch, trường mã đơn và trường trạng thái trước khi đồng bộ")
	}
	if (c.FilterField == "") != (c.FilterValue == "") {
		return errors.New("Điền cả trường và giá trị lọc dự án")
	}
	return nil
}

func genericSyncURL(profile advertiserProfile, c genericSyncConfig) (*url.URL, error) {
	base, err := url.Parse(profile.APIURL)
	if err != nil || base.Scheme != "https" || base.Hostname() == "" || base.User != nil {
		return nil, errors.New("Nhà quảng cáo cần URL API HTTPS hợp lệ")
	}
	ref, err := url.Parse(c.Endpoint)
	if err != nil || c.Endpoint == "" || !strings.HasPrefix(c.Endpoint, "/") || ref.Host != "" || ref.Scheme != "" || ref.RawQuery != "" || ref.Fragment != "" || ref.User != nil {
		return nil, errors.New("Nhập đường dẫn API giao dịch bắt đầu bằng /; tham số đặt riêng bên dưới")
	}
	u := base.ResolveReference(ref)
	if u.Host != base.Host {
		return nil, errors.New("API giao dịch phải cùng máy chủ với kết nối nhà quảng cáo")
	}
	return u, nil
}

func jsonPath(v any, path string) any {
	if path == "" {
		return v
	}
	for _, key := range strings.Split(path, ".") {
		obj, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = obj[key]
	}
	return v
}

func scalarParams(v map[string]any) map[string]string {
	out := map[string]string{}
	var walk func(map[string]any, string, int)
	walk = func(obj map[string]any, prefix string, depth int) {
		if depth > 8 {
			return
		}
		keys := make([]string, 0, len(obj))
		for k := range obj {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, key := range keys {
			name := prefix + key
			if secretParam(name) || len(name) > 64 {
				continue
			}
			if nested, ok := obj[key].(map[string]any); ok {
				walk(nested, name+".", depth+1)
				continue
			}
			switch obj[key].(type) {
			case string, json.Number, float64, bool:
				out[name] = str(obj[key])
			}
		}
	}
	walk(v, "", 0)
	return out
}

// Keep amounts, dates and states useful for mapping while masking unknown or
// personal fields. Credentials have already been excluded from source fields.
// sourceSample: a short example of a partner field for choosing report columns. Only personal data is masked
// (phone, e-mail, name, ID number, address, birth date, IP, device ids, or a value that looks like a phone / ID /
// e-mail); everything else is shown as sent, cut to 40 characters.
func sourceSample(key, value string) string {
	k := strings.ToLower(key)
	for _, w := range []string{"phone", "sdt", "mobile", "msisdn", "email", "mail", "name", "ten", "cccd", "cmnd", "nid", "id_number", "national", "passport", "address", "dia_chi", "dob", "birth", "ip", "user_agent", "idfa", "gaid", "click_url", "referrer", "deeplink", "token"} {
		if k == w || strings.HasSuffix(k, "_"+w) || strings.HasPrefix(k, w+"_") || strings.Contains(k, "."+w) || (len(w) > 3 && strings.Contains(k, w)) {
			return maskValue(value)
		}
	}
	v := strings.TrimSpace(value)
	digits := strings.TrimLeft(v, "+")
	if strings.Contains(v, "@") && strings.Contains(v, ".") && !strings.Contains(v, " ") {
		return maskValue(v)
	}
	if n := len(digits); n >= 9 && n <= 12 && strings.Trim(digits, "0123456789") == "" {
		return maskValue(v)
	}
	if r := []rune(v); len(r) > 40 {
		return string(r[:40]) + "…"
	}
	return v
}

// retryPause: wait before trying a partner again after a failed connection (shortened in tests).
var retryPause = 15 * time.Second

// netReason: why a call failed (timeout, refused…), without the address, which may carry the key.
func netReason(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return err.Error()
}

// fillBody puts the {since} {until} {merchant} … values into body text, also inside nested objects
// (Scaleo: "filters": {"offers": "{merchant}"}). A value that is exactly "{merchant_ids}" becomes the list of numbers
// typed in Merchant (owner, 2026-11-13: Permate takes "offer_ids": [2847]; the offer is now set on the web, not in
// the file — typing 2847 in Merchant did nothing before).
func fillBody(v any, r *strings.Replacer, ids []any) any {
	switch t := v.(type) {
	case string:
		if t == merchantIDsToken {
			return ids
		}
		return r.Replace(t)
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			out[k] = fillBody(x, r, ids)
		}
		return out
	}
	return v
}

const merchantIDsToken = "{merchant_ids}"

// usesMerchantIDs: the API body takes its offer ids from Merchant.
func usesMerchantIDs(c genericSyncConfig) bool {
	var walk func(v any) bool
	walk = func(v any) bool {
		switch t := v.(type) {
		case string:
			return t == merchantIDsToken
		case map[string]any:
			for _, x := range t {
				if walk(x) {
					return true
				}
			}
		}
		return false
	}
	for _, v := range c.Body {
		if walk(v) {
			return true
		}
	}
	return false
}

// merchantIDs: "2847, 2848" → [2847 2848]; nil when the text is not a list of numbers.
func merchantIDs(text string) []any {
	var out []any
	for _, part := range strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == ';' || r == ' ' }) {
		n, err := strconv.ParseInt(part, 10, 64)
		if err != nil || n <= 0 {
			return nil
		}
		out = append(out, n)
	}
	return out
}

func fetchGenericSync(ctx context.Context, client *http.Client, profile advertiserProfile, key string, cfg partnerSyncConfig, since, until time.Time) ([]map[string]any, error) {
	step := time.Duration(cfg.API.MaxDays) * 24 * time.Hour
	if step <= 0 || until.Sub(since) <= step {
		return fetchGenericPages(ctx, client, profile, key, cfg, since, until, false)
	}
	var all []map[string]any
	seen := map[string]bool{} // pieces touch at their ends: an order on the boundary comes twice
	for from := since; from.Before(until); from = from.Add(step) {
		to := from.Add(step)
		if to.After(until) {
			to = until
		}
		rows, err := fetchGenericPages(ctx, client, profile, key, cfg, from, to, false)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			id := str(jsonPath(r, cfg.API.OrderField))
			if id != "" && seen[id] {
				continue
			}
			seen[id] = true
			all = append(all, r)
		}
		if to.Before(until) {
			select { // the partner limits how fast it is called
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(20 * time.Second):
			}
		}
	}
	return all, nil
}

func fetchGenericPages(ctx context.Context, client *http.Client, profile advertiserProfile, key string, cfg partnerSyncConfig, since, until time.Time, preview bool) ([]map[string]any, error) {
	c := cfg.API
	endpoint, err := genericSyncURL(profile, c)
	if err != nil {
		return nil, err
	}
	if profile.APIAuth == "unknown" || profile.APIAuth == "" {
		return nil, errors.New("Chọn cách gửi API key ở nhà quảng cáo trước khi đọc dữ liệu")
	}
	if client == nil {
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.TLSHandshakeTimeout = 30 * time.Second
		client = &http.Client{Timeout: 60 * time.Second, Transport: transport}
	}
	safeClient := *client
	safeClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	size := c.PageSize
	if size == 0 {
		size = 100
	}
	all := []map[string]any{}
	seenPages := map[string]bool{}
	fetched := 0
	for page := 1; page <= 50; page++ {
		if page > 1 {
			timer := time.NewTimer(time.Second)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, ctx.Err()
			case <-timer.C:
			}
		}
		u := *endpoint
		q := u.Query()
		layout := "2006-01-02"
		switch c.QueryDateFormat {
		case "dmy_hms":
			layout = "02-01-2006 15:04:05"
		case "ymd_hm":
			layout = "2006-01-02 15:04"
		}
		replacer := strings.NewReplacer("{since}", since.Format(layout), "{until}", until.Format(layout), "{merchant}", cfg.Merchant, "{pub_id}", profile.APIPubID, "{page}", strconv.Itoa(page), "{limit}", strconv.Itoa(size))
		for k, v := range c.Query {
			q.Set(k, replacer.Replace(v))
		}
		if c.PageParam != "" {
			q.Set(c.PageParam, strconv.Itoa(page))
		}
		if c.LimitParam != "" {
			q.Set(c.LimitParam, strconv.Itoa(size))
		}
		switch profile.APIAuth {
		case "query:token":
			q.Set("token", key)
		case "query:token_private":
			// Ecomobi (ECO): the conversion list takes the account's private token as ?token_private=.
			q.Set("token_private", key)
		case "query:api-key":
			// Scaleo networks (Dinos): ?api-key= on every affiliate API call.
			q.Set("api-key", key)
		case "header:x-api-key", "header:authorization-token", "header:authorization-bearer":
		default:
			return nil, errors.New("Cách xác thực API chưa được hỗ trợ")
		}
		u.RawQuery = q.Encode()
		method := http.MethodGet
		var payload []byte
		if c.Method == http.MethodPost {
			method = http.MethodPost
			body := map[string]any{}
			ids := merchantIDs(cfg.Merchant)
			if usesMerchantIDs(c) && len(ids) == 0 {
				// An empty offer list makes the partner answer "no orders" (VPBank UPL, 2026-11-13) — say so instead.
				return nil, errors.New("Chưa nhập mã offer ở ô Merchant (số, nhiều mã cách nhau dấu phẩy)")
			}
			for k, v := range c.Body {
				body[k] = fillBody(v, replacer, ids)
			}
			if c.PageParam != "" {
				body[c.PageParam] = page
			}
			if c.LimitParam != "" {
				body[c.LimitParam] = size
			}
			payload, _ = json.Marshal(body)
		}
		// A partner whose server is slow to answer (Dinos: TLS handshake timeout, 2026-10-07) gets two more tries.
		var resp *http.Response
		for attempt := 0; ; attempt++ {
			var reqBody io.Reader
			if payload != nil {
				reqBody = strings.NewReader(string(payload))
			}
			req, err := http.NewRequestWithContext(ctx, method, u.String(), reqBody)
			if err != nil {
				return nil, errors.New("Không tạo được yêu cầu API")
			}
			if reqBody != nil {
				req.Header.Set("Content-Type", "application/json")
			}
			req.Header.Set("Accept", "application/json")
			req.Header.Set("User-Agent", "3RDVN-HUB Partner Report Sync/1.0")
			switch profile.APIAuth {
			case "header:x-api-key":
				req.Header.Set("X-API-Key", key)
			case "header:authorization-token":
				req.Header.Set("Authorization", "Token "+key)
			case "header:authorization-bearer":
				req.Header.Set("Authorization", "Bearer "+key)
			}
			resp, err = safeClient.Do(req)
			// Too many calls (Permate answers 429 after a few in a minute, 2026-10-16): wait a minute, twice at most.
			if err == nil && resp.StatusCode == http.StatusTooManyRequests && attempt < 2 {
				resp.Body.Close()
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(65 * time.Second):
				}
				continue
			}
			if err == nil {
				break
			}
			if attempt == 2 || ctx.Err() != nil {
				return nil, fmt.Errorf("Không kết nối được API đối tác (%s)", trim(netReason(err), 80))
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(retryPause):
			}
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, (20<<20)+1))
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("API đối tác trả HTTP %d", resp.StatusCode)
		}
		if readErr != nil || len(body) > 20<<20 {
			return nil, errors.New("Không đọc đủ dữ liệu API")
		}
		var decoded any
		dec := json.NewDecoder(strings.NewReader(string(body)))
		dec.UseNumber()
		if dec.Decode(&decoded) != nil {
			return nil, errors.New("API phải trả JSON hợp lệ")
		}
		if c.SuccessField != "" && str(jsonPath(decoded, c.SuccessField)) != c.SuccessValue {
			return nil, errors.New("API đối tác báo không thành công; chưa nhập dữ liệu")
		}
		rows, ok := jsonPath(decoded, c.RowsPath).([]any)
		if !ok {
			return nil, errors.New("Không tìm thấy danh sách giao dịch; kiểm tra đường dẫn danh sách trong JSON")
		}
		rawPage, _ := json.Marshal(rows)
		if len(rows) > 0 && seenPages[string(rawPage)] {
			return nil, errors.New("API lặp trang; kiểm tra tham số phân trang")
		}
		seenPages[string(rawPage)] = true
		fetched += len(rows)
		for _, item := range rows {
			row, ok := item.(map[string]any)
			if !ok {
				return nil, errors.New("Mỗi giao dịch phải là một object JSON")
			}
			if c.FilterField != "" && str(jsonPath(row, c.FilterField)) != c.FilterValue {
				continue
			}
			all = append(all, row)
		}
		if preview {
			return all, nil
		}
		total := -1
		if c.TotalPath != "" {
			n, err := strconv.Atoi(str(jsonPath(decoded, c.TotalPath)))
			if err != nil || n < 0 {
				return nil, errors.New("Không đọc được tổng số giao dịch")
			}
			total = n
		}
		if total >= 0 && fetched >= total {
			return all, nil
		}
		if c.PageParam == "" {
			if total > fetched {
				return nil, errors.New("API còn dữ liệu; cần cấu hình phân trang")
			}
			return all, nil
		}
		if total < 0 && len(rows) < size {
			return all, nil
		}
		if len(rows) == 0 {
			return nil, errors.New("API thiếu trang; chưa nhập dữ liệu")
		}
	}
	return nil, errors.New("Vượt 50 trang; thu hẹp khoảng ngày đồng bộ")
}

func normalizeGenericRows(rows []map[string]any, c genericSyncConfig) ([]atTransaction, error) {
	out, _, err := normalizeGenericRowsAuto(rows, c)
	return out, err
}

// normalizeGenericRowsAuto also returns the statuses it guessed (AutoStatus), to be saved into the map.
func normalizeGenericRowsAuto(rows []map[string]any, c genericSyncConfig) ([]atTransaction, map[string]string, error) {
	added := map[string]string{}
	out, err := normalizeGenericRowsWith(rows, c, added)
	return out, added, err
}

func normalizeGenericRowsWith(rows []map[string]any, c genericSyncConfig, added map[string]string) ([]atTransaction, error) {
	result := make([]atTransaction, 0, len(rows))
	seen := map[string]bool{}
	for _, row := range rows {
		id := str(jsonPath(row, c.OrderField))
		if id == "" {
			return nil, errors.New("Giao dịch thiếu mã đơn; chưa nhập dữ liệu")
		}
		if seen[id] {
			return nil, errors.New("Mã đơn lặp; kiểm tra khóa duy nhất hoặc gộp sản phẩm trước khi nhập")
		}
		seen[id] = true
		label, tries := statusKeys(row, c)
		if strings.TrimSpace(label) == "" {
			// The partner sent no status at all (FE Credit does for some leads): its own row in the map.
			label, tries = "(trống)", []string{"(trống)"}
		}
		status := ""
		for _, k := range tries {
			if status = lookupStatus(c.StatusMap, k); status != "" {
				break
			}
		}
		if status == "" && !c.StrictStatus && strings.TrimSpace(label) != "" {
			// A plain word (rejected, approved, cancelled …) is taken at its meaning; anything else waits as pending
			// until the owner assigns it (owner, 2026-10-24: TNEX "rejected" showed as Chờ xử lý).
			status = lookupStatus(integration.DefaultMapping().Status, strings.ToLower(strings.TrimSpace(label)))
			if status == "" {
				status = "pending"
			}
			added[label] = status
		}
		biz := ""
		if b, ok := c.Bases[status]; ok && !baseStatuses[status] {
			biz, status = status, b
		}
		rawOf := func(status string) (string, string, error) {
			switch status {
			case "cancelled", "rejected":
				return "2", "0", nil
			case "pending":
				return "0", "0", nil
			case "hold":
				return "1", "0", nil
			case "approved":
				return "1", "1", nil
			}
			return "", "", fmt.Errorf("Trạng thái đối tác %q chưa được gán; gán ở Đồng bộ API rồi chạy lại (chưa nhập dữ liệu)", str(jsonPath(row, c.StatusField)))
		}
		raw, confirmed, err := rawOf(status)
		if err != nil {
			return nil, err
		}
		sale, payout := int64(0), int64(0)
		if c.SaleField != "" {
			value := jsonPath(row, c.SaleField)
			if c.SaleMissingZero && (value == nil || str(value) == "") {
				value = 0
			}
			sale, err = partnerAmount(value)
			if err != nil {
				return nil, err
			}
		}
		// A partner that may not know the order value (sale_missing_zero): its figure only fills an order that has
		// none — 0 / nothing never clears one, and a value already there (typed in Đối soát) is kept (owner,
		// 2026-11-18: Permate fills {sale_value} = số tiền giải ngân, 0 until it knows, and not always right).
		unknownSale := c.SaleMissingZero
		if v := lookupStatus(c.ValueStatus, label); v != "" && sale > 0 {
			status, biz = v, ""
			if b, ok := c.Bases[status]; ok && !baseStatuses[status] {
				biz, status = status, b
			}
			if raw, confirmed, err = rawOf(status); err != nil {
				return nil, err
			}
		}
		if c.PayoutField != "" {
			// "a+b+c" adds fields up (Ecomobi splits one order's payout into payout_approved / _pending / _rejected).
			for _, f := range strings.Split(c.PayoutField, "+") {
				part, err := partnerAmount(jsonPath(row, strings.TrimSpace(f)))
				if err != nil {
					return nil, err
				}
				payout += part
			}
		}
		params := scalarParams(row)
		if biz != "" {
			params["_biz_status"] = biz
		}
		normalized := atTransaction{"transaction_id": id, "status": raw, "is_confirmed": confirmed, "transaction_value": sale, "commission": payout, "_params": params}
		if unknownSale {
			normalized["_sale_unknown"] = true
		}
		if c.TimeField != "" {
			value := str(jsonPath(row, c.TimeField))
			stamp, err := time.Parse(time.RFC3339, value)
			if c.TimeFormat == "local_vn" {
				// "2026-09-23 10:42:11" or with microseconds, Vietnam time (Permate postback_time).
				stamp, err = time.ParseInLocation("2006-01-02 15:04:05.999999", value, time.FixedZone("ICT", 7*3600))
				if err != nil {
					return nil, fmt.Errorf("Thời gian giao dịch cần dạng YYYY-MM-DD HH:MM:SS (nhận %q)", trim(value, 40))
				}
			}
			if c.TimeFormat == "unix" {
				// Unix seconds.
				var seconds int64
				seconds, err = strconv.ParseInt(value, 10, 64)
				if err == nil && seconds > 0 {
					stamp = time.Unix(seconds, 0)
				} else {
					return nil, fmt.Errorf("Thời gian giao dịch cần Unix seconds dương (nhận %q)", trim(value, 40))
				}
			}
			if c.TimeFormat == "unix_ms" {
				var milliseconds int64
				milliseconds, err = strconv.ParseInt(value, 10, 64)
				if err == nil && milliseconds > 0 {
					stamp = time.UnixMilli(milliseconds)
				} else {
					return nil, fmt.Errorf("Thời gian giao dịch cần Unix milliseconds dương (nhận %q)", trim(value, 40))
				}
			}
			if err != nil {
				return nil, fmt.Errorf("Thời gian giao dịch cần dạng RFC3339 có múi giờ (nhận %q)", trim(value, 40))
			}
			normalized["transaction_time"] = stamp.UTC().Format(time.RFC3339Nano)
		}
		result = append(result, normalized)
	}
	return result, nil
}

// Preview reads a single page and never creates conversions or earnings.
func (s *Server) previewPartnerSync(w http.ResponseWriter, r *http.Request) {
	if uatOffline(w, r) { // owner, 2026-11-13: UAT never calls a partner with the real keys
		return
	}
	tenant, id, ok := s.syncProjectFor(w, r)
	if !ok {
		return
	}
	// Trying out an API set-up typed on the web is for projects still without a config file.
	if s.fileOwned(w, r, tenant, id, "Cấu hình API") {
		return
	}
	var cfg partnerSyncConfig
	if platformhttp.Decode(r, &cfg) != nil {
		badRequest(w, r, "invalid json")
		return
	}
	if err := validateGenericSync(cfg.API, false); err != nil {
		badRequest(w, r, err.Error())
		return
	}
	_, profile := s.partnerSyncView(r.Context(), tenant, id)
	project, err := s.q.GetProject(r.Context(), dbgen.GetProjectParams{TenantID: tenant, ID: id})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	key, err := s.advertiserAPIKey(r.Context(), project.AdvertiserID)
	if err != nil {
		badRequest(w, r, "Nhà quảng cáo chưa có API key")
		return
	}
	since, until := partnerSyncRange(cfg, time.Now())
	if cfg.Since != "" {
		if _, err = time.Parse("2006-01-02", cfg.Since); err != nil {
			badRequest(w, r, "Ngày bắt đầu không hợp lệ")
			return
		}
	}
	rows, err := fetchGenericPages(r.Context(), nil, profile, key, cfg, since, until, true)
	if err != nil {
		badRequest(w, r, err.Error())
		return
	}
	names := map[string]bool{}
	samples := []map[string]string{}
	for i, row := range rows {
		params := scalarParams(row)
		for k := range params {
			names[k] = true
		}
		if i < 3 {
			for k, v := range params {
				params[k] = sourceSample(k, v)
			}
			samples = append(samples, params)
		}
	}
	fields := make([]string, 0, len(names))
	for k := range names {
		fields = append(fields, k)
	}
	sort.Strings(fields)
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"fields": fields, "samples": samples, "count": len(rows), "first_page_only": true})
}

// partnerStatusValues: POST /projects/{id}/sync/statuses {draft config} — every distinct value of the status field
// across all pages the partner returns (with counts), so the owner picks and assigns them from a list. Only the
// status values leave the server; nothing is imported.
func (s *Server) partnerStatusValues(w http.ResponseWriter, r *http.Request) {
	if uatOffline(w, r) { // owner, 2026-11-13: UAT never calls a partner with the real keys
		return
	}
	tenant, id, ok := s.syncProjectFor(w, r)
	if !ok {
		return
	}
	// Trying out an API set-up typed on the web is for projects still without a config file.
	if s.fileOwned(w, r, tenant, id, "Cấu hình API") {
		return
	}
	var cfg partnerSyncConfig
	if platformhttp.Decode(r, &cfg) != nil {
		badRequest(w, r, "invalid json")
		return
	}
	if strings.TrimSpace(cfg.API.StatusField) == "" {
		badRequest(w, r, "Chọn trường trạng thái trước")
		return
	}
	if err := validateGenericSync(cfg.API, false); err != nil {
		badRequest(w, r, err.Error())
		return
	}
	_, profile := s.partnerSyncView(r.Context(), tenant, id)
	project, err := s.q.GetProject(r.Context(), dbgen.GetProjectParams{TenantID: tenant, ID: id})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	key, err := s.advertiserAPIKey(r.Context(), project.AdvertiserID)
	if err != nil {
		badRequest(w, r, "Nhà quảng cáo chưa có API key")
		return
	}
	since, until := partnerSyncRange(cfg, time.Now())
	rows, err := fetchGenericPages(r.Context(), nil, profile, key, cfg, since, until, false)
	if err != nil {
		badRequest(w, r, err.Error())
		return
	}
	counts := map[string]int{}
	labels := map[string]string{}
	for _, row := range rows {
		v, _ := statusKeys(row, cfg.API)
		if strings.TrimSpace(v) == "" {
			v = "(trống)"
		}
		counts[v]++
		if l := strings.TrimSpace(str(jsonPath(row, "status_label"))); l != "" && l != v {
			labels[v] = l
		}
	}
	type item struct {
		Value string `json:"value"`
		Label string `json:"label"`
		Count int    `json:"count"`
	}
	out := make([]item, 0, len(counts))
	for v, n := range counts {
		out = append(out, item{v, labels[v], n})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Count > out[j].Count })
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"rows": len(rows), "statuses": out})
}
