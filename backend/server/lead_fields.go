package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Report fields (owner, 2026-10-01): every partner names its postback macros differently (fullname, cus_name,
// phone_number, sdt …). The install keeps one list of standard fields; each campaign maps the partner's macro onto
// a standard field, and the orders and lead reports show those fields as columns for every campaign at once.
//
// The list and the per-campaign maps are configuration (SQLite). The values themselves arrive with the postback and
// stay on the conversion (Postgres, conversions.metadata → "params").

type leadField struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Kind  string `json:"kind"` // text | phone | email | money | date | id
	Mask  bool   `json:"mask"` // hidden in part from viewers who only see their own orders
}

const leadFieldsSetting = "lead_fields"

func campaignFieldMapSetting(id uuid.UUID) string { return "lead_field_map:" + id.String() }

func defaultLeadFields() []leadField {
	return []leadField{
		{Key: "customer_name", Label: "Tên khách hàng", Kind: "text"},
		{Key: "customer_phone", Label: "Số điện thoại", Kind: "phone", Mask: true},
		{Key: "customer_email", Label: "Email khách", Kind: "email", Mask: true},
		{Key: "id_number", Label: "CCCD / CMND", Kind: "id", Mask: true},
		{Key: "province", Label: "Tỉnh / Thành", Kind: "text"},
		{Key: "product", Label: "Sản phẩm / Gói", Kind: "text"},
		{Key: "amount", Label: "Số tiền đăng ký", Kind: "money"},
		{Key: "partner_status", Label: "Trạng thái phía đối tác", Kind: "text"},
		{Key: "reason", Label: "Lý do / ghi chú", Kind: "text"},
		{Key: "sub_id", Label: "Sub ID", Kind: "text"},
		{Key: "lead_time", Label: "Thời gian đăng ký", Kind: "date"},
	}
}

var leadKeyRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)

func cleanLeadFields(in []leadField) ([]leadField, string) {
	seen := map[string]bool{}
	out := make([]leadField, 0, len(in))
	for _, f := range in {
		f.Key = strings.ToLower(strings.TrimSpace(f.Key))
		f.Label = strings.TrimSpace(f.Label)
		if f.Label == "" && f.Key == "" {
			continue
		}
		if !leadKeyRe.MatchString(f.Key) {
			return nil, "Mã trường chỉ gồm chữ thường không dấu, số và dấu gạch dưới, bắt đầu bằng chữ: " + f.Key
		}
		if seen[f.Key] {
			return nil, "Trùng mã trường: " + f.Key
		}
		if f.Label == "" || utf8.RuneCountInString(f.Label) > 60 {
			return nil, "Tên trường phải có và tối đa 60 ký tự"
		}
		switch f.Kind {
		case "text", "phone", "email", "money", "date", "id":
		default:
			f.Kind = "text"
		}
		seen[f.Key] = true
		out = append(out, f)
	}
	if len(out) > 40 {
		return nil, "Tối đa 40 trường"
	}
	return out, ""
}

func (s *Server) leadFields(ctx context.Context, tenant uuid.UUID) []leadField {
	raw, _ := s.lite.TenantSetting(ctx, tenant, leadFieldsSetting)
	if strings.TrimSpace(raw) == "" {
		return defaultLeadFields()
	}
	var out []leadField
	if json.Unmarshal([]byte(raw), &out) != nil {
		return defaultLeadFields()
	}
	return out
}

// campaignFieldMap: standard field key → the partner's macro name for one campaign.
func (s *Server) campaignFieldMap(ctx context.Context, tenant, campaign uuid.UUID) map[string]string {
	out := map[string]string{}
	if f := s.projectConfigOK(ctx, tenant, s.campaignProject(ctx, tenant, campaign)); f != nil {
		for k, v := range f.LeadFields {
			out[k] = v
		}
		return out
	}
	raw, _ := s.lite.TenantSetting(ctx, tenant, campaignFieldMapSetting(campaign))
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	return out
}

