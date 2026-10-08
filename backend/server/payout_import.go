package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platformhttp "github.com/3rdvn/affiliate-saas/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Hoa hồng khả dụng từ file Excel (owner, 2026-10-08: "đây là bảng up lên cho nhân sự nó xem hoa hồng nó rồi tụi nó
// tự bấm rút tiền … khi có file up lên là có số tiền khả dụng cho từng user"): the HUB gives a template listing every
// member; the owner types each person's commission for the period and uploads it. Every filled row adds that amount
// to the person's available balance (wallet_credits) exactly as written — the HUB computes no amount. Members then
// withdraw from that balance (wallet.go).

const payoutSheet = "Hoa hồng"

// The template's columns. Import finds columns by header text, so the owner may reorder them or drop optional ones.
var payoutCols = []struct {
	key, title string
	width      float64
}{
	{"code", "Mã NV", 12},
	{"name", "Họ tên", 26},
	{"email", "Email", 30},
	{"role", "Vai trò", 12},
	{"id_number", "CCCD", 15},
	{"tax_code", "Mã số thuế", 14},
	{"bank_name", "Ngân hàng", 22},
	{"bank_no", "Số tài khoản", 18},
	{"bank_holder", "Chủ tài khoản", 24},
	{"period", "Kỳ *", 16},
	{"gross", "Hoa hồng trước thuế", 18},
	{"tax", "Thuế TNCN", 12},
	{"amount", "Số tiền khả dụng *", 18},
	{"note", "Ghi chú", 30},
}

type payoutMember struct {
	pub                                                          uuid.UUID
	code, name, email, role, idNumber, taxCode, bank, no, holder string
}

