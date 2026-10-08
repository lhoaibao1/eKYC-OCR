package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Member numbers (owner, 2026-09-29): every member of a unit gets an employee code RD<yy><nnn> and an account
// code UID<yy><nnn>, handed out in order from 001 per year of joining (the Admin first: RD26001 / UID26001).
// The RD code is also the member's referral code. Numbers are not renumbered; only a deleted member's number
// is dropped (at start-up).

type memberNumber struct{ RD, UID string }

func (l *liteDB) ensureMemberNumbers(ctx context.Context) error {
	_, err := l.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS member_number (
  tenant_user_id TEXT PRIMARY KEY,
  tenant_id TEXT NOT NULL,
  year INTEGER NOT NULL,
  seq INTEGER NOT NULL,
  rd TEXT NOT NULL,
  uid TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  UNIQUE (tenant_id, year, seq)
);`)
	return err
}

// assignMemberNumber gives the member the next number of their joining year, or returns the one they have.
func (l *liteDB) assignMemberNumber(ctx context.Context, tenant, member uuid.UUID, joined time.Time) (memberNumber, error) {
	if err := l.ensureMemberNumbers(ctx); err != nil {
		return memberNumber{}, err
	}
	if err := l.ensureReferral(ctx); err != nil {
		return memberNumber{}, err
	}
	yy := joined.Year() % 100
	for range 5 {
		tx, err := l.db.BeginTx(ctx, nil)
		if err != nil {
			return memberNumber{}, err
		}
		var n memberNumber
		err = tx.QueryRowContext(ctx, `SELECT rd, uid FROM member_number WHERE tenant_user_id = ?`, member.String()).Scan(&n.RD, &n.UID)
		if err == nil {
			_ = tx.Rollback()
			return n, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			_ = tx.Rollback()
			return n, err
		}
		var seq int
		// Skip numbers a referral code already uses (codes left by people who are gone), or the insert below would
		// collide with them on every retry.
		if err := tx.QueryRowContext(ctx, `
SELECT MAX(
  (SELECT COALESCE(MAX(seq), 0) FROM member_number WHERE tenant_id = ? AND year = ? AND seq > 0),
  (SELECT COALESCE(MAX(CAST(SUBSTR(code, 5) AS INTEGER)), 0) FROM member_referral_code
    WHERE tenant_id = ? AND code GLOB ? AND LENGTH(code) = 7)) + 1`,
			tenant.String(), yy, tenant.String(), fmt.Sprintf("RD%02d[0-9][0-9][0-9]", yy)).Scan(&seq); err != nil {
			_ = tx.Rollback()
			return n, err
		}
		n = memberNumber{RD: fmt.Sprintf("RD%02d%03d", yy, seq), UID: fmt.Sprintf("UID%02d%03d", yy, seq)}
		_, err = tx.ExecContext(ctx, `INSERT INTO member_number(tenant_user_id, tenant_id, year, seq, rd, uid, created_at) VALUES (?,?,?,?,?,?,?)`,
			member.String(), tenant.String(), yy, seq, n.RD, n.UID, time.Now().Unix())
		if err == nil {
			_, err = tx.ExecContext(ctx, `INSERT INTO member_referral_code(tenant_user_id, tenant_id, code, created_at) VALUES (?,?,?,?)
ON CONFLICT(tenant_user_id) DO UPDATE SET code = excluded.code`, member.String(), tenant.String(), n.RD, time.Now().Unix())
		}
		if err == nil {
			if err = tx.Commit(); err == nil {
				return n, nil
			}
		}
		_ = tx.Rollback()
		if !strings.Contains(err.Error(), "UNIQUE") && !strings.Contains(err.Error(), "locked") && !strings.Contains(err.Error(), "busy") {
			return n, err
		}
	}
	return memberNumber{}, errors.New("could not allocate a member number")
}

// MemberNumbers maps member → numbers for a unit.
func (l *liteDB) MemberNumbers(ctx context.Context, tenant uuid.UUID) (map[uuid.UUID]memberNumber, error) {
	if err := l.ensureMemberNumbers(ctx); err != nil {
		return nil, err
	}
	rows, err := l.db.QueryContext(ctx, `SELECT tenant_user_id, rd, uid FROM member_number WHERE tenant_id = ?`, tenant.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]memberNumber{}
	for rows.Next() {
		var id string
		var n memberNumber
		if err := rows.Scan(&id, &n.RD, &n.UID); err != nil {
			return nil, err
		}
		if m, err := uuid.Parse(id); err == nil {
			out[m] = n
		}
	}
	return out, rows.Err()
}

// ensureMemberNumbers numbers everyone who has none yet, at start-up: per unit, Admins first, then by the day
// they joined.
func ensureMemberNumbers(ctx context.Context, l *liteDB, pool *pgxpool.Pool) error {
	if err := l.referralCodesPerUnit(ctx); err != nil {
		return err
	}
	rows, err := pool.Query(ctx, `SELECT id, tenant_id, created_at FROM tenant_users ORDER BY created_at, id`)
	if err != nil {
		return err
	}
	type member struct {
		id, tenant uuid.UUID
		joined     time.Time
		admin      bool
	}
	var all []member
	for rows.Next() {
		var m member
		if err := rows.Scan(&m.id, &m.tenant, &m.joined); err != nil {
			rows.Close()
			return err
		}
		all = append(all, m)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	// Numbers of members that no longer exist are dropped, so the count carries on from the last real one.
	if err := l.ensureMemberNumbers(ctx); err != nil {
		return err
	}
	alive := map[string]bool{}
	for _, m := range all {
		alive[m.id.String()] = true
	}
	if res, err := l.db.QueryContext(ctx, `SELECT tenant_user_id FROM member_number`); err == nil {
		var gone []string
		for res.Next() {
			var id string
			if res.Scan(&id) == nil && !alive[id] {
				gone = append(gone, id)
			}
		}
		res.Close()
		for _, id := range gone {
			_, _ = l.db.ExecContext(ctx, `DELETE FROM member_number WHERE tenant_user_id = ?`, id)
		}
	}
	for i := range all {
		all[i].admin = l.memberRoleCode(ctx, all[i].id) == "admin"
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].admin && !all[j].admin })
	for _, m := range all {
		if _, err := l.assignMemberNumber(ctx, m.tenant, m.id, m.joined); err != nil {
			return err
		}
	}
	return nil
}

// referralCodesPerUnit: codes used to be unique across the whole install; RD numbers repeat from unit to unit,
// so the table is rebuilt with codes unique per unit.
func (l *liteDB) referralCodesPerUnit(ctx context.Context) error {
	var ddl string
	err := l.db.QueryRowContext(ctx, `SELECT sql FROM sqlite_master WHERE type = 'table' AND name = 'member_referral_code'`).Scan(&ddl)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !strings.Contains(ddl, "code TEXT NOT NULL UNIQUE")) {
		return l.ensureReferral(ctx)
	}
	if err != nil {
		return err
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{
		`ALTER TABLE member_referral_code RENAME TO member_referral_code_old`,
		`CREATE TABLE member_referral_code (
  tenant_user_id TEXT PRIMARY KEY,
  tenant_id TEXT NOT NULL,
  code TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  UNIQUE (tenant_id, code)
)`,
		`INSERT INTO member_referral_code SELECT tenant_user_id, tenant_id, code, created_at FROM member_referral_code_old`,
		`DROP TABLE member_referral_code_old`,
	} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Members moving from the old system keep their employee code (owner, 2026-10-03: "đúng mã RD để đơn gán về
// user đó" — partners already send orders with it). The code replaces the automatic one; it does not take a place
// in the yearly sequence (seq is stored negative), so automatic numbering carries on unchanged.
var memberCodeRE = regexp.MustCompile(`^RD[0-9]{5,8}$`)

func normalMemberCode(code string) (string, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	if !memberCodeRE.MatchString(code) {
		return "", errors.New("Mã NV dạng RD + 5 đến 8 chữ số, vd. RD260147")
	}
	return code, nil
}

// memberCodeTaken: whether another member of the unit already uses the code (as number or referral code).
func (l *liteDB) memberCodeTaken(ctx context.Context, tenant uuid.UUID, code string, except uuid.UUID) bool {
	var n int
	_ = l.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM member_number WHERE tenant_id = ? AND upper(rd) = ? AND tenant_user_id <> ?)
 + (SELECT count(*) FROM member_referral_code WHERE tenant_id = ? AND upper(code) = ? AND tenant_user_id <> ?)`,
		tenant.String(), code, except.String(), tenant.String(), code, except.String()).Scan(&n)
	return n > 0
}

