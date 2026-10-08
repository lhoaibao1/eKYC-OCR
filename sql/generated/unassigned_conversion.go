// Hand-written (not sqlc): kept beside the generated queries so it runs inside the caller's transaction.

package dbgen

import (
	"context"

	"github.com/google/uuid"
)

type UpdateUnassignedConversionParams struct {
	ID                  uuid.UUID
	TenantID            uuid.UUID
	Status              string
	SaleAmount          int64
	AdvertiserPayout    int64
	PublisherCommission int64
	NetworkRevenue      int64
	Metadata            string
}

// UpdateUnassignedConversion replaces the partner-driven fields of an order that has no member and was never paid.
func (q *Queries) UpdateUnassignedConversion(ctx context.Context, arg UpdateUnassignedConversionParams) (int64, error) {
	tag, err := q.db.Exec(ctx, `UPDATE conversions SET status = $3, sale_amount = $4, advertiser_payout = $5, publisher_commission = $6,
  network_revenue = $7, metadata = $8, approved_at = CASE WHEN $3 = 'approved' THEN COALESCE(approved_at, now()) ELSE approved_at END,
  updated_at = now()
WHERE id = $1 AND tenant_id = $2 AND publisher_id IS NULL AND status <> 'paid'`,
		arg.ID, arg.TenantID, arg.Status, arg.SaleAmount, arg.AdvertiserPayout, arg.PublisherCommission, arg.NetworkRevenue, arg.Metadata)
	return tag.RowsAffected(), err
}
