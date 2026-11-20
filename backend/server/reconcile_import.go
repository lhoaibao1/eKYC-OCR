package server

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Nhập đơn từ file trong app Đối soát → Conversion (owner, 2026-11-20: a campaign with no API — TinVay CPS 2 — gets
// its orders "up thủ công … cả 2, và up qua Bi"). Each row goes through the same path as Thêm case thủ công
// (addManualCase): checked first (?commit=0 shows what would happen), recorded with ?commit=1. A row whose order is
// already in the campaign is skipped, never overwritten.

const importMaxRows = 3000

// importHeaders: the file's column names (without accents, lower case) → the field they fill.
var importHeaders = map[string]string{
	"ma don": "order", "ma don hang": "order", "order": "order", "ma case": "order",
	"ma nv": "member", "ma nhan vien": "member", "ma thanh vien": "member", "ma sale": "member",
	"gia tri don": "sale", "gia tri": "sale", "so tien giai ngan": "sale", "giai ngan": "sale",
	"hoa hong doi tac": "payout", "doi tac tra": "payout",
	"trang thai": "status",
	"ngay duyet": "date", "ngay giai ngan": "date", "ngay": "date",
	"muc": "level", "muc hoa hong": "level",
	"ma chien dich": "campaign", "chien dich": "campaign",
	"ghi chu": "note", "ly do": "note",
}

func importStatus(v string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(asciiFold(v))) {
	case "", "da duyet", "duyet", "approved", "da giai ngan", "giai ngan":
		return "approved", true
	case "cho duyet", "cho", "pending", "cho xu ly":
		return "pending", true
	case "tu choi", "rejected", "huy", "da huy", "cancelled":
		return "rejected", true
	}
	return "", false
}

