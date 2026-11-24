package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Tích hợp API (owner, 2026-10-19): a member with the role Partner is an outside system that pulls its orders from
// HUB. In the app it creates API keys, connects with one, and only then creates postbacks — URLs HUB calls when one
// of its orders comes in or changes status, so it need not poll. The API document is shown to Partners only.
// Everything is in HUB's own terms (the macros below, HUB's statuses); no advertiser or order source ever shows.
// What a Partner may read is its role's data scope (Phân quyền), by default its own orders.
//
//	Partner API:  {Postback domain}/api/partner/v1/…   Authorization: Token <API key>

// partnerMacros: what a postback URL may carry; the document lists the same.
var partnerMacros = []string{"event", "conversion_id", "order_id", "status", "sale_amount", "commission", "campaign_id", "campaign_code",
	"campaign_name", "click_id", "sub1", "sub2", "sub3", "sub4", "sub5", "utm_source", "utm_medium", "utm_campaign", "utm_content",
	"utm_term", "member_code", "created_at", "updated_at"}

const partnerRole = "partner"

func (l *liteDB) ensurePartnerAPI(ctx context.Context) error {
	_, err := l.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS partner_key (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL, member_id TEXT NOT NULL, name TEXT NOT NULL,
  key_hash TEXT NOT NULL UNIQUE, last4 TEXT NOT NULL, created_at INTEGER NOT NULL,
  last_used_at INTEGER NOT NULL DEFAULT 0, revoked_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS partner_key_member ON partner_key (tenant_id, member_id);
CREATE TABLE IF NOT EXISTS partner_hook (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL, member_id TEXT NOT NULL, name TEXT NOT NULL,
  url TEXT NOT NULL, method TEXT NOT NULL DEFAULT 'GET', events TEXT NOT NULL DEFAULT 'new,status',
  statuses TEXT NOT NULL DEFAULT '', campaigns TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'active',
  created_at INTEGER NOT NULL, cursor_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS partner_hook_member ON partner_hook (tenant_id, member_id);
CREATE TABLE IF NOT EXISTS partner_delivery (
  id INTEGER PRIMARY KEY AUTOINCREMENT, hook_id TEXT NOT NULL, conversion_id TEXT NOT NULL, order_id TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL, event TEXT NOT NULL, url TEXT NOT NULL DEFAULT '', body TEXT NOT NULL DEFAULT '',
  attempts INTEGER NOT NULL DEFAULT 0, http_status INTEGER NOT NULL DEFAULT 0, response TEXT NOT NULL DEFAULT '',
  error TEXT NOT NULL DEFAULT '', next_at INTEGER NOT NULL, sent_at INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL,
  UNIQUE (hook_id, conversion_id, status)
);
CREATE TABLE IF NOT EXISTS partner_profile (
  member_id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL, contact TEXT NOT NULL DEFAULT '', note TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'active', created_at INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS partner_seen (
  hook_id TEXT NOT NULL, conversion_id TEXT NOT NULL, PRIMARY KEY (hook_id, conversion_id)
);
CREATE INDEX IF NOT EXISTS partner_delivery_due ON partner_delivery (sent_at, next_at);
CREATE INDEX IF NOT EXISTS partner_delivery_hook ON partner_delivery (hook_id, created_at);`)
	if err != nil {
		return err
	}
	// The key is kept sealed so the Partner (and the admin) can see it again on the API key page.
	var has int
	if err := l.db.QueryRowContext(ctx, `SELECT count(*) FROM pragma_table_info('partner_key') WHERE name = 'sealed'`).Scan(&has); err != nil {
		return err
	}
	if has == 0 {
		_, err = l.db.ExecContext(ctx, `ALTER TABLE partner_key ADD COLUMN sealed TEXT NOT NULL DEFAULT ''`)
	}
	return err
}

// ---- keys ----

const keyAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"

// newAPIKey: 40 characters from an unambiguous alphabet (no 0/O, 1/l/I).
func newAPIKey() (string, error) {
	b := make([]byte, 40)
	max := big.NewInt(int64(len(keyAlphabet)))
	for i := range b {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		b[i] = keyAlphabet[n.Int64()]
	}
	return string(b), nil
}

func hashAPIKey(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

type partnerIdentity struct {
	tenant, member, keyID uuid.UUID
}

// ---- the Partner's API: /api/partner/v1, Authorization: Token <key> ----

var partnerLimiter = &windowLimiter{hits: map[string][]time.Time{}}

type partnerCtxKey struct{}

func (s *Server) partnerAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := strings.TrimSpace(r.Header.Get("Authorization"))
		key := ""
		for _, scheme := range []string{"Token ", "Bearer "} {
			if strings.HasPrefix(h, scheme) {
				key = strings.TrimSpace(h[len(scheme):])
			}
		}
		deny := func() {
			w.Header().Set("WWW-Authenticate", `Token realm="3RDVN HUB"`)
			writeJSON(w, http.StatusUnauthorized, apiError("unauthorized", "Authorization: Token <API key> is missing or invalid"))
		}
		if len(key) != 40 {
			deny()
			return
		}
		ctx := r.Context()
		if err := s.lite.ensurePartnerAPI(ctx); err != nil {
			writeInternal(w, r, err)
			return
		}
		var id, tenant, member string
		var used, revoked int64
		err := s.lite.db.QueryRowContext(ctx, `SELECT id, tenant_id, member_id, last_used_at, revoked_at FROM partner_key WHERE key_hash = ?`, hashAPIKey(key)).Scan(&id, &tenant, &member, &used, &revoked)
		if err != nil || revoked > 0 {
			deny()
			return
		}
		who := partnerIdentity{tenant: uuid.MustParse(tenant), member: uuid.MustParse(member), keyID: uuid.MustParse(id)}
		// The member must still hold the Partner role, and the admin must not have locked the partner.
		if s.lite.memberRoleCode(ctx, who.member) != partnerRole || s.partnerLocked(ctx, who.member) {
			writeJSON(w, http.StatusForbidden, apiError("forbidden", "this account no longer has API access"))
			return
		}
		// 60 calls a minute per key: postbacks carry the changes, the API is for catching up.
		if !partnerLimiter.allow(id, 60, time.Minute) {
			w.Header().Set("Retry-After", "60")
			writeJSON(w, http.StatusTooManyRequests, apiError("rate_limited", "limit is 60 requests per minute; use postbacks for changes"))
			return
		}
		if time.Now().Unix()-used > 30 {
			_, _ = s.lite.db.ExecContext(ctx, `UPDATE partner_key SET last_used_at = ? WHERE id = ?`, time.Now().Unix(), id)
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, partnerCtxKey{}, who)))
	})
}

func apiError(code, msg string) map[string]any {
	return map[string]any{"error": map[string]string{"code": code, "message": msg}}
}

func apiPartnerOf(r *http.Request) partnerIdentity {
	who, _ := r.Context().Value(partnerCtxKey{}).(partnerIdentity)
	return who
}

func (s *Server) partnerPing(w http.ResponseWriter, r *http.Request) {
	who := apiPartnerOf(r)
	names, _ := s.memberNames(r.Context(), who.tenant)
	writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"ok": true, "account": names[who.member].Name, "time": time.Now().UTC().Format(time.RFC3339)}})
}

type partnerOrder struct {
	ConversionID string `json:"conversion_id"`
	OrderID      string `json:"order_id"`
	Status       string `json:"status"`
	SaleAmount   int64  `json:"sale_amount"`
	Commission   int64  `json:"commission"`
	CampaignID   string `json:"campaign_id"`
	CampaignCode string `json:"campaign_code"`
	CampaignName string `json:"campaign_name"`
	ClickID      string `json:"click_id"`
	Sub1         string `json:"sub1"`
	Sub2         string `json:"sub2"`
	Sub3         string `json:"sub3"`
	Sub4         string `json:"sub4"`
	Sub5         string `json:"sub5"`
	UtmSource    string `json:"utm_source"`
	UtmMedium    string `json:"utm_medium"`
	UtmCampaign  string `json:"utm_campaign"`
	UtmContent   string `json:"utm_content"`
	UtmTerm      string `json:"utm_term"`
	MemberCode   string `json:"member_code"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
	created      time.Time
	updated      time.Time
	manual       bool // Thêm case thủ công: its created_at may be set back to the approval day
}

const partnerOrderSQL = `SELECT c.id, c.external_order_id, c.status, c.sale_amount, c.publisher_commission, ca.id, ca.slug, ca.name,
  coalesce(k.public_id, ''), coalesce(k.sub1, ''), coalesce(k.sub2, ''), coalesce(k.sub3, ''), coalesce(k.sub4, ''), coalesce(k.sub5, ''),
  coalesce(k.utm_source, ''), coalesce(k.utm_medium, ''), coalesce(k.utm_campaign, ''), coalesce(k.utm_content, ''), coalesce(k.utm_term, ''),
  c.publisher_id, c.created_at, c.updated_at, strpos(c.metadata, '"manual":"1"') > 0
FROM conversions c JOIN campaigns ca ON ca.id = c.campaign_id LEFT JOIN clicks k ON k.id = c.click_id
WHERE c.tenant_id = $1 AND c.publisher_id IS NOT NULL AND ($2 OR c.publisher_id = ANY($3))`

// partnerScope: the Partner's data scope as the query's $2 (everything) and $3 (member records).
func (s *Server) partnerScope(ctx context.Context, tenant, member uuid.UUID) (bool, []uuid.UUID) {
	d := s.dataScopeFor(ctx, tenant, member)
	pubs := make([]uuid.UUID, 0, len(d.Publishers))
	for p := range d.Publishers {
		pubs = append(pubs, p)
	}
	return d.All, pubs
}

func (s *Server) scanPartnerOrders(ctx context.Context, tenant uuid.UUID, rows interface {
	Next() bool
	Scan(...any) error
	Close()
	Err() error
}) ([]partnerOrder, error) {
	defer rows.Close()
	numbers, _ := s.lite.MemberNumbers(ctx, tenant)
	memberOf := map[uuid.UUID]string{}
	out := []partnerOrder{}
	for rows.Next() {
		var o partnerOrder
		var id, camp uuid.UUID
		var pub pgtype.UUID
		if err := rows.Scan(&id, &o.OrderID, &o.Status, &o.SaleAmount, &o.Commission, &camp, &o.CampaignCode, &o.CampaignName,
			&o.ClickID, &o.Sub1, &o.Sub2, &o.Sub3, &o.Sub4, &o.Sub5, &o.UtmSource, &o.UtmMedium, &o.UtmCampaign, &o.UtmContent, &o.UtmTerm, &pub, &o.created, &o.updated, &o.manual); err != nil {
			return nil, err
		}
		o.ConversionID, o.CampaignID = id.String(), camp.String()
		o.OrderID = strings.TrimPrefix(o.OrderID, "at:")
		if o.Status == "rejected" || o.Status == "cancelled" {
			o.Commission = 0
		}
		if pub.Valid {
			p := uuid.UUID(pub.Bytes)
			code, ok := memberOf[p]
			if !ok {
				code = numbers[s.publisherMember(ctx, tenant, p)].RD
				memberOf[p] = code
			}
			o.MemberCode = code
		}
		o.CreatedAt, o.UpdatedAt = o.created.UTC().Format(time.RFC3339), o.updated.UTC().Format(time.RFC3339)
		out = append(out, o)
	}
	return out, rows.Err()
}

// GET /api/partner/v1/conversions?updated_from=&updated_to=&status=&campaign_code=&page=&limit=
func (s *Server) partnerConversions(w http.ResponseWriter, r *http.Request) {
	who := apiPartnerOf(r)
	ctx := r.Context()
	q := r.URL.Query()
	// ?test=1: one made-up order in the real shape, for the partner to check its own parsing (owner, 2026-10-20:
	// "chưa có bắn thử api/postback xem đơn test có ok không"). Nothing is read from or written to the orders.
	if q.Get("test") == "1" {
		o := s.testOrder(ctx, who.tenant, who.member, q.Get("status"), q.Get("sub1"))
		writeJSON(w, http.StatusOK, map[string]any{"data": []partnerOrder{o}, "page": 1, "limit": 1, "total": 1, "has_more": false, "test": true})
		return
	}
	parse := func(name string, def time.Time) (time.Time, bool) {
		v := strings.TrimSpace(q.Get(name))
		if v == "" {
			return def, true
		}
		for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02"} {
			if t, err := time.ParseInLocation(layout, v, vnLocation()); err == nil {
				return t, true
			}
		}
		return def, false
	}
	to, ok1 := parse("updated_to", time.Now())
	from, ok2 := parse("updated_from", to.Add(-24*time.Hour))
	if !ok1 || !ok2 || !from.Before(to) {
		writeJSON(w, http.StatusBadRequest, apiError("bad_request", "updated_from / updated_to: RFC3339 or YYYY-MM-DD, from before to"))
		return
	}
	if to.Sub(from) > 31*24*time.Hour {
		writeJSON(w, http.StatusBadRequest, apiError("bad_request", "the range is at most 31 days"))
		return
	}
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	page, _ := strconv.Atoi(q.Get("page"))
	if page < 1 {
		page = 1
	}
	all, pubs := s.partnerScope(ctx, who.tenant, who.member)
	args := []any{who.tenant, all, pubs, from, to}
	where := ` AND c.updated_at >= $4 AND c.updated_at < $5`
	if st := strings.TrimSpace(q.Get("status")); st != "" {
		args = append(args, st)
		where += fmt.Sprintf(` AND c.status = $%d`, len(args))
	}
	if code := strings.TrimSpace(q.Get("campaign_code")); code != "" {
		args = append(args, code)
		where += fmt.Sprintf(` AND upper(ca.slug) = upper($%d)`, len(args))
	}
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM conversions c JOIN campaigns ca ON ca.id = c.campaign_id WHERE c.tenant_id = $1 AND c.publisher_id IS NOT NULL AND ($2 OR c.publisher_id = ANY($3))`+where, args...).Scan(&total); err != nil {
		writeInternal(w, r, err)
		return
	}
	rows, err := s.pool.Query(ctx, partnerOrderSQL+where+fmt.Sprintf(` ORDER BY c.updated_at, c.id LIMIT %d OFFSET %d`, limit, (page-1)*limit), args...)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	list, err := s.scanPartnerOrders(ctx, who.tenant, rows)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": list, "page": page, "limit": limit, "total": total, "has_more": page*limit < total,
		"updated_from": from.UTC().Format(time.RFC3339), "updated_to": to.UTC().Format(time.RFC3339)})
}

// GET /api/partner/v1/campaigns — the campaigns the Partner has tracking links for, with the links.
func (s *Server) partnerCampaigns(w http.ResponseWriter, r *http.Request) {
	who := apiPartnerOf(r)
	writeJSON(w, http.StatusOK, map[string]any{"data": s.partnerLinkCampaigns(r, who.tenant, who.member)})
}

type partnerLink struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

type partnerCampaign struct {
	CampaignID   string        `json:"campaign_id"`
	CampaignCode string        `json:"campaign_code"`
	CampaignName string        `json:"campaign_name"`
	Status       string        `json:"status"`
	Links        []partnerLink `json:"tracking_links"`
}

func (s *Server) partnerLinkCampaigns(r *http.Request, tenant, member uuid.UUID) []partnerCampaign {
	ctx := r.Context()
	pub := s.memberPublisher(ctx, tenant, member)
	base := strings.TrimSuffix(s.appBase(r), "/")
	if h := primaryHost(s.domainConfig(ctx, tenant).Link); h != "" {
		base = "https://" + h
	}
	byID := map[string]*partnerCampaign{}
	order := []string{}
	if rows, err := s.lite.db.QueryContext(ctx, `SELECT campaign_id, code, name FROM tracking_link WHERE tenant_id = ? AND publisher_id = ? AND status = 'active' ORDER BY created_at`, tenant.String(), pub.String()); err == nil {
		for rows.Next() {
			var cid, code, name string
			if rows.Scan(&cid, &code, &name) != nil {
				continue
			}
			if byID[cid] == nil {
				byID[cid] = &partnerCampaign{CampaignID: cid, Links: []partnerLink{}}
				order = append(order, cid)
			}
			byID[cid].Links = append(byID[cid].Links, partnerLink{Name: name, URL: base + "/t/" + code})
		}
		rows.Close()
	}
	out := []partnerCampaign{}
	for _, id := range order {
		cid, err := uuid.Parse(id)
		if err != nil {
			continue
		}
		x := byID[id]
		if s.pool.QueryRow(ctx, `SELECT slug, name, status FROM campaigns WHERE tenant_id = $1 AND id = $2`, tenant, cid).Scan(&x.CampaignCode, &x.CampaignName, &x.Status) == nil {
			out = append(out, *x)
		}
	}
	return out
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

// ---- postbacks HUB sends ----

func partnerMacroValues(o partnerOrder, event string) map[string]string {
	return map[string]string{"event": event, "conversion_id": o.ConversionID, "order_id": o.OrderID, "status": o.Status,
		"sale_amount": strconv.FormatInt(o.SaleAmount, 10), "commission": strconv.FormatInt(o.Commission, 10),
		"campaign_id": o.CampaignID, "campaign_code": o.CampaignCode, "campaign_name": o.CampaignName, "click_id": o.ClickID,
		"sub1": o.Sub1, "sub2": o.Sub2, "sub3": o.Sub3, "sub4": o.Sub4, "sub5": o.Sub5, "utm_source": o.UtmSource, "utm_medium": o.UtmMedium,
		"utm_campaign": o.UtmCampaign, "utm_content": o.UtmContent, "utm_term": o.UtmTerm, "member_code": o.MemberCode,
		"created_at": o.CreatedAt, "updated_at": o.UpdatedAt}
}

// partnerPostbackURL fills HUB's macros (URL-encoded) into the Partner's link.
func partnerPostbackURL(tmpl string, o partnerOrder, event string) string {
	out := tmpl
	for k, v := range partnerMacroValues(o, event) {
		out = strings.ReplaceAll(out, "{"+k+"}", url.QueryEscape(v))
	}
	return out
}

// checkPostbackTarget refuses links into the server's own network (HUB is the one calling them).
func checkPostbackTarget(ctx context.Context, raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return errors.New("Link postback phải bắt đầu bằng http:// hoặc https://")
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, u.Hostname())
	if err != nil || len(ips) == 0 {
		return errors.New("Không phân giải được tên miền của link postback")
	}
	for _, ip := range ips {
		if blockedPostbackIP(ip.IP) {
			return errors.New("Link postback trỏ vào mạng nội bộ, không được phép")
		}
	}
	return nil
}

// postbackTargetCheck is checkPostbackTarget; tests point it at a local server.
var postbackTargetCheck = checkPostbackTarget

// Review 2026-11-02: the name was checked once and then resolved again by the client, so a DNS answer that changes
// (rebinding) could still reach the inside. The address actually dialled is checked here, at connect time.
// Tests point postbackTargetCheck at a local server and switch this off with postbackDialGuard.
var postbackDialGuard = true

func blockedPostbackIP(ip net.IP) bool {
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast() ||
		ip.IsInterfaceLocalMulticast() || (ip.To4() != nil && ip.To4()[0] == 100 && ip.To4()[1]&0xC0 == 64) // 100.64.0.0/10
}

var partnerHTTP = &http.Client{
	Timeout:       10 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	Transport: &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{Timeout: 10 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			if ip := net.ParseIP(host); postbackDialGuard && ip != nil && blockedPostbackIP(ip) {
				return errors.New("Link postback trỏ vào mạng nội bộ, không được phép")
			}
			return nil
		}}).DialContext,
		TLSHandshakeTimeout: 10 * time.Second,
	},
}

// sendPartnerPostback calls the Partner once; 2xx is delivered.
func sendPartnerPostback(ctx context.Context, method, target, body string) (int, string, error) {
	if err := postbackTargetCheck(ctx, target); err != nil {
		return 0, "", err
	}
	var req *http.Request
	var err error
	if method == "POST" {
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader(body))
		if req != nil {
			req.Header.Set("Content-Type", "application/json")
		}
	} else {
		req, err = http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	}
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("User-Agent", "3RDVN-HUB-Postback/1.0")
	resp, err := partnerHTTP.Do(req)
	if err != nil {
		return 0, "", errors.New(netReason(err))
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 600))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return resp.StatusCode, string(b), fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if reason := partnerRefused(b); reason != "" {
		return resp.StatusCode, string(b), errors.New(reason)
	}
	return resp.StatusCode, string(b), nil
}

// partnerRefused: a 2xx answer whose JSON body still says it failed — {"status":"error"|"fail"|"failed"} or
// {"success":false} — counts as not delivered, so the log shows it and the retries run (owner, 2026-11-18: Dinos
// answered 200 {"status":"error","message":"Undefined array key 0"} and the log said sent).
func partnerRefused(body []byte) string {
	var m map[string]any
	if json.Unmarshal(body, &m) != nil {
		return ""
	}
	failed := false
	if v, ok := m["status"].(string); ok {
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "error", "fail", "failed", "failure":
			failed = true
		}
	}
	if v, ok := m["success"].(bool); ok && !v {
		failed = true
	}
	if !failed {
		return ""
	}
	msg, _ := m["message"].(string)
	if msg == "" {
		msg, _ = m["error"].(string)
	}
	if msg = strings.TrimSpace(msg); msg != "" {
		return "đối tác báo lỗi: " + msg
	}
	return "đối tác báo lỗi"
}

var partnerRetry = []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, 3 * time.Hour}

type partnerHook struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	URL       string   `json:"url"`
	Method    string   `json:"method"`    // GET | POST (JSON body)
	Events    []string `json:"events"`    // new | status
	Statuses  []string `json:"statuses"`  // empty = every status
	Campaigns []string `json:"campaigns"` // campaign ids; empty = every campaign
	Status    string   `json:"status"`    // active | disabled
	CreatedAt int64    `json:"created_at"`
	Sent24h   int      `json:"sent_24h"`
	Failed24h int      `json:"failed_24h"`
	LastSent  int64    `json:"last_sent_at"`
	tenant    uuid.UUID
	member    uuid.UUID
	cursor    int64
}

func splitList(s string) []string {
	out := []string{}
	for _, x := range strings.Split(s, ",") {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

const partnerHookCols = `id, tenant_id, member_id, name, url, method, events, statuses, campaigns, status, created_at, cursor_at`

func scanPartnerHook(row interface{ Scan(...any) error }) (partnerHook, error) {
	var h partnerHook
	var tenant, member, events, statuses, campaigns string
	err := row.Scan(&h.ID, &tenant, &member, &h.Name, &h.URL, &h.Method, &events, &statuses, &campaigns, &h.Status, &h.CreatedAt, &h.cursor)
	h.tenant, _ = uuid.Parse(tenant)
	h.member, _ = uuid.Parse(member)
	h.Events, h.Statuses, h.Campaigns = splitList(events), splitList(statuses), splitList(campaigns)
	return h, err
}

func inList(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// RunPartnerPostbackLoop: every 20 s, queue a postback for each order that came in or changed status since the last
// look and matches the postback's events / statuses / campaigns, then deliver what is due (retries 1 m, 5 m, 15 m,
// 1 h, 3 h).
func (s *Server) RunPartnerPostbackLoop(ctx context.Context) {
	t := time.NewTicker(20 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if err := s.lite.ensurePartnerAPI(ctx); err != nil {
			continue
		}
		s.queuePartnerPostbacks(ctx)
		s.deliverPartnerPostbacks(ctx)
	}
}

func (s *Server) queuePartnerPostbacks(ctx context.Context) {
	rows, err := s.lite.db.QueryContext(ctx, `SELECT `+partnerHookCols+` FROM partner_hook WHERE status = 'active'`)
	if err != nil {
		return
	}
	var hooks []partnerHook
	for rows.Next() {
		if h, err := scanPartnerHook(rows); err == nil {
			hooks = append(hooks, h)
		}
	}
	rows.Close()
	for _, h := range hooks {
		if s.lite.memberRoleCode(ctx, h.member) != partnerRole || s.partnerLocked(ctx, h.member) {
			continue
		}
		all, pubs := s.partnerScope(ctx, h.tenant, h.member)
		since := time.Unix(h.cursor, 0).Add(-5 * time.Second) // a little overlap; the unique key drops repeats
		res, err := s.pool.Query(ctx, partnerOrderSQL+` AND c.updated_at > $4 ORDER BY c.updated_at LIMIT 500`, h.tenant, all, pubs, since)
		if err != nil {
			continue
		}
		list, err := s.scanPartnerOrders(ctx, h.tenant, res)
		if err != nil {
			continue
		}
		cursor := h.cursor
		now := time.Now().Unix()
		for _, o := range list {
			if u := o.updated.Unix(); u > cursor {
				cursor = u
			}
			// "new" is the first time this postback sees the order (also when its filter skipped it then), if the order
			// itself is recent; every later look is a status change.
			res, _ := s.lite.db.ExecContext(ctx, `INSERT OR IGNORE INTO partner_seen (hook_id, conversion_id) VALUES (?, ?)`, h.ID, o.ConversionID)
			first := false
			if res != nil {
				n, _ := res.RowsAffected()
				first = n == 1
			}
			event := "status"
			// A case added by hand is new when first seen even if dated back (owner, 2026-11-24: "đơn thủ công t up lên
			// tại sao bắn postback lỗi" — its approval day made it look old, so the Partner got a status change only).
			if first && (o.updated.Sub(o.created) < 24*time.Hour || o.manual) {
				event = "new"
			}
			if (len(h.Statuses) > 0 && !inList(h.Statuses, o.Status)) || (len(h.Campaigns) > 0 && !inList(h.Campaigns, o.CampaignID)) {
				continue
			}
			if !inList(h.Events, event) {
				continue
			}
			body, _ := json.Marshal(partnerMacroValues(o, event))
			_, _ = s.lite.db.ExecContext(ctx, `INSERT OR IGNORE INTO partner_delivery (hook_id, conversion_id, order_id, status, event, url, body, next_at, created_at) VALUES (?,?,?,?,?,?,?,?,?)`,
				h.ID, o.ConversionID, o.OrderID, o.Status, event, partnerPostbackURL(h.URL, o, event), string(body), now, now)
		}
		if cursor > h.cursor {
			_, _ = s.lite.db.ExecContext(ctx, `UPDATE partner_hook SET cursor_at = ? WHERE id = ?`, cursor, h.ID)
		}
	}
}

func (s *Server) deliverPartnerPostbacks(ctx context.Context) {
	rows, err := s.lite.db.QueryContext(ctx, `SELECT d.id, d.url, d.body, d.attempts, h.method FROM partner_delivery d JOIN partner_hook h ON h.id = d.hook_id
WHERE d.sent_at = 0 AND d.attempts < ? AND d.next_at <= ? AND h.status = 'active' ORDER BY d.next_at LIMIT 50`, len(partnerRetry)+1, time.Now().Unix())
	if err != nil {
		return
	}
	type job struct {
		id                int64
		url, body, method string
		attempts          int
	}
	var jobs []job
	for rows.Next() {
		var j job
		if rows.Scan(&j.id, &j.url, &j.body, &j.attempts, &j.method) == nil {
			jobs = append(jobs, j)
		}
	}
	rows.Close()
	for _, j := range jobs {
		code, resp, err := sendPartnerPostback(ctx, j.method, j.url, j.body)
		now := time.Now()
		if err == nil {
			_, _ = s.lite.db.ExecContext(ctx, `UPDATE partner_delivery SET attempts = attempts + 1, http_status = ?, response = ?, error = '', sent_at = ? WHERE id = ?`, code, trim(resp, 300), now.Unix(), j.id)
			continue
		}
		next := now.Add(time.Hour)
		if j.attempts < len(partnerRetry) {
			next = now.Add(partnerRetry[j.attempts])
		}
		_, _ = s.lite.db.ExecContext(ctx, `UPDATE partner_delivery SET attempts = attempts + 1, http_status = ?, response = ?, error = ?, next_at = ? WHERE id = ?`, code, trim(resp, 300), trim(err.Error(), 300), next.Unix(), j.id)
	}
}

// ---- in the app: the Partner's own Tích hợp API pages ----

// partnerAdmin: an Admin / Sale Admin (settings.manage, unit-wide) who creates keys and postbacks for Partners
// (owner, 2026-10-19: "Admin có quyền tạo api + map postback hộ cho đối tác").
func (s *Server) partnerAdmin(r *http.Request) bool {
	return s.can(r, "settings.manage") && s.dataScope(r).All
}

// partnerSelf: the Partner a request works on — the signed-in Partner itself, or, for an admin, the Partner named by
// ?partner=<member id>. Keys and postbacks always belong to a Partner account.
func (s *Server) partnerSelf(w http.ResponseWriter, r *http.Request) (uuid.UUID, uuid.UUID, bool) {
	ctx := r.Context()
	tenant, _ := platformhttp.TenantID(ctx)
	member, ok := platformhttp.TenantUserID(ctx)
	if !ok || member == uuid.Nil {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "Tích hợp API chỉ dành cho tài khoản Partner")
		return uuid.Nil, uuid.Nil, false
	}
	if s.lite.memberRoleCode(ctx, member) != partnerRole {
		target, err := uuid.Parse(r.URL.Query().Get("partner"))
		if !s.partnerAdmin(r) {
			platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "Tích hợp API chỉ dành cho tài khoản Partner và quản trị")
			return uuid.Nil, uuid.Nil, false
		}
		if err != nil || s.lite.memberRoleCode(ctx, target) != partnerRole {
			badRequest(w, r, "Chọn đối tác (tài khoản có vai trò Partner)")
			return uuid.Nil, uuid.Nil, false
		}
		member = target
	}
	if err := s.lite.ensurePartnerAPI(ctx); err != nil {
		writeInternal(w, r, err)
		return uuid.Nil, uuid.Nil, false
	}
	return tenant, member, true
}

// partnerAPIBase: the unit's Postback domain ("postback + API", Cài đặt → Tên miền) + /api/partner/v1.
func (s *Server) partnerAPIBase(r *http.Request) string {
	return s.domainBases(r)["postback"] + "/api/partner/v1"
}

type partnerKeyView struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Last4      string `json:"last4"`
	CreatedAt  int64  `json:"created_at"`
	LastUsedAt int64  `json:"last_used_at"`
}

func (s *Server) partnerKeys(ctx context.Context, tenant, member uuid.UUID) []partnerKeyView {
	out := []partnerKeyView{}
	rows, err := s.lite.db.QueryContext(ctx, `SELECT id, name, last4, created_at, last_used_at FROM partner_key WHERE tenant_id = ? AND member_id = ? AND revoked_at = 0 ORDER BY created_at`, tenant.String(), member.String())
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var k partnerKeyView
		if rows.Scan(&k.ID, &k.Name, &k.Last4, &k.CreatedAt, &k.LastUsedAt) == nil {
			out = append(out, k)
		}
	}
	return out
}

func connectedKey(keys []partnerKeyView) bool {
	for _, k := range keys {
		if k.LastUsedAt > 0 {
			return true
		}
	}
	return false
}

// GET /integration — base URL, keys, whether a key has connected, postbacks, macros, the Partner's campaigns.
func (s *Server) partnerOverview(w http.ResponseWriter, r *http.Request) {
	// An admin who has not picked a Partner yet still gets the address and macros (the document needs them).
	if member, ok := platformhttp.TenantUserID(r.Context()); ok && r.URL.Query().Get("partner") == "" && s.lite.memberRoleCode(r.Context(), member) != partnerRole && s.partnerAdmin(r) {
		platformhttp.WriteData(w, http.StatusOK, map[string]any{"base_url": s.partnerAPIBase(r), "link_base": s.domainBases(r)["link"], "pub_id": "", "api_key": "", "macros": partnerMacros, "campaigns": []hookCampaign{}})
		return
	}
	tenant, member, ok := s.partnerSelf(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	numbers, _ := s.lite.MemberNumbers(ctx, tenant)
	key, created, used := s.currentPartnerKey(ctx, tenant, member)
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"base_url": s.partnerAPIBase(r), "link_base": s.domainBases(r)["link"], "pub_id": numbers[member].RD,
		"api_key": key, "key_created_at": created, "key_last_used_at": used,
		"macros": partnerMacros, "campaigns": s.hookCampaigns(ctx, tenant)})
}

// currentPartnerKey: the Partner's one API key (opened from its sealed copy), when it was made and last used.
func (s *Server) currentPartnerKey(ctx context.Context, tenant, member uuid.UUID) (string, int64, int64) {
	var sealed string
	var created, used int64
	err := s.lite.db.QueryRowContext(ctx, `SELECT sealed, created_at, last_used_at FROM partner_key WHERE tenant_id = ? AND member_id = ? AND revoked_at = 0 ORDER BY created_at DESC LIMIT 1`, tenant.String(), member.String()).Scan(&sealed, &created, &used)
	if err != nil || sealed == "" {
		return "", 0, 0
	}
	blob, err := base64.StdEncoding.DecodeString(sealed)
	if err != nil {
		return "", 0, 0
	}
	key, err := s.openSecret(blob)
	if err != nil {
		return "", 0, 0
	}
	return string(key), created, used
}

// POST /integration/key — make the Partner's API key, or a new one (the old key stops at once).
func (s *Server) issuePartnerKey(w http.ResponseWriter, r *http.Request) {
	tenant, member, ok := s.partnerSelf(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	key, err := newAPIKey()
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	blob, err := s.sealSecret([]byte(key))
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	now := time.Now().Unix()
	if _, err := s.lite.db.ExecContext(ctx, `UPDATE partner_key SET revoked_at = ? WHERE tenant_id = ? AND member_id = ? AND revoked_at = 0`, now, tenant.String(), member.String()); err != nil {
		writeInternal(w, r, err)
		return
	}
	if _, err := s.lite.db.ExecContext(ctx, `INSERT INTO partner_key (id, tenant_id, member_id, name, key_hash, last4, created_at, sealed) VALUES (?,?,?,?,?,?,?,?)`,
		uuid.NewString(), tenant.String(), member.String(), "API key", hashAPIKey(key), key[len(key)-4:], now, base64.StdEncoding.EncodeToString(blob)); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"api_key": key, "key_created_at": now})
}

func (s *Server) ownHook(w http.ResponseWriter, r *http.Request, tenant, member uuid.UUID) (partnerHook, bool) {
	h, err := scanPartnerHook(s.lite.db.QueryRowContext(r.Context(), `SELECT `+partnerHookCols+` FROM partner_hook WHERE id = ? AND tenant_id = ? AND member_id = ?`, chi.URLParam(r, "id"), tenant.String(), member.String()))
	if err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "postback not found")
		return h, false
	}
	return h, true
}

func (s *Server) hookStats(ctx context.Context, h *partnerHook) {
	day := time.Now().Add(-24 * time.Hour).Unix()
	_ = s.lite.db.QueryRowContext(ctx, `SELECT coalesce(sum(CASE WHEN sent_at > 0 THEN 1 ELSE 0 END), 0), coalesce(sum(CASE WHEN sent_at = 0 AND attempts > 0 THEN 1 ELSE 0 END), 0), coalesce(max(sent_at), 0)
FROM partner_delivery WHERE hook_id = ? AND created_at > ?`, h.ID, day).Scan(&h.Sent24h, &h.Failed24h, &h.LastSent)
}

// GET /integration/postbacks
func (s *Server) listPartnerHooks(w http.ResponseWriter, r *http.Request) {
	tenant, member, ok := s.partnerSelf(w, r)
	if !ok {
		return
	}
	rows, err := s.lite.db.QueryContext(r.Context(), `SELECT `+partnerHookCols+` FROM partner_hook WHERE tenant_id = ? AND member_id = ? ORDER BY created_at`, tenant.String(), member.String())
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := []partnerHook{}
	for rows.Next() {
		if h, err := scanPartnerHook(rows); err == nil {
			out = append(out, h)
		}
	}
	rows.Close()
	for i := range out {
		s.hookStats(r.Context(), &out[i])
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

// GET /integration/postbacks/{id}
func (s *Server) getPartnerHook(w http.ResponseWriter, r *http.Request) {
	tenant, member, ok := s.partnerSelf(w, r)
	if !ok {
		return
	}
	h, ok := s.ownHook(w, r, tenant, member)
	if !ok {
		return
	}
	s.hookStats(r.Context(), &h)
	platformhttp.WriteData(w, http.StatusOK, h)
}

type hookBody struct {
	Name      string   `json:"name"`
	URL       string   `json:"url"`
	Method    string   `json:"method"`
	Events    []string `json:"events"`
	Statuses  []string `json:"statuses"`
	Campaigns []string `json:"campaigns"`
	Status    string   `json:"status"`
}

var hubStatuses = []string{"pending", "hold", "approved", "paid", "rejected", "cancelled"}

// checkHookBody: one postback = one campaign + one link (owner, 2026-10-19: "postback mỗi lần tạo 1 link 1 dự án");
// a campaign has at most one postback per Partner.
func (s *Server) checkHookBody(ctx context.Context, tenant, member uuid.UUID, self string, b *hookBody) string {
	b.URL = strings.TrimSpace(b.URL)
	if len(b.Campaigns) != 1 {
		return "Chọn một chiến dịch cho postback"
	}
	camp, err := uuid.Parse(b.Campaigns[0])
	var name string
	if err != nil || s.pool.QueryRow(ctx, `SELECT name FROM campaigns WHERE tenant_id = $1 AND id = $2`, tenant, camp).Scan(&name) != nil {
		return "Chiến dịch không tồn tại"
	}
	var dup int
	_ = s.lite.db.QueryRowContext(ctx, `SELECT count(*) FROM partner_hook WHERE tenant_id = ? AND member_id = ? AND campaigns = ? AND id <> ?`, tenant.String(), member.String(), camp.String(), self).Scan(&dup)
	if dup > 0 {
		return "Chiến dịch " + name + " đã có postback; sửa postback đó thay vì tạo thêm"
	}
	b.Campaigns = []string{camp.String()}
	b.Name = name
	if b.URL == "" || len(b.URL) > 2000 {
		return "Dán link postback"
	}
	if err := postbackTargetCheck(ctx, partnerPostbackURL(b.URL, partnerOrder{}, "test")); err != nil {
		return err.Error()
	}
	if b.Method != "POST" {
		b.Method = "GET"
	}
	events := []string{}
	for _, e := range b.Events {
		if (e == "new" || e == "status") && !inList(events, e) {
			events = append(events, e)
		}
	}
	if len(events) == 0 {
		events = []string{"new", "status"}
	}
	b.Events = events
	statuses := []string{}
	for _, st := range b.Statuses {
		if inList(hubStatuses, st) && !inList(statuses, st) {
			statuses = append(statuses, st)
		}
	}
	b.Statuses = statuses
	if b.Status != "disabled" {
		b.Status = "active"
	}
	return ""
}

// POST /integration/postbacks — only after one of the Partner's keys has connected.
func (s *Server) createPartnerHook(w http.ResponseWriter, r *http.Request) {
	tenant, member, ok := s.partnerSelf(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	var b hookBody
	if platformhttp.Decode(r, &b) != nil {
		badRequest(w, r, "invalid json")
		return
	}
	if msg := s.checkHookBody(ctx, tenant, member, "", &b); msg != "" {
		badRequest(w, r, msg)
		return
	}
	id := uuid.NewString()
	now := time.Now().Unix()
	// A new postback starts from now: earlier orders are read through the API.
	if _, err := s.lite.db.ExecContext(ctx, `INSERT INTO partner_hook (id, tenant_id, member_id, name, url, method, events, statuses, campaigns, status, created_at, cursor_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
		id, tenant.String(), member.String(), b.Name, b.URL, b.Method, strings.Join(b.Events, ","), strings.Join(b.Statuses, ","), strings.Join(b.Campaigns, ","), b.Status, now, now); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusCreated, map[string]any{"id": id})
}

// PUT /integration/postbacks/{id}
func (s *Server) updatePartnerHook(w http.ResponseWriter, r *http.Request) {
	tenant, member, ok := s.partnerSelf(w, r)
	if !ok {
		return
	}
	h, ok := s.ownHook(w, r, tenant, member)
	if !ok {
		return
	}
	var b hookBody
	if platformhttp.Decode(r, &b) != nil {
		badRequest(w, r, "invalid json")
		return
	}
	if msg := s.checkHookBody(r.Context(), tenant, member, h.ID, &b); msg != "" {
		badRequest(w, r, msg)
		return
	}
	// Switched back on: from now, not a flood of what happened while it was off.
	cursor := h.cursor
	if h.Status != "active" && b.Status == "active" {
		cursor = time.Now().Unix()
	}
	if _, err := s.lite.db.ExecContext(r.Context(), `UPDATE partner_hook SET name = ?, url = ?, method = ?, events = ?, statuses = ?, campaigns = ?, status = ?, cursor_at = ? WHERE id = ?`,
		b.Name, b.URL, b.Method, strings.Join(b.Events, ","), strings.Join(b.Statuses, ","), strings.Join(b.Campaigns, ","), b.Status, cursor, h.ID); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"ok": true})
}