// setMemberCode gives a member the employee code they had before (and the matching UID and referral code).
func (l *liteDB) setMemberCode(ctx context.Context, tenant, member uuid.UUID, code string) error {
	code, err := normalMemberCode(code)
	if err != nil {
		return err
	}
	if err := l.ensureMemberNumbers(ctx); err != nil {
		return err
	}
	if err := l.ensureReferral(ctx); err != nil {
		return err
	}
	if l.memberCodeTaken(ctx, tenant, code, member) {
		return fmt.Errorf("Mã NV %s đã có người dùng", code)
	}
	digits := strings.TrimPrefix(code, "RD")
	var seq int
	fmt.Sscanf(digits, "%d", &seq)
	yy := 0
	fmt.Sscanf(digits[:2], "%d", &yy)
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().Unix()
	if _, err := tx.ExecContext(ctx, `INSERT INTO member_number(tenant_user_id, tenant_id, year, seq, rd, uid, created_at) VALUES (?,?,?,?,?,?,?)
ON CONFLICT(tenant_user_id) DO UPDATE SET year = excluded.year, seq = excluded.seq, rd = excluded.rd, uid = excluded.uid`,
		member.String(), tenant.String(), yy, -seq, code, "UID"+digits, now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO member_referral_code(tenant_user_id, tenant_id, code, created_at) VALUES (?,?,?,?)
ON CONFLICT(tenant_user_id) DO UPDATE SET code = excluded.code`, member.String(), tenant.String(), code, now); err != nil {
		return err
	}
	return tx.Commit()
}
