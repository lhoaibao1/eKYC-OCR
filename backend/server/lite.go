package server

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "modernc.org/sqlite"
)

type liteDB struct {
	db *sql.DB
}

type liteGrant struct {
	PermissionKey string
	Scope         string
}

type liteOverride struct {
	PermissionKey string
	Effect        string
}

type liteRole struct {
	ID        uuid.UUID
	TenantID  uuid.UUID
	Name      string
	Scope     string
	Protected bool
}

type liteContent struct {
	Name        string
	Destination string
	Eligibility string
	Body        string
}

func openLite(path string) (*liteDB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, err
	}
	// Wait up to 5 s for a lock instead of failing at once: the API and operator commands (bin/api member-create)
	// write the same file (2026-10-07: a bulk import hit SQLITE_BUSY).
	dsn := path
	if !strings.Contains(dsn, "?") {
		dsn += "?_pragma=busy_timeout(5000)"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`
CREATE TABLE IF NOT EXISTS permissions (key TEXT PRIMARY KEY);
CREATE TABLE IF NOT EXISTS roles (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL,
    name TEXT NOT NULL,
    scope TEXT NOT NULL,
    protected INTEGER NOT NULL DEFAULT 0,
    UNIQUE (tenant_id, name)
);
CREATE TABLE IF NOT EXISTS role_permissions (
    role_id TEXT NOT NULL,
    permission_key TEXT NOT NULL,
    PRIMARY KEY (role_id, permission_key)
);
CREATE TABLE IF NOT EXISTS user_roles (
    tenant_user_id TEXT NOT NULL,
    role_id TEXT NOT NULL,
    PRIMARY KEY (tenant_user_id, role_id)
);
CREATE TABLE IF NOT EXISTS user_permission_overrides (
    tenant_user_id TEXT NOT NULL,
    permission_key TEXT NOT NULL,
    effect TEXT NOT NULL,
    PRIMARY KEY (tenant_user_id, permission_key)
);
CREATE TABLE IF NOT EXISTS campaign_content (
    campaign_id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL,
    name TEXT NOT NULL DEFAULT '',
    destination_url TEXT NOT NULL DEFAULT '',
    eligibility TEXT NOT NULL DEFAULT '',
    body TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS lite_meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
`); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &liteDB{db: db}, nil
}

