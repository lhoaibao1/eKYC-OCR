package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/3rdvn/affiliate-saas/backend/internal/commission"
	"github.com/3rdvn/affiliate-saas/backend/internal/integration"
	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Tab Conversion of the Đối soát app (owner, 2026-10-31: "tab này sẽ có đầy đủ thông tin của lead/dữ liệu luôn. Có
// thêm case thủ công nha vì có nhiều đơn lost phải update thủ công lên"; manual cases: admin only, straight to
// approved). Every order in reach, whatever its status, with the unit's standard lead fields (Cài đặt → Trường báo
// cáo; masked fields stay masked for anyone below the whole unit) and the partner's own parameters.

const reconcileConvPageMax = 200

// GET /reconcile/conversions?page=&size=&q=&status=&campaign=
func (s *Server) reconcileConversions(w http.ResponseWriter, r *http.Request) {
	if !s.featureGate(w, r, "doi_soat") || !s.allow(w, r, "finance", "reconcile.read") {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	scope := s.dataScope(r)
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	size, _ := strconv.Atoi(q.Get("size"))
	page = max(page, 1)
	if size < 1 || size > reconcileConvPageMax {
		size = 50
	}
	search := strings.ToLower(strings.TrimSpace(q.Get("q")))
	status := strings.TrimSpace(q.Get("status"))
	campaign := strings.ToUpper(strings.TrimSpace(q.Get("campaign")))
	rows, err := s.pool.Query(ctx, reconcileConvSelect+`
WHERE c.tenant_id = $1 AND ($2 = '' OR c.status = $2) AND ($3 = '' OR upper(cp.slug) = $3)
ORDER BY c.created_at DESC, c.id`, tenant, status, campaign)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	var list []reconcileConvRow
	for rows.Next() {
		var c reconcileConvRow
		if err := c.scan(rows); err != nil {
			rows.Close()
			writeInternal(w, r, err)
			return
		}
		if !scope.Order(c.pub, c.project) {
			continue
		}
		if search != "" && !strings.Contains(strings.ToLower(c.order+" "+c.code+" "+c.partner+" "+c.sale+" "+c.meta), search) {
			continue
		}
		list = append(list, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		writeInternal(w, r, err)
		return
	}
	total := len(list)
	from := min((page-1)*size, total)
	to := min(from+size, total)
	fields := s.leadFields(ctx, tenant)
	out := s.reconcileConvItems(ctx, tenant, scope.All, fields, list[from:to])
	cols := make([]map[string]string, 0, len(fields))
	for _, f := range fields {
		cols = append(cols, map[string]string{"key": f.Key, "label": f.Label})
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"items": out, "total": total, "page": page, "size": size, "fields": cols, "can_create": s.canManualCase(r), "can_edit": s.canManualCase(r)})
}

// canManualCase: only an admin of the whole unit adds a case by hand.
func (s *Server) canManualCase(r *http.Request) bool {
	return s.dataScope(r).All && s.can(r, "settings.manage")
}

// POST /reconcile/conversions {campaign_code, order, publisher_id?, click_id?, params?: {sub1: …}, sale_amount, approved_on?, note, lead: {key: value}}
// — a lost order typed in by hand. It goes through the same path as a partner's order (applyOrder): commission,
// manager shares and earnings as usual, approved at once, marked "Thủ công" with who added it and why.
func (s *Server) createManualCase(w http.ResponseWriter, r *http.Request) {
	if !s.featureGate(w, r, "doi_soat") {
		return
	}
	if !s.canManualCase(r) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "chỉ admin thêm case thủ công")
		return
	}
	var body manualCase
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	actor, _ := platformhttp.UserID(r.Context())
	id, err := s.addManualCase(r.Context(), s.tenantOf(r), actor, body)
	if err != nil {
		var bad caseInputError
		if errors.As(err, &bad) {
			badRequest(w, r, bad.msg)
			return
		}
		writeInternal(w, r, err)
		return
	}
	s.dsNotify(s.tenantOf(r), s.dsFinanceTeam(r.Context(), s.tenantOf(r)), "manual_case", "Case thủ công "+strings.TrimSpace(body.Order)+" ("+strings.ToUpper(body.Campaign)+")", strings.TrimSpace(body.Note), "conversion")
	platformhttp.WriteData(w, http.StatusCreated, map[string]any{"id": id})
}

