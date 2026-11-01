package server

import (
	"context"
	"crypto/sha256"
	"errors"
	"regexp"

	"github.com/google/uuid"

	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

var postbackTokenShape = regexp.MustCompile(`^pb_[0-9a-f]{64}$`)

// SetPostbackToken: bin/api postback-token — makes a campaign answer to a postback token a partner already uses
// (owner, 2026-10-18: Dinos kept posting VND orders to the token from before a rotation and every one got 401, so
// orders waited for the API sync). The token becomes the campaign's only one, kept sealed so the Postback page shows it.
func (s *Server) SetPostbackToken(ctx context.Context, tenantSlug, code, token string) error {
	if !postbackTokenShape.MatchString(token) {
		return errors.New("token must look like pb_<64 hex>")
	}
	var tenant, id uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT t.id, c.id FROM campaigns c JOIN tenants t ON t.id = c.tenant_id WHERE t.slug = $1 AND upper(c.slug) = upper($2)`, tenantSlug, code).Scan(&tenant, &id); err != nil {
		return errors.New("campaign not found")
	}
	sum := sha256.Sum256([]byte(token))
	var taken uuid.UUID
	if s.pool.QueryRow(ctx, `SELECT id FROM campaigns WHERE postback_token_hash = $1 AND id <> $2`, sum[:], id).Scan(&taken) == nil {
		return errors.New("token already belongs to another campaign")
	}
	if err := s.q.RotateCampaignToken(ctx, dbgen.RotateCampaignTokenParams{ID: id, TenantID: tenant, PostbackTokenHash: sum[:]}); err != nil {
		return err
	}
	s.keepPostbackToken(ctx, tenant, id, token)
	return nil
}