// payoutMembers: every member in reach, with their RD code, role and bank details, sorted by code.
func (s *Server) payoutMembers(ctx context.Context, r *http.Request) ([]payoutMember, error) {
	tenant := s.tenantOf(r)
	rows, err := s.pool.Query(ctx, `
SELECT p.id, p.name, p.email, coalesce(tu.id::text, ''),
  coalesce(mp.id_number, ''), coalesce(mp.tax_code, ''), coalesce(mp.bank_name, ''), coalesce(mp.bank_account_number, ''), coalesce(mp.bank_account_name, '')
FROM publishers p
LEFT JOIN member_profiles mp ON mp.publisher_id = p.id
LEFT JOIN users u ON lower(u.email) = lower(p.email)
LEFT JOIN tenant_users tu ON tu.user_id = u.id AND tu.tenant_id = p.tenant_id
WHERE p.tenant_id = $1`, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	numbers, _ := s.lite.MemberNumbers(ctx, tenant)
	roles := map[string]string{}
	if res, err := s.lite.db.QueryContext(ctx, `SELECT ur.tenant_user_id, r.name FROM user_roles ur JOIN roles r ON r.id = ur.role_id WHERE r.tenant_id = ?`, tenant.String()); err == nil {
		for res.Next() {
			var id, name string
			if res.Scan(&id, &name) == nil {
				roles[id] = name
			}
		}
		res.Close()
	}
	scope := s.dataScope(r)
	var out []payoutMember
	for rows.Next() {
		var m payoutMember
		var member string
		if err := rows.Scan(&m.pub, &m.name, &m.email, &member, &m.idNumber, &m.taxCode, &m.bank, &m.no, &m.holder); err != nil {
			return nil, err
		}
		if !scope.Publisher(m.pub) {
			continue
		}
		if id, err := uuid.Parse(member); err == nil {
			m.code = numbers[id].RD
			m.role = roles[member]
		}
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool {
		if (out[i].code == "") != (out[j].code == "") {
			return out[j].code == ""
		}
		if out[i].code != out[j].code {
			return out[i].code < out[j].code
		}
		return out[i].name < out[j].name
	})
	return out, rows.Err()
}

// GET /payouts/template.xlsx — the file to fill in: one row per member, amounts left empty for the owner.
func (s *Server) payoutTemplate(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "payments", "payments.manage") {
		return
	}
	members, err := s.payoutMembers(r.Context(), r)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	data, err := payoutTemplateXLSX(members)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	name := "hoa-hong-" + time.Now().In(vnLocation()).Format("2006-01-02") + ".xlsx"
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

// payoutTemplateXLSX: the template workbook — the commission sheet (one row per member) and the instructions.
func payoutTemplateXLSX(members []payoutMember) ([]byte, error) {
	header := make([]xlsxCell, len(payoutCols))
	widths := make([]float64, len(payoutCols))
	for i, c := range payoutCols {
		header[i] = xlsxCell{Text: c.title, Style: 1}
		widths[i] = c.width
	}
	rows := [][]xlsxCell{header}
	for _, m := range members {
		rows = append(rows, []xlsxCell{
			{Text: m.code, Style: 4}, {Text: m.name}, {Text: m.email}, {Text: m.role}, {Text: m.idNumber, Style: 4}, {Text: m.taxCode, Style: 4},
			{Text: m.bank}, {Text: m.no, Style: 4}, {Text: m.holder},
			{Style: 4}, {Style: 2}, {Style: 2}, {Style: 2}, {},
		})
	}
	help := [][]xlsxCell{
		{{Text: "Cách điền file hoa hồng", Style: 1}},
		{{Text: "1. Mỗi dòng là một thành viên. Điền \"Số tiền khả dụng\" cho người có hoa hồng trong kỳ; dòng để trống ô này được bỏ qua."}},
		{{Text: "2. Bắt buộc: Mã NV (hoặc Email), Kỳ, Số tiền khả dụng."}},
		{{Text: "3. Kỳ ghi tự do, ví dụ: T10/2026, FE 3% tuần 41. Mỗi người chỉ một dòng cho mỗi kỳ."}},
		{{Text: "4. Số tiền ghi bằng đồng, không có phần lẻ (ví dụ 1500000 hoặc 1.500.000)."}},
		{{Text: "5. Có ghi Hoa hồng trước thuế và Thuế TNCN thì Trước thuế − Thuế phải bằng Số tiền khả dụng."}},
		{{Text: "6. Tải lên xong, số tiền khả dụng được cộng vào số dư của từng người; họ thấy hoa hồng theo kỳ và tự bấm Rút tiền."}},
		{{Text: "7. Tải lại đúng file đã nhập: các dòng đã nạp được bỏ qua, không cộng trùng. Muốn sửa số của một kỳ đã nạp thì xóa khoản đó trên HUB rồi tải lên lại."}},
		{{Text: "8. Có thể thêm dòng cho người chưa có trong danh sách bằng Mã NV hoặc Email của họ trên HUB."}},
	}
	return writeXLSX([]xlsxSheet{{Name: payoutSheet, Widths: widths, Rows: rows, Freeze: true}, {Name: "Hướng dẫn", Widths: []float64{120}, Rows: help}})
}

func vnLocation() *time.Location {
	if loc, err := time.LoadLocation("Asia/Ho_Chi_Minh"); err == nil {
		return loc
	}
	return time.FixedZone("ICT", 7*3600)
}

type payoutImportRow struct {
	Row     int    `json:"row"`
	Code    string `json:"code"`
	Name    string `json:"name"`
	Period  string `json:"period"`
	Gross   int64  `json:"gross"`
	Tax     int64  `json:"tax"`
	Amount  int64  `json:"amount"`
	Note    string `json:"note"`
	Status  string `json:"status"` // ok | duplicate | error
	Error   string `json:"error,omitempty"`
	pub     uuid.UUID
	idemKey string
}

// POST /payouts/import (multipart "file"; ?commit=1 to record) — checks every filled row; with commit, adds the rows
// that passed to the members' balances. Nothing is recorded while any row has an error.
func (s *Server) importPayouts(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "payments", "payments.manage") {
		return
	}
	if err := r.ParseMultipartForm(20 << 20); err != nil {
		badRequest(w, r, "file quá lớn hoặc không đọc được")
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		badRequest(w, r, "chưa chọn file")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 20<<20))
	if err != nil {
		badRequest(w, r, "không đọc được file")
		return
	}
	sheet, err := readXLSX(data, payoutSheet)
	if err != nil {
		badRequest(w, r, err.Error())
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	rows, problem := s.checkPayoutRows(ctx, r, tenant, sheet)
	if problem != "" {
		badRequest(w, r, problem)
		return
	}
	summary := map[string]any{"rows": rows, "ok": 0, "duplicate": 0, "error": 0, "total": int64(0), "committed": false}
	for _, row := range rows {
		summary[row.Status] = summary[row.Status].(int) + 1
		if row.Status == "ok" {
			summary["total"] = summary["total"].(int64) + row.Amount
		}
	}
	if r.URL.Query().Get("commit") != "1" || summary["error"].(int) > 0 || summary["ok"].(int) == 0 {
		platformhttp.WriteData(w, http.StatusOK, summary)
		return
	}
	actor, _ := platformhttp.UserID(ctx)
	added, err := s.recordPayoutRows(ctx, tenant, actor, rows)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	summary["committed"] = true
	_ = s.q.InsertTenantAudit(ctx, dbgen.InsertTenantAuditParams{
		TenantID: tenant, ActorUserID: pgUUID(actor), Action: "wallet.import", Target: payoutSheet,
		Metadata: fmt.Sprintf(`{"rows":%d,"total":%d}`, summary["ok"], summary["total"]), RequestID: platformhttp.RequestID(ctx),
	})
	link := s.appBase(r) + "/payment/wallet"
	for _, row := range added {
		s.notifyPublisher(tenant, row.pub, "wallet_credited", map[string]string{"ky": row.Period, "so_tien": vnd(row.Amount), "link": link})
	}
	platformhttp.WriteData(w, http.StatusOK, summary)
}

