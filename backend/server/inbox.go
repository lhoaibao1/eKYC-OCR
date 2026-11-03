package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// In-app notifications (owner, 2026-10-08: the bell "cho có"). Every event the unit notifies about (order
// approved, balance credited, withdrawal paid, identity reviewed, campaign join, lost-order ticket, …) now lands in
// the person's own inbox, whether or not they linked Zalo, and is pushed to their phone when they turned app
// notifications on. Tapping one opens the page it is about. A person only ever sees and marks their own rows, so
// no permission or module is needed.

func (s *Server) ensureInbox(ctx context.Context) {
	for _, q := range []string{
		`ALTER TABLE notifications ADD COLUMN IF NOT EXISTS link text NOT NULL DEFAULT ''`,
		`ALTER TABLE notifications ADD COLUMN IF NOT EXISTS kind text NOT NULL DEFAULT ''`,
		`CREATE INDEX IF NOT EXISTS notifications_user_idx ON notifications (tenant_id, user_id, created_at DESC)`,
		`CREATE TABLE IF NOT EXISTS push_subscriptions (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  endpoint text NOT NULL UNIQUE,
  p256dh text NOT NULL,
  auth text NOT NULL,
  user_agent text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  last_ok_at timestamptz)`,
		`CREATE INDEX IF NOT EXISTS push_subscriptions_user_idx ON push_subscriptions (tenant_id, user_id)`,
	} {
		if _, err := s.pool.Exec(ctx, q); err != nil {
			s.logWarn("ensure inbox", err)
		}
	}
}

func (s *Server) logWarn(what string, err error) {
	if s.log != nil {
		s.log.Warn(what, "err", err.Error())
	}
}

// inboxTitle: the heading of an inbox entry / phone notification for an event.
var inboxTitle = map[string]string{"mgr_order_new": "Đơn hàng mới"}

// inboxLink: where an entry opens when the event carried no link of its own.
func inboxLink(key string) string {
	switch {
	case strings.HasPrefix(key, "order_"), key == "mgr_order_new":
		return "/report/orders"
	case key == "payout_created", key == "wallet_credited", strings.HasPrefix(key, "withdraw_"):
		return "/payment/wallet"
	case key == "mgr_withdraw_request", key == "mgr_withdraw_cancelled":
		return "/payment/payouts"
	case strings.HasPrefix(key, "kyc_"):
		return "/account/identity"
	case key == "mgr_kyc_submitted":
		return "/setting/kyc"
	case strings.HasPrefix(key, "mgr_member_"):
		return "/user_manager/members"
	case key == "mgr_storage_alert":
		return "/notifications"
	case key == "mgr_lost_order":
		return "/report/lost-orders"
	}
	return "/notifications"
}

// appPath keeps only the path (and query) of a link built from the app's public address.
func appPath(link string) string {
	if link == "" {
		return ""
	}
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	p := u.EscapedPath()
	if p == "" {
		p = "/"
	}
	if u.RawQuery != "" {
		p += "?" + u.RawQuery
	}
	return p
}

// plainNotify turns the Zalo markdown text into plain text for the inbox and the phone.
func plainNotify(text string) string {
	return strings.TrimSpace(strings.ReplaceAll(text, "**", ""))
}

// deliverInbox stores one entry for one person and pushes it to their phones.
func (s *Server) deliverInbox(ctx context.Context, tenant, user uuid.UUID, key string, ev notifyEvent, text, link string) {
	title := inboxTitle[key]
	if title == "" {
		title = ev.Label
	}
	path := appPath(link)
	if path == "" || path == "/" {
		path = inboxLink(key)
	}
	body := plainNotify(text)
	var id uuid.UUID
	if err := s.pool.QueryRow(ctx, `INSERT INTO notifications (tenant_id, user_id, title, body, link, kind) VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
		tenant, user, title, body, path, key).Scan(&id); err != nil {
		s.logWarn("inbox insert", err)
		return
	}
	var unread int
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE tenant_id = $1 AND user_id = $2 AND read_at IS NULL`, tenant, user).Scan(&unread)
	s.pushToUser(ctx, tenant, user, map[string]any{"id": id, "title": title, "body": body, "link": path, "tag": key, "unread": unread})
}

