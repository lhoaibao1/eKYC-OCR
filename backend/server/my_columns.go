package server

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Personal table columns (owner, 2026-11-07: "làm tất cả các modules"): every table in the Đối soát app and the HUB
// Đối soát page lets a person pick which columns show and in what order. The choice is saved per person (user +
// unit) on the server — the browser keeps only a cache. No permission needed: it is the person's own view.
// We store the HIDDEN columns (not the shown ones), so a column the app adds later shows up by default.

var myColumnsReady sync.Map

const myColumnsMaxKeys = 80

func (l *liteDB) ensureMyColumns(ctx context.Context) error {
	if _, ok := myColumnsReady.Load(l.db); ok {
		return nil
	}
	_, err := l.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS user_table_columns (
user_id TEXT NOT NULL, tenant_id TEXT NOT NULL, table_key TEXT NOT NULL, value TEXT NOT NULL DEFAULT '{}',
updated_at INTEGER NOT NULL DEFAULT 0, PRIMARY KEY (user_id, tenant_id, table_key))`)
	if err == nil {
		myColumnsReady.Store(l.db, struct{}{})
	}
	return err
}

type myColumnsChoice struct {
	Order     []string `json:"order"`
	Hidden    []string `json:"hidden"`
	UpdatedAt int64    `json:"updated_at"`
}

// cleanColumnKeys keeps valid, unique keys (a key with ":" or spaces is dropped), at most myColumnsMaxKeys.
func cleanColumnKeys(in []string) []string {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, k := range in {
		if !columnKeyPattern.MatchString(k) || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, k)
		if len(out) == myColumnsMaxKeys {
			break
		}
	}
	return out
}

// getMyColumns: GET /tenant/my-columns → {data: {"<table>": {order, hidden, updated_at}}} for the signed-in person.
func (s *Server) getMyColumns(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid, ok := platformhttp.UserID(ctx)
	if !ok {
		platformhttp.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "sign in first")
		return
	}
	if err := s.lite.ensureMyColumns(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	rows, err := s.lite.db.QueryContext(ctx, `SELECT table_key, value, updated_at FROM user_table_columns WHERE user_id = ? AND tenant_id = ?`,
		uid.String(), s.tenantOf(r).String())
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer rows.Close()
	out := map[string]myColumnsChoice{}
	for rows.Next() {
		var key, raw string
		var at int64
		if err := rows.Scan(&key, &raw, &at); err != nil {
			writeInternal(w, r, err)
			return
		}
		var c myColumnsChoice
		_ = json.Unmarshal([]byte(raw), &c)
		c.Order, c.Hidden, c.UpdatedAt = cleanColumnKeys(c.Order), cleanColumnKeys(c.Hidden), at
		out[key] = c
	}
	if err := rows.Err(); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

// putMyColumns: PUT /tenant/my-columns/{table} {order[], hidden[]} — replaces this person's choice for one table.
func (s *Server) putMyColumns(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid, ok := platformhttp.UserID(ctx)
	if !ok {
		platformhttp.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "sign in first")
		return
	}
	table := chi.URLParam(r, "table")
	if !tableKeyPattern.MatchString(table) {
		badRequest(w, r, "unknown table")
		return
	}
	var body struct {
		Order  []string `json:"order"`
		Hidden []string `json:"hidden"`
	}
	// 2 lists × 80 keys × ≤60 chars fit easily in 32 KB; anything bigger is not a real choice.
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	c := myColumnsChoice{Order: cleanColumnKeys(body.Order), Hidden: cleanColumnKeys(body.Hidden), UpdatedAt: time.Now().Unix()}
	raw, _ := json.Marshal(struct {
		Order  []string `json:"order"`
		Hidden []string `json:"hidden"`
	}{c.Order, c.Hidden})
	if err := s.lite.ensureMyColumns(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	if _, err := s.lite.db.ExecContext(ctx, `INSERT INTO user_table_columns(user_id, tenant_id, table_key, value, updated_at) VALUES (?,?,?,?,?)
ON CONFLICT(user_id, tenant_id, table_key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		uid.String(), s.tenantOf(r).String(), table, string(raw), c.UpdatedAt); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, c)
}

// deleteMyColumns: DELETE /tenant/my-columns/{table} — back to the app's default columns for this person.
func (s *Server) deleteMyColumns(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid, ok := platformhttp.UserID(ctx)
	if !ok {
		platformhttp.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "sign in first")
		return
	}
	table := chi.URLParam(r, "table")
	if !tableKeyPattern.MatchString(table) {
		badRequest(w, r, "unknown table")
		return
	}
	if err := s.lite.ensureMyColumns(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	if _, err := s.lite.db.ExecContext(ctx, `DELETE FROM user_table_columns WHERE user_id = ? AND tenant_id = ? AND table_key = ?`,
		uid.String(), s.tenantOf(r).String(), table); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]bool{"ok": true})
}
