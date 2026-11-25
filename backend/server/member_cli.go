package server

import (
	"context"
	cryptoRand "crypto/rand"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/3rdvn/affiliate-saas/backend/internal/auth"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// setMemberCodeByEmail gives the login of a member record its old employee code.
func (s *Server) setMemberCodeByEmail(ctx context.Context, tenant uuid.UUID, email, code string) error {
	var member uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT tu.id FROM tenant_users tu JOIN users u ON u.id = tu.user_id WHERE tu.tenant_id = $1 AND lower(u.email) = lower($2)`, tenant, email).Scan(&member); err != nil {
		return err
	}
	return s.lite.setMemberCode(ctx, tenant, member, code)
}

// MemberInput: one member created from the command line (bin/api member-create), for operators on the server
// moving people from the old system with their employee code.
type MemberInput struct {
	Tenant, Name, Email, Phone, Code, Role string
	ManagerCode                            string // direct manager by their employee code (TeamLead, or the AM)
	Welcome                                bool   // mail "Tài khoản đã được khởi tạo" with the sign-in name and a first password
}

// CreateMember makes the member record, the login with its role and the old employee code — the same steps as
// Thành viên → Thêm thành viên. The member waits for identity (định danh) like any newcomer: the record stays
// "pending" until their eKYC is approved. It refuses an email or code already in use.
func (s *Server) CreateMember(ctx context.Context, in MemberInput) (string, error) {
	var tenant uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT id FROM tenants WHERE slug = $1`, in.Tenant).Scan(&tenant); err != nil {
		return "", fmt.Errorf("unit %q not found", in.Tenant)
	}
	email := strings.ToLower(strings.TrimSpace(in.Email))
	name := strings.TrimSpace(in.Name)
	if name == "" || !strings.Contains(email, "@") {
		return "", errors.New("name and email are required")
	}
	code, err := normalMemberCode(in.Code)
	if err != nil {
		return "", err
	}
	if err := s.lite.ensureFixedRoles(ctx, tenant); err != nil {
		return "", err
	}
	if s.lite.memberCodeTaken(ctx, tenant, code, uuid.Nil) {
		return "", fmt.Errorf("employee code %s is already used", code)
	}
	var exists int
	_ = s.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM users WHERE lower(email) = $1) + (SELECT count(*) FROM publishers WHERE tenant_id = $2 AND lower(email) = $1)`, email, tenant).Scan(&exists)
	if exists > 0 {
		return "", errors.New("email already has an account or member record")
	}
	role := in.Role
	if role == "" {
		role = "publisher"
	}
	var roleID string
	if err := s.lite.db.QueryRowContext(ctx, `SELECT id FROM roles WHERE tenant_id = ? AND code = ?`, tenant.String(), role).Scan(&roleID); err != nil {
		return "", fmt.Errorf("role %q not found", role)
	}
	manager := ""
	if mc := strings.ToUpper(strings.TrimSpace(in.ManagerCode)); mc != "" {
		if err := s.lite.db.QueryRowContext(ctx, `SELECT tenant_user_id FROM member_number WHERE tenant_id = ? AND upper(rd) = ?`, tenant.String(), mc).Scan(&manager); err != nil {
			return "", fmt.Errorf("manager %s has no account", mc)
		}
	}
	profile := memberProfile{Phone: strings.TrimSpace(in.Phone)}
	profile.normalize()
	if msg := profile.invalid(); msg != "" {
		return "", errors.New(msg)
	}
	row, err := s.q.CreatePublisher(ctx, dbgen.CreatePublisherParams{TenantID: tenant, Name: name, Email: email, Status: "pending"})
	if err != nil {
		return "", err
	}
	if err := s.saveMemberProfile(ctx, row.ID, profile); err != nil {
		return "", err
	}
	// With Welcome the person gets their sign-in name and a first password by mail; without it the password is
	// random and unknown, and they use "Quên mật khẩu".
	password, err := firstPassword()
	if err != nil {
		return "", err
	}
	if !in.Welcome {
		password = uuid.NewString() + uuid.NewString()
	}
	if _, err := s.createPublisherAccount(ctx, tenant, name, email, password, uuid.MustParse(roleID), manager, profile); err != nil {
		return "", err
	}
	if err := s.setMemberCodeByEmail(ctx, tenant, email, code); err != nil {
		return "", err
	}
	_ = s.q.InsertTenantAudit(ctx, dbgen.InsertTenantAuditParams{TenantID: tenant, Action: "member.create", Target: row.ID.String(), Metadata: `{"source":"cli","code":"` + code + `"}`})
	s.assignByMemberCode(ctx, tenant) // their earlier orders (FE leads …) come to them now
	s.notifyMemberCreated(ctx, tenant, email, name, uuid.MustParse(roleID))
	if in.Welcome {
		if err := s.sendWelcome(ctx, email, name, code, password, true); err != nil {
			return row.ID.String(), fmt.Errorf("member created, but the welcome mail failed: %w", err)
		}
	}
	return row.ID.String(), nil
}

// firstPassword: a readable first password for the welcome mail (no look-alike characters).
func firstPassword() (string, error) {
	const letters = "abcdefghjkmnpqrstuvwxyzABCDEFGHJKMNPQRSTUVWXYZ23456789"
	b := make([]byte, 10)
	if _, err := cryptoRand.Read(b); err != nil {
		return "", err
	}
	for i := range b {
		b[i] = letters[int(b[i])%len(letters)]
	}
	return string(b), nil
}

// sendWelcome mails a member moved from the old system their sign-in name and first password. wait sends it
// before returning (command line); otherwise it goes in the background like the other mails.
func (s *Server) sendWelcome(ctx context.Context, email, name, code, password string, wait bool) error {
	public, mailCfg, open := s.resetOpen(ctx)
	if !open {
		return errors.New("mail is not set up")
	}
	vars := map[string]string{"thuong_hieu": s.loadAppearance(ctx).ProductName, "ten": name, "email": email, "ma_nv": code, "mat_khau": password}
	msg := renderMail(s.mailTemplates(ctx)["welcome"], s.mailFrame(ctx), email, public+"/auth/login", vars)
	if !wait {
		s.sendKind("welcome", mailCfg, msg)
		return nil
	}
	return sendMail(ctx, s.smtpFor(ctx, "welcome", mailCfg), msg)
}

// WelcomeMember gives an existing member a new first password and mails the welcome (bin/api member-welcome).
func (s *Server) WelcomeMember(ctx context.Context, tenantSlug, email string) error {
	var tenant uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT id FROM tenants WHERE slug = $1`, tenantSlug).Scan(&tenant); err != nil {
		return fmt.Errorf("unit %q not found", tenantSlug)
	}
	var user, member uuid.UUID
	var name string
	if err := s.pool.QueryRow(ctx, `SELECT u.id, tu.id, u.display_name FROM users u JOIN tenant_users tu ON tu.user_id = u.id AND tu.tenant_id = $1 WHERE lower(u.email) = lower($2)`, tenant, email).Scan(&user, &member, &name); err != nil {
		return errors.New("no login with this email in the unit")
	}
	var code string
	_ = s.lite.db.QueryRowContext(ctx, `SELECT rd FROM member_number WHERE tenant_user_id = ?`, member.String()).Scan(&code)
	password, err := firstPassword()
	if err != nil {
		return err
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	if _, err := s.pool.Exec(ctx, `UPDATE users SET password_hash = $1, updated_at = now() WHERE id = $2`, hash, user); err != nil {
		return err
	}
	return s.sendWelcome(ctx, strings.ToLower(email), name, code, password, true)
}

