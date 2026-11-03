package server

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Access history (owner, 2026-09-29): every sign-in (and how: password, Google, Microsoft, Zalo), failed
// password sign-in, sign-out, and the pages a person opens, with IP and device. Kept in Postgres with the other
// events; a year of history is kept. Admins read it on the member's page, a person reads their own.

func ensureAccessLog(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Exec(ctx, `
CREATE TABLE IF NOT EXISTS access_log (
  id bigserial PRIMARY KEY,
  user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  tenant_id uuid,
  event text NOT NULL,
  method text NOT NULL DEFAULT '',
  path text NOT NULL DEFAULT '',
  ip text NOT NULL DEFAULT '',
  user_agent text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS access_log_user_time ON access_log (user_id, created_at DESC);
DELETE FROM access_log WHERE created_at < now() - interval '365 days';`)
	return err
}

// logAccess records one event; failures never block the request.
func (s *Server) logAccess(r *http.Request, user uuid.UUID, event, method, path string) {
	var tenant any
	if t, ok := platformhttp.TenantID(r.Context()); ok && t != uuid.Nil {
		tenant = t
	}
	_, _ = s.pool.Exec(context.WithoutCancel(r.Context()), `INSERT INTO access_log (user_id, tenant_id, event, method, path, ip, user_agent) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		user, tenant, event, method, trim(path, 300), platformhttp.ClientIP(r), trim(r.UserAgent(), 300))
}

// signInMethod turns the audit action of a sign-in into how the person signed in.
func signInMethod(action string) string {
	switch {
	case strings.Contains(action, "google"):
		return "google"
	case strings.Contains(action, "microsoft"):
		return "microsoft"
	case strings.Contains(action, "zalo"):
		return "zalo"
	case strings.Contains(action, "passkey"):
		return "passkey"
	case strings.Contains(action, "reset"):
		return "reset"
	default:
		return "password"
	}
}

// recordVisit: POST /account/visit {path}. The same page within a minute counts once.
func (s *Server) recordVisit(w http.ResponseWriter, r *http.Request) {
	uid, _ := platformhttp.UserID(r.Context())
	var body struct {
		Path string `json:"path"`
	}
	if err := platformhttp.Decode(r, &body); err != nil || !strings.HasPrefix(body.Path, "/") {
		badRequest(w, r, "path is required")
		return
	}
	var recent bool
	_ = s.pool.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM access_log WHERE user_id = $1 AND event = 'view' AND path = $2 AND created_at > now() - interval '1 minute')`, uid, body.Path).Scan(&recent)
	if !recent {
		s.logAccess(r, uid, "view", "", body.Path)
	}
	w.WriteHeader(http.StatusNoContent)
}

type accessRow struct {
	Event     string    `json:"event"`
	Method    string    `json:"method"`
	Path      string    `json:"path"`
	IP        string    `json:"ip"`
	UserAgent string    `json:"user_agent"`
	At        time.Time `json:"at"`
}

func (s *Server) accessHistory(ctx context.Context, user uuid.UUID, limit int) ([]accessRow, error) {
	rows, err := s.pool.Query(ctx, `SELECT event, method, path, ip, user_agent, created_at FROM access_log WHERE user_id = $1 ORDER BY created_at DESC LIMIT $2`, user, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []accessRow{}
	for rows.Next() {
		var a accessRow
		if err := rows.Scan(&a.Event, &a.Method, &a.Path, &a.IP, &a.UserAgent, &a.At); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ownAccess: GET /account/access — a person's own history.
func (s *Server) ownAccess(w http.ResponseWriter, r *http.Request) {
	uid, _ := platformhttp.UserID(r.Context())
	list, err := s.accessHistory(r.Context(), uid, 300)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, list)
}
