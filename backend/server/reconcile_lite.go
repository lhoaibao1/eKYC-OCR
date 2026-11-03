package server

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Review 2026-11-02: a member lives in Postgres (tenant_users) and its role in SQLite (user_roles); the two are not one
// transaction. These two helpers keep the gap small and visible.

// retryLite runs a SQLite write again a few times while the file is busy (one connection, other processes such as
// `bin/api member-create` write it too). Any other error comes back at once.
func retryLite(ctx context.Context, fn func() error) error {
	delay := 100 * time.Millisecond
	var err error
	for i := 0; i < 3; i++ {
		if err = fn(); err == nil || !liteBusy(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(delay):
		}
		delay *= 3
	}
	return err
}

func liteBusy(err error) bool {
	m := strings.ToLower(err.Error())
	return strings.Contains(m, "database is locked") || strings.Contains(m, "sqlite_busy") || strings.Contains(m, "busy")
}

// idsMissing: the ids in want that are not in have (order of want kept).
func idsMissing(want, have []string) []string {
	in := make(map[string]struct{}, len(have))
	for _, h := range have {
		in[h] = struct{}{}
	}
	var out []string
	for _, w := range want {
		if _, ok := in[w]; !ok {
			out = append(out, w)
		}
	}
	return out
}

// RunLiteReconcileLoop reports, once an hour, members that exist in Postgres but have no role in SQLite (and roles of
// members that no longer exist). It only reports (log "lite_drift"): fixing needs the owner to say which role.
func (s *Server) RunLiteReconcileLoop(ctx context.Context) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(5 * time.Minute):
	}
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		s.reconcileLiteOnce(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Server) reconcileLiteOnce(ctx context.Context) (noRole, orphanRole []string) {
	rows, err := s.pool.Query(ctx, `SELECT id FROM tenant_users WHERE created_at < now() - interval '10 minutes'`)
	if err != nil {
		slog.Warn("lite reconcile", "err", err.Error())
		return nil, nil
	}
	var pg []string
	for rows.Next() {
		var id uuid.UUID
		if rows.Scan(&id) == nil {
			pg = append(pg, id.String())
		}
	}
	rows.Close()
	if len(pg) == 0 { // never act on an empty answer
		return nil, nil
	}
	lr, err := s.lite.db.QueryContext(ctx, `SELECT DISTINCT tenant_user_id FROM user_roles`)
	if err != nil {
		slog.Warn("lite reconcile", "err", err.Error())
		return nil, nil
	}
	var lite []string
	for lr.Next() {
		var id string
		if lr.Scan(&id) == nil {
			lite = append(lite, id)
		}
	}
	lr.Close()
	noRole, orphanRole = idsMissing(pg, lite), idsMissing(lite, pg)
	if len(noRole) > 0 || len(orphanRole) > 0 {
		head := func(v []string) []string {
			if len(v) > 5 {
				return v[:5]
			}
			return v
		}
		slog.Warn("lite_drift", "members_without_role", len(noRole), "roles_without_member", len(orphanRole), "sample_no_role", head(noRole), "sample_orphan", head(orphanRole))
	}
	return noRole, orphanRole
}