// DELETE /integration/postbacks/{id}
func (s *Server) deletePartnerHook(w http.ResponseWriter, r *http.Request) {
	tenant, member, ok := s.partnerSelf(w, r)
	if !ok {
		return
	}
	h, ok := s.ownHook(w, r, tenant, member)
	if !ok {
		return
	}
	_, _ = s.lite.db.ExecContext(r.Context(), `DELETE FROM partner_delivery WHERE hook_id = ?`, h.ID)
	_, _ = s.lite.db.ExecContext(r.Context(), `DELETE FROM partner_seen WHERE hook_id = ?`, h.ID)
	if _, err := s.lite.db.ExecContext(r.Context(), `DELETE FROM partner_hook WHERE id = ?`, h.ID); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"ok": true})
}

// POST /integration/postbacks/{id}/test — one sample postback (event=test) now.
func (s *Server) testPartnerHook(w http.ResponseWriter, r *http.Request) {
	tenant, member, ok := s.partnerSelf(w, r)
	if !ok {
		return
	}
	h, ok := s.ownHook(w, r, tenant, member)
	if !ok {
		return
	}
	var body struct {
		Status string `json:"status"`
		Sub1   string `json:"sub1"`
		Event  string `json:"event"`
	}
	_ = platformhttp.Decode(r, &body)
	sample := s.testOrder(r.Context(), tenant, member, body.Status, body.Sub1)
	// The postback's own campaign, so the test looks like what this link will really get.
	if len(h.Campaigns) == 1 {
		if id, err := uuid.Parse(h.Campaigns[0]); err == nil {
			_ = s.pool.QueryRow(r.Context(), `SELECT id::text, slug, name FROM campaigns WHERE tenant_id = $1 AND id = $2`, tenant, id).Scan(&sample.CampaignID, &sample.CampaignCode, &sample.CampaignName)
		}
	}
	event := "test"
	if body.Event == "new" || body.Event == "status" {
		event = body.Event
	}
	target := partnerPostbackURL(h.URL, sample, event)
	payload, _ := json.Marshal(partnerMacroValues(sample, event))
	code, resp, err := sendPartnerPostback(r.Context(), h.Method, target, string(payload))
	res := map[string]any{"url": target, "method": h.Method, "http_status": code, "response": trim(resp, 300), "ok": err == nil}
	if h.Method == "POST" {
		res["body"] = string(payload)
	}
	if err != nil {
		res["error"] = err.Error()
	}
	platformhttp.WriteData(w, http.StatusOK, res)
}

