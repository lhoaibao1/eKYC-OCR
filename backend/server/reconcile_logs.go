package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Nhật ký trong app Đối soát (owner, 2026-11-18: "trong Bi thêm tính năng check log như vậy đi chứ mỗi lần hỏi là k
// biết gì luôn và lịch sử truyền log postback"). Three logs an admin of the whole unit can search without the server:
//   - clicks: what each click arrived with (raw query, e.g. Dinos' ?s1=…&s2=…), what HUB kept (subs, UTM), the link,
//     where it was sent and the order it led to;
//   - out: postbacks HUB sent to Partners (partner_delivery): the URL called, HTTP code, the Partner's answer, retries;
//   - in: postbacks partners sent to HUB (postback_events): the raw body, how it was read and the result.
// Raw bodies can hold customers' details, so only an admin of the whole unit reads them (canManualCase).

const reconcileLogPageMax = 200

// GET /reconcile/logs?kind=clicks|out|in&q=&from=YYYY-MM-DD[THH:MM]&to=YYYY-MM-DD[THH:MM]&campaign=CODE&publisher=ID&page=&size=
// campaign / publisher (owner, 2026-11-24: "nhật ký … k có bộ lọc? Rồi tìm chiến dịch kiểu gì, publisher kiểu gì").
func (s *Server) reconcileLogs(w http.ResponseWriter, r *http.Request) {
	if !s.featureGate(w, r, "doi_soat") {
		return
	}
	if !s.canManualCase(r) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "chỉ admin xem nhật ký")
		return
	}
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	size, _ := strconv.Atoi(q.Get("size"))
	page = max(page, 1)
	if size < 1 || size > reconcileLogPageMax {
		size = 50
	}
	var from, to *time.Time
	// A day, or a day and a time (owner, 2026-11-24: "Thiếu khung giờ"): "to" takes in its whole day / whole minute.
	if t, err := time.ParseInLocation("2006-01-02T15:04", q.Get("from"), vnZone); err == nil {
		from = &t
	} else if t, err := time.ParseInLocation("2006-01-02", q.Get("from"), vnZone); err == nil {
		from = &t
	}
	if t, err := time.ParseInLocation("2006-01-02T15:04", q.Get("to"), vnZone); err == nil {
		end := t.Add(time.Minute)
		to = &end
	} else if t, err := time.ParseInLocation("2006-01-02", q.Get("to"), vnZone); err == nil {
		end := t.AddDate(0, 0, 1)
		to = &end
	}
	search := strings.TrimSpace(q.Get("q"))
	if len(search) > 200 {
		search = search[:200]
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	var f logFilter
	if code := strings.TrimSpace(q.Get("campaign")); code != "" {
		var id uuid.UUID
		if err := s.pool.QueryRow(ctx, `SELECT id FROM campaigns WHERE tenant_id = $1 AND upper(slug) = upper($2)`, tenant, code).Scan(&id); err != nil {
			badRequest(w, r, "không thấy chiến dịch "+code)
			return
		}
		f.campaign = &id
	}
	if v := strings.TrimSpace(q.Get("publisher")); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			badRequest(w, r, "thành viên không hợp lệ")
			return
		}
		f.publisher = &id
	}
	var (
		items []map[string]any
		total int
		err   error
	)
	switch q.Get("kind") {
	case "clicks":
		items, total, err = s.clickLog(ctx, tenant, search, from, to, f, page, size)
	case "out":
		items, total, err = s.postbackOutLog(ctx, tenant, search, from, to, f, page, size)
	case "in":
		items, total, err = s.postbackInLog(ctx, tenant, search, from, to, f, page, size)
	default:
		badRequest(w, r, "chọn nhật ký: clicks, out hoặc in")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"items": items, "total": total, "page": page, "size": size})
}

// logFilter: the campaign and the member (publisher) picked on the Nhật ký page; nil = all.
type logFilter struct{ campaign, publisher *uuid.UUID }

