package server

import (
	"context"
	"net/http"
	"sync"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Personal look (owner, 2026-09-30): each person picks their own interface style and light/dark for themselves,
// no permission needed. The unit's appearance (Settings → Giao diện) is only the default for people who have not
// chosen. Brand, logos and colours stay unit-wide.

var uiPrefReady sync.Map

func (l *liteDB) ensureUIPref(ctx context.Context) error {
	if _, ok := uiPrefReady.Load(l.db); ok {
		return nil
	}
	_, err := l.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS user_ui_pref (user_id TEXT PRIMARY KEY, ui_system TEXT NOT NULL DEFAULT '', color_mode TEXT NOT NULL DEFAULT '')`)
	if err == nil {
		uiPrefReady.Store(l.db, struct{}{})
	}
	return err
}

type uiPref struct {
	UI   string `json:"ui_system"`  // "" = the unit's default
	Mode string `json:"color_mode"` // "" = the unit's default
}

func (l *liteDB) uiPref(ctx context.Context, user uuid.UUID) uiPref {
	var p uiPref
	if l.ensureUIPref(ctx) == nil {
		_ = l.db.QueryRowContext(ctx, `SELECT ui_system, color_mode FROM user_ui_pref WHERE user_id = ?`, user.String()).Scan(&p.UI, &p.Mode)
	}
	return p
}

var uiSystemsKnown = map[string]bool{"": true, "astra": true, "bento": true, "executive": true, "charm": true, "perspective": true}

// putUIPref: PUT /auth/ui-pref {ui_system?, color_mode?} — a field left out keeps its value, "" goes back to the default.
func (s *Server) putUIPref(w http.ResponseWriter, r *http.Request) {
	var body struct {
		UI   *string `json:"ui_system"`
		Mode *string `json:"color_mode"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	ctx := r.Context()
	uid, _ := platformhttp.UserID(ctx)
	p := s.lite.uiPref(ctx, uid)
	if body.UI != nil {
		p.UI = *body.UI
	}
	if body.Mode != nil {
		p.Mode = *body.Mode
	}
	if !uiSystemsKnown[p.UI] || (p.Mode != "" && p.Mode != "light" && p.Mode != "dark") {
		badRequest(w, r, "unknown interface or colour mode")
		return
	}
	if err := s.lite.ensureUIPref(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	if _, err := s.lite.db.ExecContext(ctx, `INSERT INTO user_ui_pref(user_id, ui_system, color_mode) VALUES (?,?,?)
ON CONFLICT(user_id) DO UPDATE SET ui_system = excluded.ui_system, color_mode = excluded.color_mode`, uid.String(), p.UI, p.Mode); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, p)
}
