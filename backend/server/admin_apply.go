package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"time"

	"github.com/google/uuid"

	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Sửa được cả hai bên (owner, 2026-12-09: "Admin sửa user thì HUB méo đổi luôn? ... có thật sự đồng bộ chưa"): what
// Admin (the shadow stack B, SHADOW_PEOPLE_PUSH=on, shadow_people.go) changes about an existing person is queued there
// as an op {op, key, before, after} and travels in the shadow-push bundle (version 2, "ops"). On HUB,
// scripts/shadow-lite-pull runs `bin/api admin-apply BUNDLE` after the SQLite apply. Each op is applied once
// (admin_applied_ops in hub.sqlite, which also carries the result back to Admin in the HUB → Admin snapshot):
//
//   - HUB already equals `after`   → applied (nothing written);
//   - HUB equals `before`          → HUB's own logic does the change (lock, KYC review, roles …), one audit row;
//   - HUB differs from both        → conflict: HUB wins, its data flows back to Admin.
//
// Ops (the key is in brackets): lock [publisher] the login lock; member [publisher] name, email, phone and bank on
// the member record; account [user] a person's own display name, phone and bank; roles / manager [tenant user];
// kyc [user] approve / send back a pending identity or ask again; kyc_exempt [user]. Never identity fields,
// passwords, sessions, 2FA, passkeys, OAuth, API keys or KYC files. Commands (contract, ekyc_settings; owner,
// 2026-12-10) run HUB's own handler instead: admin_apply_commands.go.

const (
	adminApplyMaxAge = 120 * time.Second
	adminApplyMaxOps = 200
)

// peopleOp: one change made on Admin.
type peopleOp struct {
	ID        string          `json:"id"` // made on Admin (uuid), the idempotency key on HUB
	Op        string          `json:"op"`
	Tenant    string          `json:"tenant"`
	Key       string          `json:"key"`
	Before    json.RawMessage `json:"before"`
	After     json.RawMessage `json:"after"`
	Actor     string          `json:"actor"`      // Admin's user id (the same person on HUB)
	ActorName string          `json:"actor_name"` // for HUB's audit row
}

var peopleOpKinds = []string{"lock", "member", "account", "roles", "manager", "kyc", "kyc_exempt"}

// The states compared on both sides (fixed field order, so equal states marshal equally).
type lockState struct {
	Locked bool `json:"locked"`
}

type memberState struct {
	Name              string `json:"name"`
	Email             string `json:"email"`
	Phone             string `json:"phone"`
	BankName          string `json:"bank_name"`
	BankAccountNumber string `json:"bank_account_number"`
	BankAccountName   string `json:"bank_account_name"`
}

type accountState struct {
	DisplayName       string `json:"display_name"`
	Phone             string `json:"phone"`
	BankName          string `json:"bank_name"`
	BankAccountNumber string `json:"bank_account_number"`
	BankAccountName   string `json:"bank_account_name"`
}

type rolesState struct {
	Roles []string `json:"roles"`
}

type managerState struct {
	Manager string `json:"manager"`
}

type kycState struct {
	Status string `json:"status"`
	Note   string `json:"note"`
}

type exemptState struct {
	Exempt bool   `json:"exempt"`
	Note   string `json:"note"`
}

// sameState: two states (JSON) say the same thing, whatever the key order or spacing.
func sameState(a, b json.RawMessage) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	ra, _ := json.Marshal(x)
	rb, _ := json.Marshal(y)
	return string(ra) == string(rb)
}

// personIDs: a person's member record, login and place in the unit (zero when missing).
type personIDs struct {
	Publisher, User, Member uuid.UUID
}

func (s *Server) personBy(ctx context.Context, tenant uuid.UUID, kind string, id uuid.UUID) personIDs {
	var p personIDs
	var q string
	switch kind {
	case "publisher":
		p.Publisher = id
		q = `SELECT coalesce(u.id, '00000000-0000-0000-0000-000000000000'), coalesce(tu.id, '00000000-0000-0000-0000-000000000000')
			FROM publishers pb LEFT JOIN users u ON u.email = pb.email LEFT JOIN tenant_users tu ON tu.user_id = u.id AND tu.tenant_id = pb.tenant_id
			WHERE pb.id = $2 AND pb.tenant_id = $1`
		if s.pool.QueryRow(ctx, q, tenant, id).Scan(&p.User, &p.Member) != nil || p.Member == uuid.Nil {
			p.User, p.Member = uuid.Nil, uuid.Nil
		}
		return p
	case "user":
		p.User = id
		_ = s.pool.QueryRow(ctx, `SELECT id FROM tenant_users WHERE tenant_id = $1 AND user_id = $2`, tenant, id).Scan(&p.Member)
	case "member":
		p.Member = id
		_ = s.pool.QueryRow(ctx, `SELECT user_id FROM tenant_users WHERE tenant_id = $1 AND id = $2`, tenant, id).Scan(&p.User)
	}
	if p.User != uuid.Nil {
		_ = s.pool.QueryRow(ctx, `SELECT pb.id FROM publishers pb JOIN users u ON u.email = pb.email WHERE pb.tenant_id = $1 AND u.id = $2`, tenant, p.User).Scan(&p.Publisher)
	}
	return p
}