// getLeadFields: GET /lead-fields — any signed-in member (the report needs it to draw its columns).
func (s *Server) getLeadFields(w http.ResponseWriter, r *http.Request) {
	tenant, _ := platformhttp.TenantID(r.Context())
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"fields": s.leadFields(r.Context(), tenant), "defaults": defaultLeadFields()})
}

// putLeadFields: PUT /lead-fields {fields} — settings.manage.
func (s *Server) putLeadFields(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	var body struct {
		Fields []leadField `json:"fields"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	clean, msg := cleanLeadFields(body.Fields)
	if msg != "" {
		badRequest(w, r, msg)
		return
	}
	tenant, _ := platformhttp.TenantID(r.Context())
	before := map[string]bool{}
	for _, f := range s.leadFields(r.Context(), tenant) {
		before[f.Key] = true
	}
	b, _ := json.Marshal(clean)
	if err := s.lite.SaveTenantSetting(r.Context(), tenant, leadFieldsSetting, string(b)); err != nil {
		writeInternal(w, r, err)
		return
	}
	var added []string
	for _, f := range clean {
		if !before[f.Key] {
			added = append(added, "lf_"+f.Key)
		}
	}
	s.showNewOrderColumns(r.Context(), tenant, added)
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"fields": clean, "defaults": defaultLeadFields()})
}

// showNewOrderColumns: a report field added in Cài đặt → Trường báo cáo also goes into the unit's saved columns of
// Đơn hàng (managers' view; the members' view keeps its own choice), after the report-field columns already there —
// a saved choice used to hide it on HUB while Đối soát showed it (owner, 2026-11-19: "bên hub vẫn có cái có cái ko").
func (s *Server) showNewOrderColumns(ctx context.Context, tenant uuid.UUID, cols []string) {
	if len(cols) == 0 {
		return
	}
	raw, _ := s.lite.TenantSetting(ctx, tenant, "columns:conversions")
	var saved []string
	if json.Unmarshal([]byte(raw), &saved) != nil || len(saved) == 0 {
		return // nothing saved: the default already shows every field that has values
	}
	at := len(saved)
	for i, c := range saved {
		if strings.HasPrefix(c, "lf_") {
			at = i + 1
		}
	}
	have := map[string]bool{}
	for _, c := range saved {
		have[c] = true
	}
	var add []string
	for _, c := range cols {
		if !have[c] {
			add = append(add, c)
		}
	}
	if len(add) == 0 {
		return
	}
	out := append(append(append([]string{}, saved[:at]...), add...), saved[at:]...)
	b, _ := json.Marshal(out)
	_ = s.lite.SaveTenantSetting(ctx, tenant, "columns:conversions", string(b))
}

// getCampaignFieldMap: GET /campaigns/{id}/field-map — the map plus the macro names this campaign's recent
// postbacks actually carried (names only, never the customer values).
func (s *Server) getCampaignFieldMap(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "campaigns", "campaigns.manage") {
		return
	}
	row, ok := s.campaignForOffer(w, r)
	if !ok {
		return
	}
	platformhttp.WriteData(w, http.StatusOK, s.fieldMapView(r.Context(), row.TenantID, row.ID))
}

func (s *Server) fieldMapView(ctx context.Context, tenant, campaign uuid.UUID) map[string]any {
	seen := map[string]bool{}
	configured := map[string]bool{}
	samples := []map[string]string{}
	if rows, err := s.pool.Query(ctx, `SELECT metadata FROM conversions WHERE tenant_id=$1 AND campaign_id=$2 ORDER BY created_at DESC LIMIT 50`, tenant, campaign); err == nil {
		for rows.Next() {
			var raw string
			var meta struct {
				Params map[string]string `json:"params"`
			}
			if rows.Scan(&raw) == nil && json.Unmarshal([]byte(raw), &meta) == nil {
				sample := map[string]string{}
				for k, v := range meta.Params {
					if !secretParam(k) {
						seen[k] = true
						sample[k] = sourceSample(k, v)
					}
				}
				if len(samples) < 3 && len(sample) > 0 {
					samples = append(samples, sample)
				}
			}
		}
		rows.Close()
	}
	partner := ""
	if row, err := s.q.GetCampaign(ctx, dbgen.GetCampaignParams{TenantID: tenant, ID: campaign}); err == nil {
		partner = s.projectPartner(ctx, tenant, row.ProjectID)
		parameters, _ := s.postbackParameters(ctx, tenant, row.ProjectID)
		for _, p := range parameters {
			configured[p.Name] = true
		}
	}
	if rows, err := s.pool.Query(ctx, `SELECT raw_body FROM postback_events WHERE tenant_id = $1 AND campaign_id = $2 ORDER BY created_at DESC LIMIT 50`, tenant, campaign); err == nil {
		for rows.Next() {
			var raw string
			if rows.Scan(&raw) == nil {
				for k := range rawPostbackKeys(raw) {
					seen[k] = true
				}
			}
		}
		rows.Close()
	}
	// Only what the partner sent: hide the app's own bookkeeping (_biz_status, sync_source) and the standard field
	// names the sync fills itself (lead_time, sub_id, partner_status…) — "Tự nhận theo mã" already covers those.
	internal := map[string]bool{"sync_source": true}
	for _, f := range s.leadFields(ctx, tenant) {
		internal[f.Key] = true
	}
	macros := make([]string, 0, len(seen))
	for k := range seen {
		if !secretParam(k) && !strings.HasPrefix(k, "_") && !internal[k] {
			macros = append(macros, k)
		}
	}
	sort.Strings(macros)
	available := make([]string, 0, len(configured))
	for k := range configured {
		if !secretParam(k) && !strings.HasPrefix(k, "_") && !internal[k] {
			available = append(available, k)
		}
	}
	sort.Strings(available)
	return map[string]any{"map": s.campaignFieldMap(ctx, tenant, campaign), "fields": s.leadFields(ctx, tenant), "seen": macros, "configured": available, "samples": samples,
		"partner_label": partnerLabels[partner], "catalog": partnerMacroNames(partner)}
}

// putCampaignFieldMap: PUT /campaigns/{id}/field-map {map: {field_key: macro}}.
func (s *Server) putCampaignFieldMap(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "campaigns", "campaigns.manage") {
		return
	}
	row, ok := s.campaignForOffer(w, r)
	if !ok {
		return
	}
	if s.fileOwned(w, r, row.TenantID, row.ProjectID, "Cột báo cáo") {
		return
	}
	var body struct {
		Map map[string]string `json:"map"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	known := map[string]bool{}
	for _, f := range s.leadFields(r.Context(), row.TenantID) {
		known[f.Key] = true
	}
	clean := map[string]string{}
	for k, v := range body.Map {
		v = strings.TrimSpace(strings.Trim(strings.TrimSpace(v), "{}"))
		if !known[k] || v == "" {
			continue
		}
		if len(v) > 64 || secretParam(v) {
			badRequest(w, r, "Tên macro tối đa 64 ký tự")
			return
		}
		clean[k] = v
	}
	b, _ := json.Marshal(clean)
	if err := s.lite.SaveTenantSetting(r.Context(), row.TenantID, campaignFieldMapSetting(row.ID), string(b)); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, s.fieldMapView(r.Context(), row.TenantID, row.ID))
}

