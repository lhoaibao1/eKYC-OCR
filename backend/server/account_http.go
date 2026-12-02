package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/3rdvn/affiliate-saas/backend/internal/auth"
	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

type accountProfile struct {
	DisplayName       string `json:"display_name"`
	Phone             string `json:"phone"`
	BankName          string `json:"bank_name"`
	BankAccountNumber string `json:"bank_account_number"`
	BankAccountName   string `json:"bank_account_name"`
	IDNumber          string `json:"id_number"`
	DateOfBirth       string `json:"date_of_birth"`
	IDIssueDate       string `json:"id_issue_date"`
	IDIssuePlace      string `json:"id_issue_place"`
	Address           string `json:"address"`
	TaxCode           string `json:"tax_code"`
	ContractSigned    bool   `json:"contract_signed"`
	ContractNote      string `json:"contract_note"`
}

func (s *Server) getAccount(w http.ResponseWriter, r *http.Request) {
	uid, _ := platformhttp.UserID(r.Context())
	user, err := s.q.GetUserByID(r.Context(), uid)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	profile, prefix, err := s.lite.Account(r.Context(), uid)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if profile.DisplayName == "" {
		profile.DisplayName = user.DisplayName
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{
		"email":               user.Email,
		"display_name":        profile.DisplayName,
		"phone":               profile.Phone,
		"bank_name":           profile.BankName,
		"bank_account_number": profile.BankAccountNumber,
		"bank_account_name":   profile.BankAccountName,
		"id_number":           profile.IDNumber,
		"date_of_birth":       profile.DateOfBirth,
		"id_issue_date":       profile.IDIssueDate,
		"id_issue_place":      profile.IDIssuePlace,
		"address":             profile.Address,
		"tax_code":            profile.TaxCode,
		"contract_signed":     profile.ContractSigned,
		"contract_note":       profile.ContractNote,
		"api_key_prefix":      prefix,
		"has_password":        !s.passwordUnknown(r.Context(), uid),
		"consent_bank_needed": s.needConsent(r.Context(), uid, consentBank),
	})
}

func (s *Server) putAccount(w http.ResponseWriter, r *http.Request) {
	uid, _ := platformhttp.UserID(r.Context())
	var in struct {
		accountProfile
		ConsentBank bool `json:"consent_bank"` // the unticked box next to the bank account (consent.go)
	}
	if err := platformhttp.Decode(r, &in); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	body := in.accountProfile
	body.DisplayName = strings.TrimSpace(body.DisplayName)
	body.Phone = strings.TrimSpace(body.Phone)
	body.BankName = strings.TrimSpace(body.BankName)
	body.BankAccountNumber = strings.TrimSpace(body.BankAccountNumber)
	body.BankAccountName = strings.TrimSpace(body.BankAccountName)
	body.IDNumber = strings.TrimSpace(body.IDNumber)
	body.DateOfBirth = strings.TrimSpace(body.DateOfBirth)
	body.IDIssueDate = strings.TrimSpace(body.IDIssueDate)
	body.IDIssuePlace = strings.TrimSpace(body.IDIssuePlace)
	body.Address = strings.TrimSpace(body.Address)
	body.TaxCode = strings.TrimSpace(body.TaxCode)
	body.ContractNote = strings.TrimSpace(body.ContractNote)
	if body.DisplayName == "" {
		badRequest(w, r, "cần tên hiển thị")
		return
	}
	if body.DateOfBirth != "" {
		if _, err := time.Parse("2006-01-02", body.DateOfBirth); err != nil {
			badRequest(w, r, "ngày sinh không hợp lệ")
			return
		}
	}
	if body.IDIssueDate != "" {
		if _, err := time.Parse("2006-01-02", body.IDIssueDate); err != nil {
			badRequest(w, r, "ngày cấp không hợp lệ")
			return
		}
	}
	if body.IDNumber != "" && !cccdPattern.MatchString(body.IDNumber) {
		badRequest(w, r, "CCCD phải là 12 số, hoặc CMND 9 số")
		return
	}
	if body.TaxCode != "" && !taxPattern.MatchString(body.TaxCode) {
		badRequest(w, r, "mã số thuế phải là 10, 12 (số CCCD) hoặc 13 số")
		return
	}
	if body.BankAccountNumber != "" && !bankNumberPattern.MatchString(body.BankAccountNumber) {
		badRequest(w, r, "số tài khoản chỉ gồm 6 đến 20 chữ số")
		return
	}
	if body.ContractSigned && (body.IDNumber == "" || body.Address == "" || body.Phone == "") {
		badRequest(w, r, "cần số điện thoại, CCCD và địa chỉ trước khi xác nhận hợp đồng")
		return
	}
	// Bank details are sensitive data: new or changed ones need the person's own consent (consent.go).
	if cur, _, err := s.lite.Account(r.Context(), uid); err == nil && body.BankAccountNumber != "" &&
		(cur.BankAccountNumber != body.BankAccountNumber || cur.BankName != body.BankName || cur.BankAccountName != body.BankAccountName) &&
		s.needConsent(r.Context(), uid, consentBank) {
		if !in.ConsentBank {
			badRequest(w, r, "Vui lòng đánh dấu đồng ý cho xử lý thông tin tài khoản ngân hàng (dữ liệu cá nhân nhạy cảm) trước khi lưu")
			return
		}
		if err := s.recordConsent(r, uid, consentBank, "khai_ngan_hang"); err != nil {
			writeInternal(w, r, err)
			return
		}
	}
	// Identity comes from eKYC: once sent, the person cannot change it here.
	if k, _, err := s.lite.KYC(r.Context(), uid); err == nil && (k.Status == "pending" || k.Status == "approved") {
		if cur, _, err := s.lite.Account(r.Context(), uid); err == nil {
			body.IDNumber, body.DateOfBirth, body.IDIssueDate, body.IDIssuePlace, body.Address = cur.IDNumber, cur.DateOfBirth, cur.IDIssueDate, cur.IDIssuePlace, cur.Address
		}
	}
	if _, err := s.pool.Exec(r.Context(), `UPDATE users SET display_name = $1, updated_at = now() WHERE id = $2`, body.DisplayName, uid); err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := s.lite.SaveAccount(r.Context(), uid, body); err != nil {
		writeInternal(w, r, err)
		return
	}
	tenant, _ := platformhttp.TenantID(r.Context())
	s.accountToMember(r.Context(), tenant, uid, body)
	s.getAccount(w, r)
}