// GET /integration/postbacks/{id}/deliveries — the newest 100.
func (s *Server) listPartnerDeliveries(w http.ResponseWriter, r *http.Request) {
	tenant, member, ok := s.partnerSelf(w, r)
	if !ok {
		return
	}
	h, ok := s.ownHook(w, r, tenant, member)
	if !ok {
		return
	}
	rows, err := s.lite.db.QueryContext(r.Context(), `SELECT id, order_id, status, event, url, attempts, http_status, response, error, next_at, sent_at, created_at FROM partner_delivery WHERE hook_id = ? ORDER BY created_at DESC, id DESC LIMIT 100`, h.ID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, attempts, code, next, sent, created int64
		var order, status, event, u, resp, e string
		if rows.Scan(&id, &order, &status, &event, &u, &attempts, &code, &resp, &e, &next, &sent, &created) == nil {
			out = append(out, map[string]any{"id": id, "order_id": order, "status": status, "event": event, "url": u, "attempts": attempts,
				"http_status": code, "response": resp, "error": e, "next_at": next, "sent_at": sent, "created_at": created})
		}
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

// GET /integration/partners — for an admin: every Partner account, with its keys and postbacks at a glance.
func (s *Server) listPartners(w http.ResponseWriter, r *http.Request) {
	if !s.partnerAdmin(r) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	ctx := r.Context()
	tenant, _ := platformhttp.TenantID(ctx)
	if err := s.lite.ensurePartnerAPI(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	rows, err := s.lite.db.QueryContext(ctx, `SELECT ur.tenant_user_id FROM user_roles ur JOIN roles ro ON ro.id = ur.role_id WHERE ro.tenant_id = ? AND ro.code = ?`, tenant.String(), partnerRole)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	var ids []uuid.UUID
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			if m, err := uuid.Parse(id); err == nil {
				ids = append(ids, m)
			}
		}
	}
	rows.Close()
	names, _ := s.memberNames(ctx, tenant)
	numbers, _ := s.lite.MemberNumbers(ctx, tenant)
	type partnerRow struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		Email     string `json:"email"`
		Phone     string `json:"phone"`
		Code      string `json:"code"`
		Contact   string `json:"contact"`
		Note      string `json:"note"`
		Status    string `json:"status"`
		Keys      int    `json:"keys"`
		Connected bool   `json:"connected"`
		Postbacks int    `json:"postbacks"`
		LastUsed  int64  `json:"last_used_at"`
		Sent24h   int    `json:"sent_24h"`
		Failed24h int    `json:"failed_24h"`
	}
	out := []partnerRow{}
	for _, m := range ids {
		keys := s.partnerKeys(ctx, tenant, m)
		x := partnerRow{ID: m.String(), Name: names[m].Name, Email: names[m].Email, Code: numbers[m].RD, Keys: len(keys), Connected: connectedKey(keys)}
		for _, k := range keys {
			if k.LastUsedAt > x.LastUsed {
				x.LastUsed = k.LastUsedAt
			}
		}
		_ = s.lite.db.QueryRowContext(ctx, `SELECT count(*) FROM partner_hook WHERE tenant_id = ? AND member_id = ?`, tenant.String(), m.String()).Scan(&x.Postbacks)
		x.Status = "active"
		_ = s.lite.db.QueryRowContext(ctx, `SELECT contact, note, status FROM partner_profile WHERE member_id = ?`, m.String()).Scan(&x.Contact, &x.Note, &x.Status)
		if pub := s.memberPublisher(ctx, tenant, m); pub != uuid.Nil {
			_ = s.pool.QueryRow(ctx, `SELECT phone FROM member_profiles WHERE publisher_id = $1`, pub).Scan(&x.Phone)
		}
		day := time.Now().Add(-24 * time.Hour).Unix()
		_ = s.lite.db.QueryRowContext(ctx, `SELECT coalesce(sum(CASE WHEN d.sent_at > 0 THEN 1 ELSE 0 END), 0), coalesce(sum(CASE WHEN d.sent_at = 0 AND d.attempts > 0 THEN 1 ELSE 0 END), 0)
FROM partner_delivery d JOIN partner_hook h ON h.id = d.hook_id WHERE h.member_id = ? AND d.created_at > ?`, m.String(), day).Scan(&x.Sent24h, &x.Failed24h)
		out = append(out, x)
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) partnerLocked(ctx context.Context, member uuid.UUID) bool {
	var status string
	_ = s.lite.db.QueryRowContext(ctx, `SELECT status FROM partner_profile WHERE member_id = ?`, member.String()).Scan(&status)
	return status == "disabled"
}

type hookCampaign struct {
	ID     string `json:"id"`
	Code   string `json:"code"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

// hookCampaigns: every campaign of the unit, to pick the ones a postback is for (one postback per campaign).
func (s *Server) hookCampaigns(ctx context.Context, tenant uuid.UUID) []hookCampaign {
	out := []hookCampaign{}
	rows, err := s.pool.Query(ctx, `SELECT id, slug, name, status FROM campaigns WHERE tenant_id = $1 ORDER BY (status = 'active') DESC, name`, tenant)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var c hookCampaign
		var id uuid.UUID
		if rows.Scan(&id, &c.Code, &c.Name, &c.Status) == nil {
			c.ID = id.String()
			out = append(out, c)
		}
	}
	return out
}

// POST /integration/partners {name, email, phone, contact, note} — an admin adds a partner: a member account with
// the role Partner, invited by mail to set its password (the same invite as Thêm thành viên).
func (s *Server) createPartner(w http.ResponseWriter, r *http.Request) {
	if !s.partnerAdmin(r) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	ctx := r.Context()
	tenant, _ := platformhttp.TenantID(ctx)
	var body struct {
		Name    string `json:"name"`
		Email   string `json:"email"`
		Phone   string `json:"phone"`
		Contact string `json:"contact"`
		Note    string `json:"note"`
	}
	if platformhttp.Decode(r, &body) != nil {
		badRequest(w, r, "invalid json")
		return
	}
	body.Name, body.Email = strings.TrimSpace(body.Name), strings.ToLower(strings.TrimSpace(body.Email))
	body.Contact, body.Note = strings.TrimSpace(body.Contact), strings.TrimSpace(body.Note)
	if body.Name == "" || len([]rune(body.Name)) > 120 || !strings.Contains(body.Email, "@") {
		badRequest(w, r, "Nhập tên đối tác và email đăng nhập")
		return
	}
	if err := s.lite.ensureFixedRoles(ctx, tenant); err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := s.lite.ensurePartnerAPI(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	var exists int
	_ = s.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM users WHERE lower(email) = $1) + (SELECT count(*) FROM publishers WHERE tenant_id = $2 AND lower(email) = $1)`, body.Email, tenant).Scan(&exists)
	if exists > 0 {
		badRequest(w, r, "Email này đã có tài khoản; đổi vai trò của tài khoản đó sang Partner ở Thành viên")
		return
	}
	var roleID string
	if err := s.lite.db.QueryRowContext(ctx, `SELECT id FROM roles WHERE tenant_id = ? AND code = ?`, tenant.String(), partnerRole).Scan(&roleID); err != nil {
		writeInternal(w, r, err)
		return
	}
	profile := memberProfile{Phone: strings.TrimSpace(body.Phone)}
	profile.normalize()
	if msg := profile.invalid(); msg != "" {
		badRequest(w, r, msg)
		return
	}
	row, err := s.q.CreatePublisher(ctx, dbgen.CreatePublisherParams{TenantID: tenant, Name: body.Name, Email: body.Email, Status: "pending"})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := s.saveMemberProfile(ctx, row.ID, profile); err != nil {
		writeInternal(w, r, err)
		return
	}
	res, err := s.createPublisherAccount(ctx, tenant, body.Name, body.Email, "", uuid.MustParse(roleID), "", profile)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	member := s.publisherMember(ctx, tenant, row.ID)
	_, _ = s.lite.db.ExecContext(ctx, `INSERT INTO partner_profile (member_id, tenant_id, contact, note, status, created_at) VALUES (?,?,?,?, 'active', ?) ON CONFLICT(member_id) DO UPDATE SET contact = excluded.contact, note = excluded.note`,
		member.String(), tenant.String(), body.Contact, body.Note, time.Now().Unix())
	_ = s.q.InsertTenantAudit(ctx, dbgen.InsertTenantAuditParams{TenantID: tenant, Action: "partner.create", Target: row.ID.String(), Metadata: "{}"})
	platformhttp.WriteData(w, http.StatusCreated, map[string]any{"id": member.String(), "invited": res["invited"]})
}

