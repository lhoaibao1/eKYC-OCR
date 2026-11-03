package server

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/3rdvn/affiliate-saas/backend/internal/auth"
	"github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// BootstrapPlatform creates the first control-plane owner. It does nothing when
// a platform user already exists, and it never resets an existing password.
func BootstrapPlatform(ctx context.Context, pool *pgxpool.Pool, email, password, name string) error {
	email = platformhttp.NormalizeEmail(email)
	if email == "" || password == "" {
		return errors.New("bootstrap email and password are required")
	}
	q := dbgen.New(pool)
	n, err := q.CountPlatformUsers(ctx)
	if err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	qq := q.WithTx(tx)
	user, err := qq.CreateUser(ctx, dbgen.CreateUserParams{
		Email: email, PasswordHash: hash, DisplayName: name, Status: "active",
	})
	if err != nil {
		return err
	}
	if err := qq.CreatePlatformUser(ctx, dbgen.CreatePlatformUserParams{UserID: user.ID, Role: "owner"}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func insertUser(ctx context.Context, q *dbgen.Queries, email, password, name string) (dbgen.User, error) {
	hash, err := auth.HashPassword(password)
	if err != nil {
		return dbgen.User{}, err
	}
	return q.CreateUser(ctx, dbgen.CreateUserParams{
		Email:        platformhttp.NormalizeEmail(email),
		PasswordHash: hash,
		DisplayName:  strings.TrimSpace(name),
		Status:       "active",
	})
}

func lookupUser(ctx context.Context, q *dbgen.Queries, email string) (dbgen.User, error) {
	user, err := q.GetUserByEmail(ctx, platformhttp.NormalizeEmail(email))
	if err != nil {
		return dbgen.User{}, err
	}
	return user, nil
}

func isNotFound(err error) bool {
	return errors.Is(err, pgx.ErrNoRows)
}

func CreateActiveUser(ctx context.Context, pool *pgxpool.Pool, email, password, name string) (uuid.UUID, error) {
	user, err := insertUser(ctx, dbgen.New(pool), email, password, name)
	if err != nil {
		return uuid.Nil, err
	}
	return user.ID, nil
}

func GrantPlatform(ctx context.Context, pool *pgxpool.Pool, userID uuid.UUID, role string) error {
	return dbgen.New(pool).CreatePlatformUser(ctx, dbgen.CreatePlatformUserParams{UserID: userID, Role: role})
}
