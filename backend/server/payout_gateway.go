package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	payos "github.com/payOSHQ/payos-lib-golang/v2"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Rút tiền tự động (owner, 2026-10-11: "thêm đại hết vào"). A withdrawal the admin approves is transferred through a
// payout gateway (chi hộ) to the member's bank account instead of by hand, and marked paid when the gateway says
// it succeeded. The settings page lists every gateway the owner asked for; only gateways whose API is wired here
// (payOS, official SDK) can be switched on — the others keep their keys until their API documents arrive, so no
// money is ever sent through a guessed API.
//
// Safety: off until the admin switches it on; each withdrawal is sent at most once at a time (idempotency key =
// withdrawal + attempt); a failed transfer leaves the request pending for a retry or a refusal; limits per transfer
// and per day; "send by itself when a member asks" is a separate switch, off by default.

const payoutGatewayKey = "payout_gateway"

type gatewayInfo struct {
	Key    string   `json:"key"`
	Label  string   `json:"label"`
	Ready  bool     `json:"ready"` // wired: can send money
	Note   string   `json:"note"`
	Fields []string `json:"fields"` // credential fields, in order
	Secret []string `json:"secret"` // which of them are secret (stored sealed, never sent back)
}

var payoutGateways = []gatewayInfo{
	{Key: "payos", Label: "payOS (Casso)", Ready: true, Note: "Chi hộ vào tài khoản ngân hàng qua Napas 247. Lấy khoá ở my.payos.vn → Kênh chi.",
		Fields: []string{"client_id", "api_key", "checksum_key"}, Secret: []string{"api_key", "checksum_key"}},
	{Key: "momo", Label: "MoMo Business", Note: "Chưa kết nối: cần hợp đồng chi hộ và tài liệu API từ MoMo.",
		Fields: []string{"partner_code", "access_key", "secret_key"}, Secret: []string{"access_key", "secret_key"}},
	{Key: "vnpay", Label: "VNPAY", Note: "Chưa kết nối: cần hợp đồng chi hộ và tài liệu API từ VNPAY.",
		Fields: []string{"tmn_code", "hash_secret"}, Secret: []string{"hash_secret"}},
	{Key: "zalopay", Label: "ZaloPay", Note: "Chưa kết nối: cần hợp đồng chi hộ và tài liệu API từ ZaloPay.",
		Fields: []string{"app_id", "key1", "key2"}, Secret: []string{"key1", "key2"}},
	{Key: "bank", Label: "API ngân hàng trực tiếp", Note: "Chưa kết nối: cần tên ngân hàng và tài liệu API doanh nghiệp ngân hàng cấp.",
		Fields: []string{"bank", "client_id", "client_secret"}, Secret: []string{"client_secret"}},
}

func gatewayByKey(k string) (gatewayInfo, bool) {
	for _, g := range payoutGateways {
		if g.Key == k {
			return g, true
		}
	}
	return gatewayInfo{}, false
}

type payoutGatewayConfig struct {
	Active    string                       `json:"active"`      // "" = off
	AutoSend  bool                         `json:"auto_send"`   // send by itself when a member asks
	MaxPerTx  int64                        `json:"max_per_tx"`  // VND, 0 = no limit
	MaxPerDay int64                        `json:"max_per_day"` // VND, 0 = no limit
	Plain     map[string]map[string]string `json:"plain"`       // gateway → field → value
	Sealed    map[string]map[string][]byte `json:"sealed"`      // gateway → field → sealed value
	UpdatedAt time.Time                    `json:"updated_at"`
	UpdatedBy string                       `json:"updated_by"`
}

func (s *Server) loadPayoutGateway(ctx context.Context, tenant uuid.UUID) payoutGatewayConfig {
	var c payoutGatewayConfig
	if raw, _ := s.lite.TenantSetting(ctx, tenant, payoutGatewayKey); raw != "" {
		_ = json.Unmarshal([]byte(raw), &c)
	}
	if c.Plain == nil {
		c.Plain = map[string]map[string]string{}
	}
	if c.Sealed == nil {
		c.Sealed = map[string]map[string][]byte{}
	}
	return c
}

