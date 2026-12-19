package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Resolve the actor and the subject on HUB. Admin supplies their identifiers, while
// HUB decides whether the person may still perform this operation in this tenant.
func (s *Server) peopleRequest(ctx context.Context, tenant, actor, key uuid.UUID, op peopleOp) (*http.Request, error) {
	var membership uuid.UUID
	err := s.pool.QueryRow(ctx, `SELECT tu.id FROM tenant_users tu JOIN users u ON u.id=tu.user_id
		JOIN tenants t ON t.id=tu.tenant_id WHERE tu.tenant_id=$1 AND tu.user_id=$2
		AND tu.status='active' AND u.status='active' AND t.status='active'`, tenant, actor).Scan(&membership)
	if isNotFound(err) {
		return nil, refusePeopleChange("người sửa không còn quyền truy cập HUB")
	}
	if err != nil {
		return nil, err
	}
	ctx = platformhttp.WithUser(platformhttp.WithTenant(ctx, tenant, membership), actor)
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://app.3rdvn.io.vn/admin-apply", nil)
	if err != nil {
		return nil, err
	}
	// Contracts and eKYC settings (admin_apply_commands.go): the right the HUB route asks for.
	switch op.Op {
	case "contract":
		if !s.isUnitAdmin(r) {
			return nil, refusePeopleChange("cần quyền quản trị đơn vị trên HUB để quản lý hợp đồng")
		}
		return r, nil
	case "ekyc_settings", "mail_templates":
		grants, _, err := s.authz(r)
		if err != nil {
			return nil, err
		}
		if !grants["settings.manage"].Allowed {
			return nil, refusePeopleChange("cần quyền quản lý cài đặt trên HUB")
		}
		return r, nil
	case "withdrawal": // payments.manage is checked by the HUB route's own handler (admin_apply_withdrawal.go)
		return r, nil
	case "payout": // payments.manage is checked by importPayoutRows itself (admin_apply_payout.go)
		return r, nil
	case "membership": // the HUB route's own right (campaigns.manage) is checked by its handler (admin_apply_membership.go)
		return r, nil
	case "avatar": // only one's own photo (admin_apply_commands.go; owner, 2026-12-12)
		if actor != key {
			return nil, refusePeopleChange("chỉ được đổi ảnh của mình")
		}
		return r, nil
	case "pricing": // Khoán / Chia hoa hồng (admin_apply_pricing.go; owner, 2026-12-11)
		if err := s.pricingActorCheck(r, tenant, membership, op); err != nil {
			return nil, err
		}
		return r, nil
	}
	var subjectQuery string
	switch op.Op {
	case "lock", "member":
		subjectQuery = `SELECT EXISTS (SELECT 1 FROM platform_users pu JOIN users u ON u.id=pu.user_id WHERE u.email=p.email)
			FROM publishers p WHERE p.tenant_id=$1 AND p.id=$2`
	case "manager", "roles":
		subjectQuery = `SELECT EXISTS (SELECT 1 FROM platform_users pu WHERE pu.user_id=tu.user_id)
			FROM tenant_users tu WHERE tu.tenant_id=$1 AND tu.id=$2`
	case "kyc", "kyc_exempt", "account":
		subjectQuery = `SELECT EXISTS (SELECT 1 FROM platform_users pu WHERE pu.user_id=tu.user_id)
			FROM tenant_users tu WHERE tu.tenant_id=$1 AND tu.user_id=$2`
	default:
		return nil, refusePeopleChange("thao tác lạ")
	}
	var system bool
	err = s.pool.QueryRow(ctx, subjectQuery, tenant, key).Scan(&system)
	if isNotFound(err) {
		return nil, refusePeopleChange("HUB không có người này")
	}
	if err != nil {
		return nil, err
	}
	if system {
		return nil, refusePeopleChange("không thể sửa tài khoản hệ thống từ Admin")
	}
	if op.Op == "account" {
		if actor != key {
			return nil, refusePeopleChange("chỉ được sửa tài khoản của mình")
		}
		return r, nil
	}
	grants, _, err := s.authz(r)
	if err != nil {
		return nil, err
	}
	if op.Op == "roles" {
		if !grants["rbac.manage"].Allowed {
			return nil, refusePeopleChange("cần quyền quản lý phân quyền trên HUB")
		}
		return r, nil
	}
	if !grants["publishers.manage"].Allowed {
		return nil, refusePeopleChange("cần quyền quản lý thành viên trên HUB")
	}
	scope := s.dataScope(r)
	if op.Op == "kyc" || op.Op == "kyc_exempt" {
		if !scope.All {
			return nil, refusePeopleChange("cần quyền xét duyệt định danh trên HUB")
		}
		return r, nil
	}
	lic, err := s.q.GetCurrentLicense(ctx, tenant)
	if isNotFound(err) || (err == nil && !lic.StartsAt.Valid) {
		return nil, refusePeopleChange("đơn vị chưa có giấy phép")
	}
	if err != nil {
		return nil, err
	}
	entitlement, err := s.evaluateLicense(r, lic)
	if err != nil {
		return nil, err
	}
	if !entitlement.Allows("publishers") {
		return nil, refusePeopleChange("giấy phép không gồm quản lý thành viên")
	}
	publisher := key
	if op.Op == "manager" {
		err := s.pool.QueryRow(ctx, `SELECT p.id FROM publishers p JOIN users u ON u.email=p.email
			JOIN tenant_users tu ON tu.user_id=u.id AND tu.tenant_id=p.tenant_id
			WHERE p.tenant_id=$1 AND tu.id=$2`, tenant, key).Scan(&publisher)
		if isNotFound(err) {
			return nil, refusePeopleChange("HUB không có thành viên này")
		}
		if err != nil {
			return nil, err
		}
	}
	if !scope.Publisher(publisher) {
		return nil, refusePeopleChange("thành viên ngoài phạm vi quản lý")
	}
	return r, nil
}