// rawPostbackKeys reads the parameter names out of a stored postback body (a query string or a JSON object).
func rawPostbackKeys(raw string) map[string]bool {
	out := map[string]bool{}
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "{") {
		var obj map[string]any
		if json.Unmarshal([]byte(raw), &obj) == nil {
			for k := range obj {
				out[k] = true
			}
		}
		return out
	}
	if vals, err := url.ParseQuery(raw); err == nil {
		for k := range vals {
			out[k] = true
		}
	}
	return out
}

// secretParam: parameters that look like credentials are never kept with the order or offered as macros.
func secretParam(k string) bool {
	k = strings.ToLower(k)
	for _, bad := range []string{"token", "secret", "password", "passwd", "signature", "api_key", "apikey", "x-api-key", "hmac", "sign"} {
		if strings.Contains(k, bad) {
			return true
		}
	}
	return false
}

// mergeLeadParams keeps the partner's fields on the conversion: a later postback for the same order adds to or
// replaces what an earlier one sent.
func mergeLeadParams(existing string, params map[string]string) string {
	meta := map[string]any{}
	if strings.TrimSpace(existing) != "" {
		_ = json.Unmarshal([]byte(existing), &meta)
	}
	if len(params) == 0 {
		if existing == "" {
			return "{}"
		}
		return existing
	}
	kept := map[string]string{}
	if old, ok := meta["params"].(map[string]any); ok {
		for k, v := range old {
			if sv, ok := v.(string); ok {
				kept[k] = sv
			}
		}
	}
	for k, v := range params {
		if secretParam(k) || len(k) > 64 {
			continue
		}
		if len(kept) >= 80 && kept[k] == "" {
			continue
		}
		if utf8.RuneCountInString(v) > 500 {
			v = string([]rune(v)[:500])
		}
		kept[k] = v
	}
	meta["params"] = kept
	b, err := json.Marshal(meta)
	if err != nil {
		return existing
	}
	return string(b)
}

