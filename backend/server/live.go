package server

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Live updates (owner, 2026-10-07: "web realtime, mỗi lần muốn xem dữ liệu là phải load"). The browser keeps one
// Server-Sent Events stream open (GET /api/v1/live). Every few seconds the API compares a small fingerprint of each
// kind of data per unit (orders, clicks, members, money, lost orders, campaigns, notifications) and, when one moved,
// tells that unit's open pages which kinds changed. The page then reloads only the lists showing that kind, through
// its normal (permission-checked) requests: the stream itself carries no data, only topic names.

const (
	liveEvery = 3 * time.Second
	livePing  = 25 * time.Second // under Cloudflare's 100 s idle limit
	// A stream ends after a while and the browser opens a new one: the new request passes the session checks again,
	// so a session that expired or went idle stops getting events.
	liveMaxAge = 5 * time.Minute
)

type liveHub struct {
	mu   sync.Mutex
	subs map[uuid.UUID]map[chan []string]struct{}
	last map[uuid.UUID]map[string]string
}

func newLiveHub() *liveHub {
	return &liveHub{subs: map[uuid.UUID]map[chan []string]struct{}{}, last: map[uuid.UUID]map[string]string{}}
}

func (h *liveHub) add(tenant uuid.UUID) chan []string {
	ch := make(chan []string, 4)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.subs[tenant] == nil {
		h.subs[tenant] = map[chan []string]struct{}{}
	}
	h.subs[tenant][ch] = struct{}{}
	return ch
}

func (h *liveHub) remove(tenant uuid.UUID, ch chan []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.subs[tenant], ch)
	if len(h.subs[tenant]) == 0 {
		delete(h.subs, tenant)
		delete(h.last, tenant) // nobody watching: start fresh next time
	}
}

func (h *liveHub) tenants() []uuid.UUID {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]uuid.UUID, 0, len(h.subs))
	for t := range h.subs {
		out = append(out, t)
	}
	return out
}

// changed stores the new fingerprints and returns the topics that moved since the last look.
func (h *liveHub) changed(tenant uuid.UUID, now map[string]string) []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	before, seen := h.last[tenant]
	h.last[tenant] = now
	if !seen {
		return nil
	}
	var out []string
	for k, v := range now {
		if before[k] != v {
			out = append(out, k)
		}
	}
	return out
}

func (h *liveHub) send(tenant uuid.UUID, topics []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs[tenant] {
		select {
		case ch <- topics:
		default: // a slow page catches up on the next change
		}
	}
}

// liveFingerprints: one cheap value per topic for a unit; any write that matters moves it.
func (s *Server) liveFingerprints(ctx context.Context, tenant uuid.UUID) (map[string]string, error) {
	var orders, clicks, members, money, lost, campaigns, notes string
	err := s.pool.QueryRow(ctx, `SELECT
  (SELECT count(*)::text || '/' || coalesce(max(updated_at)::text, '') FROM conversions WHERE tenant_id = $1),
  (SELECT count(*)::text || '/' || coalesce(max(occurred_at)::text, '') FROM clicks WHERE tenant_id = $1),
  (SELECT count(*)::text || '/' || coalesce(max(updated_at)::text, '') FROM publishers WHERE tenant_id = $1),
  (SELECT count(*)::text || '/' || count(*) FILTER (WHERE status = 'payable')::text FROM earnings WHERE tenant_id = $1)
    || '|' || (SELECT count(*)::text || '/' || coalesce(string_agg(status, ',' ORDER BY id), '') FROM payouts WHERE tenant_id = $1)
    || '|' || (SELECT count(*)::text || '/' || coalesce(sum(amount), 0)::text || '/' || count(*) FILTER (WHERE release_at > now())::text FROM wallet_credits WHERE tenant_id = $1)
    || '|' || (SELECT count(*)::text || '/' || coalesce(string_agg(status, ',' ORDER BY id), '') FROM withdrawals WHERE tenant_id = $1),
  (SELECT count(*)::text || '/' || coalesce(max(updated_at)::text, '') FROM lost_order_tickets WHERE tenant_id = $1),
  (SELECT count(*)::text || '/' || coalesce(max(updated_at)::text, '') FROM campaigns WHERE tenant_id = $1),
  (SELECT count(*)::text || '/' || coalesce(max(created_at)::text, '') FROM notifications WHERE tenant_id = $1)`, tenant).
		Scan(&orders, &clicks, &members, &money, &lost, &campaigns, &notes)
	if err != nil {
		return nil, err
	}
	// Prices per person (Khoán hoa hồng) live in SQLite: they belong to "campaigns", so the members' rates on open
	// pages follow a change (owner, 2026-10-10: a price was changed, the member's app still showed the old one).
	var priced string
	_ = s.lite.db.QueryRowContext(ctx, `SELECT (SELECT count(*) || '/' || coalesce(max(updated_at), 0) || '/' || coalesce(sum(amount), 0) FROM member_price WHERE tenant_id = ?) || '|' ||
  (SELECT count(*) || '/' || coalesce(max(updated_at), 0) || '/' || coalesce(sum(amount), 0) FROM member_rate WHERE tenant_id = ?)`, tenant.String(), tenant.String()).Scan(&priced)
	return map[string]string{"orders": orders, "clicks": clicks, "members": members, "money": money, "lost_orders": lost, "campaigns": campaigns + "|" + priced, "notifications": notes, "access": s.accessFingerprint(ctx)}, nil
}

