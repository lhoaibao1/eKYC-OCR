package server

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
)

// SetAdvertiserKey: bin/api advertiser-key — stores a partner API key the way Advertiser → Sửa → API key does
// (sealed, last 4 kept to show), for keys the owner sends in chat.
func (s *Server) SetAdvertiserKey(ctx context.Context, tenantSlug, name, key string) error {
	key = strings.TrimSpace(key)
	if key == "" || len(key) > 2000 {
		return errors.New("empty or too long key")
	}
	var tenant, id uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT a.tenant_id, a.id FROM advertisers a JOIN tenants t ON t.id = a.tenant_id WHERE t.slug = $1 AND upper(a.name) = upper($2)`, tenantSlug, name).Scan(&tenant, &id); err != nil {
		return errors.New("advertiser not found")
	}
	if err := s.lite.ensureAdvertiserProfile(ctx); err != nil {
		return err
	}
	sealed, err := s.sealSecret([]byte(key))
	if err != nil {
		return err
	}
	tail := key
	if len(tail) > 4 {
		tail = tail[len(tail)-4:]
	}
	res, err := s.lite.db.ExecContext(ctx, `UPDATE advertiser_profile SET api_key = ?, api_key_tail = ? WHERE advertiser_id = ?`, sealed, tail, id.String())
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("advertiser has no profile yet; open it once on the web")
	}
	_, err = s.pool.Exec(ctx, `UPDATE advertisers SET integration_status = 'configured', updated_at = now() WHERE id = $1 AND tenant_id = $2`, id, tenant)
	return err
}