// leadValues resolves the standard fields of one conversion: the campaign's mapped macro first, then a parameter
// already named like the standard field.
func leadValues(fields []leadField, fmap map[string]string, metadata string, maskIt bool) map[string]string {
	var meta struct {
		Params map[string]string `json:"params"`
	}
	_ = json.Unmarshal([]byte(metadata), &meta)
	out := map[string]string{}
	if len(meta.Params) == 0 {
		return out
	}
	for _, f := range fields {
		// A value typed in Đối soát (Sửa case) wins over the partner's; " " means emptied by hand.
		v, edited := meta.Params[caseEditPrefix+f.Key]
		v = strings.TrimSpace(v)
		if edited {
			if v == "" {
				continue
			}
		} else if m := fmap[f.Key]; m != "" {
			v = strings.TrimSpace(meta.Params[m])
		}
		if v == "" && !edited {
			v = strings.TrimSpace(meta.Params[f.Key])
		}
		if v == "" {
			continue
		}
		if maskIt && f.Mask {
			v = maskValue(v)
		}
		out[f.Key] = v
	}
	return out
}

func maskValue(v string) string {
	r := []rune(v)
	if at := strings.IndexRune(v, '@'); at > 0 {
		name := []rune(v[:at])
		if len(name) <= 2 {
			return string(name[:1]) + "***" + v[at:]
		}
		return string(name[:2]) + "***" + v[at:]
	}
	switch {
	case len(r) <= 4:
		return strings.Repeat("*", len(r))
	case len(r) <= 7:
		return string(r[:1]) + strings.Repeat("*", len(r)-3) + string(r[len(r)-2:])
	default:
		return string(r[:3]) + strings.Repeat("*", len(r)-6) + string(r[len(r)-3:])
	}
}

