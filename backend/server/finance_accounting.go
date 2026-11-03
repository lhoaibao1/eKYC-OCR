package server

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	"github.com/google/uuid"
)

type vatAmounts struct{ Base, VAT, Total int64 }

// Integer đồng, with user-supplied rates. No statutory tax rate is inferred.
// invoiceKindLabel names a statement's Hóa đơn: company contract with a VAT invoice, or personal without one.
func invoiceKindLabel(kind string) string {
	if kind == "tncn" {
		return "Không VAT, trừ TNCN"
	}
	return "Có xuất VAT"
}

func statementVAT(amount int64, mode string, bps int64) vatAmounts {
	proportional := func(n, d int64) int64 { return amount/d*n + (amount%d*n+d/2)/d }
	switch mode {
	case "exclusive":
		v := proportional(bps, 10000)
		return vatAmounts{amount, v, amount + v}
	case "inclusive":
		// Số tiền đã gồm VAT (owner, 2026-11-01: "13tr đã bao VAT lấy 13tr*10% = 1.3tr rồi lấy 13tr − 1.3tr"): VAT is
		// the rate of the amount itself, taken off it — not the amount ÷ (1 + rate).
		v := proportional(bps, 10000)
		return vatAmounts{amount - v, v, amount}
	default:
		return vatAmounts{amount, 0, amount}
	}
}

type statementCase struct {
	ID        uuid.UUID  `json:"conversion_id"`
	Order     string     `json:"order"`
	Campaign  string     `json:"campaign_code"`
	Publisher *uuid.UUID `json:"publisher_id"`
	Sale      string     `json:"sale_name"`
	Approved  time.Time  `json:"approved_at"`
	Amount    int64      `json:"sale_amount"`
	Owed      int64      `json:"owed"`
	Paid      int64      `json:"paid"`
	Status    string     `json:"status"`
	MoveNote  string     `json:"move_note,omitempty"` // why this case is reconciled in another month (finance_exceptions.go)
	Disbursed *time.Time `json:"disbursed_at"`        // Ngày giải ngân: when the partner approved / disbursed it (owner, 2026-10-31)
	// What the members get on the case, every person and part (owner, 2026-11-01: "lúc đối soát k hiện rõ ràng như hệ
	// số hoa hồng, tỉ lệ nhận"): beside the partner's figure it shows both rates and what the company keeps.
	Member int64 `json:"member_amount"`
	// for Member, worked out from the Khoán / Chia tables like Đối soát nhân sự (member_statements.go)
	campaign, project uuid.UUID
	own               int64
	meta              string
	at                time.Time
}