// pushToUser sends a phone notification to every device the person turned notifications on for.
func (s *Server) pushToUser(ctx context.Context, tenant, user uuid.UUID, msg map[string]any) int {
	if UATMode { // uat.go: no phone notifications from UAT
		return 0
	}
	rows, err := s.pool.Query(ctx, `SELECT id::text, endpoint, p256dh, auth FROM push_subscriptions WHERE tenant_id = $1 AND user_id = $2`, tenant, user)
	if err != nil {
		return 0
	}
	var subs []pushSub
	for rows.Next() {
		var p pushSub
		if rows.Scan(&p.ID, &p.Endpoint, &p.P256dh, &p.Auth) == nil {
			subs = append(subs, p)
		}
	}
	rows.Close()
	if len(subs) == 0 {
		return 0
	}
	keys, err := s.vapid(ctx)
	if err != nil {
		s.logWarn("vapid", err)
		return 0
	}
	payload, _ := json.Marshal(msg)
	sent := 0
	for _, sub := range subs {
		err := s.sendPush(ctx, keys, sub, payload)
		switch {
		case err == nil:
			sent++
			_, _ = s.pool.Exec(ctx, `UPDATE push_subscriptions SET last_ok_at = now() WHERE id = $1`, sub.ID)
		case errors.Is(err, errPushGone):
			_, _ = s.pool.Exec(ctx, `DELETE FROM push_subscriptions WHERE id = $1`, sub.ID)
		default:
			s.logWarn("web push", err)
		}
	}
	if sent > 0 && s.log != nil {
		s.log.Info("web push sent", "user", user.String()[:8], "devices", sent)
	}
	return sent
}

// ---- HTTP ----

type inboxRow struct {
	ID        uuid.UUID  `json:"id"`
	Title     string     `json:"title"`
	Body      string     `json:"body"`
	Link      string     `json:"link"`
	Kind      string     `json:"kind"`
	CreatedAt time.Time  `json:"created_at"`
	ReadAt    *time.Time `json:"read_at"`
}

// inboxScope: the Đối soát app shows only its own notifications (kind "ds.…", ds_notify.go) and the HUB never shows
// them (owner, 2026-10-31: "nó là thông báo của hệ thống đối soát thôi").
func inboxScope(r *http.Request) string {
	if DoisoatApp || r.URL.Query().Get("app") == "doisoat" {
		return "kind LIKE 'ds.%'"
	}
	return "kind NOT LIKE 'ds.%'"
}

func inboxWho(r *http.Request) (uuid.UUID, uuid.UUID, bool) {
	tenant, ok1 := platformhttp.TenantID(r.Context())
	user, ok2 := platformhttp.UserID(r.Context())
	return tenant, user, ok1 && ok2
}

// GET /tenant/notifications — the newest 100 of mine (and unit-wide announcements).
func (s *Server) listInbox(w http.ResponseWriter, r *http.Request) {
	tenant, user, ok := inboxWho(r)
	if !ok {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "no unit")
		return
	}
	rows, err := s.pool.Query(r.Context(), `SELECT id, title, body, link, kind, created_at, read_at FROM notifications
WHERE tenant_id = $1 AND (user_id IS NULL OR user_id = $2) AND `+inboxScope(r)+` ORDER BY created_at DESC LIMIT 500`, tenant, user)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer rows.Close()
	out := []inboxRow{}
	for rows.Next() {
		var n inboxRow
		if err := rows.Scan(&n.ID, &n.Title, &n.Body, &n.Link, &n.Kind, &n.CreatedAt, &n.ReadAt); err != nil {
			writeInternal(w, r, err)
			return
		}
		out = append(out, n)
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

// GET /tenant/notifications/unread — the number on the bell.
func (s *Server) unreadInbox(w http.ResponseWriter, r *http.Request) {
	tenant, user, ok := inboxWho(r)
	if !ok {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "no unit")
		return
	}
	var n int
	_ = s.pool.QueryRow(r.Context(), `SELECT count(*) FROM notifications WHERE tenant_id = $1 AND user_id = $2 AND read_at IS NULL AND `+inboxScope(r), tenant, user).Scan(&n)
	platformhttp.WriteData(w, http.StatusOK, map[string]int{"count": n})
}