// field: a credential, opened when secret.
func (s *Server) gatewayField(c payoutGatewayConfig, gateway, field string) string {
	if v := c.Plain[gateway][field]; v != "" {
		return v
	}
	if blob := c.Sealed[gateway][field]; len(blob) > 0 {
		if v, err := s.openSecret(blob); err == nil {
			return string(v)
		}
	}
	return ""
}

func isSecretField(g gatewayInfo, f string) bool {
	for _, x := range g.Secret {
		if x == f {
			return true
		}
	}
	return false
}

// ---- senders ----

// payoutSender moves money through one gateway.
type payoutSender interface {
	// Send starts a transfer; ref is the gateway's id of it ("" when the gateway did not answer clearly).
	Send(ctx context.Context, reference, idempotency string, amount int64, description, bin, account string) (ref string, state string, err error)
	// Status: where a transfer stands (by the gateway's id, or by our reference when the id is unknown).
	Status(ctx context.Context, ref, reference string) (state string, message string, err error)
	Balance(ctx context.Context) (string, error)
}

// newPayoutSender builds the sender of the active gateway (tests replace it).
var newPayoutSender = func(s *Server, c payoutGatewayConfig) (payoutSender, error) {
	switch c.Active {
	case "payos":
		client, err := payos.NewPayOS(&payos.PayOSOptions{
			ClientId:    s.gatewayField(c, "payos", "client_id"),
			ApiKey:      s.gatewayField(c, "payos", "api_key"),
			ChecksumKey: s.gatewayField(c, "payos", "checksum_key"),
			BaseURL:     payos.PayOSBaseUrl,
			Timeout:     45 * time.Second,
		})
		if err != nil {
			return nil, err
		}
		return payosSender{client}, nil
	}
	return nil, fmt.Errorf("cổng %q chưa kết nối", c.Active)
}

type payosSender struct{ c *payos.PayOS }

// gateway states: processing | succeeded | failed
func payosState(tx payos.PayoutTransactionState, approval payos.PayoutApprovalState) string {
	switch tx {
	case payos.PayoutTransactionStateSucceeded:
		return "succeeded"
	case payos.PayoutTransactionStateFailed, payos.PayoutTransactionStateCancelled, payos.PayoutTransactionStateReversed:
		return "failed"
	}
	switch approval {
	case payos.PayoutApprovalStateRejected, payos.PayoutApprovalStateCancelled, payos.PayoutApprovalStateFailed:
		return "failed"
	}
	return "processing"
}

func payosResult(p *payos.Payout) (string, string) {
	if p == nil || len(p.Transactions) == 0 {
		if p != nil {
			return payosState("", p.ApprovalState), ""
		}
		return "processing", ""
	}
	t := p.Transactions[0]
	msg := ""
	if t.ErrorMessage != nil {
		msg = *t.ErrorMessage
	}
	return payosState(t.State, p.ApprovalState), msg
}

func (p payosSender) Send(ctx context.Context, reference, idem string, amount int64, desc, bin, account string) (string, string, error) {
	out, err := p.c.Payouts.Create(ctx, payos.PayoutRequest{ReferenceId: reference, Amount: int(amount), Description: desc, ToBin: bin, ToAccountNumber: account}, &idem)
	if err != nil {
		return "", "", err
	}
	state, msg := payosResult(out)
	if state == "failed" && msg != "" {
		return out.Id, state, errors.New(msg)
	}
	return out.Id, state, nil
}

func (p payosSender) Status(ctx context.Context, ref, reference string) (string, string, error) {
	if ref != "" {
		out, err := p.c.Payouts.Get(ctx, ref)
		if err != nil {
			return "", "", err
		}
		state, msg := payosResult(out)
		return state, msg, nil
	}
	// Review 2026-11-02: an empty reference would list the account's latest transfer, which is somebody else's.
	if strings.TrimSpace(reference) == "" {
		return "", "", errors.New("chưa có mã tham chiếu để tra lệnh chi")
	}
	limit := 5
	page, err := p.c.Payouts.List(ctx, &payos.GetPayoutListParams{ReferenceId: &reference, Limit: &limit})
	if err != nil {
		return "", "", err
	}
	if page == nil {
		return "missing", "", nil
	}
	for i := range page.Data {
		if page.Data[i].ReferenceId == reference {
			state, msg := payosResult(&page.Data[i])
			return state, msg, nil
		}
	}
	return "missing", "", nil
}