func (s *Server) clickLog(ctx context.Context, tenant uuid.UUID, search string, from, to *time.Time, f logFilter, page, size int) ([]map[string]any, int, error) {
	links, _ := s.lite.trackingLinks(ctx, tenant)
	type linkInfo struct{ code, name string }
	byID := map[uuid.UUID]linkInfo{}
	var matched []uuid.UUID // links whose code or name has the search text
	low := strings.ToLower(search)
	for _, l := range links {
		byID[l.ID] = linkInfo{l.Code, l.Name}
		if low != "" && (strings.Contains(strings.ToLower(l.Code), low) || strings.Contains(strings.ToLower(l.Name), low)) {
			matched = append(matched, l.ID)
		}
	}
	if matched == nil {
		matched = []uuid.UUID{}
	}
	const where = `c.tenant_id = $1 AND ($2::timestamptz IS NULL OR c.occurred_at >= $2) AND ($3::timestamptz IS NULL OR c.occurred_at < $3)
  AND ($4 = '' OR c.tracking_link_id = ANY($5::uuid[]) OR concat_ws(' ', c.public_id, c.raw_query, c.sub1, c.sub2, c.sub3, c.sub4, c.sub5, c.utm_source, c.utm_campaign, c.ip, p.name, cp.slug, cv.external_order_id) ILIKE '%' || $4 || '%')
  AND ($6::uuid IS NULL OR c.campaign_id = $6) AND ($7::uuid IS NULL OR c.publisher_id = $7)`
	const join = `FROM clicks c LEFT JOIN publishers p ON p.id = c.publisher_id LEFT JOIN campaigns cp ON cp.id = c.campaign_id
LEFT JOIN (SELECT DISTINCT ON (x.click_id) x.click_id, x.external_order_id, x.status FROM conversions x WHERE x.tenant_id = $1 AND x.click_id IS NOT NULL ORDER BY x.click_id, x.created_at) cv ON cv.click_id = c.id`
	args := []any{tenant, from, to, search, matched, f.campaign, f.publisher}
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) `+join+` WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.pool.Query(ctx, `SELECT c.occurred_at, c.public_id, c.tracking_link_id, coalesce(p.name, ''), coalesce(upper(cp.slug), ''), c.raw_query,
  c.sub1, c.sub2, c.sub3, c.sub4, c.sub5, c.utm_source, c.utm_medium, c.utm_campaign, c.utm_content, c.utm_term,
  c.ip, c.user_agent, c.referer, c.destination, coalesce(cv.external_order_id, ''), coalesce(cv.status, '')
`+join+` WHERE `+where+` ORDER BY c.occurred_at DESC LIMIT $8 OFFSET $9`, append(args, size, (page-1)*size)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var at time.Time
		var link uuid.UUID
		var public, pub, camp, raw, s1, s2, s3, s4, s5, us, um, uc, ucon, ut, ip, ua, ref, dest, order, status string
		if err := rows.Scan(&at, &public, &link, &pub, &camp, &raw, &s1, &s2, &s3, &s4, &s5, &us, &um, &uc, &ucon, &ut, &ip, &ua, &ref, &dest, &order, &status); err != nil {
			return nil, 0, err
		}
		li := byID[link]
		out = append(out, map[string]any{
			"at": at, "click_id": public, "link_code": li.code, "link_name": li.name, "publisher": pub, "campaign": camp, "raw_query": raw,
			"sub1": s1, "sub2": s2, "sub3": s3, "sub4": s4, "sub5": s5, "utm_source": us, "utm_medium": um, "utm_campaign": uc, "utm_content": ucon, "utm_term": ut,
			"ip": ip, "device": deviceOf(ua), "user_agent": ua, "referer": ref, "destination": dest,
			"order": strings.TrimPrefix(order, "at:"), "order_status": orderStatusVN[status],
		})
	}
	return out, total, rows.Err()
}