// POST /tenant/notifications/{id}/read
func (s *Server) readInbox(w http.ResponseWriter, r *http.Request) {
	tenant, user, ok := inboxWho(r)
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if !ok || err != nil {
		badRequest(w, r, "invalid id")
		return
	}
	if _, err := s.pool.Exec(r.Context(), `UPDATE notifications SET read_at = now() WHERE id = $1 AND tenant_id = $2 AND user_id = $3 AND read_at IS NULL`, id, tenant, user); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]bool{"ok": true})
}

// POST /tenant/notifications/read-all
func (s *Server) readAllInbox(w http.ResponseWriter, r *http.Request) {
	tenant, user, ok := inboxWho(r)
	if !ok {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "no unit")
		return
	}
	if _, err := s.pool.Exec(r.Context(), `UPDATE notifications SET read_at = now() WHERE tenant_id = $1 AND user_id = $2 AND read_at IS NULL AND `+inboxScope(r), tenant, user); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]bool{"ok": true})
}

// GET /tenant/push — the server key the phone subscribes with, and whether this device is subscribed.
func (s *Server) pushInfo(w http.ResponseWriter, r *http.Request) {
	keys, err := s.vapid(r.Context())
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	tenant, user, _ := inboxWho(r)
	var devices int
	_ = s.pool.QueryRow(r.Context(), `SELECT count(*) FROM push_subscriptions WHERE tenant_id = $1 AND user_id = $2`, tenant, user).Scan(&devices)
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"public_key": keys.public, "devices": devices})
}

// POST /tenant/push/subscribe {endpoint, keys: {p256dh, auth}} — this phone wants notifications for me.
func (s *Server) pushSubscribe(w http.ResponseWriter, r *http.Request) {
	tenant, user, ok := inboxWho(r)
	if !ok {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "no unit")
		return
	}
	// PushSubscription.toJSON() as browsers send it: Chrome / Android add expirationTime (owner, 2026-10-25: no phone
	// notifications — every Android sign-up for them was refused as "invalid json").
	var body struct {
		Endpoint       string   `json:"endpoint"`
		ExpirationTime *float64 `json:"expirationTime"`
		Keys           struct {
			P256dh string `json:"p256dh"`
			Auth   string `json:"auth"`
		} `json:"keys"`
		Test bool `json:"test"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	u, err := url.Parse(body.Endpoint)
	if err != nil || u.Scheme != "https" || body.Keys.P256dh == "" || body.Keys.Auth == "" {
		badRequest(w, r, "invalid subscription")
		return
	}
	ua := r.UserAgent()
	if len(ua) > 300 {
		ua = ua[:300]
	}
	// One endpoint = one phone; it follows whoever signed in on it last.
	if _, err := s.pool.Exec(r.Context(), `INSERT INTO push_subscriptions (tenant_id, user_id, endpoint, p256dh, auth, user_agent) VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (endpoint) DO UPDATE SET tenant_id = excluded.tenant_id, user_id = excluded.user_id, p256dh = excluded.p256dh, auth = excluded.auth, user_agent = excluded.user_agent`,
		tenant, user, body.Endpoint, body.Keys.P256dh, body.Keys.Auth, ua); err != nil {
		writeInternal(w, r, err)
		return
	}
	sent := 0
	if body.Test {
		brand := s.loadAppearance(r.Context()).ProductName
		if brand == "" {
			brand = "3RDHub Vietnam"
		}
		sent = s.pushToUser(r.Context(), tenant, user, map[string]any{"title": brand, "body": "Đã bật thông báo. Đơn hàng, hoa hồng, rút tiền… sẽ báo về máy này.", "link": "/notifications", "tag": "welcome"})
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"ok": true, "sent": sent})
}

// POST /tenant/push/unsubscribe {endpoint}
func (s *Server) pushUnsubscribe(w http.ResponseWriter, r *http.Request) {
	tenant, user, ok := inboxWho(r)
	var body struct {
		Endpoint string `json:"endpoint"`
	}
	if !ok || platformhttp.Decode(r, &body) != nil {
		badRequest(w, r, "invalid json")
		return
	}
	_, _ = s.pool.Exec(r.Context(), `DELETE FROM push_subscriptions WHERE endpoint = $1 AND tenant_id = $2 AND user_id = $3`, body.Endpoint, tenant, user)
	platformhttp.WriteData(w, http.StatusOK, map[string]bool{"ok": true})
}
