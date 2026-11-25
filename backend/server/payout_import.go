package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Hoa hồng khả dụng từ file Excel (owner, 2026-10-08: "đây là bảng up lên cho nhân sự nó xem hoa hồng nó rồi tụi nó
// tự bấm rút tiền … khi có file up lên là có số tiền khả dụng cho từng user"): the HUB gives a template listing every
// member; the owner types each person's commission for the period and uploads it. Every filled row adds that amount
// to the person's available balance (wallet_credits) exactly as written — the HUB computes no amount. Members then
// withdraw from that balance (wallet.go).

const payoutSheet = "Hoa hồng"

// The template's columns (owner, 2026-10-19: "làm tối giản dùm t … Thuế TNCN thì thêm dô file ai trừ thì t ghi còn k
// thì k ghi"): who, which period, the commission, the tax the owner deducts (empty = none), a note. What the member
// can withdraw is Hoa hồng − Thuế TNCN; nothing more is withheld when they withdraw. Import finds columns by header
// text, so the owner may reorder them; the last ones are only read, from files made before.
var payoutCols = []struct {
	key, title string
	width      float64
}{
	{"code", "Mã NV", 12},
	{"name", "Họ tên", 28},
	{"period", "Kỳ *", 16},
	{"gross", "Hoa hồng *", 18},
	{"tax", "Thuế TNCN (%)", 16},
	{"note", "Ghi chú", 32},
	{"email", "Email", 30},
	{"amount", "Số tiền khả dụng *", 18},
	{"gross", "Hoa hồng trước thuế", 18},
}

// payoutTemplateCols: the columns the template is written with.
const payoutTemplateCols = 6

// noTaxText: what the template shows in Thuế TNCN for a member marked "không trừ thuế TNCN".
const noTaxText = "Không trừ thuế"

type payoutMember struct {
	pub                                                          uuid.UUID
	code, name, email, role, idNumber, taxCode, bank, no, holder string
	noTax                                                        bool // marked "không trừ thuế TNCN" (member_tax)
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
	noTax := s.lite.noTaxMembers(ctx, tenant)
	for i := range out {
		out[i].noTax = noTax[out[i].pub]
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

// GET /payouts/template.xlsx — the file to fill in: one row per member, the amount left for the owner, and a second
// sheet with each member's rate on every campaign as set in Khoán / Chia hoa hồng (owner, 2026-10-11: "chỉ hiện %
// bonus đã được set thôi chứ sao hiện sẵn hoa hồng" — the owner works the amounts out himself).
func (s *Server) payoutTemplate(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "payments", "payments.manage") {
		return
	}
	ctx := r.Context()
	members, err := s.payoutMembers(ctx, r)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	data, err := payoutTemplateXLSX(members, s.memberRateSheet(ctx, s.tenantOf(r), members))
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

// rateSheet: each member's own rate per campaign column ("Campaign" or "Campaign · level").
type rateSheet struct {
	columns []string
	rates   map[uuid.UUID][]string // publisher → one text per column ("" = not set)
}

// memberRateSheet: the rates set for the members (their own price, or what their manager split to them), on the
// campaigns that have prices; columns nobody has a rate in are left out.
func (s *Server) memberRateSheet(ctx context.Context, tenant uuid.UUID, members []payoutMember) rateSheet {
	out := rateSheet{rates: map[uuid.UUID][]string{}}
	rows, err := s.pool.Query(ctx, `SELECT id, name FROM campaigns WHERE tenant_id = $1 ORDER BY name`, tenant)
	if err != nil {
		return out
	}
	type camp struct {
		id   uuid.UUID
		name string
	}
	var camps []camp
	for rows.Next() {
		var c camp
		if rows.Scan(&c.id, &c.name) == nil {
			camps = append(camps, c)
		}
	}
	rows.Close()
	memberOf := map[uuid.UUID]uuid.UUID{}
	for _, m := range members {
		memberOf[m.pub] = s.publisherMember(ctx, tenant, m.pub)
	}
	for _, c := range camps {
		name := c.name
		if content, err := s.lite.Content(ctx, c.id); err == nil && content.Name != "" {
			name = content.Name
		}
		for _, lv := range s.campaignLevels(ctx, c.id) {
			sc := s.splitContext(ctx, tenant, c.id, lv.Label) // once per campaign and level (same as ownRate)
			if len(sc.prices) == 0 {
				continue
			}
			col := make([]string, 0, len(members))
			any := false
			for _, m := range members {
				text := ""
				if mid := memberOf[m.pub]; mid != uuid.Nil {
					if rate := sc.lineRates(splitLine(sc.managers, mid))[0]; rate != nil {
						text, any = rateText(*rate), true
					}
				}
				col = append(col, text)
			}
			if !any {
				continue
			}
			title := name
			if lv.Label != "" {
				title += " · " + lv.Label
			}
			out.columns = append(out.columns, title)
			for i, m := range members {
				out.rates[m.pub] = append(out.rates[m.pub], col[i])
			}
		}
	}
	return out
}

// payoutTemplateXLSX: the commission sheet (one row per member, the amount left for the owner), the members' rates,
// and the instructions.
func payoutTemplateXLSX(members []payoutMember, rates rateSheet) ([]byte, error) {
	header := make([]xlsxCell, payoutTemplateCols)
	widths := make([]float64, payoutTemplateCols)
	for i, c := range payoutCols[:payoutTemplateCols] {
		header[i] = xlsxCell{Text: c.title, Style: 1}
		widths[i] = c.width
	}
	rows := [][]xlsxCell{header}
	for _, m := range members {
		tax := xlsxCell{}
		if m.noTax {
			tax = xlsxCell{Text: noTaxText}
		}
		rows = append(rows, []xlsxCell{{Text: m.code, Style: 4}, {Text: m.name}, {Style: 4}, {Style: 2}, tax, {}})
	}
	rateHead := []xlsxCell{{Text: "Mã NV", Style: 1}, {Text: "Họ tên", Style: 1}, {Text: "Vai trò", Style: 1}}
	rateWidths := []float64{12, 26, 12}
	for _, c := range rates.columns {
		rateHead = append(rateHead, xlsxCell{Text: c, Style: 1})
		rateWidths = append(rateWidths, 18)
	}
	rateRows := [][]xlsxCell{rateHead}
	for _, m := range members {
		line := []xlsxCell{{Text: m.code, Style: 4}, {Text: m.name}, {Text: m.role}}
		for _, t := range rates.rates[m.pub] {
			line = append(line, xlsxCell{Text: t})
		}
		rateRows = append(rateRows, line)
	}
	help := [][]xlsxCell{
		{{Text: "Cách điền file hoa hồng", Style: 1}},
		{{Text: "1. Mỗi dòng một thành viên. Điền Kỳ và Hoa hồng cho người có hoa hồng; dòng để trống được bỏ qua."}},
		{{Text: "2. Thuế TNCN ghi theo %: 5%, 10%, 15% hoặc 20% (ghi 10 hay 10% đều được), HUB tự tính số tiền thuế trên Hoa hồng. Không trừ thì để trống. Người được đánh dấu \"Không trừ thuế\" trên HUB thì không ghi được thuế."}},
		{{Text: "3. Số dư của thành viên cộng đủ Hoa hồng. Thuế TNCN được trừ khi thành viên rút tiền, thành viên thấy rõ số thuế bị trừ."}},
		{{Text: "4. Số tiền ghi bằng đồng, ví dụ 1500000 hoặc 1.500.000. Kỳ ghi tự do, ví dụ T10/2026; một người có thể nhiều dòng trong một kỳ (ví dụ Hoa hồng có thuế và Thưởng để trống Thuế TNCN)."}},
		{{Text: "5. Tải lại đúng file đã nhập thì dòng đã nạp được bỏ qua. Muốn sửa số một kỳ đã nạp: xóa khoản đó trên HUB rồi tải lên lại."}},
	}
	return writeXLSX([]xlsxSheet{
		{Name: payoutSheet, Widths: widths, Rows: rows, Freeze: true},
		{Name: "Mức hoa hồng", Widths: rateWidths, Rows: rateRows, Freeze: true},
		{Name: "Hướng dẫn", Widths: []float64{140}, Rows: help},
	})
}

func vnLocation() *time.Location {
	if loc, err := time.LoadLocation("Asia/Ho_Chi_Minh"); err == nil {
		return loc
	}
	return time.FixedZone("ICT", 7*3600)
}

type payoutImportRow struct {
	Row     int     `json:"row"`
	Code    string  `json:"code"`
	Name    string  `json:"name"`
	Period  string  `json:"period"`
	Gross   int64   `json:"gross"`
	Tax     int64   `json:"tax"`
	TaxRate float64 `json:"tax_rate,omitempty"` // % written in Thuế TNCN; Tax = Hoa hồng × TaxRate
	Amount  int64   `json:"amount"`
	Note    string  `json:"note"`
	Status  string  `json:"status"` // ok | duplicate | error
	Error   string  `json:"error,omitempty"`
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
	s.payoutSheet(w, r, sheet)
}

// POST /payouts/import-rows {"rows":[{code, period, gross, tax, note}]} (?commit=1) — the same check and recording as
// the file, for commissions typed or pasted on the web (owner, 2026-10-20: "nhập file lên hoặc là nhập trên web").
func (s *Server) importPayoutRows(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "payments", "payments.manage") {
		return
	}
	var body struct {
		Rows []struct {
			Code   string `json:"code"`
			Period string `json:"period"`
			Gross  string `json:"gross"`
			Tax    string `json:"tax"`
			Note   string `json:"note"`
		} `json:"rows"`
	}
	if platformhttp.Decode(r, &body) != nil || len(body.Rows) == 0 || len(body.Rows) > 5000 {
		badRequest(w, r, "Nhập ít nhất một dòng (tối đa 5000)")
		return
	}
	// The rows become a sheet with the template's headers, so web and file go through one check.
	sheet := []map[int]xlsxValue{{0: {Text: "Mã NV"}, 1: {Text: "Kỳ *"}, 2: {Text: "Hoa hồng *"}, 3: {Text: "Thuế TNCN"}, 4: {Text: "Ghi chú"}}}
	for _, row := range body.Rows {
		sheet = append(sheet, map[int]xlsxValue{0: {Text: strings.TrimSpace(row.Code)}, 1: {Text: strings.TrimSpace(row.Period)}, 2: {Text: strings.TrimSpace(row.Gross)}, 3: {Text: strings.TrimSpace(row.Tax)}, 4: {Text: strings.TrimSpace(row.Note)}})
	}
	s.payoutSheet(w, r, sheet)
}

// payoutSheet checks the rows (file or web) and, with ?commit=1 and no error, adds them to the members' balances.
func (s *Server) payoutSheet(w http.ResponseWriter, r *http.Request, sheet []map[int]xlsxValue) {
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
	// ?release_at=YYYY-MM-DD: the credits are số dư tạm until 00:00 of that day (Vietnam time); none or a past day =
	// withdrawable at once (owner, 2026-10-23).
	var releaseAt *time.Time
	if v := strings.TrimSpace(r.URL.Query().Get("release_at")); v != "" {
		day, err := time.ParseInLocation("2006-01-02", v, vnLocation())
		if err != nil {
			badRequest(w, r, "Ngày được rút không hợp lệ")
			return
		}
		if day.After(time.Now()) {
			releaseAt = &day
		}
	}
	actor, _ := platformhttp.UserID(ctx)
	added, err := s.recordPayoutRows(ctx, tenant, actor, rows, releaseAt)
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
		state := "đã vào số dư, rút được ngay"
		if releaseAt != nil {
			state = "là hoa hồng tạm tính, được rút từ ngày " + releaseAt.Format("02/01/2006")
		}
		s.notifyPublisher(tenant, row.pub, "wallet_credited", map[string]string{"ky": row.Period, "so_tien": vnd(row.Amount), "trang_thai": state, "link": link})
	}
	platformhttp.WriteData(w, http.StatusOK, summary)
}

// recordPayoutRows adds the rows that passed to the members' balances, in one transaction. A row whose key was
// recorded meanwhile is skipped. It returns the rows actually added.
func (s *Server) recordPayoutRows(ctx context.Context, tenant, actor uuid.UUID, rows []payoutImportRow, releaseAt *time.Time) ([]payoutImportRow, error) {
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
		err := tx.QueryRow(ctx, `INSERT INTO wallet_credits (tenant_id, publisher_id, period, gross, tax, amount, note, idempotency_key, created_by, release_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) ON CONFLICT (tenant_id, idempotency_key) DO NOTHING RETURNING id`,
			tenant, row.pub, row.Period, row.Gross, row.Tax, row.Amount, row.Note, row.idemKey, pgUUID(actor), releaseAt).Scan(&id)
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

// creditKey: the key of a person's first khoản in a period; more khoản in that period add "#2", "#3", ….
func creditKey(period string, pub uuid.UUID) string {
	return "credit:" + strings.ToLower(strings.Join(strings.Fields(period), " ")) + ":" + pub.String()
}

type loadedCredit struct {
	key         string
	amount, tax int64
	used        bool // matched by a row of this file already
}

// creditsOf: the khoản loaded under a period key (base or base#n), oldest first.
func (s *Server) creditsOf(ctx context.Context, tenant uuid.UUID, base string) []*loadedCredit {
	rows, err := s.pool.Query(ctx, `SELECT idempotency_key, amount, tax FROM wallet_credits WHERE tenant_id = $1
  AND (idempotency_key = $2 OR left(idempotency_key, length($2) + 1) = $2 || '#') ORDER BY created_at, idempotency_key`, tenant, base)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []*loadedCredit
	for rows.Next() {
		c := &loadedCredit{}
		if rows.Scan(&c.key, &c.amount, &c.tax) == nil {
			out = append(out, c)
		}
	}
	return out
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
		_, hasAmount := found["amount"]
		_, hasGross := found["gross"]
		if hasAmount || hasGross {
			col, start = found, i+1
			break
		}
		if i > 20 {
			break
		}
	}
	if start < 0 {
		return nil, "không thấy dòng tiêu đề có cột \"Hoa hồng\" — hãy dùng file mẫu tải từ HUB"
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
	had, taken := map[string][]*loadedCredit{}, map[string]bool{}
	var out []payoutImportRow
	for i := start; i < len(sheet); i++ {
		row := sheet[i]
		_, newFile := col["gross"]
		amountCell := get(row, "amount")
		if newFile {
			amountCell = get(row, "gross")
		}
		if n, ok := xlsxMoney(amountCell); amountCell.Text == "" || (ok && n == 0) {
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
		// Thuế TNCN is a % of Hoa hồng (owner, 2026-10-23: "thuế TNCN là % chứ, 5-10-15-20%"); an amount over 100 đ is
		// still read as đồng, as files made before wrote it.
		taxPct := 0.0
		if v := get(row, "tax"); v.Text != "" && !strings.Contains(strings.ToLower(v.Text), "không") {
			if pct, isPct, ok := taxPercent(v); !ok {
				fail("Thuế TNCN không hợp lệ: " + v.Text + " — ghi theo %, ví dụ 10%")
			} else if isPct {
				taxPct = pct
			} else {
				p.Tax = int64(pct)
			}
		}
		if (p.Tax > 0 || taxPct > 0) && m.noTax {
			fail(p.Name + " được đánh dấu không trừ thuế TNCN — để trống ô Thuế TNCN")
		}
		if newFile {
			n, ok := xlsxMoney(amountCell)
			if ok && taxPct > 0 {
				p.Tax, p.TaxRate = int64(math.Round(float64(n)*taxPct/100)), taxPct
			}
			if !ok || n <= 0 {
				fail("Hoa hồng không hợp lệ: " + amountCell.Text)
			} else if p.Tax >= n {
				fail(fmt.Sprintf("Thuế TNCN %s không nhỏ hơn Hoa hồng %s", vnd(p.Tax), vnd(n)))
			} else {
				// The balance gets the whole Hoa hồng; Thuế TNCN is kept back when the member withdraws (owner,
				// 2026-10-23: "có trừ thuế là có trừ thuế khi rút … chứ đâu phải + số dư sau trừ thuế").
				p.Gross, p.Amount = n, n
			}
		} else {
			// A file made before 2026-10-19: Số tiền khả dụng (and maybe Hoa hồng trước thuế / Thuế TNCN).
			if taxPct > 0 {
				fail("file cũ không có cột Hoa hồng nên không tính được thuế theo % — dùng file mẫu mới")
			}
			if n, ok := xlsxMoney(amountCell); !ok || n <= 0 {
				fail("Số tiền khả dụng không hợp lệ: " + amountCell.Text)
			} else {
				p.Amount = n
			}
		}
		if p.Status == "ok" {
			// One person may get several khoản in one Kỳ — e.g. Hoa hồng with thuế and a Thưởng without (owner,
			// 2026-11-25: "1 người t muốn chia mấy khoản kệ t … Thưởng là k tính thuế"). A row equal to a khoản already
			// loaded for that person and Kỳ (same Hoa hồng and thuế) is that khoản: skipped, so uploading the same file
			// again adds nothing. Any other row is one more khoản, with the next free key (credit:…, credit:…#2, …).
			base := creditKey(p.Period, p.pub)
			ex, loaded := had[base]
			if !loaded {
				ex = s.creditsOf(ctx, tenant, base)
				had[base] = ex
				for _, c := range ex {
					taken[c.key] = true
				}
			}
			var match *loadedCredit
			for _, c := range ex {
				if !c.used && c.amount == p.Amount && c.tax == p.Tax {
					match = c
					break
				}
			}
			if match != nil {
				match.used = true
				p.Status, p.Error = "duplicate", "đã nạp trước đó, bỏ qua"
			} else {
				p.idemKey = base
				for n := 2; taken[p.idemKey]; n++ {
					p.idemKey = fmt.Sprintf("%s#%d", base, n)
				}
				taken[p.idemKey] = true
				if len(ex) > 0 {
					var sum int64
					for _, c := range ex {
						sum += c.amount
					}
					// Not an error, but said out loud: a corrected amount would be a second khoản, not a fix.
					p.Error = fmt.Sprintf("nạp thêm — kỳ này người này đã có %s (muốn sửa số thì xóa khoản cũ ở tab Đã nạp)", vnd(sum))
				}
			}
		}
		out = append(out, p)
	}
	return out, ""
}

// taxPercent reads Thuế TNCN: "10%", "10", 10 or 0.1 (a cell formatted as %) are 10 %; up to 35 %, the top bracket.
// A number over 100 is an amount in đồng (isPct false, value in đồng) from a file made before 2026-10-23.
func taxPercent(v xlsxValue) (value float64, isPct, ok bool) {
	t := strings.TrimSpace(v.Text)
	pctSign := strings.HasSuffix(t, "%")
	var n float64
	if v.IsNum && !pctSign {
		n = v.Num
	} else {
		f, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(strings.TrimSuffix(t, "%")), ",", "."), 64)
		if err != nil {
			if m, mok := xlsxMoney(v); mok && m > 100 {
				return float64(m), false, true
			}
			return 0, false, false
		}
		n = f
	}
	switch {
	case n < 0:
		return 0, false, false
	case n > 100 && !pctSign:
		m, mok := xlsxMoney(v)
		return float64(m), false, mok
	case n > 0 && n < 1 && !pctSign:
		n *= 100 // 0.1 = 10 %
	}
	if n > 35 {
		return 0, false, false
	}
	return math.Round(n*100) / 100, true, true
}
