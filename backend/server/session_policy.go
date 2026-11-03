package server

import (
	"context"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Session policy (owner, 2026-09-30): a sign-in must not last forever. Two limits, both set by an admin:
//   - idle: no activity for this long → signed out. Activity is a person using the page (the browser reports it
//     once a minute), not background polling, so a tab left open does not keep a session alive.
//   - max: the longest a session lives, however busy the person is.
//
// The browser also signs out by itself at the idle limit; the server enforces it for everything else.
const (
	idleKey        = "session_idle_minutes"
	maxKey         = "session_max_hours"
	defaultIdleMin = 30
	defaultMaxHour = 12
)

type sessionPolicy struct {
	Idle time.Duration
	Max  time.Duration
}

var (
	policyMu   sync.Mutex
	policyAt   time.Time
	policyLast sessionPolicy
	sessionsDB sync.Once
)

// ensureSessionColumn adds sessions.last_seen_at (also in migrations/0014); safe to run any number of times.
func (s *Server) ensureSessionColumn(ctx context.Context) {
	sessionsDB.Do(func() {
		_, _ = s.pool.Exec(ctx, `ALTER TABLE sessions ADD COLUMN IF NOT EXISTS last_seen_at timestamptz NOT NULL DEFAULT now()`)
	})
}

func (s *Server) sessionPolicy(ctx context.Context) sessionPolicy {
	policyMu.Lock()
	defer policyMu.Unlock()
	if time.Since(policyAt) < 15*time.Second && policyLast.Idle > 0 {
		return policyLast
	}
	num := func(key string, def, lo, hi int) int {
		v, _ := s.lite.TenantSetting(ctx, uuid.Nil, key)
		n, err := strconv.Atoi(v)
		if err != nil || n < lo || n > hi {
			return def
		}
		return n
	}
	policyLast = sessionPolicy{
		Idle: time.Duration(num(idleKey, defaultIdleMin, 5, 1440)) * time.Minute,
		Max:  time.Duration(num(maxKey, defaultMaxHour, 1, 720)) * time.Hour,
	}
	policyAt = time.Now()
	return policyLast
}

// sessionSettings: GET/PUT /session-settings {idle_minutes, max_hours}.
func (s *Server) getSessionSettings(w http.ResponseWriter, r *http.Request) {
	p := s.sessionPolicy(r.Context())
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"idle_minutes": int(p.Idle / time.Minute), "max_hours": int(p.Max / time.Hour)})
}

func (s *Server) putSessionSettings(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	var body struct {
		Idle int `json:"idle_minutes"`
		Max  int `json:"max_hours"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	if body.Idle < 5 || body.Idle > 1440 {
		badRequest(w, r, "thời gian không hoạt động phải từ 5 đến 1440 phút")
		return
	}
	if body.Max < 1 || body.Max > 720 {
		badRequest(w, r, "thời hạn tối đa của phiên phải từ 1 đến 720 giờ")
		return
	}
	if err := s.lite.SaveTenantSetting(r.Context(), uuid.Nil, idleKey, strconv.Itoa(body.Idle)); err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := s.lite.SaveTenantSetting(r.Context(), uuid.Nil, maxKey, strconv.Itoa(body.Max)); err != nil {
		writeInternal(w, r, err)
		return
	}
	policyMu.Lock()
	policyAt = time.Time{}
	policyMu.Unlock()
	s.getSessionSettings(w, r)
}

// checkIdle is called by requireSession with the session it just found. It signs the session out when it has
// been idle too long, and records activity when the request says a person is at the screen.
// It reports false when the session is over.
func (s *Server) checkIdle(w http.ResponseWriter, r *http.Request, id uuid.UUID) bool {
	ctx := r.Context()
	s.ensureSessionColumn(ctx)
	var seen time.Time
	if err := s.pool.QueryRow(ctx, `SELECT last_seen_at FROM sessions WHERE id = $1`, id).Scan(&seen); err != nil {
		return true // never lock people out because the check itself failed
	}
	idle := s.sessionPolicy(ctx).Idle
	if time.Since(seen) > idle {
		_, _ = s.pool.Exec(ctx, `UPDATE sessions SET revoked_at = now() WHERE id = $1 AND revoked_at IS NULL`, id)
		clearSessionCookie(w)
		platformhttp.WriteError(w, r, http.StatusUnauthorized, "session_expired", "phiên đăng nhập đã hết hạn do không hoạt động")
		return false
	}
	// A person at the screen: the page's activity ping, or the Zalo mini app (no page to ping from).
	if (r.Header.Get("X-Activity") == "1" || r.Header.Get("X-Client") == "zalo") && time.Since(seen) > 20*time.Second {
		_, _ = s.pool.Exec(ctx, `UPDATE sessions SET last_seen_at = now() WHERE id = $1`, id)
	}
	return true
}

// touchSession: POST /session/touch — the page's activity ping (sent once a minute while the person is active).
// requireSession has already done the recording; this only answers with the policy so the page knows its limits.
func (s *Server) touchSession(w http.ResponseWriter, r *http.Request) {
	s.getSessionSettings(w, r)
}