// peopleState reads one op's state as it stands here (Admin before / after a change; HUB before applying one).
func (s *Server) peopleState(ctx context.Context, tenant uuid.UUID, op string, key uuid.UUID) (json.RawMessage, error) {
	var v any
	switch op {
	case "lock":
		var pStatus, uStatus string
		err := s.pool.QueryRow(ctx, `SELECT pb.status, coalesce((SELECT u.status FROM users u JOIN tenant_users tu ON tu.user_id = u.id AND tu.tenant_id = pb.tenant_id
			WHERE u.email = pb.email LIMIT 1), '') FROM publishers pb WHERE pb.id = $1 AND pb.tenant_id = $2`, key, tenant).Scan(&pStatus, &uStatus)
		if err != nil {
			return nil, err
		}
		v = lockState{Locked: pStatus == "disabled" || uStatus == "locked"}
	case "member":
		var st memberState
		if err := s.pool.QueryRow(ctx, `SELECT name, email FROM publishers WHERE id = $1 AND tenant_id = $2`, key, tenant).Scan(&st.Name, &st.Email); err != nil {
			return nil, err
		}
		profiles, err := s.memberProfiles(ctx, []uuid.UUID{key})
		if err != nil {
			return nil, err
		}
		p := profiles[key]
		st.Phone, st.BankName, st.BankAccountNumber, st.BankAccountName = p.Phone, p.BankName, p.BankAccountNumber, p.BankAccountName
		v = st
	case "account":
		var st accountState
		if err := s.pool.QueryRow(ctx, `SELECT u.display_name FROM users u JOIN tenant_users tu ON tu.user_id = u.id WHERE u.id = $1 AND tu.tenant_id = $2`, key, tenant).Scan(&st.DisplayName); err != nil {
			return nil, err
		}
		a, _, err := s.lite.Account(ctx, key)
		if err != nil {
			return nil, err
		}
		st.Phone, st.BankName, st.BankAccountNumber, st.BankAccountName = a.Phone, a.BankName, a.BankAccountNumber, a.BankAccountName
		v = st
	case "roles":
		rows, err := s.lite.db.QueryContext(ctx, `SELECT role_id FROM user_roles WHERE tenant_user_id = ? ORDER BY role_id`, key.String())
		if err != nil {
			return nil, err
		}
		st := rolesState{Roles: []string{}}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, err
			}
			st.Roles = append(st.Roles, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		v = st
	case "manager":
		if err := s.lite.ensureReferral(ctx); err != nil {
			return nil, err
		}
		var st managerState
		err := s.lite.db.QueryRowContext(ctx, `SELECT manager_tenant_user_id FROM member_manager WHERE tenant_user_id = ?`, key.String()).Scan(&st.Manager)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		v = st
	case "kyc":
		k, found, err := s.lite.KYC(ctx, key)
		if err != nil {
			return nil, err
		}
		st := kycState{}
		if found {
			st = kycState{Status: k.Status, Note: k.Note}
		}
		v = st
	case "kyc_exempt":
		if err := s.lite.ensureKYCExempt(ctx); err != nil {
			return nil, err
		}
		var st exemptState
		err := s.lite.db.QueryRowContext(ctx, `SELECT note FROM kyc_exempt WHERE user_id = ?`, key.String()).Scan(&st.Note)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		st.Exempt = err == nil
		v = st
	default:
		return nil, fmt.Errorf("thao tác lạ: %q", op)
	}
	return json.Marshal(v)
}

// ---- HUB: bin/api admin-apply BUNDLE ----