// manualCase: one order typed in (Thêm case thủ công) or one row of a file (Nhập file, reconcile_import.go).
type manualCase struct {
	Campaign   string            `json:"campaign_code"`
	Order      string            `json:"order"`
	Publisher  uuid.UUID         `json:"publisher_id"`
	SaleAmount int64             `json:"sale_amount"`
	Payout     *int64            `json:"advertiser_payout"`
	ApprovedOn string            `json:"approved_on"`
	Note       string            `json:"note"`
	Lead       map[string]string `json:"lead"`
	Status     string            `json:"status"` // approved (default) | pending | rejected — a file can bring any of them
	Level      string            `json:"level"`  // Mức hoa hồng (High / ETB …); empty = the campaign's rule
	Source     string            `json:"-"`      // "manual" (form) | "file"
	// A file row (owner, 2026-11-20: "nhập mà biết var hay click đó của sale nào thì t chọn mẹ cho t"): every column
	// the partner sent (kept as the order's partner parameters), the HUB click found in it, and leave-unassigned when
	// no sale could be found (the order waits in Gán Publisher).
	// The form too (owner, 2026-11-22: "Thêm case thủ công lại không có các trường var, clickid, subid … rồi các tham
	// số"): the HUB click id and the partner's sub/var parameters; with no sale picked the sale is found from them the
	// way the partner sync does (click id, member code in the project's sub, click time).
	Params     map[string]string `json:"params"`
	ClickID    string            `json:"click_id"`
	Unassigned bool              `json:"-"`
}

// caseInputError: something wrong in what was typed or in a file row (shown as is).
type caseInputError struct{ msg string }

func (e caseInputError) Error() string { return e.msg }

