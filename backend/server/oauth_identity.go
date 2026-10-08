package server

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
)

// Google / Microsoft accounts linked to users, kept in SQLite with the other access data.

var errIdentityTaken = errors.New("identity already linked to another user")

type identityView struct {
	Provider string `json:"provider"`
	Email    string `json:"email"`
	LinkedAt string `json:"linked_at"`
}

func (l *liteDB) ensureIdentity(ctx context.Context) error {
	_, err := l.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS oauth_identity (
  provider TEXT NOT NULL,
  subject TEXT NOT NULL,
  user_id TEXT NOT NULL,
  email TEXT NOT NULL DEFAULT '',
  linked_at TEXT NOT NULL,
  PRIMARY KEY (provider, subject)
);
CREATE UNIQUE INDEX IF NOT EXISTS oauth_identity_user ON oauth_identity(user_id, provider);`)
	return err
}

func (l *liteDB) IdentityUser(ctx context.Context, provider, subject string) (uuid.UUID, bool, error) {
	if err := l.ensureIdentity(ctx); err != nil {
		return uuid.Nil, false, err
	}
	var raw string
	err := l.db.QueryRowContext(ctx, `SELECT user_id FROM oauth_identity WHERE provider = ? AND subject = ?`, provider, subject).Scan(&raw)
	if err == sql.ErrNoRows {
		return uuid.Nil, false, nil
	}
	if err != nil {
		return uuid.Nil, false, err
	}
	id, err := uuid.Parse(raw)
	return id, err == nil, err
}

// LinkIdentity binds one provider account to a user; a user has at most one account per provider, and
// relinking replaces the old one.
func (l *liteDB) LinkIdentity(ctx context.Context, provider, subject string, user uuid.UUID, email string) error {
	if err := l.ensureIdentity(ctx); err != nil {
		return err
	}
	owner, found, err := l.IdentityUser(ctx, provider, subject)
	if err != nil {
		return err
	}
	if found && owner != user {
		return errIdentityTaken
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM oauth_identity WHERE user_id = ? AND provider = ?`, user.String(), provider); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO oauth_identity(provider, subject, user_id, email, linked_at) VALUES (?,?,?,?,?)`,
		provider, subject, user.String(), email, time.Now().UTC().Format(time.RFC3339)); err != nil {
		return err
	}
	return tx.Commit()
}

func (l *liteDB) UnlinkIdentity(ctx context.Context, user uuid.UUID, provider string) error {
	if err := l.ensureIdentity(ctx); err != nil {
		return err
	}
	_, err := l.db.ExecContext(ctx, `DELETE FROM oauth_identity WHERE user_id = ? AND provider = ?`, user.String(), provider)
	return err
}

func (l *liteDB) UserIdentities(ctx context.Context, user uuid.UUID) ([]identityView, error) {
	if err := l.ensureIdentity(ctx); err != nil {
		return nil, err
	}
	rows, err := l.db.QueryContext(ctx, `SELECT provider, email, linked_at FROM oauth_identity WHERE user_id = ? ORDER BY provider`, user.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []identityView{}
	for rows.Next() {
		var v identityView
		if err := rows.Scan(&v.Provider, &v.Email, &v.LinkedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