func (l *liteDB) ensureAdminApplied(ctx context.Context) error {
	_, err := l.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS admin_applied_ops (
  op_id TEXT PRIMARY KEY, op TEXT NOT NULL, key TEXT NOT NULL, result TEXT NOT NULL, note TEXT NOT NULL DEFAULT '', applied_at INTEGER NOT NULL)`)
	return err
}

// AdminApply applies the ops of one shadow-push bundle (bin/api admin-apply BUNDLE). A bundle without ops, or a
// version-1 one, does nothing.
func (s *Server) AdminApply(ctx context.Context, path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(io.LimitReader(f, 64<<20))
	f.Close()
	if err != nil {
		return nil, err
	}
	var b struct {
		Version int        `json:"version"`
		MadeAt  string     `json:"made_at"`
		Ops     []peopleOp `json:"ops"`
	}
	if err := json.Unmarshal(raw, &b); err != nil {
		return nil, fmt.Errorf("gói hỏng: %w", err)
	}
	if b.Version != 2 || len(b.Ops) == 0 {
		return []string{"admin-apply: không có thao tác"}, nil
	}
	made, err := time.Parse(time.RFC3339, b.MadeAt)
	if err != nil {
		return nil, errors.New("gói thiếu made_at")
	}
	if age := time.Since(made); age > adminApplyMaxAge || age < -adminApplyMaxAge {
		return nil, fmt.Errorf("gói đã cũ %d giây (tối đa %d)", int(age.Seconds()), int(adminApplyMaxAge.Seconds()))
	}
	if len(b.Ops) > adminApplyMaxOps {
		return nil, fmt.Errorf("gói có %d thao tác (tối đa %d): không áp dụng", len(b.Ops), adminApplyMaxOps)
	}
	// Two overlapping pulls must not run the same side effects before either records the receipt.
	guard, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer guard.Rollback(ctx)
	var acquired bool
	if err := guard.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended('hub:admin-apply', 0))`).Scan(&acquired); err != nil {
		return nil, err
	}
	if !acquired {
		return nil, errors.New("HUB đang áp dụng gói trước")
	}
	if err := s.lite.ensureAdminApplied(ctx); err != nil {
		return nil, err
	}
	counts := map[string]int{}
	var lines []string
	for _, op := range b.Ops {
		if _, err := uuid.Parse(op.ID); err != nil {
			counts["hỏng"]++
			continue
		}
		var seen int
		if err := s.lite.db.QueryRowContext(ctx, `SELECT count(*) FROM admin_applied_ops WHERE op_id = ?`, op.ID).Scan(&seen); err != nil {
			return lines, err
		}
		if seen > 0 {
			counts["đã có"]++
			continue
		}
		result, note, err := s.applyPeopleOp(ctx, op)
		if err != nil {
			// A later op can depend on this one. Leave the remainder in order for the next bundle.
			return lines, fmt.Errorf("admin-apply %s (%s): sẽ thử lại: %w", op.ID, op.Op, err)
		}
		if _, err := s.lite.db.ExecContext(ctx, `INSERT OR IGNORE INTO admin_applied_ops (op_id, op, key, result, note, applied_at) VALUES (?,?,?,?,?,?)`,
			op.ID, op.Op, op.Key, result, note, time.Now().Unix()); err != nil {
			return lines, err
		}
		counts[result]++
		if result != "applied" {
			lines = append(lines, fmt.Sprintf("%s %s %s: %s (%s)", op.ID, op.Op, op.Key, result, note))
		}
	}
	return append([]string{fmt.Sprintf("admin-apply: %d thao tác — áp dụng %d, xung đột %d, đã có %d, hỏng %d", len(b.Ops),
		counts["applied"], counts["conflict"], counts["đã có"], counts["hỏng"])}, lines...), nil
}

type peopleRefusal string

func (e peopleRefusal) Error() string { return string(e) }

func refusePeopleChange(msg string) error { return peopleRefusal(msg) }

func peopleApplyFailure(err error) (string, string, error) {
	var refusal peopleRefusal
	switch {
	case errors.As(err, &refusal), errors.Is(err, errEmailTaken), errors.Is(err, errKYCNotPending), errors.Is(err, errWrongManager):
		return "conflict", err.Error(), nil
	case errors.Is(err, sql.ErrNoRows), isNotFound(err):
		return "conflict", "HUB không có người này", nil
	default:
		return "", "", err
	}
}