// AnnounceMember sends the managers the "Tài khoản mới được tạo" notice for an existing account.
func (s *Server) AnnounceMember(ctx context.Context, tenantSlug, email string) error {
	var tenant uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT id FROM tenants WHERE slug = $1`, tenantSlug).Scan(&tenant); err != nil {
		return fmt.Errorf("unit %q not found", tenantSlug)
	}
	var member uuid.UUID
	var name string
	if err := s.pool.QueryRow(ctx, `SELECT tu.id, u.display_name FROM tenant_users tu JOIN users u ON u.id = tu.user_id WHERE tu.tenant_id = $1 AND lower(u.email) = lower($2)`, tenant, email).Scan(&member, &name); err != nil {
		return fmt.Errorf("no account %q", email)
	}
	var role string
	_ = s.lite.db.QueryRowContext(ctx, `SELECT role_id FROM user_roles WHERE tenant_user_id = ?`, member.String()).Scan(&role)
	roleID, _ := uuid.Parse(role)
	s.notifyMemberCreated(ctx, tenant, email, name, roleID)
	return nil
}

// SetMemberCode gives an existing account an employee code and assigns the orders that carry it.
func (s *Server) SetMemberCode(ctx context.Context, tenantSlug, email, code string) error {
	var tenant uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT id FROM tenants WHERE slug = $1`, tenantSlug).Scan(&tenant); err != nil {
		return fmt.Errorf("unit %q not found", tenantSlug)
	}
	if err := s.setMemberCodeByEmail(ctx, tenant, strings.ToLower(strings.TrimSpace(email)), code); err != nil {
		return err
	}
	s.assignByMemberCode(ctx, tenant)
	return nil
}