func (s *Server) changeOwnPassword(w http.ResponseWriter, r *http.Request) {
	uid, _ := platformhttp.UserID(r.Context())
	var body struct {
		Current string `json:"current_password"`
		Next    string `json:"new_password"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	user, err := s.q.GetUserByID(r.Context(), uid)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	// An account made by signing up with Google / Microsoft / Zalo has a random password nobody knows: it sets one
	// without the current password (owner, 2026-10-07). Every other account confirms the current one.
	// Review 2026-11-02: no limit on guessing the current password with a stolen session.
	if !signupLimiter.allow("pwchange:"+uid.String(), 10, 15*time.Minute) {
		tooMany(w, r)
		return
	}
	unknown := s.passwordUnknown(r.Context(), uid)
	if !unknown && auth.VerifyPassword(user.PasswordHash, body.Current) != nil {
		platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "mật khẩu hiện tại không đúng")
		return
	}
	hash, err := auth.HashPassword(body.Next)
	if err != nil {
		badRequest(w, r, "mật khẩu mới phải từ 8 ký tự")
		return
	}
	if _, err := s.pool.Exec(r.Context(), `UPDATE users SET password_hash = $1, updated_at = now() WHERE id = $2`, hash, uid); err != nil {
		writeInternal(w, r, err)
		return
	}
	// Review 2026-11-02: every other device is signed out when the password changes (the reset flow already did this);
	// this browser keeps its session.
	var keep []byte
	if c, err := r.Cookie(sessionCookie); err == nil {
		keep = hashToken(c.Value)
	}
	if _, err := s.pool.Exec(r.Context(), `UPDATE sessions SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL AND token_hash IS DISTINCT FROM $2`, uid, keep); err != nil {
		s.log.Warn("revoke other sessions", "err", err)
	}
	action := "auth.password_change"
	if unknown {
		action = "auth.password_set"
	}
	_ = s.q.InsertPlatformAudit(r.Context(), dbgen.InsertPlatformAuditParams{
		ActorUserID: pgUUID(uid), Action: action, Target: user.Email, Metadata: "{}", RequestID: platformhttp.RequestID(r.Context()),
	})
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"ok": true})
}

// passwordUnknown: the account was made by signing up with a provider (its password is random) and no password has
// been set, changed or reset since.
func (s *Server) passwordUnknown(ctx context.Context, uid uuid.UUID) bool {
	var unknown bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (
  SELECT 1 FROM audit_logs a WHERE a.actor_user_id = $1 AND a.action LIKE 'member.signup.%'
    AND NOT EXISTS (SELECT 1 FROM platform_audit_logs p WHERE p.actor_user_id = $1
      AND p.action IN ('auth.password_reset', 'auth.password_change', 'auth.password_set') AND p.created_at >= a.created_at))`, uid).Scan(&unknown)
	return err == nil && unknown
}

func (s *Server) rotateOwnAPIKey(w http.ResponseWriter, r *http.Request) {
	uid, _ := platformhttp.UserID(r.Context())
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		writeInternal(w, r, err)
		return
	}
	token := "3rd_" + hex.EncodeToString(raw)
	sum := sha256.Sum256([]byte(token))
	prefix := token[:12]
	if err := s.lite.SaveAPIKey(r.Context(), uid, prefix, hex.EncodeToString(sum[:])); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"prefix": prefix, "token": token})
}