func (s *Server) statementCases(ctx context.Context, tenant, id uuid.UUID) ([]statementCase, error) {
	rows, err := s.pool.Query(ctx, `SELECT c.id,COALESCE(c.external_order_id,''),upper(cp.slug),c.publisher_id,COALESCE(p.name,''),CASE WHEN c.project_id=ANY($3::uuid[]) THEN c.created_at ELSE COALESCE(c.approved_at,c.created_at) END,COALESCE(c.sale_amount,0),i.owed,(SELECT COALESCE(sum(amount),0) FROM partner_payments WHERE conversion_id=c.id)::bigint,c.status,
 COALESCE((SELECT m.note FROM finance_case_period m WHERE m.tenant_id=st.tenant_id AND m.conversion_id=c.id),''),c.approved_at,
 c.campaign_id,c.project_id,COALESCE(c.publisher_commission,0)::bigint,COALESCE(c.metadata,'{}'),COALESCE(c.approved_at,c.created_at)
 FROM finance_statement_items i JOIN finance_statements st ON st.id=i.statement_id AND st.tenant_id=$2
 JOIN conversions c ON c.id=i.conversion_id AND c.tenant_id=st.tenant_id JOIN campaigns cp ON cp.id=c.campaign_id LEFT JOIN publishers p ON p.id=c.publisher_id
 WHERE i.statement_id=$1 ORDER BY 6,c.id`, id, tenant, s.orderDateProjects(ctx, tenant))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []statementCase{}
	for rows.Next() {
		var i statementCase
		if err := rows.Scan(&i.ID, &i.Order, &i.Campaign, &i.Publisher, &i.Sale, &i.Approved, &i.Amount, &i.Owed, &i.Paid, &i.Status, &i.MoveNote, &i.Disbursed, &i.campaign, &i.project, &i.own, &i.meta, &i.at); err != nil {
			return nil, err
		}
		if i.Status == "paid" {
			i.Paid = max(i.Owed, i.Paid)
		}
		out = append(out, i)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	for k := range out {
		if c := &out[k]; c.Publisher != nil {
			for _, w := range s.orderEarnings(ctx, tenant, c.ID, c.campaign, c.project, *c.Publisher, c.Amount, c.own, metadataParams(c.meta), c.at) {
				c.Member += w.Amount
			}
		}
	}
	return out, nil
}
func filterStatementCases(items []statementCase, r *http.Request) []statementCase {
	q := strings.ToLower(asciiFold(strings.TrimSpace(r.URL.Query().Get("q"))))
	campaign := r.URL.Query().Get("campaign")
	assignment := r.URL.Query().Get("publisher")
	out := []statementCase{}
	for _, i := range items {
		if campaign != "" && i.Campaign != campaign || assignment == "unassigned" && i.Publisher != nil || assignment == "assigned" && i.Publisher == nil {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(asciiFold(i.Order+" "+i.Campaign+" "+i.Sale)), q) {
			continue
		}
		out = append(out, i)
	}
	return out
}
func (s *Server) statementItems(w http.ResponseWriter, r *http.Request) {
	if !s.financeGate(w, r) {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	items, err := s.statementCases(r.Context(), s.tenantOf(r), id)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	// Preserve the original array response for callers without pagination parameters.
	if r.URL.Query().Get("page") == "" {
		platformhttp.WriteData(w, http.StatusOK, filterStatementCases(items, r))
		return
	}
	filtered := filterStatementCases(items, r)
	var owed, paid int64
	for _, i := range filtered {
		owed += i.Owed
		paid += i.Paid
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	size, _ := strconv.Atoi(r.URL.Query().Get("page_size"))
	if size < 1 {
		size = 50
	}
	size = min(size, 200)
	pages := max(1, (len(filtered)+size-1)/size)
	page = max(1, min(page, pages))
	start := min((page-1)*size, len(filtered))
	campaigns := map[string]bool{}
	for _, i := range items {
		campaigns[i.Campaign] = true
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"items": filtered[start:min(start+size, len(filtered))], "total": len(filtered), "all_cases": len(items), "page": page, "page_size": size, "owed": owed, "paid": paid, "campaigns": campaigns, "can_assign": s.canAssignReconcile(r), "adjustments": s.statementAdjustments(r.Context(), id), "moves": s.statementMovesOf(r.Context(), s.tenantOf(r), id)})
}

func (s *Server) refreshStatement(w http.ResponseWriter, r *http.Request) {
	if !s.financeGate(w, r) {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	var status, period string
	var adv uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT status,period,advertiser_id FROM finance_statements WHERE id=$1 AND tenant_id=$2 FOR UPDATE`, id, tenant).Scan(&status, &period, &adv); err != nil {
		platformhttp.WriteError(w, r, 404, "not_found", "không thấy biên bản")
		return
	}
	if status != "draft" {
		badRequest(w, r, "chỉ cập nhật danh sách case khi biên bản ở trạng thái Nháp")
		return
	}
	n, err := s.rebuildStatement(ctx, tx, tenant, id, adv, period)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.financeAudit(ctx, tenant, "finance.statement.refresh", id.String(), map[string]any{"cases": n})
	platformhttp.WriteData(w, 200, map[string]any{"cases": n})
}
func (s *Server) exportStatement(w http.ResponseWriter, r *http.Request) {
	if !s.financeGate(w, r) {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	var partner, period, mode, status, invoice, kind string
	var invoiceDate *time.Time
	var ours, rate int64
	var confirmed *int64
	if err := s.pool.QueryRow(ctx, `SELECT a.name,st.period,st.our_amount,st.partner_amount,st.vat_mode,st.vat_rate_bps,st.status,st.invoice_no,st.invoice_date,st.invoice_kind FROM finance_statements st JOIN advertisers a ON a.id=st.advertiser_id WHERE st.id=$1 AND st.tenant_id=$2`, id, tenant).Scan(&partner, &period, &ours, &confirmed, &mode, &rate, &status, &invoice, &invoiceDate, &kind); err != nil {
		platformhttp.WriteError(w, r, 404, "not_found", "không thấy biên bản")
		return
	}
	items, err := s.statementCases(ctx, tenant, id)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	items = filterStatementCases(items, r)
	text := func(v string) xlsxCell { return xlsxCell{Text: v} }
	num := func(v int64) xlsxCell { return xlsxCell{Num: float64(v), IsNum: true, Style: 2} }
	base := ours
	if confirmed != nil {
		base = *confirmed
	}
	vat := statementVAT(base, mode, rate)
	summary := [][]xlsxCell{{{Text: "BIÊN BẢN ĐỐI SOÁT", Style: 1}}, {text("Đối tác"), text(partner)}, {text("Kỳ"), text(period)}, {text("Số case xuất theo bộ lọc"), num(int64(len(items)))}, {text("Số tiền của toàn biên bản"), num(ours)}, {text("Tiền trước VAT"), num(vat.Base)}, {text("VAT (%)"), {Num: float64(rate) / 100, IsNum: true}}, {text("Thuế GTGT (VAT)"), num(vat.VAT)}, {text("Tổng gồm VAT"), num(vat.Total)}, {text("Thực nhận sau VAT"), num(vat.Base)}, {text("Hóa đơn"), text(invoiceKindLabel(kind))}, {text("Số hóa đơn"), text(invoice)}, {text("Bộ lọc"), text(r.URL.Query().Encode())}}
	var filteredOwed, filteredPaid int64
	for _, item := range items {
		filteredOwed += item.Owed
		filteredPaid += item.Paid
	}
	date := ""
	if invoiceDate != nil {
		date = invoiceDate.Format("02/01/2006")
	}
	labels := map[string]string{"draft": "Nháp", "sent": "Đã gửi đối tác", "confirmed": "Đối tác xác nhận", "locked": "Đã chốt"}
	summary = append(summary, []xlsxCell{text("Trạng thái biên bản"), text(labels[status])}, []xlsxCell{text("Số hóa đơn"), text(invoice)}, []xlsxCell{text("Ngày hóa đơn"), text(date)}, []xlsxCell{text("Phải thu của case đã lọc"), num(filteredOwed)}, []xlsxCell{text("Đã thu của case đã lọc"), num(filteredPaid)}, []xlsxCell{text("Còn lại của case đã lọc"), num(max(0, filteredOwed-filteredPaid))})
	detail := [][]xlsxCell{}
	head := []xlsxCell{}
	for _, v := range []string{"Mã đơn", "Chiến dịch", "Publisher", "Ngày đối soát", "Ngày giải ngân", "Giá trị đơn", "Phải thu", "Đã thu", "Còn lại", "Ngoại lệ / chuyển kỳ"} {
		head = append(head, xlsxCell{Text: v, Style: 1})
	}
	detail = append(detail, head)
	for _, i := range items {
		name := i.Sale
		if i.Publisher == nil {
			name = "Chưa gán Publisher"
		}
		disbursed := ""
		if i.Disbursed != nil {
			disbursed = i.Disbursed.In(vnZone).Format("02/01/2006")
		}
		detail = append(detail, []xlsxCell{text(i.Order), text(i.Campaign), text(name), text(i.Approved.In(vnZone).Format("02/01/2006")), text(disbursed), num(i.Amount), num(i.Owed), num(i.Paid), num(max(0, i.Owed-i.Paid)), text(i.MoveNote)})
	}
	// Lịch sử chuyển kỳ and the adjustments travel with the file (owner, 2026-10-31).
	moves := [][]xlsxCell{{{Text: "Thời gian", Style: 1}, {Text: "Mã đơn", Style: 1}, {Text: "Từ kỳ", Style: 1}, {Text: "Sang kỳ", Style: 1}, {Text: "Lý do", Style: 1}, {Text: "Người chuyển", Style: 1}, {Text: "Hoàn tác lúc", Style: 1}}}
	for _, m := range s.statementMovesOf(ctx, tenant, id) {
		undone := ""
		if m.UndoneAt != nil {
			undone = m.UndoneAt.In(vnZone).Format("02/01/2006 15:04")
		}
		moves = append(moves, []xlsxCell{text(m.At.In(vnZone).Format("02/01/2006 15:04")), text(m.Order), text(m.From), text(m.To), text(m.Note), text(m.By), text(undone)})
	}
	adjs := [][]xlsxCell{{{Text: "Thời gian", Style: 1}, {Text: "Mã đơn", Style: 1}, {Text: "Lý do", Style: 1}, {Text: "Số tiền", Style: 1}}}
	for _, a := range s.statementAdjustments(ctx, id) {
		adjs = append(adjs, []xlsxCell{text(a.At.In(vnZone).Format("02/01/2006 15:04")), text(a.Order), text(a.Note), num(a.Amount)})
	}
	data, err := writeXLSX([]xlsxSheet{{Name: "Bien ban", Widths: []float64{38, 65}, Rows: summary}, {Name: "Tat ca case da loc", Widths: []float64{40, 25, 32, 18, 18, 24, 24, 24, 24, 50}, Rows: detail, Freeze: true},
		{Name: "Lich su chuyen ky", Widths: []float64{20, 32, 12, 12, 60, 28, 20}, Rows: moves, Freeze: true}, {Name: "Dieu chinh", Widths: []float64{20, 32, 60, 20}, Rows: adjs, Freeze: true}})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="bien-ban-%s-%s.xlsx"`, period, id.String()[:8]))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func (s *Server) financeTaxReport(w http.ResponseWriter, r *http.Request) {
	if !s.financeGate(w, r) {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	from, err := time.ParseInLocation("2006-01", r.URL.Query().Get("from"), vnZone)
	to, err2 := time.ParseInLocation("2006-01", r.URL.Query().Get("to"), vnZone)
	if err != nil || err2 != nil || to.Before(from) || to.After(from.AddDate(5, 0, 0)) {
		badRequest(w, r, "chọn khoảng tháng hợp lệ (tối đa 5 năm)")
		return
	}
	end := to.AddDate(0, 1, 0)
	rows, err := s.pool.Query(ctx, `WITH credits AS(SELECT publisher_id,sum(gross)::bigint gross,sum(tax)::bigint tax FROM wallet_credits WHERE tenant_id=$1 AND period>=$2 AND period<=$3 GROUP BY publisher_id), paid AS(SELECT w.publisher_id,sum(w.amount)::bigint amount,sum(w.tax)::bigint tax FROM withdrawals w LEFT JOIN LATERAL (SELECT o.paid_on::timestamp AT TIME ZONE 'Asia/Ho_Chi_Minh' AS paid_on FROM payment_order_lines l JOIN payment_orders o ON o.id=l.order_id WHERE l.withdrawal_id=w.id AND o.tenant_id=w.tenant_id AND o.status='paid' ORDER BY o.paid_at DESC LIMIT 1) pay ON true WHERE w.tenant_id=$1 AND w.status='paid' AND COALESCE(pay.paid_on,w.decided_at)>=$4 AND COALESCE(pay.paid_on,w.decided_at)<$5 GROUP BY w.publisher_id) SELECT p.id,p.name,COALESCE(c.gross,0),COALESCE(c.tax,0),COALESCE(w.amount,0),COALESCE(w.tax,0) FROM publishers p LEFT JOIN credits c ON c.publisher_id=p.id LEFT JOIN paid w ON w.publisher_id=p.id WHERE p.tenant_id=$1 AND(c.publisher_id IS NOT NULL OR w.publisher_id IS NOT NULL) ORDER BY p.name,p.id`, tenant, from.Format("2006-01"), to.Format("2006-01"), from, end)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	personal := []map[string]any{}
	codes := s.publisherCodes(ctx, tenant)
	for rows.Next() {
		var id uuid.UUID
		var name string
		var gross, tax, paid, withheld int64
		if err := rows.Scan(&id, &name, &gross, &tax, &paid, &withheld); err != nil {
			rows.Close()
			writeInternal(w, r, err)
			return
		}
		personal = append(personal, map[string]any{"publisher_id": id, "name": name, "code": codes[id], "gross": gross, "planned_tax": tax, "paid_gross": paid, "withheld_tax": withheld, "paid_net": paid - withheld})
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	var receiptVAT int64
	if err := s.pool.QueryRow(ctx, `SELECT COALESCE(sum(vat_amount),0)::bigint FROM finance_receipts WHERE tenant_id=$1 AND received_on>=$2 AND received_on<$3`, tenant, from, end).Scan(&receiptVAT); err != nil {
		writeInternal(w, r, err)
		return
	}
	vatRows, err := s.pool.Query(ctx, `SELECT st.id,a.name,st.period,st.our_amount,st.partner_amount,st.vat_mode,st.vat_rate_bps,st.status,st.invoice_no FROM finance_statements st JOIN advertisers a ON a.id=st.advertiser_id WHERE st.tenant_id=$1 AND st.period>=$2 AND st.period<=$3 ORDER BY st.period,a.name`, tenant, from.Format("2006-01"), to.Format("2006-01"))
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer vatRows.Close()
	vatList := []map[string]any{}
	for vatRows.Next() {
		var id uuid.UUID
		var partner, period, mode, status, invoice string
		var ours, rate int64
		var confirmed *int64
		if err := vatRows.Scan(&id, &partner, &period, &ours, &confirmed, &mode, &rate, &status, &invoice); err != nil {
			writeInternal(w, r, err)
			return
		}
		base := ours
		if confirmed != nil {
			base = *confirmed
		}
		v := statementVAT(base, mode, rate)
		vatList = append(vatList, map[string]any{"id": id, "partner": partner, "period": period, "status": status, "invoice_no": invoice, "tax_base": v.Base, "vat_amount": v.VAT, "invoice_total": v.Total, "vat_rate_bps": rate})
	}
	if err := vatRows.Err(); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, 200, map[string]any{"personal": personal, "vat": vatList, "receipt_vat": receiptVAT, "from": from.Format("2006-01"), "to": to.Format("2006-01")})
}

// The accountant can trace one receipt back to its real case allocations.
func (s *Server) receiptAllocations(w http.ResponseWriter, r *http.Request) {
	if !s.financeGate(w, r) {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx := r.Context()
	rows, err := s.pool.Query(ctx, `SELECT pp.id,c.id,COALESCE(c.external_order_id,''),upper(cp.slug),COALESCE(p.name,''),pp.amount,pp.paid_on,pp.note FROM partner_payments pp JOIN finance_receipts f ON f.id=pp.receipt_id AND f.tenant_id=$2 JOIN conversions c ON c.id=pp.conversion_id AND c.tenant_id=f.tenant_id JOIN campaigns cp ON cp.id=c.campaign_id LEFT JOIN publishers p ON p.id=c.publisher_id WHERE pp.receipt_id=$1 AND pp.tenant_id=$2 ORDER BY pp.created_at,pp.id`, id, s.tenantOf(r))
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var payment, conversion uuid.UUID
		var order, campaign, publisher, note string
		var amount int64
		var on time.Time
		if err := rows.Scan(&payment, &conversion, &order, &campaign, &publisher, &amount, &on, &note); err != nil {
			writeInternal(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": payment, "conversion_id": conversion, "order": order, "campaign_code": campaign, "publisher": publisher, "amount": amount, "paid_on": on.Format("2006-01-02"), "note": note})
	}
	if err := rows.Err(); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, 200, out)
}
