package server

import (
	"context"
	"testing"
)

// The trigger logs a change of status, unit status or partner status once, and nothing for other edits.
func TestStatusHistoryTrigger(t *testing.T) {
	s, _, _ := bootSignupServer(t)
	ctx := context.Background()
	s.ensureStatusHistory(ctx)
	s.ensureStatusHistory(ctx) // twice: idempotent
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	var id string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM conversions WHERE metadata ~ '^\s*\{' LIMIT 1`).Scan(&id); err != nil {
		t.Skip("no order in the test database")
	}
	count := func() (n int) {
		_ = tx.QueryRow(ctx, `SELECT count(*) FROM conversion_status_history WHERE conversion_id = $1`, id).Scan(&n)
		return
	}
	before := count()
	if _, err := tx.Exec(ctx, `UPDATE conversions SET metadata = jsonb_set(metadata::jsonb, '{params}', coalesce(metadata::jsonb->'params', '{}'::jsonb) || '{"status":"Test step X"}', true)::text WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if count() != before+1 {
		t.Fatal("partner status change not logged")
	}
	if _, err := tx.Exec(ctx, `UPDATE conversions SET metadata = jsonb_set(metadata::jsonb, '{params,note_x}', '"y"', true)::text WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if count() != before+1 {
		t.Fatal("an unrelated edit was logged")
	}
}