// addManualCase: the order goes through the same path as a partner's (applyOrder) — commission, manager shares and
// earnings as usual — marked "Thủ công" with who added it and why.
func (s *Server) addManualCase(ctx context.Context, tenant, actor uuid.UUID, body manualCase) (uuid.UUID, error) {
	bad := func(msg string) (uuid.UUID, error) { return uuid.Nil, caseInputError{msg} }
	order := strings.TrimSpace(body.Order)
	note := strings.TrimSpace(body.Note)
	status := strings.TrimSpace(body.Status)
	if status == "" {
		status = "approved"
	}
	switch {
	case order == "" || utf8.RuneCountInString(order) > 120:
		return bad("nhập mã đơn (tối đa 120 ký tự)")
	case body.Publisher == uuid.Nil && strings.TrimSpace(body.ClickID) == "" && !body.Unassigned && len(body.Params) == 0:
		return bad("chọn sale, hoặc nhập click id / tham số có mã thành viên")
	case strings.TrimSpace(body.ClickID) != "" && !clickIDPattern.MatchString(strings.TrimSpace(body.ClickID)):
		return bad("click id của HUB có dạng clk_…")
	case body.SaleAmount < 0 || body.SaleAmount > 1_000_000_000_000 || (body.Payout != nil && (*body.Payout < 0 || *body.Payout > 1_000_000_000_000)):
		return bad("số tiền không hợp lệ")
	case note == "" || utf8.RuneCountInString(note) > 500:
		return bad("ghi lý do thêm thủ công (tối đa 500 ký tự)")
	case status != "approved" && status != "pending" && status != "rejected":
		return bad("trạng thái phải là Đã duyệt, Chờ duyệt hoặc Từ chối")
	}
	now := time.Now().In(vnZone)
	var approved *time.Time
	if body.ApprovedOn != "" {
		d, err := time.ParseInLocation("2006-01-02", body.ApprovedOn, vnZone)
		if err != nil || d.After(now) {
			return bad("ngày duyệt không hợp lệ (không được ở tương lai)")
		}
		d = d.Add(12 * time.Hour)
		approved = &d
	}
	var campID uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT id FROM campaigns WHERE tenant_id = $1 AND upper(slug) = upper($2)`, tenant, strings.TrimSpace(body.Campaign)).Scan(&campID); err != nil {
		return bad("chọn chiến dịch")
	}
	var dup int
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM conversions WHERE tenant_id = $1 AND campaign_id = $2 AND external_order_id = $3`, tenant, campID, order).Scan(&dup)
	if dup > 0 {
		return bad("đơn " + order + " đã có trong chiến dịch này")
	}
	params := map[string]string{}
	for k, v := range body.Params {
		if v = strings.TrimSpace(v); k != "" && !strings.HasPrefix(k, "_") && v != "" && utf8.RuneCountInString(v) <= 500 {
			params[k] = v
		}
	}
	known := map[string]bool{}
	for _, f := range s.leadFields(ctx, tenant) {
		known[f.Key] = true
	}
	for k, v := range body.Lead {
		if v = strings.TrimSpace(v); known[k] && v != "" && utf8.RuneCountInString(v) <= 300 {
			params[k] = v
		}
	}
	if l := strings.TrimSpace(body.Level); l != "" {
		params["_level"] = l
	}
	body.ClickID = clickIDPattern.FindString(strings.TrimSpace(body.ClickID))
	if body.Publisher == uuid.Nil && body.ClickID == "" && !body.Unassigned {
		var project uuid.UUID
		_ = s.pool.QueryRow(ctx, `SELECT project_id FROM campaigns WHERE id = $1`, campID).Scan(&project)
		codes, err := s.memberCodePublishers(ctx, tenant)
		if err != nil {
			return uuid.Nil, err
		}
		pub, click, _ := s.reportImportSale(ctx, tenant, campID, s.partnerSync(ctx, tenant, project), params, codes)
		keys := make([]string, 0, len(body.Params))
		for k := range body.Params {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		if pub == uuid.Nil && click == "" { // a value the click was made with (its sub1 …, a parameter sent to the advertiser), when only one click has it
			for _, k := range keys {
				if utf8.RuneCountInString(strings.TrimSpace(body.Params[k])) < 8 {
					continue // too short to name one click
				}
				if found := s.campaignClicks(ctx, tenant, campID, body.Params[k], 2); len(found) == 1 {
					pub, click = found[0].pub, found[0].public
					break
				}
			}
		}
		if pub == uuid.Nil && click == "" { // typed by hand: a member code in any of the parameters
			for _, k := range keys {
				if p, ok := codes[memberSubCode(body.Params[k])]; ok && strings.TrimSpace(body.Params[k]) != "" {
					pub = p
					break
				}
			}
		}
		if pub == uuid.Nil && click == "" {
			return bad("không tìm ra sale từ click id / tham số — chọn sale")
		}
		body.Publisher, body.ClickID = pub, click
	}
	if body.ClickID != "" && body.Publisher != uuid.Nil {
		var owner uuid.UUID
		if err := s.pool.QueryRow(ctx, `SELECT publisher_id FROM clicks WHERE tenant_id = $1 AND campaign_id = $2 AND public_id = $3`, tenant, campID, body.ClickID).Scan(&owner); err != nil {
			return bad("click id không thuộc chiến dịch này")
		}
		if owner != body.Publisher {
			return bad("click id này là của sale khác")
		}
	}
	if body.ClickID != "" { // the click's own parameters go on the order too (owner, 2026-11-22: "tham số gốc 1 đống ntn mà nhập thủ công méo có")
		for k, v := range s.clickParams(ctx, tenant, body.ClickID) {
			if _, typed := params[k]; !typed {
				params[k] = v
			}
		}
	}
	params["manual"], params["manual_note"], params["manual_by"] = "1", note, actor.String()
	params["sync_source"] = "manual"
	if body.Source == "file" {
		params["sync_source"] = "file"
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)
	camp, err := q.GetCampaign(ctx, dbgen.GetCampaignParams{ID: campID, TenantID: tenant})
	if err != nil {
		return uuid.Nil, err
	}
	in := integration.Normalized{ExternalOrderID: order, Status: status, SaleAmount: body.SaleAmount, AdvertiserPayout: body.Payout, Params: params}
	switch {
	case body.ClickID != "":
		in.ClickID = body.ClickID // the click names the sale and stays on the order
	case body.Publisher != uuid.Nil:
		in.PublisherID = body.Publisher.String()
	}
	res, err := s.applyOrder(ctx, q, dbgen.GetCampaignByTokenHashRow(camp), in)
	if err != nil {
		msg := err.Error()
		switch {
		case strings.Contains(msg, "click"):
			msg = "click id không thuộc chiến dịch này"
		case strings.Contains(msg, "not accepting"):
			msg = "chiến dịch đang tạm dừng hoặc đã kết thúc, không nhận đơn mới"
		case strings.Contains(msg, "publisher"):
			msg = "sale này đang bị khóa"
		case errors.Is(err, errOrderConflict):
			msg = "đơn đã có, tải lại trang"
		}
		return bad(msg)
	}
	id, _ := res["id"].(uuid.UUID)
	if approved != nil {
		if _, err := tx.Exec(ctx, `UPDATE conversions SET approved_at = $2, created_at = LEAST(created_at, $2) WHERE id = $1`, id, *approved); err != nil {
			return uuid.Nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return uuid.Nil, err
	}
	if approved != nil { // due dates follow the approval day typed in
		if spec, err := commission.Parse(camp.Commission); err == nil {
			if _, err := s.repriceOrder(ctx, tenant, campID, camp.ProjectID, spec, id); err != nil {
				s.log.Warn("manual case reprice", "order", order, "err", err)
			}
		}
	}
	s.financeAudit(ctx, tenant, "finance.case.manual", id.String(), map[string]any{"order": order, "campaign": body.Campaign, "sale_amount": body.SaleAmount, "status": status, "note": note, "source": params["sync_source"]})
	return id, nil
}

const reconcileConvSelect = `
SELECT c.id, c.campaign_id, c.publisher_id, c.project_id, COALESCE(c.external_order_id, ''), upper(cp.slug), cp.name, pr.name, COALESCE(a.name, ''),
  COALESCE(p.name, ''), c.status, c.sale_amount, c.created_at, c.approved_at, COALESCE(c.metadata, '{}'),
  c.advertiser_payout, c.publisher_commission, c.updated_at
FROM conversions c
JOIN campaigns cp ON cp.id = c.campaign_id
JOIN projects pr ON pr.id = c.project_id
LEFT JOIN advertisers a ON a.id = pr.advertiser_id
LEFT JOIN publishers p ON p.id = c.publisher_id`

type reconcileConvRow struct {
	id, campaign, project                          uuid.UUID
	pub                                            pgtype.UUID
	order, code, campName, projName, partner, sale string
	status, meta                                   string
	amount, payout, pubComm                        int64
	created, updated                               time.Time
	approved                                       *time.Time
}

func (c *reconcileConvRow) scan(rows pgx.Rows) error {
	return rows.Scan(&c.id, &c.campaign, &c.pub, &c.project, &c.order, &c.code, &c.campName, &c.projName, &c.partner, &c.sale, &c.status, &c.amount, &c.created, &c.approved, &c.meta, &c.payout, &c.pubComm, &c.updated)
}

// reconcileConvItems: the rows as the Conversion / Tìm kiếm pages show them; wholeUnit sees unmasked lead fields and
// the partner's raw parameters.
func (s *Server) reconcileConvItems(ctx context.Context, tenant uuid.UUID, wholeUnit bool, fields []leadField, list []reconcileConvRow) []map[string]any {
	codes := s.publisherCodes(ctx, tenant)
	maps := map[uuid.UUID]map[string]string{}
	out := make([]map[string]any, 0, len(list))
	for _, c := range list {
		fmap, ok := maps[c.campaign]
		if !ok {
			fmap = s.campaignFieldMap(ctx, tenant, c.campaign)
			maps[c.campaign] = fmap
		}
		var m struct {
			Params map[string]string `json:"params"`
		}
		_ = json.Unmarshal([]byte(c.meta), &m)
		item := map[string]any{"id": c.id, "order": c.order, "campaign_code": c.code, "campaign_name": c.campName, "project_name": c.projName,
			"partner": c.partner, "sale_name": c.sale, "status": c.status, "biz_status": m.Params["_biz_status"], "sale_amount": c.amount,
			"created_at": c.created, "lead": leadValues(fields, fmap, c.meta, !wholeUnit), "manual": m.Params["manual"] == "1",
			"manual_note": m.Params["manual_note"], "advertiser_payout": c.payout, "publisher_commission": c.pubComm, "updated_at": c.updated,
			"source": m.Params["sync_source"]}
		if c.pub.Valid {
			item["sale_code"] = codes[uuid.UUID(c.pub.Bytes)]
		}
		if c.approved != nil {
			item["approved_at"] = *c.approved
		}
		if wholeUnit { // the partner's raw parameters, for whoever sees the whole unit
			extra := map[string]string{}
			for k, v := range m.Params {
				if !strings.HasPrefix(k, "_") && v != "" {
					extra[k] = v
				}
			}
			item["params"] = extra
		}
		out = append(out, item)
	}
	return out
}

// GET /reconcile/conversions/params?campaign_code= — the partner parameters (sub / var / click id …) this campaign's
// orders carry, for the Thêm case form, with the project's member-code and click-id subs first.
func (s *Server) manualCaseParams(w http.ResponseWriter, r *http.Request) {
	if !s.featureGate(w, r, "doi_soat") {
		return
	}
	if !s.canManualCase(r) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "chỉ admin thêm case thủ công")
		return
	}
	ctx, tenant := r.Context(), s.tenantOf(r)
	var camp, project uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT id, project_id FROM campaigns WHERE tenant_id = $1 AND upper(slug) = upper($2)`, tenant, strings.TrimSpace(r.URL.Query().Get("campaign_code"))).Scan(&camp, &project); err != nil {
		badRequest(w, r, "chọn chiến dịch")
		return
	}
	cfg := s.partnerSync(ctx, tenant, project)
	skip := map[string]bool{"manual": true, "manual_note": true, "manual_by": true, "sync_source": true}
	for _, f := range s.leadFields(ctx, tenant) {
		skip[f.Key] = true // typed in the report fields above
	}
	seen := map[string]bool{}
	var keys []string
	add := func(k string) {
		if k = strings.TrimSpace(k); k != "" && !strings.HasPrefix(k, "_") && !skip[k] && !seen[k] && len(keys) < 40 {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	// SUB1, SUB2, SUB3 always (owner, 2026-11-22: "SUB1,2,3 mới đúng"), then the project's member and click subs.
	add("sub1")
	add("sub2")
	add("sub3")
	add(cfg.MemberSub)
	add(cfg.ClickSub)
	rows, err := s.pool.Query(ctx, `SELECT metadata FROM conversions WHERE tenant_id = $1 AND campaign_id = $2 ORDER BY created_at DESC LIMIT 300`, tenant, camp)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	var rest []string
	restSeen := map[string]bool{}
	for rows.Next() {
		var meta string
		if rows.Scan(&meta) != nil {
			continue
		}
		var m struct {
			Params map[string]string `json:"params"`
		}
		if json.Unmarshal([]byte(meta), &m) == nil {
			for k := range m.Params {
				if !restSeen[k] {
					restSeen[k] = true
					rest = append(rest, k)
				}
			}
		}
	}
	rows.Close()
	sort.Strings(rest)
	for _, k := range rest {
		add(k)
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"keys": keys, "member_sub": cfg.MemberSub, "click_sub": cfg.ClickSub})
}

type campaignClick struct {
	at                                       time.Time
	public, publisher, linkCode, raw, ip, ua string
	dest, order                              string
	subs                                     [5]string
	pub                                      uuid.UUID
}

// campaignClicks: the clicks of a campaign that carry v — its click id, one of its subs, or v anywhere in what the
// click arrived with or in the link the customer was sent to (where the advertiser's own ids such as aff_click_id are).
func (s *Server) campaignClicks(ctx context.Context, tenant, campaign uuid.UUID, v string, limit int) []campaignClick {
	v = strings.TrimSpace(v)
	if utf8.RuneCountInString(v) < 4 {
		return nil
	}
	rows, err := s.pool.Query(ctx, `SELECT c.occurred_at, c.public_id, c.publisher_id, coalesce(p.name, ''), c.tracking_link_id, c.raw_query, c.ip, c.user_agent, c.destination,
  c.sub1, c.sub2, c.sub3, c.sub4, c.sub5,
  coalesce((SELECT x.external_order_id FROM conversions x WHERE x.tenant_id = c.tenant_id AND x.click_id = c.id ORDER BY x.created_at LIMIT 1), '')
