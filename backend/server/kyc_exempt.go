package server

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Identity exemption (owner, 2026-09-30): Admin / Sale Admin can let one member use the system without
// identifying themselves. The member is never sent to eKYC or the manual identity form, and the payment step
// that follows identity is not forced either. Asking the member to (re)do eKYC ends the exemption.

var kycExemptReady sync.Map // *sql.DB → struct{}

func (l *liteDB) ensureKYCExempt(ctx context.Context) error {
	if _, ok := kycExemptReady.Load(l.db); ok {
		return nil
	}
	_, err := l.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS kyc_exempt (
  user_id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL, granted_by TEXT NOT NULL, granted_at INTEGER NOT NULL, note TEXT NOT NULL DEFAULT '');`)
	if err == nil {
		kycExemptReady.Store(l.db, struct{}{})
	}
	return err
}

func (l *liteDB) kycExempt(ctx context.Context, uid uuid.UUID) bool {
	if l.ensureKYCExempt(ctx) != nil {
		return false
	}
	var n int
	_ = l.db.QueryRowContext(ctx, `SELECT count(*) FROM kyc_exempt WHERE user_id = ?`, uid.String()).Scan(&n)
	return n > 0
}

func (l *liteDB) kycExemptSet(ctx context.Context, tenant uuid.UUID) map[uuid.UUID]bool {
	out := map[uuid.UUID]bool{}
	if l.ensureKYCExempt(ctx) != nil {
		return out
	}
	rows, err := l.db.QueryContext(ctx, `SELECT user_id FROM kyc_exempt WHERE tenant_id = ?`, tenant.String())
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			if u, err := uuid.Parse(id); err == nil {
				out[u] = true
			}
		}
	}
	return out
}

func (l *liteDB) clearKYCExempt(ctx context.Context, uid uuid.UUID) {
	if l.ensureKYCExempt(ctx) == nil {
		_, _ = l.db.ExecContext(ctx, `DELETE FROM kyc_exempt WHERE user_id = ?`, uid.String())
	}
}

// exemptKYC: POST /kyc/{userID}/exempt {exempt, note} — switch the exemption on or off for one member.
func (s *Server) exemptKYC(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.kycSubject(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	var body struct {
		Exempt bool   `json:"exempt"`
		Note   string `json:"note"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	body.Note = strings.TrimSpace(body.Note)
	if len(body.Note) > 500 {
		badRequest(w, r, "note is too long")
		return
	}
	if err := s.setKYCExempt(ctx, uid, body.Exempt, body.Note); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]bool{"exempt": body.Exempt})
}

// setKYCExempt switches the exemption on or off; exemptKYC and Admin's changes applied on HUB (admin_apply.go)
// share it.
func (s *Server) setKYCExempt(ctx context.Context, uid uuid.UUID, exempt bool, note string) error {
	if err := s.lite.ensureKYCExempt(ctx); err != nil {
		return err
	}
	tenant, _ := platformhttp.TenantID(ctx)
	actor, _ := platformhttp.UserID(ctx)
	action := "member.kyc_exempt_off"
	if exempt {
		action = "member.kyc_exempt_on"
		if _, err := s.lite.db.ExecContext(ctx, `INSERT INTO kyc_exempt(user_id, tenant_id, granted_by, granted_at, note) VALUES (?,?,?,?,?)
ON CONFLICT(user_id) DO UPDATE SET granted_by = excluded.granted_by, granted_at = excluded.granted_at, note = excluded.note`,
			uid.String(), tenant.String(), actor.String(), time.Now().Unix(), note); err != nil {
			return err
		}
		// A pending "please redo eKYC" request would still send them to eKYC; the exemption replaces it.
		_, _ = s.lite.db.ExecContext(ctx, `DELETE FROM kyc_request WHERE user_id = ? AND status = 'requested'`, uid.String())
	} else {
		s.lite.clearKYCExempt(ctx, uid)
	}
	s.idLog(ctx, tenant, actor, strings.Replace(action, "member.kyc_", "kyc.", 1), uid, map[string]any{"note": note}) // identity_log.go
	email := ""
	_ = s.pool.QueryRow(ctx, `SELECT email FROM users WHERE id = $1`, uid).Scan(&email)
	_ = s.q.InsertTenantAudit(ctx, dbgen.InsertTenantAuditParams{
		TenantID: tenant, ActorUserID: pgUUID(actor), Action: action, Target: email,
		Metadata: "{}", RequestID: platformhttp.RequestID(ctx),
	})
	return nil
}
