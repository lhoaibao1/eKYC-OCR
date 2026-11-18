package server

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
)

// File chuyển khoản for Duyệt rút tiền (owner, 2026-11-18: "ở chổ duyệt rút tiền, m làm luôn file đánh lệnh luôn dùm
// t lun nhé để t down về ck cho lẹ"). The pending withdrawal requests in reach — or the ones picked (?ids=a,b) — as
// Techcombank's batch-transfer file, the same template as a payment order's (payment_orders.go
// techcombankBatchSheet): the amount is what the member receives (withdrawal − thuế TNCN), from the company account
// in Cài đặt → Lệnh chi & UNC. A request the payout gateway is already carrying is left out. Downloading changes
// nothing: after the bank runs the batch, each request is still marked Đã chuyển.
func (s *Server) withdrawalBankFile(w http.ResponseWriter, r *http.Request) {
	if !s.featureGate(w, r, "rut_tien_file_ck") || !s.allow(w, r, "payments", "payments.manage") {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	scope := s.dataScope(r)
	picked := map[uuid.UUID]bool{}
	for _, part := range strings.Split(r.URL.Query().Get("ids"), ",") {
		if id, err := uuid.Parse(strings.TrimSpace(part)); err == nil {
			picked[id] = true
		}
	}
	company := s.financeRoles(ctx, tenant).Company
	from := strings.Join(strings.Fields(company.AccountNumber), "")
	if from == "" || len(from) > 14 {
		badRequest(w, r, "nhập số tài khoản công ty (tối đa 14 số) ở Cài đặt → Lệnh chi & UNC trước khi xuất file Techcombank")
		return
	}
	s.ensurePayoutGatewayColumns(ctx)
	rows, err := s.pool.Query(ctx, `SELECT w.id, w.publisher_id, p.name, w.amount, w.tax, w.bank_name, w.bank_account_number, w.bank_account_name
FROM withdrawals w JOIN publishers p ON p.id = w.publisher_id
WHERE w.tenant_id = $1 AND w.status = 'pending' AND w.gateway_state NOT IN ('processing', 'succeeded')
ORDER BY w.requested_at, w.id`, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	codes := s.publisherCodes(ctx, tenant)
	var lines []orderLine
	for rows.Next() {
		var l orderLine
		if err := rows.Scan(&l.WithdrawalID, &l.PublisherID, &l.Name, &l.Amount, &l.Tax, &l.BankName, &l.AccountNumber, &l.AccountName); err != nil {
			rows.Close()
			writeInternal(w, r, err)
			return
		}
		if !scope.Publisher(l.PublisherID) || (len(picked) > 0 && !picked[l.WithdrawalID]) {
			continue
		}
		l.Kind, l.Status, l.Open = "withdrawal", "pending", true
		l.Code = codes[l.PublisherID]
		l.Net = l.Amount - l.Tax
		lines = append(lines, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		writeInternal(w, r, err)
		return
	}
	if len(lines) == 0 {
		badRequest(w, r, "không có yêu cầu rút tiền nào đang chờ chuyển")
		return
	}
	now := time.Now()
	code := "RT" + now.In(vnZone).Format("060102")
	batch, missing := techcombankBatchSheet(code, from, lines)
	sheets := []xlsxSheet{batch}
	if len(missing.Rows) > 1 {
		sheets = append(sheets, missing)
	}
	data, err := writeXLSX(sheets)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	var total int64
	for _, l := range lines {
		total += l.Net
	}
	s.financeAudit(ctx, tenant, "finance.withdrawal.bankfile", code, map[string]any{"lines": len(lines), "total": total, "missing_codes": len(missing.Rows) - 1})
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, tcbFileName(code, now)))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}