FROM clicks c LEFT JOIN publishers p ON p.id = c.publisher_id
WHERE c.tenant_id = $1 AND c.campaign_id = $2 AND c.publisher_id IS NOT NULL
  AND (c.public_id = $3 OR $3 IN (c.sub1, c.sub2, c.sub3, c.sub4, c.sub5) OR strpos(c.raw_query, $3) > 0 OR strpos(c.destination, $3) > 0)
ORDER BY c.occurred_at DESC LIMIT $4`, tenant, campaign, v, limit)
	if err != nil {
		s.log.Warn("campaign clicks", "err", err)
		return nil
	}
	defer rows.Close()
	links, _ := s.lite.trackingLinks(ctx, tenant)
	codes := map[uuid.UUID]string{}
	for _, l := range links {
		codes[l.ID] = l.Code
	}
	var out []campaignClick
	for rows.Next() {
		var c campaignClick
		var link uuid.UUID
		if rows.Scan(&c.at, &c.public, &c.pub, &c.publisher, &link, &c.raw, &c.ip, &c.ua, &c.dest, &c.subs[0], &c.subs[1], &c.subs[2], &c.subs[3], &c.subs[4], &c.order) == nil {
			c.linkCode = codes[link]
			out = append(out, c)
		}
	}
	return out
}

// clickParams: what a click came with (sub1 … and every parameter of its link) and the parameters HUB sent on to the
// advertiser, as an order's partner parameters.
func (s *Server) clickParams(ctx context.Context, tenant uuid.UUID, public string) map[string]string {
	var raw, dest string
	var subs [5]string
	if s.pool.QueryRow(ctx, `SELECT raw_query, destination, sub1, sub2, sub3, sub4, sub5 FROM clicks WHERE tenant_id = $1 AND public_id = $2`, tenant, public).
		Scan(&raw, &dest, &subs[0], &subs[1], &subs[2], &subs[3], &subs[4]) != nil {
		return nil
	}
	out := map[string]string{}
	put := func(q url.Values) {
		for k, vs := range q {
			if k = strings.TrimSpace(k); k != "" && !strings.HasPrefix(k, "_") && len(vs) > 0 && strings.TrimSpace(vs[0]) != "" && utf8.RuneCountInString(vs[0]) <= 500 {
				if _, ok := out[k]; !ok {
					out[k] = strings.TrimSpace(vs[0])
				}
			}
		}
	}
	for i, v := range subs {
		if v != "" {
			out[fmt.Sprintf("sub%d", i+1)] = v
		}
	}
	if q, err := url.ParseQuery(raw); err == nil {
		put(q)
	}
	if u, err := url.Parse(dest); err == nil {
		put(u.Query())
	}
	return out
}

// GET /reconcile/conversions/clicks?campaign_code=&q= — Thêm case thủ công → Tìm click: the campaign's clicks that
// carry what the partner reported (click id, sub1 …, the advertiser's own id), to tie the order to its click.
func (s *Server) manualCaseClicks(w http.ResponseWriter, r *http.Request) {
	if !s.featureGate(w, r, "doi_soat") {
		return
	}
	if !s.canManualCase(r) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "chỉ admin thêm case thủ công")
		return
	}
	ctx, tenant := r.Context(), s.tenantOf(r)
	var camp uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT id FROM campaigns WHERE tenant_id = $1 AND upper(slug) = upper($2)`, tenant, strings.TrimSpace(r.URL.Query().Get("campaign_code"))).Scan(&camp); err != nil {
		badRequest(w, r, "chọn chiến dịch")
		return
	}
	items := []map[string]any{}
	for _, c := range s.campaignClicks(ctx, tenant, camp, r.URL.Query().Get("q"), 20) {
		items = append(items, map[string]any{"at": c.at, "click_id": c.public, "publisher_id": c.pub, "publisher": c.publisher, "link_code": c.linkCode,
			"raw_query": c.raw, "destination": c.dest, "ip": c.ip, "device": deviceOf(c.ua), "order": strings.TrimPrefix(c.order, "at:"),
			"params": s.clickParams(ctx, tenant, c.public)})
	}
	platformhttp.WriteData(w, http.StatusOK, items)
}