// PostgreSQL and SQLite have separate transactions. Re-read the state on retry and preserve any conflicting HUB edit.
func (s *Server) applyPeopleOp(ctx context.Context, op peopleOp) (string, string, error) {
	tenant, err := uuid.Parse(op.Tenant)
	if err != nil || tenant == uuid.Nil {
		return "conflict", "tenant hỏng", nil
	}
	key, err := uuid.Parse(op.Key)
	if err != nil || key == uuid.Nil {
		return "conflict", "key hỏng", nil
	}
	if !slices.Contains(peopleOpKinds, op.Op) && !isAdminCommand(op.Op) {
		return "conflict", "thao tác lạ", nil
	}
	actor, err := uuid.Parse(op.Actor)
	if err != nil || actor == uuid.Nil {
		return "conflict", "thiếu người sửa", nil
	}
	if isAdminCommand(op.Op) {
		return s.applyAdminCommand(ctx, tenant, key, actor, op) // contracts and eKYC settings (admin_apply_commands.go)
	}
	op.After, err = canonicalPeopleAfter(op)
	if err != nil {
		return "conflict", err.Error(), nil
	}
	// The audit may have committed just before the SQLite receipt failed. In that case the operation
	// already completed, even if someone has subsequently changed the person on HUB.
	requestID := "admin-apply:" + op.ID
	var audited bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM audit_logs WHERE tenant_id=$1 AND action=$2 AND request_id=$3)`,
		tenant, "admin_sync."+op.Op, requestID).Scan(&audited); err != nil {
		return "", "", err
	}
	if audited {
		return "applied", "HUB đã ghi lịch sử", nil
	}
	r, err := s.peopleRequest(ctx, tenant, actor, key, op)
	if err != nil {
		return peopleApplyFailure(err)
	}
	cur, err := s.peopleState(ctx, tenant, op.Op, key)
	if err != nil {
		return peopleApplyFailure(err)
	}
	note := "HUB đã giống"
	if !sameState(cur, op.After) {
		if !sameState(cur, op.Before) {
			return "conflict", "HUB đã đổi khác: giữ HUB", nil
		}
		if err := s.applyPeopleChange(r, tenant, key, op); err != nil {
			return peopleApplyFailure(err)
		}
		now, err := s.peopleState(ctx, tenant, op.Op, key)
		if err != nil {
			return "", "", err
		}
		if !sameState(now, op.After) {
			return "", "", errors.New("HUB chưa nhận đủ thay đổi")
		}
		note = ""
	}
	// A crash can occur after writing the change or its audit but before publishing the SQLite receipt.
	// Record an acknowledgement even for an already-matching state. Replays of this op keep one audit row.
	meta, _ := json.Marshal(map[string]string{"by": "Admin: " + op.ActorName, "admin_user": op.Actor, "op_id": op.ID, "note": note})
	err = s.q.InsertTenantAudit(ctx, dbgen.InsertTenantAuditParams{
		TenantID: tenant, ActorUserID: pgUUID(actor), Action: "admin_sync." + op.Op, Target: op.Key,
		Metadata: string(meta), RequestID: requestID,
	})
	if err != nil {
		return "", "", err
	}
	return "applied", note, nil
}

// applyPeopleChange makes HUB's state of the op equal `after`, through the same code HUB's own screens use.
func (s *Server) applyPeopleChange(r *http.Request, tenant, key uuid.UUID, op peopleOp) error {
	ctx := r.Context()
	switch op.Op {
	case "lock":
		var want lockState
		if err := json.Unmarshal(op.After, &want); err != nil {
			return err
		}
		t, refusal := s.resolveMember(r, key)
		if refusal == nil {
			refusal = s.applyMemberLock(r, t, want.Locked)
		}
		if refusal != nil {
			return peopleRefusalError(refusal)
		}
	case "member":
		var want memberState
		if err := json.Unmarshal(op.After, &want); err != nil {
			return err
		}
		return s.applyMemberState(r, tenant, key, want)
	case "account":
		var want accountState
		if err := json.Unmarshal(op.After, &want); err != nil {
			return err
		}
		acc, _, err := s.lite.Account(ctx, key)
		if err != nil {
			return err
		}
		if want.BankAccountNumber != "" && (acc.BankAccountNumber != want.BankAccountNumber || acc.BankName != want.BankName || acc.BankAccountName != want.BankAccountName) && s.needConsent(ctx, key, consentBank) {
			return refusePeopleChange("cần sự đồng ý xử lý thông tin ngân hàng trên HUB")
		}
		if _, err := s.pool.Exec(ctx, `UPDATE users SET display_name = $1, updated_at = now() WHERE id = $2`, want.DisplayName, key); err != nil {
			return err
		}
		acc.DisplayName, acc.Phone, acc.BankName, acc.BankAccountNumber, acc.BankAccountName = want.DisplayName, want.Phone, want.BankName, want.BankAccountNumber, want.BankAccountName
		if err := s.lite.SaveAccount(ctx, key, acc); err != nil {
			return err
		}
		s.accountToMember(ctx, tenant, key, acc) // as putAccount does
	case "roles":
		var want rolesState
		if err := json.Unmarshal(op.After, &want); err != nil {
			return err
		}
		ids := make([]uuid.UUID, 0, len(want.Roles))
		for _, id := range want.Roles {
			u, err := uuid.Parse(id)
			if err != nil {
				return err
			}
			ids = append(ids, u)
		}
		if refusal := s.replaceMemberRoles(ctx, tenant, key, ids); refusal != nil {
			return peopleRefusalError(refusal)
		}
	case "manager":
		var want managerState
		if err := json.Unmarshal(op.After, &want); err != nil {
			return err
		}
		if want.Manager == "" {
			if !s.can(r, "members.manage") {
				return refusePeopleChange("cần quyền quản lý nhân sự để bỏ quản lý")
			}
			return s.lite.ClearManager(ctx, key)
		}
		roleCode, err := s.lite.readMemberRoleCode(ctx, key)
		if err != nil {
			return err
		}
		m, err := s.checkManager(ctx, tenant, roleCode, want.Manager)
		if errors.Is(err, errWrongManager) {
			return refusePeopleChange("quản lý không phù hợp với vai trò trên HUB")
		}
		if err != nil {
			return err
		}
		return s.lite.SetManager(ctx, tenant, key, m, "admin")
	case "kyc":
		var want kycState
		if err := json.Unmarshal(op.After, &want); err != nil {
			return err
		}
		switch want.Status {
		case "approved", "rejected":
			_, err := s.decideKYC(r, key, want.Status, want.Note) // only a pending identity (its own guard)
			if errors.Is(err, errKYCNotPending) {
				return refusePeopleChange(err.Error())
			}
			return err
		case "requested":
			s.lite.clearKYCExempt(ctx, key) // asking for eKYC ends an exemption (requestKYC)
			_, err := s.askKYCAgain(r, key, want.Note)
			return err
		default:
			return fmt.Errorf("không đổi định danh sang %q", want.Status)
		}
	case "kyc_exempt":
		var want exemptState
		if err := json.Unmarshal(op.After, &want); err != nil {
			return err
		}
		return s.setKYCExempt(ctx, key, want.Exempt, want.Note)
	}
	return nil
}

func peopleRefusalError(refusal *memberRefusal) error {
	if refusal.status >= 500 {
		return errors.New(refusal.msg)
	}
	return refusePeopleChange(refusal.msg)
}

// applyMemberState: the member record's name, email, phone and bank as updatePublisher saves them (and, for a member
// with a login, the display name and account copy updatePublisherAccount keeps in step).
func (s *Server) applyMemberState(r *http.Request, tenant, publisher uuid.UUID, want memberState) error {
	ctx := r.Context()
	row, err := s.q.GetPublisher(ctx, dbgen.GetPublisherParams{ID: publisher, TenantID: tenant})
	if err != nil {
		return err
	}
	if want.Email != row.Email {
		status, msg := s.changeMemberEmail(r, tenant, publisher, row.Email, want.Email)
		if msg != "" {
			if status >= 500 {
				return errors.New(msg)
			}
			return refusePeopleChange(msg)
		}
	}
	if want.Name != row.Name {
		if _, err := s.pool.Exec(ctx, `UPDATE publishers SET name = $1, updated_at = now() WHERE id = $2 AND tenant_id = $3`, want.Name, publisher, tenant); err != nil {
			return err
		}
	}
	profiles, err := s.memberProfiles(ctx, []uuid.UUID{publisher})
	if err != nil {
		return err
	}
	p := profiles[publisher]
	p.Phone, p.BankName, p.BankAccountNumber, p.BankAccountName = want.Phone, want.BankName, want.BankAccountNumber, want.BankAccountName
	if err := s.saveMemberProfile(ctx, publisher, p); err != nil {
		return err
	}
	var user uuid.UUID
	err = s.pool.QueryRow(ctx, `SELECT u.id FROM tenant_users tu JOIN users u ON u.id = tu.user_id WHERE tu.tenant_id = $1 AND u.email = $2`, tenant, want.Email).Scan(&user)
	if isNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := s.pool.Exec(ctx, `UPDATE users SET display_name = $1, updated_at = now() WHERE id = $2`, want.Name, user); err != nil {
		return err
	}
	acc, _, err := s.lite.Account(ctx, user)
	if err != nil {
		return err
	}
	acc.DisplayName = want.Name
	for dst, src := range map[*string]string{&acc.Phone: want.Phone, &acc.BankName: want.BankName, &acc.BankAccountNumber: want.BankAccountNumber, &acc.BankAccountName: want.BankAccountName} {
		if src != "" {
			*dst = src
		}
	}
	return s.lite.SaveAccount(ctx, user, acc)
}
