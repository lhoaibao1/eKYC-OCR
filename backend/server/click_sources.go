package server

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Báo cáo Click with what each click carried, and Báo cáo nguồn (owner, 2026-11-18: "Báo cáo Click, và UTM chưa rõ
// ràng. Cần thêm trường báo cáo để biết link đó hoặc báo cáo UTM để thu thập các trường như sub … cả báo cáo click
// nó cũng chả có gì"). Every click already stores its link, sub1–sub5, utm_*, the page that sent it (referer) and
// whether an order came of it (conversions.click_id); these were never shown. Orders matched without a click (by
// member code) cannot be traced to a source and are not counted here.

type clickRow struct {
	ID, Campaign, Link, Publisher                          uuid.UUID
	Public, IP, UA, Referer, PublisherName                 string
	Sub1, Sub2, Sub3, Sub4, Sub5                           string
	UtmSource, UtmMedium, UtmCampaign, UtmContent, UtmTerm string
	At                                                     time.Time
	Order, OrderStatus                                     string
	Commission                                             int64
}

// refererSource: the site a click came from ("facebook.com"), "" when the link was opened straight.
func refererSource(ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	u, err := url.Parse(ref)
	if err != nil || u.Host == "" {
		return ref
	}
	host := strings.ToLower(u.Hostname())
	for _, p := range []string{"www.", "m.", "l.", "lm.", "mbasic.", "web."} {
		host = strings.TrimPrefix(host, p)
	}
	return host
}

// readClicks: the clicks in reach, newest first (at most limit), with the first order each led to.
func (s *Server) readClicks(ctx context.Context, tenant uuid.UUID, scope dataScope, only *uuid.UUID, from, to *time.Time, campaign *uuid.UUID, limit int) ([]clickRow, error) {
	rows, err := s.pool.Query(ctx, `SELECT c.id, c.public_id, c.campaign_id, c.tracking_link_id, c.publisher_id, c.occurred_at, c.ip, c.user_agent, c.referer, coalesce(p.name, ''),
  c.sub1, c.sub2, c.sub3, c.sub4, c.sub5, c.utm_source, c.utm_medium, c.utm_campaign, c.utm_content, c.utm_term,
  coalesce(cv.external_order_id, ''), coalesce(cv.status, ''), coalesce(cv.publisher_commission, 0)
FROM clicks c LEFT JOIN publishers p ON p.id = c.publisher_id AND p.tenant_id = c.tenant_id
LEFT JOIN (SELECT DISTINCT ON (x.click_id) x.click_id, x.external_order_id, x.status, x.publisher_commission FROM conversions x
  WHERE x.tenant_id = $1 AND x.click_id IS NOT NULL ORDER BY x.click_id, x.created_at) cv ON cv.click_id = c.id
WHERE c.tenant_id = $1 AND ($2::uuid IS NULL OR c.publisher_id = $2) AND ($3::timestamptz IS NULL OR c.occurred_at >= $3) AND ($4::timestamptz IS NULL OR c.occurred_at < $4)
  AND ($5::uuid IS NULL OR c.campaign_id = $5)
ORDER BY c.occurred_at DESC LIMIT $6`, tenant, only, from, to, campaign, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]clickRow, 0, 256)
	for rows.Next() {
		var c clickRow
		var at pgtype.Timestamptz
		if err := rows.Scan(&c.ID, &c.Public, &c.Campaign, &c.Link, &c.Publisher, &at, &c.IP, &c.UA, &c.Referer, &c.PublisherName,
			&c.Sub1, &c.Sub2, &c.Sub3, &c.Sub4, &c.Sub5, &c.UtmSource, &c.UtmMedium, &c.UtmCampaign, &c.UtmContent, &c.UtmTerm,
			&c.Order, &c.OrderStatus, &c.Commission); err != nil {
			return nil, err
		}
		if !scope.Click(c.Publisher, c.Campaign) {
			continue
		}
		c.At = at.Time.UTC()
		c.Order = strings.TrimPrefix(c.Order, "at:")
		out = append(out, c)
	}
	return out, rows.Err()
}

// linkNames: tracking link id → the name its owner gave it, else its code.
func (s *Server) linkNames(ctx context.Context, tenant uuid.UUID) map[uuid.UUID]string {
	out := map[uuid.UUID]string{}
	links, _ := s.lite.trackingLinks(ctx, tenant)
	for _, l := range links {
		out[l.ID] = firstSet(strings.TrimSpace(l.Name), l.Code)
	}
	return out
}