// POST /reconcile/conversions/import (multipart "file", "campaign_code"; ?commit=1 records)
func (s *Server) importManualCases(w http.ResponseWriter, r *http.Request) {
	if !s.featureGate(w, r, "doi_soat") {
		return
	}
	if !s.canManualCase(r) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "chỉ admin nhập đơn từ file")
		return
	}
	if err := r.ParseMultipartForm(20 << 20); err != nil {
		badRequest(w, r, "file quá lớn hoặc không đọc được")
		return
	}
	file, head, err := r.FormFile("file")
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
	sheet, err := readXLSX(data, "")
	if err != nil {
		badRequest(w, r, err.Error())
		return
	}
	if len(sheet) < 2 {
		badRequest(w, r, "file chưa có dòng đơn nào (dòng đầu là tiêu đề cột)")
		return
	}
	if len(sheet)-1 > importMaxRows {
		badRequest(w, r, fmt.Sprintf("tối đa %d đơn mỗi file", importMaxRows))
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	fields := s.leadFields(ctx, tenant)
	col := map[int]string{}
	for i, v := range sheet[0] {
		name := strings.ToLower(strings.Join(strings.Fields(asciiFold(v.Text)), " "))
		name = strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(name, "*"), ":"))
		if f, ok := importHeaders[name]; ok {
			col[i] = f
			continue
		}
		for _, lf := range fields { // a report field by its label (Tên khách hàng, Số điện thoại …) or key
			if name == strings.ToLower(asciiFold(lf.Label)) || name == lf.Key {
				col[i] = "lead:" + lf.Key
			}
		}
	}
	has := map[string]bool{}
	for _, f := range col {
		has[f] = true
	}
	if !has["order"] || !has["member"] {
		badRequest(w, r, "file cần cột Mã đơn và Mã NV (tải file mẫu để xem đủ cột)")
		return
	}
	campaign := strings.TrimSpace(r.FormValue("campaign_code"))
	if campaign == "" && !has["campaign"] {
		badRequest(w, r, "chọn chiến dịch, hoặc thêm cột Mã chiến dịch vào file")
		return
	}
	codes, err := s.memberCodePublishers(ctx, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	commit := r.URL.Query().Get("commit") == "1"
	actor, _ := platformhttp.UserID(ctx)
	defaultNote := "Nhập file " + strings.TrimSpace(head.Filename)
	type result struct {
		Row    int    `json:"row"`
		Order  string `json:"order"`
		Member string `json:"member"`
		Sale   int64  `json:"sale_amount"`
		Status string `json:"status"`
		OK     bool   `json:"ok"`
		Error  string `json:"error,omitempty"`
	}
	var out []result
	created, failed := 0, 0
	seen := map[string]bool{}
	for i, row := range sheet[1:] {
		c := manualCase{Campaign: campaign, Source: "file", Lead: map[string]string{}, Note: defaultNote}
		res := result{Row: i + 2}
		var member string
		blank := true
		var problem string
		for idx, v := range row {
			text := strings.TrimSpace(v.Text)
			if text != "" || v.IsNum {
				blank = false
			}
			switch f := col[idx]; {
			case f == "order":
				c.Order = text
				if v.IsNum && strings.ContainsAny(text, "eE") {
					// Excel turned a long code into a number (1.79E+16) and lost its last digits.
					problem = "Mã đơn bị Excel đổi sang dạng số; đặt cột Mã đơn là Text rồi nhập lại"
				}
			case f == "member":
				member = strings.ToUpper(text)
			case f == "sale":
				if n, ok := xlsxMoney(v); ok {
					c.SaleAmount = n
				} else if text != "" {
					problem = "giá trị đơn không đọc được"
				}
			case f == "payout":
				if n, ok := xlsxMoney(v); ok && (text != "" || v.IsNum) {
					c.Payout = &n
				}
			case f == "status":
				st, ok := importStatus(text)
				if !ok {
					problem = "trạng thái \"" + text + "\" không hiểu (Đã duyệt / Chờ duyệt / Từ chối)"
				}
				c.Status = st
			case f == "date":
				if text == "" && !v.IsNum {
					continue
				}
				if d, ok := xlsxDate(v, vnZone); ok {
					c.ApprovedOn = d.Format("2006-01-02")
				} else {
					problem = "ngày không đọc được (dd/mm/yyyy)"
				}
			case f == "level":
				c.Level = text
			case f == "campaign":
				if text != "" {
					c.Campaign = text
				}
			case f == "note":
				if text != "" {
					c.Note = text
				}
			case strings.HasPrefix(f, "lead:"):
				c.Lead[strings.TrimPrefix(f, "lead:")] = text
			}
		}
		if blank {
			continue
		}
		res.Order, res.Member, res.Sale, res.Status = c.Order, member, c.SaleAmount, c.Status
		if res.Status == "" {
			res.Status = "approved"
		}
		pub, ok := codes[member]
		switch {
		case problem != "":
		case member == "":
			problem = "thiếu Mã NV"
		case !ok:
			problem = "không có thành viên mã " + member
		case seen[strings.ToUpper(c.Campaign)+"|"+c.Order]:
			problem = "mã đơn lặp trong file"
		}
		seen[strings.ToUpper(c.Campaign)+"|"+c.Order] = true
		c.Publisher = pub
		if problem == "" && !commit {
			problem = s.checkManualCase(r, tenant, c)
		}
		if problem == "" && commit {
			if _, err := s.addManualCase(ctx, tenant, actor, c); err != nil {
				var bad caseInputError
				if !errors.As(err, &bad) {
					writeInternal(w, r, err)
					return
				}
				problem = bad.msg
			} else {
				created++
			}
		}
		res.OK, res.Error = problem == "", problem
		if !res.OK {
			failed++
		}
		out = append(out, res)
	}
	if commit && created > 0 {
		s.dsNotify(tenant, s.dsFinanceTeam(ctx, tenant), "manual_case", fmt.Sprintf("Nhập file: %d case", created), defaultNote, "conversion")
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"rows": out, "created": created, "failed": failed, "committed": commit})
}