func (s *Server) revokeOwnAPIKey(w http.ResponseWriter, r *http.Request) {
	uid, _ := platformhttp.UserID(r.Context())
	if err := s.lite.DeleteAPIKey(r.Context(), uid); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) searchHub(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len([]rune(q)) < 2 {
		platformhttp.WriteData(w, http.StatusOK, []any{})
		return
	}
	if len(q) > 80 {
		q = q[:80]
	}
	q = strings.NewReplacer("%", "", "_", "").Replace(q)
	tenantID, _ := platformhttp.TenantID(r.Context())
	like := "%" + q + "%"
	rows, err := s.pool.Query(r.Context(), `
SELECT kind, id, label FROM (
  SELECT 'campaign' AS kind, id::text, name AS label FROM campaigns WHERE tenant_id = $1 AND name ILIKE $2 AND (NOT hub_hidden OR $3)
  UNION ALL
  SELECT 'publisher', id::text, name FROM publishers WHERE tenant_id = $1 AND (name ILIKE $2 OR email ILIKE $2)
  UNION ALL
  SELECT 'advertiser', id::text, name FROM advertisers WHERE tenant_id = $1 AND name ILIKE $2
) s
ORDER BY label
LIMIT 12`, tenantID, like, s.seesHiddenCampaigns(r)) // $3: hidden-from-HUB campaigns (owner, 2026-12-02)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer rows.Close()
	// Only what the person may open anyway: campaigns with campaigns.read, members in their scope with
	// publishers.read, advertisers with advertisers.read.
	scope := s.dataScope(r)
	allowed := map[string]bool{"campaign": s.can(r, "campaigns.read"), "publisher": s.can(r, "publishers.read"), "advertiser": s.can(r, "advertisers.read")}
	out := make([]map[string]string, 0)
	for rows.Next() {
		var kind, id, label string
		if err := rows.Scan(&kind, &id, &label); err != nil {
			writeInternal(w, r, err)
			return
		}
		if !allowed[kind] {
			continue
		}
		if kind == "publisher" {
			if pid, err := uuid.Parse(id); err != nil || !scope.Publisher(pid) {
				continue
			}
		}
		href := "/campaigns"
		switch kind {
		case "publisher":
			href = "/user_manager/members"
		case "advertiser":
			href = "/partner/advertisers"
		}
		out = append(out, map[string]string{"kind": kind, "id": id, "label": label, "href": href})
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) listPermissionKeys(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "rbac.manage") && !s.can(r, "members.read") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	keys, err := s.lite.PermissionKeys(r.Context())
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, keys)
}

var bankNumberPattern = regexp.MustCompile(`^[0-9]{6,20}$`)

// accountToMember copies what a person fills in about themselves (phone, bank, tax code, and identity when typed
// by hand) onto their member record,
// which is what admins see and what payouts use. Empty fields leave the record's value alone.
func (s *Server) accountToMember(ctx context.Context, tenant, uid uuid.UUID, a accountProfile) {
	var publisher uuid.UUID
	if s.pool.QueryRow(ctx, `SELECT p.id FROM publishers p JOIN users u ON u.email = p.email WHERE p.tenant_id = $1 AND u.id = $2`, tenant, uid).Scan(&publisher) != nil {
		return
	}
	profiles, err := s.memberProfiles(ctx, []uuid.UUID{publisher})
	if err != nil {
		return
	}
	p := profiles[publisher]
	for dst, src := range map[*string]string{&p.Phone: a.Phone, &p.BankName: a.BankName, &p.BankAccountNumber: a.BankAccountNumber, &p.BankAccountName: a.BankAccountName, &p.TaxCode: a.TaxCode,
		&p.IDNumber: a.IDNumber, &p.DateOfBirth: a.DateOfBirth, &p.IDIssueDate: a.IDIssueDate, &p.IDIssuePlace: a.IDIssuePlace, &p.Address: a.Address} {
		if src != "" {
			*dst = src
		}
	}
	_ = s.saveMemberProfile(ctx, publisher, p)
}

// identityRequired: with eKYC switched off, people type their identity details instead; until they have, that
// comes before anything else.
func (s *Server) identityRequired(r *http.Request) bool {
	uid, ok := platformhttp.UserID(r.Context())
	tenant, _ := platformhttp.TenantID(r.Context())
	if !ok || s.dataScope(r).All || s.ekycEnabled(r.Context(), tenant) || s.lite.kycExempt(r.Context(), uid) {
		return false
	}
	a, _, err := s.lite.Account(r.Context(), uid)
	return err == nil && (a.IDNumber == "" || a.DateOfBirth == "" || a.Address == "")
}

// paymentRequired: after the identity (eKYC, or typed in when eKYC is off) comes the bank account and personal
// tax code, before using the app.
func (s *Server) paymentRequired(r *http.Request) bool {
	uid, ok := platformhttp.UserID(r.Context())
	tenant, _ := platformhttp.TenantID(r.Context())
	if !ok || s.dataScope(r).All || s.lite.kycExempt(r.Context(), uid) {
		return false
	}
	a, _, err := s.lite.Account(r.Context(), uid)
	if err != nil {
		return false
	}
	if s.ekycEnabled(r.Context(), tenant) {
		k, _, err := s.lite.KYC(r.Context(), uid)
		if err != nil || (k.Status != "pending" && k.Status != "approved") {
			return false
		}
	} else if a.IDNumber == "" {
		return false
	}
	return a.BankAccountNumber == "" || a.TaxCode == ""
}
