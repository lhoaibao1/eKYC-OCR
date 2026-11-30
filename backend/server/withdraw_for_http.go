package server

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Rút tiền hộ (owner, 2026-11-30: "Thêm cái nút admin tự bấm rút tiền hộ user như bữa t bảo"): the button form of
// bin/api withdraw-for (2026-11-25, "admin thay thế user tạo lệnh rút luôn dùm t"). The person who manages payments
// makes a member's withdrawal request with the member's own rules — định danh, ngân hàng, hợp đồng, số dư, mức tối
// thiểu, Thuế TNCN (s.withdraw) — and it waits on Duyệt rút tiền like any other request.
//
//	GET  /withdrawals/for/{publisher} — what the dialog shows before the click
//	POST /withdrawals/for/{publisher} {amount} — the request (amount 0 = the whole withdrawable balance)

const withdrawForItem = "rut_tien_ho"

type withdrawForView struct {
	Publisher    uuid.UUID  `json:"publisher_id"`
	Name         string     `json:"name"`
	Available    int64      `json:"available"`
	Held         int64      `json:"held"`
	NextRelease  *string    `json:"next_release"`
	Bank         walletBank `json:"bank"`
	ContractHeld bool       `json:"contract_held"`
	MinAmount    int64      `json:"min_amount"`
	Blocked      string     `json:"blocked"` // why no request can be made now; "" = it can
}

// withdrawForTarget: the member record, in the caller's reach, with payments.manage.
func (s *Server) withdrawForTarget(w http.ResponseWriter, r *http.Request) (uuid.UUID, uuid.UUID, string, bool) {
	if !s.featureGate(w, r, withdrawForItem) || !s.allow(w, r, "payments", "payments.manage") {
		return uuid.Nil, uuid.Nil, "", false
	}
	pub, ok := pathID(w, r, "publisher")
	if !ok {
		return uuid.Nil, uuid.Nil, "", false
	}
	tenant := s.tenantOf(r)
	var name string
	if err := s.pool.QueryRow(r.Context(), `SELECT name FROM publishers WHERE id = $1 AND tenant_id = $2`, pub, tenant).Scan(&name); err != nil || !s.dataScope(r).Publisher(pub) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "không tìm thấy thành viên")
		return uuid.Nil, uuid.Nil, "", false
	}
	return tenant, pub, name, true
}

func (s *Server) withdrawForPreview(w http.ResponseWriter, r *http.Request) {
	tenant, pub, name, ok := s.withdrawForTarget(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	bal, err := walletBalanceOf(ctx, s.pool, tenant, pub)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	held, err := s.contractHoldsWithdraw(ctx, tenant, pub)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	v := withdrawForView{Publisher: pub, Name: name, Available: bal.Available, Held: bal.Held, Bank: s.walletBankOf(ctx, tenant, pub),
		ContractHeld: held, MinAmount: s.payoutSettings(ctx, tenant).MinAmount}
	if bal.NextRelease != nil {
		d := bal.NextRelease.In(vnLocation()).Format("02/01/2006")
		v.NextRelease = &d
	}
	switch {
	case !v.Bank.KYCDone:
		v.Blocked = "Thành viên chưa hoàn tất định danh"
	case !v.Bank.Ready:
		v.Blocked = "Thành viên chưa nhập đủ ngân hàng, số tài khoản và chủ tài khoản"
	case held:
		v.Blocked = "Thành viên chưa ký hợp đồng dịch vụ"
	case v.Available <= 0:
		v.Blocked = "Thành viên chưa có số dư được rút"
	case v.MinAmount > 0 && v.Available < v.MinAmount:
		v.Blocked = "Số dư được rút thấp hơn mức tối thiểu " + vnd(v.MinAmount)
	}
	platformhttp.WriteData(w, http.StatusOK, v)
}

func (s *Server) withdrawForHTTP(w http.ResponseWriter, r *http.Request) {
	tenant, pub, name, ok := s.withdrawForTarget(w, r)
	if !ok {
		return
	}
	var body struct {
		Amount int64 `json:"amount"`
	}
	if err := platformhttp.Decode(r, &body); err != nil || body.Amount < 0 {
		badRequest(w, r, "số tiền không hợp lệ")
		return
	}
	ctx := r.Context()
	if held, err := s.contractHoldsWithdraw(ctx, tenant, pub); err != nil {
		writeInternal(w, r, err)
		return
	} else if held {
		platformhttp.WriteError(w, r, http.StatusUnprocessableEntity, "contract_unsigned", "Thành viên chưa ký hợp đồng dịch vụ nên chưa rút được.")
		return
	}
	amount := body.Amount
	if amount == 0 {
		bal, err := walletBalanceOf(ctx, s.pool, tenant, pub)
		if err != nil {
			writeInternal(w, r, err)
			return
		}
		amount = bal.Available
	}
	id, bank, err := s.withdraw(ctx, tenant, pub, amount)
	var refusal withdrawRefusal
	if errors.As(err, &refusal) {
		// The member's wording ("Bạn cần …") read by the admin acting for them.
		msg := strings.Replace(refusal.msg, "Bạn cần", "Thành viên cần", 1)
		platformhttp.WriteError(w, r, http.StatusUnprocessableEntity, "refused", msg)
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	actor, _ := platformhttp.UserID(ctx)
	_ = s.q.InsertTenantAudit(ctx, dbgen.InsertTenantAuditParams{TenantID: tenant, Action: "wallet.withdraw_for", Target: pub.String(),
		Metadata: fmt.Sprintf(`{"withdrawal":%q,"amount":%d,"by":%q,"via":"admin"}`, id, amount, actor)})
	s.notifyManagers(tenant, "mgr_withdraw_request", map[string]string{"ten": name, "so_tien": vnd(amount), "ngan_hang": bank.label(), "link": s.publicBase(ctx) + "/payment/payouts"})
	var tax int64
	_ = s.pool.QueryRow(ctx, `SELECT tax FROM withdrawals WHERE id = $1`, id).Scan(&tax)
	platformhttp.WriteData(w, http.StatusCreated, map[string]any{"id": id, "amount": amount, "tax": tax, "net": amount - tax, "bank": bank.label(), "name": name})
}