// PUT /integration/partners/{id} {contact, note, status} — details, or lock / unlock (a locked partner's keys are
// refused and its postbacks stop).
func (s *Server) updatePartner(w http.ResponseWriter, r *http.Request) {
	if !s.partnerAdmin(r) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	ctx := r.Context()
	tenant, _ := platformhttp.TenantID(ctx)
	member, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil || s.lite.memberRoleCode(ctx, member) != partnerRole {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "partner not found")
		return
	}
	var body struct {
		Contact string `json:"contact"`
		Note    string `json:"note"`
		Status  string `json:"status"`
	}
	if platformhttp.Decode(r, &body) != nil {
		badRequest(w, r, "invalid json")
		return
	}
	if body.Status != "disabled" {
		body.Status = "active"
	}
	if err := s.lite.ensurePartnerAPI(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	was := s.partnerLocked(ctx, member)
	if _, err := s.lite.db.ExecContext(ctx, `INSERT INTO partner_profile (member_id, tenant_id, contact, note, status, created_at) VALUES (?,?,?,?,?,?)
ON CONFLICT(member_id) DO UPDATE SET contact = excluded.contact, note = excluded.note, status = excluded.status`,
		member.String(), tenant.String(), strings.TrimSpace(body.Contact), strings.TrimSpace(body.Note), body.Status, time.Now().Unix()); err != nil {
		writeInternal(w, r, err)
		return
	}
	// Unlocked: its postbacks go on from now, not with everything that happened while it was locked.
	if was && body.Status == "active" {
		_, _ = s.lite.db.ExecContext(ctx, `UPDATE partner_hook SET cursor_at = ? WHERE member_id = ?`, time.Now().Unix(), member.String())
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"ok": true})
}