// WithdrawFor makes a withdrawal request for a member the way they would from Ví (bin/api withdraw-for), for an admin
// acting for them (owner, 2026-11-25: "admin thay thế user tạo lệnh rút luôn dùm t"): the same checks (định danh,
// ngân hàng, hợp đồng, số dư, mức tối thiểu) and Thuế TNCN; the request waits on Duyệt rút tiền like any other.
// amount 0 = the whole withdrawable balance. dry only reports.
func (s *Server) WithdrawFor(ctx context.Context, tenantSlug, code string, amount int64, dry bool) (string, error) {
	var tenant uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT id FROM tenants WHERE slug = $1`, tenantSlug).Scan(&tenant); err != nil {
		return "", fmt.Errorf("unit %q: %w", tenantSlug, err)
	}
	numbers, err := s.lite.MemberNumbers(ctx, tenant)
	if err != nil {
		return "", err
	}
	var member uuid.UUID
	for id, n := range numbers {
		if strings.EqualFold(n.RD, code) {
			member = id
		}
	}
	if member == uuid.Nil {
		return "", fmt.Errorf("no member with code %s", code)
	}
	var pub uuid.UUID
	var name string
	if err := s.pool.QueryRow(ctx, `SELECT p.id, p.name FROM tenant_users tu JOIN users u ON u.id = tu.user_id
JOIN publishers p ON p.tenant_id = tu.tenant_id AND lower(p.email) = lower(u.email) WHERE tu.id = $1 AND tu.tenant_id = $2`, member, tenant).Scan(&pub, &name); err != nil {
		return "", fmt.Errorf("%s has no member record: %w", code, err)
	}
	bal, err := walletBalanceOf(ctx, s.pool, tenant, pub)
	if err != nil {
		return "", err
	}
	if amount == 0 {
		amount = bal.Available
	}
	if held, err := s.contractHoldsWithdraw(ctx, tenant, pub); err != nil {
		return "", err
	} else if held {
		return "", fmt.Errorf("%s %s: chưa ký hợp đồng dịch vụ", code, name)
	}
	if dry {
		bank := s.walletBankOf(ctx, tenant, pub)
		return fmt.Sprintf("%s %s: rút được %s, sẽ rút %s · %s · định danh %v", code, name, vnd(bal.Available), vnd(amount), bank.label(), bank.KYCDone), nil
	}
	id, bank, err := s.withdraw(ctx, tenant, pub, amount)
	var refusal withdrawRefusal
	if errors.As(err, &refusal) {
		return "", fmt.Errorf("%s %s: %s", code, name, refusal.msg)
	}
	if err != nil {
		return "", err
	}
	_ = s.q.InsertTenantAudit(ctx, dbgen.InsertTenantAuditParams{TenantID: tenant, Action: "wallet.withdraw_for", Target: pub.String(),
		Metadata: fmt.Sprintf(`{"withdrawal":%q,"amount":%d,"code":%q}`, id, amount, code)})
	s.notifyManagers(tenant, "mgr_withdraw_request", map[string]string{"ten": name, "so_tien": vnd(amount), "ngan_hang": bank.label(), "link": s.publicBase(ctx) + "/payment/payouts"})
	return fmt.Sprintf("%s %s: lệnh rút %s (%s) chờ duyệt · %s", code, name, vnd(amount), id, bank.label()), nil
}