func (s *Server) postbackOutLog(ctx context.Context, tenant uuid.UUID, search string, from, to *time.Time, f logFilter, page, size int) ([]map[string]any, int, error) {
	if err := s.lite.ensurePartnerAPI(ctx); err != nil {
		return nil, 0, err
	}
	var fromUnix, toUnix int64 = 0, 1 << 62
	if from != nil {
		fromUnix = from.Unix()
	}
	if to != nil {
		toUnix = to.Unix()
	}
	// A campaign or member picked: the orders of that campaign / member (Postgres), as one JSON list for SQLite.
	only, ids := 0, "[]"
	if f.campaign != nil || f.publisher != nil {
		var list []string
		rows, err := s.pool.Query(ctx, `SELECT id::text FROM conversions WHERE tenant_id = $1 AND ($2::uuid IS NULL OR campaign_id = $2) AND ($3::uuid IS NULL OR publisher_id = $3)
  AND ($4::timestamptz IS NULL OR updated_at >= $4)`, tenant, f.campaign, f.publisher, from)
		if err != nil {
			return nil, 0, err
		}
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				list = append(list, id)
			}
		}
		rows.Close()
		b, _ := json.Marshal(list)
		only, ids = 1, string(b)
		if list == nil {
			ids = "[]"
		}
	}
	const where = `h.tenant_id = ? AND d.created_at >= ? AND d.created_at < ?
  AND (? = '' OR (d.order_id || ' ' || d.url || ' ' || d.response || ' ' || d.error || ' ' || h.name || ' ' || d.status) LIKE '%' || ? || '%')
  AND (? = 0 OR d.conversion_id IN (SELECT value FROM json_each(?)))`
	args := []any{tenant.String(), fromUnix, toUnix, search, search, only, ids}
	var total int
	if err := s.lite.db.QueryRowContext(ctx, `SELECT count(*) FROM partner_delivery d JOIN partner_hook h ON h.id = d.hook_id WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.lite.db.QueryContext(ctx, `SELECT d.created_at, h.name, h.member_id, h.method, d.order_id, d.status, d.event, d.url, d.attempts, d.http_status, d.response, d.error, d.sent_at, d.next_at
FROM partner_delivery d JOIN partner_hook h ON h.id = d.hook_id WHERE `+where+` ORDER BY d.created_at DESC, d.id DESC LIMIT ? OFFSET ?`, append(args, size, (page-1)*size)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	names, _ := s.memberNames(ctx, tenant)
	out := []map[string]any{}
	for rows.Next() {
		var created, sent, next int64
		var attempts, code int
		var hook, member, method, order, status, event, url, resp, errText string
		if err := rows.Scan(&created, &hook, &member, &method, &order, &status, &event, &url, &attempts, &code, &resp, &errText, &sent, &next); err != nil {
			return nil, 0, err
		}
		state := "Chờ gửi"
		switch {
		case sent > 0:
			state = "Đã gửi"
		case attempts > len(partnerRetry):
			state = "Hết lượt thử"
		case attempts > 0:
			state = "Lỗi, sẽ thử lại"
		}
		partner := ""
		if id, err := uuid.Parse(member); err == nil {
			partner = names[id].Name
		}
		item := map[string]any{
			"at": time.Unix(created, 0).UTC(), "postback": hook, "partner": partner, "method": method, "order": order, "status": orderStatusVN[status],
			"event": map[string]string{"new": "Đơn mới", "status": "Đổi trạng thái"}[event], "url": url, "attempts": attempts, "http_status": code,
			"response": resp, "error": errText, "state": state,
		}
		if sent > 0 {
			item["sent_at"] = time.Unix(sent, 0).UTC()
		} else if attempts > 0 && attempts <= len(partnerRetry) {
			item["next_at"] = time.Unix(next, 0).UTC()
		}
		out = append(out, item)
	}
	return out, total, rows.Err()
}

func (s *Server) postbackInLog(ctx context.Context, tenant uuid.UUID, search string, from, to *time.Time, f logFilter, page, size int) ([]map[string]any, int, error) {
	const where = `e.tenant_id = $1 AND ($2::timestamptz IS NULL OR e.created_at >= $2) AND ($3::timestamptz IS NULL OR e.created_at < $3)
  AND ($4 = '' OR concat_ws(' ', e.raw_body, e.normalized, e.error, e.result, cp.slug) ILIKE '%' || $4 || '%')
  AND ($5::uuid IS NULL OR e.campaign_id = $5)`
	args := []any{tenant, from, to, search, f.campaign}
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM postback_events e LEFT JOIN campaigns cp ON cp.id = e.campaign_id WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.pool.Query(ctx, `SELECT e.created_at, coalesce(upper(cp.slug), ''), coalesce(cp.name, ''), e.result, e.error, e.raw_body, e.normalized
FROM postback_events e LEFT JOIN campaigns cp ON cp.id = e.campaign_id WHERE `+where+` ORDER BY e.created_at DESC LIMIT $6 OFFSET $7`, append(args, size, (page-1)*size)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var at time.Time
		var code, name, result, errText, raw, norm string
		if err := rows.Scan(&at, &code, &name, &result, &errText, &raw, &norm); err != nil {
			return nil, 0, err
		}
		out = append(out, map[string]any{"at": at, "campaign": code, "campaign_name": name, "result": result, "error": errText, "raw": trim(raw, 4000), "normalized": trim(norm, 4000)})
	}
	return out, total, rows.Err()
}