// testOrder: a made-up order in the real shape for a Partner — its Pub ID, a campaign it has links for, the status
// and sub1 asked for. Its ids start with TEST so it can never be taken for a real order.
func (s *Server) testOrder(ctx context.Context, tenant, member uuid.UUID, status, sub1 string) partnerOrder {
	if !inList(hubStatuses, status) {
		status = "pending"
	}
	if sub1 = strings.TrimSpace(sub1); sub1 == "" {
		sub1 = "test-click-123"
	}
	now := time.Now().UTC()
	o := partnerOrder{ConversionID: "TEST-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:20], OrderID: "TEST-" + now.In(vnLocation()).Format("060102150405"),
		Status: status, SaleAmount: 10000000, Commission: 100000, CampaignID: "TEST", CampaignCode: "TEST", CampaignName: "Chiến dịch thử",
		ClickID: "clk_test", Sub1: sub1, CreatedAt: now.Add(-time.Hour).Format(time.RFC3339), UpdatedAt: now.Format(time.RFC3339)}
	if status == "rejected" || status == "cancelled" {
		o.Commission = 0
	}
	numbers, _ := s.lite.MemberNumbers(ctx, tenant)
	o.MemberCode = numbers[member].RD
	pub := s.memberPublisher(ctx, tenant, member)
	var cid string
	if s.lite.db.QueryRowContext(ctx, `SELECT campaign_id FROM tracking_link WHERE tenant_id = ? AND publisher_id = ? ORDER BY created_at LIMIT 1`, tenant.String(), pub.String()).Scan(&cid) == nil {
		if id, err := uuid.Parse(cid); err == nil {
			_ = s.pool.QueryRow(ctx, `SELECT id::text, slug, name FROM campaigns WHERE tenant_id = $1 AND id = $2`, tenant, id).Scan(&o.CampaignID, &o.CampaignCode, &o.CampaignName)
		}
	}
	return o
}