func (p payosSender) Balance(ctx context.Context) (string, error) {
	b, err := p.c.PayoutsAccount.Balance(ctx)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s · %s · %s %s", b.AccountName, b.AccountNumber, b.Balance, b.Currency), nil
}

var apiStatus = regexp.MustCompile(`status (\d{3})`)

// refusedByGateway: the gateway answered with a client error (4xx): nothing was sent.
func refusedByGateway(err error) bool {
	if m := apiStatus.FindStringSubmatch(err.Error()); m != nil {
		code, _ := strconv.Atoi(m[1])
		return code >= 400 && code < 500
	}
	return false
}

// ---- withdrawals ----

// gatewayColumnsReady: pools whose withdrawals table already has the gateway columns. Review 2026-11-02: this ran
// seven ALTER TABLEs (each takes a short exclusive lock) on every wallet page, cancel and 2-minute check.
var gatewayColumnsReady sync.Map

func (s *Server) ensurePayoutGatewayColumns(ctx context.Context) {
	if _, ok := gatewayColumnsReady.Load(s.pool); ok {
		return
	}
	failed := false
	defer func() {
		if !failed {
			gatewayColumnsReady.Store(s.pool, true)
		}
	}()
	for _, q := range []string{
		`ALTER TABLE withdrawals ADD COLUMN IF NOT EXISTS gateway text NOT NULL DEFAULT ''`,
		`ALTER TABLE withdrawals ADD COLUMN IF NOT EXISTS gateway_ref text NOT NULL DEFAULT ''`,
		`ALTER TABLE withdrawals ADD COLUMN IF NOT EXISTS gateway_reference text NOT NULL DEFAULT ''`,
		`ALTER TABLE withdrawals ADD COLUMN IF NOT EXISTS gateway_state text NOT NULL DEFAULT ''`,
		`ALTER TABLE withdrawals ADD COLUMN IF NOT EXISTS gateway_error text NOT NULL DEFAULT ''`,
		`ALTER TABLE withdrawals ADD COLUMN IF NOT EXISTS gateway_attempts int NOT NULL DEFAULT 0`,
		`ALTER TABLE withdrawals ADD COLUMN IF NOT EXISTS gateway_sent_at timestamptz`,
	} {
		if _, err := s.pool.Exec(ctx, q); err != nil {
			slog.Warn("payout gateway columns", "err", err.Error())
			failed = true // try again next time
		}
	}
}

type bankRef struct {
	Code      string `json:"code"`
	BIN       string `json:"bin"`
	ShortName string `json:"short_name"`
	Name      string `json:"name"`
	TCB       string `json:"tcb"` // Techcombank's 8-digit bank code for batch transfers (payment_orders.go)
}

var bankList = sync.OnceValue(func() []bankRef {
	var out []bankRef
	_ = json.Unmarshal(banksJSON, &out)
	return out
})

// bankBIN: the Napas BIN of the bank a member wrote (short name, code or full name, as the bank list has it).
func bankBIN(name string) string {
	n := strings.ToLower(strings.TrimSpace(name))
	if n == "" {
		return ""
	}
	for _, b := range bankList() {
		if strings.ToLower(b.ShortName) == n || strings.ToLower(b.Code) == n || strings.ToLower(b.Name) == n {
			return b.BIN
		}
	}
	return ""
}

var errGatewayBusy = errors.New("yêu cầu này đang chuyển hoặc đã xử lý")