func (l *liteDB) seed(ctx context.Context, pool *pgxpool.Pool) error {
	var seeded string
	_ = l.db.QueryRowContext(ctx, `SELECT value FROM lite_meta WHERE key = 'seeded'`).Scan(&seeded)
	if seeded == "1" {
		return nil
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	copyPerms, err := pool.Query(ctx, `SELECT key FROM permissions`)
	if err != nil {
		return err
	}
	for copyPerms.Next() {
		var key string
		if err := copyPerms.Scan(&key); err != nil {
			copyPerms.Close()
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO permissions(key) VALUES (?)`, key); err != nil {
			copyPerms.Close()
			return err
		}
	}
	copyPerms.Close()
	roles, err := pool.Query(ctx, `SELECT id, tenant_id, name, scope, protected FROM roles`)
	if err != nil {
		return err
	}
	for roles.Next() {
		var id, tenant uuid.UUID
		var name, scope string
		var protected bool
		if err := roles.Scan(&id, &tenant, &name, &scope, &protected); err != nil {
			roles.Close()
			return err
		}
		flag := 0
		if protected {
			flag = 1
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO roles(id, tenant_id, name, scope, protected) VALUES (?,?,?,?,?)`, id.String(), tenant.String(), name, scope, flag); err != nil {
			roles.Close()
			return err
		}
	}
	roles.Close()
	rp, err := pool.Query(ctx, `SELECT role_id, permission_key FROM role_permissions`)
	if err != nil {
		return err
	}
	for rp.Next() {
		var id uuid.UUID
		var key string
		if err := rp.Scan(&id, &key); err != nil {
			rp.Close()
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO role_permissions(role_id, permission_key) VALUES (?,?)`, id.String(), key); err != nil {
			rp.Close()
			return err
		}
	}
	rp.Close()
	ur, err := pool.Query(ctx, `SELECT tenant_user_id, role_id FROM user_roles`)
	if err != nil {
		return err
	}
	for ur.Next() {
		var member, role uuid.UUID
		if err := ur.Scan(&member, &role); err != nil {
			ur.Close()
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO user_roles(tenant_user_id, role_id) VALUES (?,?)`, member.String(), role.String()); err != nil {
			ur.Close()
			return err
		}
	}
	ur.Close()
	ov, err := pool.Query(ctx, `SELECT tenant_user_id, permission_key, effect FROM user_permission_overrides`)
	if err != nil {
		return err
	}
	for ov.Next() {
		var member uuid.UUID
		var key, effect string
		if err := ov.Scan(&member, &key, &effect); err != nil {
			ov.Close()
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO user_permission_overrides(tenant_user_id, permission_key, effect) VALUES (?,?,?)`, member.String(), key, effect); err != nil {
			ov.Close()
			return err
		}
	}
	ov.Close()
	camps, err := pool.Query(ctx, `SELECT id, tenant_id, name, destination_url, eligibility FROM campaigns`)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for camps.Next() {
		var id, tenant uuid.UUID
		var name, dest, eligibility string
		if err := camps.Scan(&id, &tenant, &name, &dest, &eligibility); err != nil {
			camps.Close()
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO campaign_content(campaign_id, tenant_id, name, destination_url, eligibility, body, updated_at) VALUES (?,?,?,?,?,?,?)`, id.String(), tenant.String(), name, dest, eligibility, "", now); err != nil {
			camps.Close()
			return err
		}
	}
	camps.Close()
	if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO lite_meta(key, value) VALUES ('seeded', '1')`); err != nil {
		return err
	}
	return tx.Commit()
}

func (l *liteDB) Grants(ctx context.Context, member uuid.UUID) ([]liteGrant, error) {
	rows, err := l.db.QueryContext(ctx, `
SELECT rp.permission_key, r.scope
FROM user_roles ur
JOIN roles r ON r.id = ur.role_id
JOIN role_permissions rp ON rp.role_id = r.id
WHERE ur.tenant_user_id = ?`, member.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []liteGrant
	for rows.Next() {
		var g liteGrant
		if err := rows.Scan(&g.PermissionKey, &g.Scope); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (l *liteDB) Scopes(ctx context.Context, member uuid.UUID) ([]string, error) {
	rows, err := l.db.QueryContext(ctx, `
SELECT r.scope FROM user_roles ur JOIN roles r ON r.id = ur.role_id WHERE ur.tenant_user_id = ?`, member.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var scope string
		if err := rows.Scan(&scope); err != nil {
			return nil, err
		}
		out = append(out, scope)
	}
	return out, rows.Err()
}

func (l *liteDB) Overrides(ctx context.Context, member uuid.UUID) ([]liteOverride, error) {
	rows, err := l.db.QueryContext(ctx, `SELECT permission_key, effect FROM user_permission_overrides WHERE tenant_user_id = ?`, member.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []liteOverride
	for rows.Next() {
		var o liteOverride
		if err := rows.Scan(&o.PermissionKey, &o.Effect); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (l *liteDB) ListRoles(ctx context.Context, tenant uuid.UUID) ([]liteRole, error) {
	rows, err := l.db.QueryContext(ctx, `SELECT id, tenant_id, name, scope, protected FROM roles WHERE tenant_id = ? ORDER BY name`, tenant.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []liteRole
	for rows.Next() {
		var id, tenantID, name, scope string
		var protected int
		if err := rows.Scan(&id, &tenantID, &name, &scope, &protected); err != nil {
			return nil, err
		}
		rid, _ := uuid.Parse(id)
		tid, _ := uuid.Parse(tenantID)
		out = append(out, liteRole{ID: rid, TenantID: tid, Name: name, Scope: scope, Protected: protected == 1})
	}
	return out, rows.Err()
}

func (l *liteDB) CreateRole(ctx context.Context, id, tenant uuid.UUID, name, scope string, protected bool, perms []string) error {
	flag := 0
	if protected {
		flag = 1
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO roles(id, tenant_id, name, scope, protected) VALUES (?,?,?,?,?)`, id.String(), tenant.String(), name, scope, flag); err != nil {
		return err
	}
	for _, key := range perms {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO permissions(key) VALUES (?)`, key); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO role_permissions(role_id, permission_key) VALUES (?,?)`, id.String(), key); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (l *liteDB) GetRole(ctx context.Context, id, tenant uuid.UUID) (liteRole, error) {
	var rid, tid, name, scope string
	var protected int
	err := l.db.QueryRowContext(ctx, `SELECT id, tenant_id, name, scope, protected FROM roles WHERE id = ? AND tenant_id = ?`, id.String(), tenant.String()).Scan(&rid, &tid, &name, &scope, &protected)
	if err != nil {
		return liteRole{}, err
	}
	parsed, _ := uuid.Parse(rid)
	parsedTenant, _ := uuid.Parse(tid)
	return liteRole{ID: parsed, TenantID: parsedTenant, Name: name, Scope: scope, Protected: protected == 1}, nil
}

func (l *liteDB) MemberProtected(ctx context.Context, member uuid.UUID) (int64, error) {
	var n int64
	err := l.db.QueryRowContext(ctx, `
SELECT count(*) FROM user_roles ur JOIN roles r ON r.id = ur.role_id
WHERE ur.tenant_user_id = ? AND r.protected = 1`, member.String()).Scan(&n)
	return n, err
}

func (l *liteDB) ProtectedCount(ctx context.Context, tenant uuid.UUID) (int64, error) {
	var n int64
	err := l.db.QueryRowContext(ctx, `
SELECT count(*) FROM user_roles ur JOIN roles r ON r.id = ur.role_id
WHERE r.tenant_id = ? AND r.protected = 1`, tenant.String()).Scan(&n)
	return n, err
}

func (l *liteDB) ReplaceRoles(ctx context.Context, member uuid.UUID, roles []uuid.UUID) error {
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM user_roles WHERE tenant_user_id = ?`, member.String()); err != nil {
		return err
	}
	for _, role := range roles {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO user_roles(tenant_user_id, role_id) VALUES (?,?)`, member.String(), role.String()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (l *liteDB) AssignRole(ctx context.Context, member, role uuid.UUID) error {
	_, err := l.db.ExecContext(ctx, `INSERT OR IGNORE INTO user_roles(tenant_user_id, role_id) VALUES (?,?)`, member.String(), role.String())
	return err
}

func (l *liteDB) UpsertOverride(ctx context.Context, member uuid.UUID, permission, effect string) error {
	_, err := l.db.ExecContext(ctx, `INSERT OR REPLACE INTO user_permission_overrides(tenant_user_id, permission_key, effect) VALUES (?,?,?)`, member.String(), permission, effect)
	return err
}

func (l *liteDB) SaveContent(ctx context.Context, campaign, tenant uuid.UUID, name, dest, eligibility, body string) error {
	_, err := l.db.ExecContext(ctx, `
INSERT INTO campaign_content(campaign_id, tenant_id, name, destination_url, eligibility, body, updated_at)
VALUES (?,?,?,?,?,?,?)
ON CONFLICT(campaign_id) DO UPDATE SET
    name = excluded.name,
    destination_url = excluded.destination_url,
    eligibility = excluded.eligibility,
    body = excluded.body,
    updated_at = excluded.updated_at`,
		campaign.String(), tenant.String(), name, dest, eligibility, body, time.Now().UTC().Format(time.RFC3339))
	return err
}

func (l *liteDB) Content(ctx context.Context, campaign uuid.UUID) (liteContent, error) {
	var c liteContent
	err := l.db.QueryRowContext(ctx, `SELECT name, destination_url, eligibility, body FROM campaign_content WHERE campaign_id = ?`, campaign.String()).Scan(&c.Name, &c.Destination, &c.Eligibility, &c.Body)
	if err == sql.ErrNoRows {
		return liteContent{}, nil
	}
	return c, err
}

func (l *liteDB) ensureAccount(ctx context.Context) error {
	_, err := l.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS user_profiles (
  user_id TEXT PRIMARY KEY,
  display_name TEXT NOT NULL DEFAULT '',
  phone TEXT NOT NULL DEFAULT '',
  bank_name TEXT NOT NULL DEFAULT '',
  bank_account_number TEXT NOT NULL DEFAULT '',
  bank_account_name TEXT NOT NULL DEFAULT '',
  id_number TEXT NOT NULL DEFAULT '',
  date_of_birth TEXT NOT NULL DEFAULT '',
  id_issue_date TEXT NOT NULL DEFAULT '',
  id_issue_place TEXT NOT NULL DEFAULT '',
  address TEXT NOT NULL DEFAULT '',
  tax_code TEXT NOT NULL DEFAULT '',
  contract_signed INTEGER NOT NULL DEFAULT 0,
  contract_note TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS user_api_keys (
  user_id TEXT PRIMARY KEY,
  prefix TEXT NOT NULL,
  hash TEXT NOT NULL
);`)
	return err
}

func (l *liteDB) Account(ctx context.Context, id uuid.UUID) (accountProfile, string, error) {
	if err := l.ensureAccount(ctx); err != nil {
		return accountProfile{}, "", err
	}
	var p accountProfile
	var signed int
	err := l.db.QueryRowContext(ctx, `
SELECT display_name, phone, bank_name, bank_account_number, bank_account_name,
       id_number, date_of_birth, id_issue_date, id_issue_place, address, tax_code,
       contract_signed, contract_note
FROM user_profiles WHERE user_id = ?`, id.String()).Scan(
		&p.DisplayName, &p.Phone, &p.BankName, &p.BankAccountNumber, &p.BankAccountName,
		&p.IDNumber, &p.DateOfBirth, &p.IDIssueDate, &p.IDIssuePlace, &p.Address, &p.TaxCode,
		&signed, &p.ContractNote,
	)
	if err == sql.ErrNoRows {
		err = nil
	}
	if err != nil {
		return accountProfile{}, "", err
	}
	p.ContractSigned = signed == 1
	var prefix string
	err = l.db.QueryRowContext(ctx, `SELECT prefix FROM user_api_keys WHERE user_id = ?`, id.String()).Scan(&prefix)
	if err == sql.ErrNoRows {
		err = nil
	}
	return p, prefix, err
}

func (l *liteDB) SaveAccount(ctx context.Context, id uuid.UUID, p accountProfile) error {
	if err := l.ensureAccount(ctx); err != nil {
		return err
	}
	signed := 0
	if p.ContractSigned {
		signed = 1
	}
	_, err := l.db.ExecContext(ctx, `
INSERT INTO user_profiles (
  user_id, display_name, phone, bank_name, bank_account_number, bank_account_name,
  id_number, date_of_birth, id_issue_date, id_issue_place, address, tax_code,
  contract_signed, contract_note
) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(user_id) DO UPDATE SET
  display_name=excluded.display_name,
  phone=excluded.phone,
  bank_name=excluded.bank_name,
  bank_account_number=excluded.bank_account_number,
  bank_account_name=excluded.bank_account_name,
  id_number=excluded.id_number,
  date_of_birth=excluded.date_of_birth,
  id_issue_date=excluded.id_issue_date,
  id_issue_place=excluded.id_issue_place,
  address=excluded.address,
  tax_code=excluded.tax_code,
  contract_signed=excluded.contract_signed,
  contract_note=excluded.contract_note`,
		id.String(), p.DisplayName, p.Phone, p.BankName, p.BankAccountNumber, p.BankAccountName,
		p.IDNumber, p.DateOfBirth, p.IDIssueDate, p.IDIssuePlace, p.Address, p.TaxCode,
		signed, p.ContractNote,
	)
	return err
}

func (l *liteDB) SaveAPIKey(ctx context.Context, id uuid.UUID, prefix, hash string) error {
	if err := l.ensureAccount(ctx); err != nil {
		return err
	}
	_, err := l.db.ExecContext(ctx, `
INSERT INTO user_api_keys (user_id, prefix, hash) VALUES (?,?,?)
ON CONFLICT(user_id) DO UPDATE SET prefix=excluded.prefix, hash=excluded.hash`, id.String(), prefix, hash)
	return err
}

func (l *liteDB) DeleteAPIKey(ctx context.Context, id uuid.UUID) error {
	if err := l.ensureAccount(ctx); err != nil {
		return err
	}
	_, err := l.db.ExecContext(ctx, `DELETE FROM user_api_keys WHERE user_id = ?`, id.String())
	return err
}

func (l *liteDB) MemberRoleIDs(ctx context.Context, member uuid.UUID) ([]string, error) {
	rows, err := l.db.QueryContext(ctx, `SELECT role_id FROM user_roles WHERE tenant_user_id = ?`, member.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (l *liteDB) PermissionKeys(ctx context.Context) ([]string, error) {
	rows, err := l.db.QueryContext(ctx, `SELECT key FROM permissions ORDER BY key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, err
		}
		out = append(out, key)
	}
	return out, rows.Err()
}