// POST /integration/try {path, query} — "Thử ngay" in the API document: the call is made to the Partner API as the
// Partner would make it (its API key in Authorization), and the real answer comes back with the request shown.
func (s *Server) tryPartnerAPI(w http.ResponseWriter, r *http.Request) {
	tenant, member, ok := s.partnerSelf(w, r)
	if !ok {
		return
	}
	var body struct {
		Path  string `json:"path"`
		Query string `json:"query"`
	}
	if platformhttp.Decode(r, &body) != nil {
		badRequest(w, r, "invalid json")
		return
	}
	allowed := map[string]bool{"/ping": true, "/conversions": true, "/orders": true, "/campaigns": true}
	if !allowed[body.Path] {
		badRequest(w, r, "Đường dẫn không có trong API")
		return
	}
	key, _, _ := s.currentPartnerKey(r.Context(), tenant, member)
	if key == "" {
		badRequest(w, r, "Chưa có API key — tạo ở trang API key")
		return
	}
	query := strings.TrimPrefix(strings.TrimSpace(body.Query), "?")
	if _, err := url.ParseQuery(query); err != nil || len(query) > 500 {
		badRequest(w, r, "Tham số không hợp lệ")
		return
	}
	target := "/api/partner/v1" + body.Path
	if query != "" {
		target += "?" + query
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, target, nil)
	if err != nil {
		badRequest(w, r, "Tham số không hợp lệ")
		return
	}
	req.Header.Set("Authorization", "Token "+key)
	rec := &recorder{header: http.Header{}, code: http.StatusOK}
	start := time.Now()
	s.Handler().ServeHTTP(rec, req)
	full := s.partnerAPIBase(r) + body.Path
	if query != "" {
		full += "?" + query
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"url": full, "status": rec.code, "ms": time.Since(start).Milliseconds(), "body": trim(rec.body.String(), 60000)})
}

// recorder keeps one in-process response (tryPartnerAPI).
type recorder struct {
	header http.Header
	body   strings.Builder
	code   int
}

func (r *recorder) Header() http.Header         { return r.header }
func (r *recorder) Write(b []byte) (int, error) { return r.body.Write(b) }
func (r *recorder) WriteHeader(code int)        { r.code = code }