// accessFingerprint moves when anyone's role, a role's permissions or a person's own permission changes, so open
// pages load their rights again (owner, 2026-10-10: a member given "Xử lý lead" did not see the page — the app kept
// the rights it loaded at start). The tables are small; one hash of all of them.
func (s *Server) accessFingerprint(ctx context.Context) string {
	h := fnv.New64a()
	for _, q := range []string{
		`SELECT tenant_user_id || ':' || permission_key || ':' || effect FROM user_permission_overrides ORDER BY 1`,
		`SELECT tenant_user_id || ':' || role_id FROM user_roles ORDER BY 1`,
		`SELECT role_id || ':' || permission_key FROM role_permissions ORDER BY 1`,
	} {
		rows, err := s.lite.db.QueryContext(ctx, q)
		if err != nil {
			continue
		}
		for rows.Next() {
			var v string
			if rows.Scan(&v) == nil {
				h.Write([]byte(v))
				h.Write([]byte{0})
			}
		}
		rows.Close()
		h.Write([]byte{1})
	}
	return strconv.FormatUint(h.Sum64(), 36)
}

// RunLiveLoop checks the watched units every few seconds and tells their pages what changed.
func (s *Server) RunLiveLoop(ctx context.Context) {
	t := time.NewTicker(liveEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		for _, tenant := range s.live.tenants() {
			qctx, cancel := context.WithTimeout(ctx, 2*time.Second)
			fp, err := s.liveFingerprints(qctx, tenant)
			cancel()
			if err != nil {
				slog.Warn("live fingerprints", "err", err.Error())
				continue
			}
			if topics := s.live.changed(tenant, fp); len(topics) > 0 {
				s.live.send(tenant, topics)
			}
		}
	}
}

// GET /api/v1/live — the event stream of one signed-in page.
func (s *Server) liveStream(w http.ResponseWriter, r *http.Request) {
	tenant, ok := platformhttp.TenantID(r.Context())
	if !ok {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "no unit")
		return
	}
	rc := http.NewResponseController(w)
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache, no-transform")
	h.Set("X-Accel-Buffering", "no") // nginx: pass each event on at once
	w.WriteHeader(http.StatusOK)
	ch := s.live.add(tenant)
	defer s.live.remove(tenant, ch)
	write := func(text string) bool {
		if _, err := fmt.Fprint(w, text); err != nil {
			return false
		}
		return rc.Flush() == nil
	}
	if !write("retry: 5000\nevent: ready\ndata: {}\n\n") {
		return
	}
	ping := time.NewTicker(livePing)
	defer ping.Stop()
	end := time.NewTimer(liveMaxAge)
	defer end.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-end.C:
			// Planned end: the page reconnects without reloading everything.
			write("event: bye\ndata: {}\n\n")
			return
		case <-ping.C:
			if !write(": ping\n\n") {
				return
			}
		case topics := <-ch:
			b, _ := json.Marshal(map[string]any{"topics": topics})
			if !write("event: change\ndata: " + string(b) + "\n\n") {
				return
			}
		}
	}
}
