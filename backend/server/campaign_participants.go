package server

import (
	"net/http"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// GET /campaign-memberships — every member's place in every campaign, for the Publisher tham gia page (owner,
// 2026-10-23: the campaign page is no place for that list, "sẽ có 1 modules quản lý riêng"). Changes go through
// PUT /campaigns/{id}/memberships as before.
func (s *Server) listAllMemberships(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "campaigns", "campaigns.manage") {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	scope := s.dataScope(r)
	codes := s.publisherCodes(ctx, tenant)
	rows, err := s.pool.Query(ctx, `SELECT m.id, m.campaign_id, m.publisher_id, m.status, m.created_at, m.updated_at, p.name, p.email
FROM campaign_memberships m JOIN publishers p ON p.id = m.publisher_id WHERE m.tenant_id = $1 ORDER BY (m.status = 'pending') DESC, m.updated_at DESC LIMIT 20000`, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, camp, pub uuid.UUID
		var status, name, email string
		var created, updated time.Time
		if rows.Scan(&id, &camp, &pub, &status, &created, &updated, &name, &email) != nil || !scope.Publisher(pub) {
			continue
		}
		out = append(out, map[string]any{"id": id, "campaign_id": camp, "publisher_id": pub, "status": status, "name": name, "email": email,
			"code": codes[pub], "created_at": created.UTC(), "updated_at": updated.UTC()})
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}