// sendWithdrawal transfers one pending withdrawal through the active gateway.
func (s *Server) sendWithdrawal(ctx context.Context, tenant, id uuid.UUID, by string) (string, error) {
	s.ensurePayoutGatewayColumns(ctx)
	cfg := s.loadPayoutGateway(ctx, tenant)
	g, ok := gatewayByKey(cfg.Active)
	if !ok || !g.Ready {
		return "", errors.New("chưa bật cổng chi hộ nào (Cài đặt → Rút tiền tự động)")
	}
	var amount int64
	var bankName, account string
	// The member receives the withdrawal less the income tax withheld (wallet.go).
	if err := s.pool.QueryRow(ctx, `SELECT amount - tax, bank_name, bank_account_number FROM withdrawals WHERE id = $1 AND tenant_id = $2 AND status = 'pending'`, id, tenant).Scan(&amount, &bankName, &account); err != nil {
		return "", errGatewayBusy
	}
	bin := bankBIN(bankName)
	if bin == "" || strings.TrimSpace(account) == "" {
		return "", fmt.Errorf("không nhận ra ngân hàng %q hoặc thiếu số tài khoản", bankName)
	}
	if cfg.MaxPerTx > 0 && amount > cfg.MaxPerTx {
		return "", fmt.Errorf("vượt hạn mức mỗi lần (%s)", vnd(cfg.MaxPerTx))
	}
	if cfg.MaxPerDay > 0 {
		var today int64
		_ = s.pool.QueryRow(ctx, `SELECT coalesce(sum(amount), 0) FROM withdrawals WHERE tenant_id = $1 AND gateway_state IN ('processing', 'succeeded') AND gateway_sent_at >= date_trunc('day', now() AT TIME ZONE 'Asia/Ho_Chi_Minh') AT TIME ZONE 'Asia/Ho_Chi_Minh'`, tenant).Scan(&today)
		if today+amount > cfg.MaxPerDay {
			return "", fmt.Errorf("vượt hạn mức trong ngày (%s, đã chuyển %s)", vnd(cfg.MaxPerDay), vnd(today))
		}
	}
	sender, err := newPayoutSender(s, cfg)
	if err != nil {
		return "", err
	}
	// Take the request: only one transfer at a time, never twice after success, never one on a payment order
	// (Đối soát → Lệnh chi pays those by bank transfer).
	s.ensureFinance(ctx)
	// Review 2026-11-02: the claim is one short transaction — lock the row, read the payment order in a LATER statement,
	// then claim and write the reference together — and only after it commits does the network call happen (never
	// under the lock). Before, the "not on an order" test was a subquery of the UPDATE and could be stale.
	var attempt int
	var reference string
	claimErr := func() error {
		tx, err := s.pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx)
		var st, gs string
		if err := tx.QueryRow(ctx, `SELECT status, gateway_state FROM withdrawals WHERE id = $1 AND tenant_id = $2 FOR UPDATE`, id, tenant).Scan(&st, &gs); err != nil {
			return errGatewayBusy
		}
		var onOrder bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM payment_order_lines WHERE withdrawal_id = $1 AND open)`, id).Scan(&onOrder); err != nil {
			return err
		}
		if st != "pending" || (gs != "" && gs != "failed") || onOrder {
			return errGatewayBusy
		}
		if err := tx.QueryRow(ctx, `UPDATE withdrawals SET gateway = $3, gateway_state = 'processing', gateway_error = '', gateway_attempts = gateway_attempts + 1, gateway_sent_at = now(), gateway_ref = '' WHERE id = $1 AND tenant_id = $2 RETURNING gateway_attempts`, id, tenant, cfg.Active).Scan(&attempt); err != nil {
			return err
		}
		reference = fmt.Sprintf("WD%s-%d", strings.ReplaceAll(id.String(), "-", "")[:16], attempt)
		if _, err := tx.Exec(ctx, `UPDATE withdrawals SET gateway_reference = $2 WHERE id = $1`, id, reference); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}()
	if claimErr != nil {
		if errors.Is(claimErr, errGatewayBusy) {
			return "", errGatewayBusy
		}
		return "", claimErr
	}
	ref, state, err := sender.Send(ctx, reference, id.String()+"-"+strconv.Itoa(attempt), amount, "3RDHub rut tien", bin, strings.TrimSpace(account))
	if err != nil && (state == "failed" || refusedByGateway(err)) {
		_, _ = s.pool.Exec(ctx, `UPDATE withdrawals SET gateway_state = 'failed', gateway_error = $2, gateway_ref = $3 WHERE id = $1`, id, trim(err.Error(), 300), ref)
		slog.Warn("payout gateway refused", "withdrawal", id, "by", by, "err", err.Error())
		return "failed", err
	}
	if err != nil { // no clear answer (network, timeout): the status check finds out by our reference
		_, _ = s.pool.Exec(ctx, `UPDATE withdrawals SET gateway_error = $2 WHERE id = $1`, id, trim("Chưa rõ kết quả: "+err.Error(), 300))
		return "processing", nil
	}
	_, _ = s.pool.Exec(ctx, `UPDATE withdrawals SET gateway_ref = $2 WHERE id = $1`, id, ref)
	if state == "succeeded" {
		s.finishWithdrawal(ctx, tenant, id, cfg.Active, ref)
	}
	slog.Info("payout gateway sent", "withdrawal", id, "by", by, "state", state)
	return state, nil
}

// finishWithdrawal: the gateway says the money arrived — the request is paid and the member is told.
func (s *Server) finishWithdrawal(ctx context.Context, tenant, id uuid.UUID, gateway, ref string) {
	var pub uuid.UUID
	var amount int64
	var bn, bno, bh string
	err := s.pool.QueryRow(ctx, `UPDATE withdrawals SET status = 'paid', gateway_state = 'succeeded', decided_at = now(), note = $3