// A bundle carries complete states as emitted by peopleState. Reject missing,
// extra or null fields before writing any part of the change.
func canonicalPeopleAfter(op peopleOp) (json.RawMessage, error) {
	var state any
	switch op.Op {
	case "member":
		state = &memberState{}
	case "account":
		state = &accountState{}
	case "roles":
		state = &rolesState{}
	case "manager":
		state = &managerState{}
	case "kyc":
		state = &kycState{}
	case "kyc_exempt":
		state = &exemptState{}
	case "lock":
		state = &lockState{}
	default:
		return nil, refusePeopleChange("thao tác lạ")
	}
	if err := json.Unmarshal(op.After, state); err != nil {
		return nil, refusePeopleChange("dữ liệu thay đổi không hợp lệ")
	}
	raw, err := json.Marshal(state)
	if err != nil || !sameState(raw, op.After) {
		return nil, refusePeopleChange("trạng thái người dùng thiếu hoặc sai trường")
	}
	switch st := state.(type) {
	case *memberState:
		st.Name = strings.TrimSpace(st.Name)
		email, ok := validSignupEmail(st.Email)
		if st.Name == "" || !ok {
			return nil, refusePeopleChange("tên hoặc email không hợp lệ")
		}
		st.Email = email
		p := memberProfile{Phone: st.Phone, BankName: st.BankName, BankAccountName: st.BankAccountName, BankAccountNumber: st.BankAccountNumber}
		p.normalize()
		if msg := p.invalid(); msg != "" {
			return nil, refusePeopleChange(msg)
		}
		st.Phone, st.BankName, st.BankAccountName, st.BankAccountNumber = p.Phone, p.BankName, p.BankAccountName, p.BankAccountNumber
		if st.BankAccountNumber != "" && !bankNumberPattern.MatchString(st.BankAccountNumber) {
			return nil, refusePeopleChange("số tài khoản chỉ gồm 6 đến 20 chữ số")
		}
	case *accountState:
		st.DisplayName = strings.TrimSpace(st.DisplayName)
		st.Phone = strings.TrimSpace(st.Phone)
		st.BankName = strings.TrimSpace(st.BankName)
		st.BankAccountName = strings.TrimSpace(st.BankAccountName)
		st.BankAccountNumber = strings.TrimSpace(st.BankAccountNumber)
		if st.DisplayName == "" {
			return nil, refusePeopleChange("cần tên hiển thị")
		}
		if st.BankAccountNumber != "" && !bankNumberPattern.MatchString(st.BankAccountNumber) {
			return nil, refusePeopleChange("số tài khoản chỉ gồm 6 đến 20 chữ số")
		}
	case *rolesState:
		if st.Roles == nil || len(st.Roles) > 1 {
			return nil, refusePeopleChange("chỉ được chọn tối đa một vai trò")
		}
		for _, id := range st.Roles {
			if _, err := uuid.Parse(id); err != nil {
				return nil, refusePeopleChange("mã vai trò không hợp lệ")
			}
		}
	case *managerState:
		if st.Manager != "" {
			if _, err := uuid.Parse(st.Manager); err != nil {
				return nil, refusePeopleChange("mã quản lý không hợp lệ")
			}
		}
	case *kycState:
		st.Note = strings.TrimSpace(st.Note)
		if (st.Status != "approved" && st.Status != "rejected" && st.Status != "requested") || (st.Status == "rejected" && st.Note == "") || len(st.Note) > 500 {
			return nil, refusePeopleChange("quyết định hoặc ghi chú định danh không hợp lệ")
		}
	case *exemptState:
		st.Note = strings.TrimSpace(st.Note)
		if len(st.Note) > 500 || (!st.Exempt && st.Note != "") {
			return nil, refusePeopleChange("ghi chú miễn định danh không hợp lệ")
		}
	}
	return json.Marshal(state)
}
