package server

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Không trừ thuế TNCN (owner, 2026-10-19: "như Trần Nhật Nam là t k trừ thuế nên m lên hệ thống trừ ra dùm t để sau
// này k lộn"): members the owner pays without deducting personal income tax. The commission file shows
// "Không trừ thuế" in their Thuế TNCN cell and refuses a tax amount for them.

func (l *liteDB) ensureMemberTax(ctx context.Context) error {
	_, err := l.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS member_tax (
  publisher_id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL, no_tax INTEGER NOT NULL DEFAULT 0, updated_at INTEGER NOT NULL
)`)
	return err
}

// noTaxMembers: the member records marked "không trừ thuế TNCN".
func (l *liteDB) noTaxMembers(ctx context.Context, tenant uuid.UUID) map[uuid.UUID]bool {
	out := map[uuid.UUID]bool{}
	if l.ensureMemberTax(ctx) != nil {
		return out
	}
	rows, err := l.db.QueryContext(ctx, `SELECT publisher_id FROM member_tax WHERE tenant_id = ? AND no_tax = 1`, tenant.String())
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			if p, err := uuid.Parse(id); err == nil {
				out[p] = true
			}
		}
	}
	return out
}

func (l *liteDB) setNoTax(ctx context.Context, tenant, pub uuid.UUID, on bool) error {
	if err := l.ensureMemberTax(ctx); err != nil {
		return err
	}
	v := 0
	if on {
		v = 1
	}
	_, err := l.db.ExecContext(ctx, `INSERT INTO member_tax (publisher_id, tenant_id, no_tax, updated_at) VALUES (?,?,?,?)
ON CONFLICT(publisher_id) DO UPDATE SET no_tax = excluded.no_tax, updated_at = excluded.updated_at`, pub.String(), tenant.String(), v, time.Now().Unix())
	return err
}

// PUT /publishers/{id}/no-tax {"no_tax": true}
func (s *Server) putMemberNoTax(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "payments", "payments.manage") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	if _, err := s.q.GetPublisher(ctx, dbgen.GetPublisherParams{ID: id, TenantID: tenant}); err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "member not found")
		return
	}
	var body struct {
		NoTax bool `json:"no_tax"`
	}
	if platformhttp.Decode(r, &body) != nil {
		badRequest(w, r, "invalid json")
		return
	}
	if err := s.lite.setNoTax(ctx, tenant, id, body.NoTax); err != nil {
		writeInternal(w, r, err)
		return
	}
	actor, _ := platformhttp.UserID(ctx)
	meta := `{"no_tax":false}`
	if body.NoTax {
		meta = `{"no_tax":true}`
	}
	_ = s.q.InsertTenantAudit(ctx, dbgen.InsertTenantAuditParams{TenantID: tenant, ActorUserID: pgUUID(actor), Action: "member.no_tax", Target: id.String(), Metadata: meta, RequestID: platformhttp.RequestID(ctx)})
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"no_tax": body.NoTax})
}