WHERE id = $1 AND tenant_id = $2 AND status = 'pending' AND gateway_state = 'processing' RETURNING publisher_id, amount - tax, bank_name, bank_account_number, bank_account_name`, id, tenant, trim("Chuyển tự động qua "+gateway+" · "+ref, 300)).Scan(&pub, &amount, &bn, &bno, &bh)
	if err != nil {
		return
	}
	s.signPayoutSlip(ctx, tenant, id, s.memberCodeOf(ctx, tenant, pub), amount, 0, amount, time.Now(), "Chuyển tự động qua "+gateway+" · "+ref)
	s.notifyPublisher(tenant, pub, "withdraw_paid", map[string]string{"so_tien": vnd(amount), "ngan_hang": walletBank{Name: bn, Number: bno, Holder: bh}.label(), "link": s.publicBase(ctx) + "/payment/wallet"})
}

// checkWithdrawals follows transfers in progress (and, when switched on, sends new requests by themselves).
func (s *Server) checkWithdrawals(ctx context.Context) {
	s.ensurePayoutGatewayColumns(ctx)
	rows, err := s.pool.Query(ctx, `SELECT id, tenant_id, gateway_ref, gateway_reference, gateway_sent_at FROM withdrawals WHERE status = 'pending' AND gateway_state = 'processing' LIMIT 200`)
	if err != nil {
		return
	}
	type item struct {
		id, tenant     uuid.UUID
		ref, reference string
		sent           *time.Time
	}
	var list []item
	for rows.Next() {
		var it item
		if rows.Scan(&it.id, &it.tenant, &it.ref, &it.reference, &it.sent) == nil {
			list = append(list, it)
		}
	}
	rows.Close()
	for _, it := range list {
		cfg := s.loadPayoutGateway(ctx, it.tenant)
		sender, err := newPayoutSender(s, cfg)
		if err != nil {
			continue
		}
		state, msg, err := sender.Status(ctx, it.ref, it.reference)
		if err != nil {
			continue
		}
		switch {
		case state == "succeeded":
			s.finishWithdrawal(ctx, it.tenant, it.id, cfg.Active, it.ref)
		case state == "failed":
			_, _ = s.pool.Exec(ctx, `UPDATE withdrawals SET gateway_state = 'failed', gateway_error = $2 WHERE id = $1 AND gateway_state = 'processing'`, it.id, trim(nonEmptyMsg(msg, "Cổng chi hộ báo thất bại"), 300))
		case state == "missing" && it.sent != nil && time.Since(*it.sent) > 24*time.Hour:
			// Review 2026-11-02: a list that comes back empty is not proof that nothing was sent (the gateway may be
			// slow to show it), and a resend takes a new key — so wait a full day before calling it not sent.
			_, _ = s.pool.Exec(ctx, `UPDATE withdrawals SET gateway_state = 'failed', gateway_error = 'Cổng chi hộ không có lệnh này sau 24 giờ (không chuyển) — kiểm tra my.payos.vn trước khi gửi lại' WHERE id = $1 AND gateway_state = 'processing'`, it.id)
		}
	}
	// Send new requests by themselves where the unit switched that on.
	auto, err := s.pool.Query(ctx, `SELECT id, tenant_id FROM withdrawals WHERE status = 'pending' AND gateway_state = '' ORDER BY requested_at LIMIT 50`)
	if err != nil {
		return
	}
	var pending [][2]uuid.UUID
	for auto.Next() {
		var id, tenant uuid.UUID
		if auto.Scan(&id, &tenant) == nil {
			pending = append(pending, [2]uuid.UUID{id, tenant})
		}
	}
	auto.Close()
	for _, p := range pending {
		if cfg := s.loadPayoutGateway(ctx, p[1]); cfg.AutoSend && cfg.Active != "" {
			if _, err := s.sendWithdrawal(ctx, p[1], p[0], "tự động"); err != nil && !errors.Is(err, errGatewayBusy) {
				_, _ = s.pool.Exec(ctx, `UPDATE withdrawals SET gateway_state = CASE WHEN gateway_state = '' THEN 'failed' ELSE gateway_state END, gateway_error = $2 WHERE id = $1 AND gateway_state IN ('', 'failed')`, p[0], trim(err.Error(), 300))
			}
		}
	}
}

func nonEmptyMsg(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}

// RunPayoutGateway follows transfers every two minutes.
func (s *Server) RunPayoutGateway(ctx context.Context) {
	t := time.NewTicker(2 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			jctx, cancel := context.WithTimeout(ctx, 90*time.Second)
			s.checkWithdrawals(jctx)
			cancel()
		}
	}
}

// ---- HTTP ----

func (s *Server) gatewayAdmin(w http.ResponseWriter, r *http.Request) bool {
	if !s.isUnitAdmin(r) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "Chỉ admin cài đặt được rút tiền tự động")
		return false
	}
	return true
}

func (s *Server) payoutGatewayView(c payoutGatewayConfig) map[string]any {
	gw := make([]map[string]any, 0, len(payoutGateways))
	for _, g := range payoutGateways {
		fields := map[string]any{}
		for _, f := range g.Fields {
			if isSecretField(g, f) {
				fields[f] = map[string]bool{"set": len(c.Sealed[g.Key][f]) > 0}
			} else {
				fields[f] = c.Plain[g.Key][f]
			}
		}
		gw = append(gw, map[string]any{"key": g.Key, "label": g.Label, "ready": g.Ready, "note": g.Note, "fields": g.Fields, "secret": g.Secret, "values": fields})
	}
	return map[string]any{"active": c.Active, "auto_send": c.AutoSend, "max_per_tx": c.MaxPerTx, "max_per_day": c.MaxPerDay, "gateways": gw, "updated_at": c.UpdatedAt, "updated_by": c.UpdatedBy}
}

// GET /payout-gateway
func (s *Server) getPayoutGateway(w http.ResponseWriter, r *http.Request) {
	if !s.gatewayAdmin(w, r) {
		return
	}
	platformhttp.WriteData(w, http.StatusOK, s.payoutGatewayView(s.loadPayoutGateway(r.Context(), s.tenantOf(r))))
}

// PUT /payout-gateway {active, auto_send, max_per_tx, max_per_day, values: {gateway: {field: value}}}
// Secret fields left empty keep what was saved.
func (s *Server) putPayoutGateway(w http.ResponseWriter, r *http.Request) {
	if !s.gatewayAdmin(w, r) {
		return
	}
	var body struct {
		Active    string                       `json:"active"`
		AutoSend  bool                         `json:"auto_send"`
		MaxPerTx  int64                        `json:"max_per_tx"`
		MaxPerDay int64                        `json:"max_per_day"`
		Values    map[string]map[string]string `json:"values"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "dữ liệu không hợp lệ")
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	c := s.loadPayoutGateway(ctx, tenant)
	for key, vals := range body.Values {
		g, ok := gatewayByKey(key)
		if !ok {
			badRequest(w, r, "cổng không hợp lệ")
			return
		}
		for _, f := range g.Fields {
			v, sent := vals[f]
			if !sent {
				continue
			}
			v = strings.TrimSpace(v)
			if len(v) > 4000 {
				badRequest(w, r, "khoá quá dài")
				return
			}
			if isSecretField(g, f) {
				if v == "" {
					continue // keep
				}
				sealed, err := s.sealSecret([]byte(v))
				if err != nil {
					writeInternal(w, r, err)
					return
				}
				if c.Sealed[key] == nil {
					c.Sealed[key] = map[string][]byte{}
				}
				c.Sealed[key][f] = sealed
				continue
			}
			if c.Plain[key] == nil {
				c.Plain[key] = map[string]string{}
			}
			c.Plain[key][f] = v
		}
	}
	if body.Active != "" {
		g, ok := gatewayByKey(body.Active)
		if !ok {
			badRequest(w, r, "cổng không hợp lệ")
			return
		}
		if !g.Ready {
			platformhttp.WriteError(w, r, http.StatusUnprocessableEntity, "not_wired", g.Label+" chưa kết nối API, chưa bật được. "+g.Note)
			return
		}
		for _, f := range g.Fields {
			if s.gatewayField(c, g.Key, f) == "" {
				badRequest(w, r, "Nhập đủ khoá của "+g.Label+" trước khi bật")
				return
			}
		}
	}
	if body.MaxPerTx < 0 || body.MaxPerDay < 0 {
		badRequest(w, r, "hạn mức không hợp lệ")
		return
	}
	c.Active, c.AutoSend, c.MaxPerTx, c.MaxPerDay = body.Active, body.AutoSend && body.Active != "", body.MaxPerTx, body.MaxPerDay
	c.UpdatedAt, c.UpdatedBy = time.Now().UTC(), s.adminName(r)
	raw, _ := json.Marshal(c)
	if err := s.lite.SaveTenantSetting(ctx, tenant, payoutGatewayKey, string(raw)); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, s.payoutGatewayView(c))
}