// recordPayoutRows adds the rows that passed to the members' balances, in one transaction. A row recorded already
// (same person and period) is skipped. It returns the rows actually added.
func (s *Server) recordPayoutRows(ctx context.Context, tenant, actor uuid.UUID, rows []payoutImportRow) ([]payoutImportRow, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var added []payoutImportRow
	for _, row := range rows {
		if row.Status != "ok" {
			continue
		}
		var id uuid.UUID
		err := tx.QueryRow(ctx, `INSERT INTO wallet_credits (tenant_id, publisher_id, period, gross, tax, amount, note, idempotency_key, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) ON CONFLICT (tenant_id, idempotency_key) DO NOTHING RETURNING id`,
			tenant, row.pub, row.Period, row.Gross, row.Tax, row.Amount, row.Note, row.idemKey, pgUUID(actor)).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			continue // recorded already
		}
		if err != nil {
			return nil, err
		}
		added = append(added, row)
	}
	return added, tx.Commit(ctx)
}

// creditKey: one credit per person and period.
func creditKey(period string, pub uuid.UUID) string {
	return "credit:" + strings.ToLower(strings.Join(strings.Fields(period), " ")) + ":" + pub.String()
}

// checkPayoutRows reads the sheet against the members in reach. The second result is a problem with the file
// itself (no header row).
func (s *Server) checkPayoutRows(ctx context.Context, r *http.Request, tenant uuid.UUID, sheet []map[int]xlsxValue) ([]payoutImportRow, string) {
	// Header text without the "*" and "(…)" hints, lower case: "Số tiền khả dụng *" → "số tiền khả dụng".
	head := func(t string) string {
		t = strings.SplitN(t, "(", 2)[0]
		t = strings.ReplaceAll(t, "*", "")
		return strings.ToLower(strings.Join(strings.Fields(t), " "))
	}
	// The header row: the first row holding "Số tiền khả dụng".
	col := map[string]int{}
	start := -1
	for i, row := range sheet {
		found := map[string]int{}
		for c, v := range row {
			for _, pc := range payoutCols {
				if head(v.Text) == head(pc.title) {
					found[pc.key] = c
				}
			}
		}
		if _, ok := found["amount"]; ok {
			col, start = found, i+1
			break
		}
		if i > 20 {
			break
		}
	}
	if start < 0 {
		return nil, "không thấy dòng tiêu đề có cột \"Số tiền khả dụng\" — hãy dùng file mẫu tải từ HUB"
	}
	if _, ok := col["period"]; !ok {
		return nil, "file thiếu cột bắt buộc: Kỳ"
	}
	_, hasCode := col["code"]
	_, hasEmail := col["email"]
	if !hasCode && !hasEmail {
		return nil, "file thiếu cột Mã NV hoặc Email"
	}
	members, _ := s.payoutMembers(ctx, r)
	byCode, byEmail := map[string]payoutMember{}, map[string]payoutMember{}
	for _, m := range members {
		if m.code != "" {
			byCode[strings.ToUpper(m.code)] = m
		}
		byEmail[strings.ToLower(m.email)] = m
	}
	get := func(row map[int]xlsxValue, key string) xlsxValue {
		if c, ok := col[key]; ok {
			return row[c]
		}
		return xlsxValue{}
	}
	seen := map[string]int{}
	var out []payoutImportRow
	for i := start; i < len(sheet); i++ {
		row := sheet[i]
		amountCell := get(row, "amount")
		if amountCell.Text == "" {
			continue // nothing for this person this period
		}
		p := payoutImportRow{Row: i + 1, Code: get(row, "code").Text, Name: get(row, "name").Text, Period: strings.Join(strings.Fields(get(row, "period").Text), " "), Note: get(row, "note").Text, Status: "ok"}
		fail := func(msg string) {
			if p.Status != "error" {
				p.Status, p.Error = "error", msg
			}
		}
		m, ok := byCode[strings.ToUpper(strings.TrimSpace(p.Code))]
		if !ok || p.Code == "" {
			m, ok = byEmail[strings.ToLower(get(row, "email").Text)]
		}
		if !ok {
			fail("không tìm thấy thành viên theo Mã NV / Email")
		} else {
			p.pub, p.Code, p.Name = m.pub, m.code, m.name
		}
		if p.Period == "" {
			fail("thiếu Kỳ")
		}
		if n, ok := xlsxMoney(amountCell); !ok || n <= 0 {
			fail("Số tiền khả dụng không hợp lệ: " + amountCell.Text)
		} else {
			p.Amount = n
		}
		if v := get(row, "gross"); v.Text != "" {
			if n, ok := xlsxMoney(v); ok {
				p.Gross = n
			} else {
				fail("Hoa hồng trước thuế không hợp lệ: " + v.Text)
			}
		}
		if v := get(row, "tax"); v.Text != "" {
			if n, ok := xlsxMoney(v); ok {
				p.Tax = n
			} else {
				fail("Thuế TNCN không hợp lệ: " + v.Text)
			}
		}
		if p.Gross > 0 && p.Amount > 0 && p.Gross-p.Tax != p.Amount {
			fail(fmt.Sprintf("Trước thuế − Thuế = %s, khác Số tiền khả dụng %s", vnd(p.Gross-p.Tax), vnd(p.Amount)))
		}
		if p.Status == "ok" {
			p.idemKey = creditKey(p.Period, p.pub)
			if prev, dup := seen[p.idemKey]; dup {
				fail(fmt.Sprintf("trùng người và kỳ với dòng %d", prev))
			} else {
				seen[p.idemKey] = p.Row
				var had int64
				err := s.pool.QueryRow(ctx, `SELECT amount FROM wallet_credits WHERE tenant_id = $1 AND idempotency_key = $2`, tenant, p.idemKey).Scan(&had)
				switch {
				case err == nil && had == p.Amount:
					p.Status, p.Error = "duplicate", "đã nạp trước đó, bỏ qua"
				case err == nil:
					fail(fmt.Sprintf("kỳ này đã nạp %s cho người này — muốn sửa thì xóa khoản cũ ở tab Đã nạp rồi tải lên lại", vnd(had)))
				}
			}
		}
		out = append(out, p)
	}
	return out, ""
}