// attachLeadFields adds "fields" to each listed conversion.
func (s *Server) attachLeadFields(ctx context.Context, tenant uuid.UUID, out []map[string]any, maskIt bool) {
	if len(out) == 0 {
		return
	}
	ids := make([]uuid.UUID, 0, len(out))
	for _, row := range out {
		if id, ok := row["id"].(uuid.UUID); ok {
			ids = append(ids, id)
		}
	}
	metas := map[uuid.UUID]string{}
	rows, err := s.pool.Query(ctx, `SELECT id, metadata FROM conversions WHERE tenant_id = $1 AND id = ANY($2)`, tenant, ids)
	if err != nil {
		return
	}
	for rows.Next() {
		var id uuid.UUID
		var meta string
		if rows.Scan(&id, &meta) == nil {
			metas[id] = meta
		}
	}
	rows.Close()
	changed := s.statusLastChange(ctx, tenant, ids)
	fields := s.leadFields(ctx, tenant)
	firstOfBase := map[string]string{"paid": ""}
	for _, st := range s.orderStatuses(ctx, tenant) {
		if _, ok := firstOfBase[st.Base]; !ok {
			firstOfBase[st.Base] = st.Key
		}
	}
	if k := firstOfBase["approved"]; k != "" {
		firstOfBase["paid"] = k
	}
	maps := map[uuid.UUID]map[string]string{}
	for _, row := range out {
		id, _ := row["id"].(uuid.UUID)
		camp, _ := row["campaign_id"].(uuid.UUID)
		fmap, ok := maps[camp]
		if !ok {
			fmap = s.campaignFieldMap(ctx, tenant, camp)
			maps[camp] = fmap
		}
		row["fields"] = leadValues(fields, fmap, metas[id], maskIt)
		var meta struct {
			Params map[string]string `json:"params"`
		}
		_ = json.Unmarshal([]byte(metas[id]), &meta)
		// The unit's own order status (Cài đặt → Trạng thái đơn): the one the order carries, else the first unit status
		// of the same money kind, so every order reads in the unit's words and filters on one list.
		biz := meta.Params["_biz_status"]
		if biz == "" {
			biz = firstOfBase[fmt.Sprint(row["status"])]
		}
		if biz != "" {
			row["biz_status"] = biz
		}
		row["status_key"] = biz
		if biz == "" {
			row["status_key"] = row["status"]
		}
		if meta.Params["sync_source"] != "" {
			row["partner_order_id"] = meta.Params["transaction_id"]
			row["partner_conversion_id"] = meta.Params["conversion_id"]
		}
		// Ngày cập nhật (owner, 2026-10-31: "Lên đơn ngày nào cập nhật ngày đó, đến thời điểm mà phát sinh thêm thời
		// gian cập nhật"): the day the order came in, moved only by a real change HUB recorded (statusLastChange) —
		// FE Credit dates its own steps, so its newest dated step counts too. HUB's own last write stays as
		// hub_updated_at; every step stays in Lịch sử xử lý. Typed-in leads keep HUB's time: HUB is their source.
		if meta.Params["sync_source"] != "landing" {
			row["hub_updated_at"] = row["updated_at"]
			created, _ := row["created_at"].(time.Time)
			t, ok := changed[id]
			if _, fe := meta.Params["status_histories"]; fe {
				if ft, fok := partnerUpdatedAt(meta.Params); fok && (!ok || ft.After(t)) {
					t, ok = ft, true
				}
			}
			if ok && (created.IsZero() || t.After(created)) {
				row["updated_at"] = t.UTC()
			} else if c, has := row["created_at"]; has {
				row["updated_at"] = c
			}
		}
		// The newest step and who made it — the customer in the app or the partner (phone order cards, 2026-10-24).
		if text := lastPartnerStep(meta.Params); text != "" {
			row["last_step"] = map[string]string{"text": text, "actor": stepActor(text)}
		}
		// The partner's link for the customer to go on (FE Credit), for Sao chép deeplink in the order card.
		if d := meta.Params["deeplink"]; strings.HasPrefix(d, "https://") {
			row["deeplink"] = d
		}
		// FE Credit (HTFN): Trans_id is its trans_id (the order id already), conversion_id is its AppID.
		if meta.Params["trans_id"] != "" && meta.Params["app_id"] != "" {
			row["partner_conversion_id"] = meta.Params["app_id"]
		}
	}
}