// checkManualCase: what addManualCase would refuse, without writing (the campaign, a duplicate order, the date).
func (s *Server) checkManualCase(r *http.Request, tenant uuid.UUID, c manualCase) string {
	ctx := r.Context()
	if strings.TrimSpace(c.Order) == "" {
		return "thiếu Mã đơn"
	}
	var campID uuid.UUID
	var status string
	if err := s.pool.QueryRow(ctx, `SELECT id, status FROM campaigns WHERE tenant_id = $1 AND upper(slug) = upper($2)`, tenant, strings.TrimSpace(c.Campaign)).Scan(&campID, &status); err != nil {
		return "không có chiến dịch " + c.Campaign
	}
	if status != "active" {
		return "chiến dịch đang tạm dừng hoặc đã kết thúc, không nhận đơn mới"
	}
	var dup int
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM conversions WHERE tenant_id = $1 AND campaign_id = $2 AND external_order_id = $3`, tenant, campID, strings.TrimSpace(c.Order)).Scan(&dup)
	if dup > 0 {
		return "đơn đã có trong chiến dịch này (bỏ qua)"
	}
	if c.ApprovedOn != "" {
		if d, err := time.ParseInLocation("2006-01-02", c.ApprovedOn, vnZone); err != nil || d.After(time.Now().In(vnZone)) {
			return "ngày ở tương lai"
		}
	}
	if c.SaleAmount < 0 {
		return "giá trị đơn âm"
	}
	return ""
}

// GET /reconcile/conversions/import-template.xlsx — the file to fill in.
func (s *Server) manualCaseTemplate(w http.ResponseWriter, r *http.Request) {
	if !s.featureGate(w, r, "doi_soat") {
		return
	}
	if !s.canManualCase(r) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "chỉ admin nhập đơn từ file")
		return
	}
	head := []string{"Mã đơn", "Mã NV", "Giá trị đơn", "Trạng thái", "Ngày duyệt", "Mức", "Hoa hồng đối tác", "Tên khách hàng", "Số điện thoại", "Ghi chú"}
	cells := make([]xlsxCell, len(head))
	for i, h := range head {
		cells[i] = xlsxCell{Text: h, Style: 1}
	}
	sample := []xlsxCell{{Text: "DON-0001"}, {Text: "RD260001"}, {Num: 10000000, IsNum: true, Style: 2}, {Text: "Đã duyệt"}, {Text: time.Now().In(vnZone).Format("02/01/2006")}, {Text: "High"}, {}, {Text: "Nguyễn Văn A"}, {Text: "0900000000"}, {Text: "Đối tác xác nhận qua email"}}
	guide := [][]xlsxCell{
		{{Text: "Cột", Style: 1}, {Text: "Cách điền", Style: 1}},
		{{Text: "Mã đơn *"}, {Text: "Mã đơn của đối tác. Đơn đã có trong chiến dịch sẽ được bỏ qua. Mã dài toàn số: đặt cột là Text để Excel không làm tròn."}},
		{{Text: "Mã NV *"}, {Text: "Mã thành viên (RD…) của sale."}},
		{{Text: "Giá trị đơn"}, {Text: "Số tiền (đ), ví dụ 10000000 hoặc 10.000.000."}},
		{{Text: "Trạng thái"}, {Text: "Đã duyệt (mặc định), Chờ duyệt hoặc Từ chối."}},
		{{Text: "Ngày duyệt"}, {Text: "dd/mm/yyyy, không được ở tương lai. Để trống = hôm nay."}},
		{{Text: "Mức"}, {Text: "Mức hoa hồng trong Bảng hoa hồng của chiến dịch (ví dụ High). Để trống = mức mặc định."}},
		{{Text: "Hoa hồng đối tác"}, {Text: "Đối tác trả cho mình (đ). Để trống = tính theo giá chiến dịch."}},
		{{Text: "Tên khách hàng, Số điện thoại…"}, {Text: "Mọi trường báo cáo (Cài đặt → Trường báo cáo) theo đúng tên cột."}},
		{{Text: "Ghi chú"}, {Text: "Lý do nhập; để trống = tên file."}},
	}
	data, err := writeXLSX([]xlsxSheet{
		{Name: "Don", Rows: [][]xlsxCell{cells, sample}, Widths: []float64{22, 14, 16, 14, 14, 10, 18, 24, 16, 36}, Freeze: true},
		{Name: "Huong dan", Rows: guide, Widths: []float64{30, 90}},
	})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="mau-nhap-don.xlsx"`)
	_, _ = w.Write(data)
}
