// Hand-written (not sqlc): kept beside the generated queries so it runs inside the caller's transaction.

package dbgen

import (
	"context"
	"time"

	"github.com/google/uuid"
)

type InsertShareEarningParams struct {
	TenantID     uuid.UUID
	ConversionID uuid.UUID
	PublisherID  uuid.UUID
	Amount       int64
}

// InsertShareEarning records a manager's share of an approved order (kind "share").
func (q *Queries) InsertShareEarning(ctx context.Context, arg InsertShareEarningParams) error {
	_, err := q.db.Exec(ctx, `INSERT INTO earnings (tenant_id, conversion_id, publisher_id, amount, status, kind)
VALUES ($1, $2, $3, $4, 'payable', 'share')`, arg.TenantID, arg.ConversionID, arg.PublisherID, arg.Amount)
	return err
}

type ConversionEarning struct {
	ID          uuid.UUID
	PublisherID uuid.UUID
	Amount      int64
	Status      string
	Kind        string
}

// ListConversionEarnings: every earning of one order (its publisher's and the managers' shares).
func (q *Queries) ListConversionEarnings(ctx context.Context, tenant, conversion uuid.UUID) ([]ConversionEarning, error) {
	rows, err := q.db.Query(ctx, `SELECT id, publisher_id, amount, status, kind FROM earnings WHERE tenant_id = $1 AND conversion_id = $2 ORDER BY kind, created_at`, tenant, conversion)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ConversionEarning{}
	for rows.Next() {
		var e ConversionEarning
		if err := rows.Scan(&e.ID, &e.PublisherID, &e.Amount, &e.Status, &e.Kind); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// SetConversionApprovedAt puts the partner's approval time on an approved order.
func (q *Queries) SetConversionApprovedAt(ctx context.Context, id uuid.UUID, at time.Time) error {
	_, err := q.db.Exec(ctx, `UPDATE conversions SET approved_at = $2 WHERE id = $1`, id, at)
	return err
}

// Conn: the connection or transaction these queries run on, for hand-written statements in the same transaction.
func (q *Queries) Conn() DBTX { return q.db }
