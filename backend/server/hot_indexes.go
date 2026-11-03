package server

import (
	"context"
	"log/slog"
	"strings"
)

// hotIndexes are the statements of migrations/0025_hot_indexes.sql. Prod is not migrated by a separate step, so the
// server creates them itself — CONCURRENTLY, in the background, so writes are never blocked while an index builds.
var hotIndexes = []string{
	`conversions_tenant_updated_idx ON conversions (tenant_id, updated_at)`,
	`conversions_tenant_publisher_idx ON conversions (tenant_id, publisher_id)`,
	`ledger_conversion_idx ON ledger_entries (conversion_id)`,
	`clicks_tenant_time_idx ON clicks (tenant_id, occurred_at DESC)`,
	`clicks_tenant_publisher_idx ON clicks (tenant_id, publisher_id, occurred_at DESC)`,
	`users_lower_email_idx ON users (lower(email))`,
	`publishers_tenant_lower_email_idx ON publishers (tenant_id, lower(email))`,
}

func (s *Server) ensureHotIndexes(ctx context.Context) {
	for _, def := range hotIndexes {
		name := strings.Fields(def)[0]
		// A CONCURRENTLY build that was cut off leaves an INVALID index that IF NOT EXISTS would skip: drop it first.
		var invalid bool
		if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid WHERE c.relname = $1 AND NOT i.indisvalid)`, name).Scan(&invalid); err == nil && invalid {
			_, _ = s.pool.Exec(ctx, `DROP INDEX CONCURRENTLY IF EXISTS `+name)
		}
		if _, err := s.pool.Exec(ctx, `CREATE INDEX CONCURRENTLY IF NOT EXISTS `+def); err != nil {
			slog.Warn("hot index", "index", name, "err", err.Error())
		}
	}
}