var orderStatusVN = map[string]string{"pending": "Chờ duyệt", "hold": "Tạm giữ", "approved": "Đã duyệt", "paid": "Đã thanh toán", "rejected": "Từ chối", "cancelled": "Đã hủy"}

// clickSourceDims: what Báo cáo nguồn can group by, and how to read it off a click.
var clickSourceDims = map[string]func(c clickRow, links map[uuid.UUID]string) string{
	"utm_source":   func(c clickRow, _ map[uuid.UUID]string) string { return c.UtmSource },
	"utm_medium":   func(c clickRow, _ map[uuid.UUID]string) string { return c.UtmMedium },
	"utm_campaign": func(c clickRow, _ map[uuid.UUID]string) string { return c.UtmCampaign },
	"utm_content":  func(c clickRow, _ map[uuid.UUID]string) string { return c.UtmContent },
	"utm_term":     func(c clickRow, _ map[uuid.UUID]string) string { return c.UtmTerm },
	"sub1":         func(c clickRow, _ map[uuid.UUID]string) string { return c.Sub1 },
	"sub2":         func(c clickRow, _ map[uuid.UUID]string) string { return c.Sub2 },
	"sub3":         func(c clickRow, _ map[uuid.UUID]string) string { return c.Sub3 },
	"sub4":         func(c clickRow, _ map[uuid.UUID]string) string { return c.Sub4 },
	"sub5":         func(c clickRow, _ map[uuid.UUID]string) string { return c.Sub5 },
	"source":       func(c clickRow, _ map[uuid.UUID]string) string { return refererSource(c.Referer) },
	"link":         func(c clickRow, l map[uuid.UUID]string) string { return l[c.Link] },
	"device":       func(c clickRow, _ map[uuid.UUID]string) string { return deviceOf(c.UA) },
	"campaign":     func(c clickRow, _ map[uuid.UUID]string) string { return c.Campaign.String() },
	"publisher":    func(c clickRow, _ map[uuid.UUID]string) string { return c.PublisherName },
}

// GET /clicks/sources?by=utm_source&from=YYYY-MM-DD&to=YYYY-MM-DD&campaign=<id> — clicks grouped by one field:
// clicks, distinct IPs, orders, approved orders and the commission of those orders (members: their own clicks).
func (s *Server) clickSources(w http.ResponseWriter, r *http.Request) {
	if !s.featureGate(w, r, "bao_cao_nguon") || !s.allow(w, r, "clicks", "clicks.read") {
		return
	}
	q := r.URL.Query()
	by := q.Get("by")
	read, ok := clickSourceDims[by]
	if !ok {
		badRequest(w, r, "chọn trường để gộp (utm_source, sub1, source, link …)")
		return
	}
	var from, to *time.Time
	if t, err := time.ParseInLocation("2006-01-02", q.Get("from"), vnZone); err == nil {
		from = &t
	}
	if t, err := time.ParseInLocation("2006-01-02", q.Get("to"), vnZone); err == nil {
		end := t.AddDate(0, 0, 1)
		to = &end
	}
	var campaign *uuid.UUID
	if id, err := uuid.Parse(q.Get("campaign")); err == nil {
		campaign = &id
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	clicks, err := s.readClicks(ctx, tenant, s.dataScope(r), nil, from, to, campaign, 200000)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	links := map[uuid.UUID]string{}
	if by == "link" {
		links = s.linkNames(ctx, tenant)
	}
	type group struct {
		Value      string `json:"value"`
		Clicks     int    `json:"clicks"`
		IPs        int    `json:"ips"`
		Orders     int    `json:"orders"`
		Approved   int    `json:"approved"`
		Commission int64  `json:"commission"`
		ips        map[string]bool
	}
	groups := map[string]*group{}
	for _, c := range clicks {
		v := strings.TrimSpace(read(c, links))
		g := groups[v]
		if g == nil {
			g = &group{Value: v, ips: map[string]bool{}}
			groups[v] = g
		}
		g.Clicks++
		if c.IP != "" && !g.ips[c.IP] {
			g.ips[c.IP] = true
			g.IPs++
		}
		if c.Order != "" {
			g.Orders++
			if c.OrderStatus == "approved" || c.OrderStatus == "paid" {
				g.Approved++
				g.Commission += c.Commission
			}
		}
	}
	out := make([]*group, 0, len(groups))
	for _, g := range groups {
		out = append(out, g)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Clicks != out[j].Clicks {
			return out[i].Clicks > out[j].Clicks
		}
		return out[i].Value < out[j].Value
	})
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"by": by, "groups": out, "clicks": len(clicks)})
}
