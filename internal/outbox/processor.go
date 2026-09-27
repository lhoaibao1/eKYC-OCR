package outbox

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

type tenantKey struct{}

type Processor struct {
	Pool        *pgxpool.Pool
	Client      *http.Client
	MaxAttempts int
	Timeout     time.Duration
	Backoff     time.Duration
}

func New(pool *pgxpool.Pool) *Processor {
	return &Processor{
		Pool:        pool,
		Client:      &http.Client{Timeout: 5 * time.Second},
		MaxAttempts: 5,
		Timeout:     5 * time.Second,
		Backoff:     30 * time.Second,
	}
}

func TenantID(ctx context.Context) (uuid.UUID, bool) {
	id, ok := ctx.Value(tenantKey{}).(uuid.UUID)
	return id, ok && id != uuid.Nil
}

// RunOnce claims pending outbox rows and delivers them. Each job carries the
// tenant id, a timeout, and an idempotent status transition. Failures go back
// to pending with linear backoff until MaxAttempts.
func (p *Processor) RunOnce(ctx context.Context) error {
	if p.MaxAttempts <= 0 {
		p.MaxAttempts = 5
	}
	if p.Timeout <= 0 {
		p.Timeout = 5 * time.Second
	}
	if p.Backoff <= 0 {
		p.Backoff = 30 * time.Second
	}
	if p.Client == nil {
		p.Client = &http.Client{Timeout: p.Timeout}
	}
	q := dbgen.New(p.Pool)
	rows, err := q.ClaimOutbox(ctx, 20)
	if err != nil {
		return err
	}
	for _, row := range rows {
		jobCtx, cancel := context.WithTimeout(ctx, p.Timeout)
		jobCtx = context.WithValue(jobCtx, tenantKey{}, row.TenantID)
		err := p.deliver(jobCtx, row.Kind, row.Payload)
		cancel()
		status := "delivered"
		next := pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
		msg := ""
		if err != nil {
			msg = err.Error()
			if len(msg) > 500 {
				msg = msg[:500]
			}
			if int(row.Attempts) >= p.MaxAttempts {
				status = "failed"
			} else {
				status = "pending"
				next.Time = time.Now().UTC().Add(time.Duration(row.Attempts) * p.Backoff)
			}
		}
		if ferr := q.FinishOutbox(ctx, dbgen.FinishOutboxParams{
			ID: row.ID, Status: status, NextAttemptAt: next, LastError: msg,
		}); ferr != nil {
			return ferr
		}
	}
	return nil
}

func (p *Processor) deliver(ctx context.Context, kind, payload string) error {
	if _, ok := TenantID(ctx); !ok {
		return fmt.Errorf("missing tenant context")
	}
	switch kind {
	case "publisher_postback":
		var body struct {
			URL string `json:"url"`
		}
		if err := json.Unmarshal([]byte(payload), &body); err != nil {
			return err
		}
		if body.URL == "" {
			return fmt.Errorf("publisher postback url is empty")
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, body.URL, bytes.NewReader([]byte(payload)))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		res, err := p.Client.Do(req)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<20))
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			return fmt.Errorf("publisher postback status %d", res.StatusCode)
		}
		return nil
	default:
		return fmt.Errorf("unknown outbox kind %s", kind)
	}
}