// POST /payout-gateway/test — checks the keys by reading the payout account's balance (moves no money).
func (s *Server) testPayoutGateway(w http.ResponseWriter, r *http.Request) {
	if !s.gatewayAdmin(w, r) {
		return
	}
	var body struct {
		Gateway string `json:"gateway"`
	}
	_ = platformhttp.Decode(r, &body)
	c := s.loadPayoutGateway(r.Context(), s.tenantOf(r))
	if body.Gateway != "" {
		c.Active = body.Gateway
	}
	sender, err := newPayoutSender(s, c)
	if err != nil {
		platformhttp.WriteError(w, r, http.StatusUnprocessableEntity, "not_wired", err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	info, err := sender.Balance(ctx)
	if err != nil {
		platformhttp.WriteError(w, r, http.StatusBadGateway, "gateway", "Không kết nối được: "+trim(err.Error(), 300))
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]string{"account": info})
}

// POST /withdrawals/{id}/send — transfer this request through the active gateway now.
func (s *Server) sendWithdrawalHTTP(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "payments", "payments.manage") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	state, err := s.sendWithdrawal(r.Context(), s.tenantOf(r), id, s.adminName(r))
	if err != nil {
		code := http.StatusUnprocessableEntity
		if errors.Is(err, errGatewayBusy) {
			code = http.StatusConflict
		}
		platformhttp.WriteError(w, r, code, "gateway", err.Error())
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]string{"state": state})
}
