package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"time"

	"github.com/google/uuid"
)

// The browser submits the selected row IDs, never monetary values. Reload scope and payment data for export.
func (s *Server) exportReconciliation(w http.ResponseWriter, r *http.Request) {
	if !s.featureGate(w, r, "doi_soat") {
		return
	}
	var body struct {
		Rows     []uuid.UUID `json:"rows"`
		Projects []uuid.UUID `json:"projects"`
		Filters  []string    `json:"filters"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<20)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Rows) > exportMaxRows || len(body.Filters) > 30 {
		badRequest(w, r, "bộ lọc xuất đối soát không hợp lệ")
		return
	}
	report := s.reconciliationData(w, r)
	if report == nil {
		return
	}
	selected := map[uuid.UUID]bool{}
	for _, id := range body.Rows {
		selected[id] = true
	}
	projects := map[uuid.UUID]bool{}
	for _, id := range body.Projects {
		projects[id] = true
	}
	rows := make([]map[string]any, 0)
	for _, row := range report["rows"].([]map[string]any) {
		if selected[row["id"].(uuid.UUID)] && (len(projects) == 0 || projects[row["project_id"].(uuid.UUID)]) {
			rows = append(rows, row)
		}
	}
	data, err := reconciliationWorkbook(report, rows, projects, body.Filters)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="doi-soat-`+time.Now().In(vnZone).Format("2006-01-02-150405")+`.xlsx"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func reconciliationWorkbook(report map[string]any, rows []map[string]any, selectedProjects map[uuid.UUID]bool, filters []string) ([]byte, error) {
	text := func(v any) xlsxCell {
		if v == nil {
			return xlsxCell{}
		}
		return xlsxCell{Text: fmt.Sprint(v)}
	}
	num := func(v int64) xlsxCell { return xlsxCell{Num: float64(v), IsNum: true, Style: 2} }
	header := func(labels ...string) []xlsxCell {
		out := make([]xlsxCell, len(labels))
		for i, label := range labels {
			out[i] = xlsxCell{Text: label, Style: 1}
		}
		return out
	}
	stateLabels := map[string]string{"paid": "Đã thanh toán", "partial": "Thanh toán một phần", "unpaid": "Chưa thanh toán", "none": "Chưa có hoa hồng"}
	admin := report["role"] == "admin"
	type aggregate struct {
		name, partner                               string
		count, total, paid, unpaid, owed, got, left int64
	}
	add := func(a *aggregate, row map[string]any) {
		a.count++
		a.total += row["mine_total"].(int64)
		a.paid += row["mine_paid"].(int64)
		a.unpaid += row["mine_unpaid"].(int64)
		if admin {
			a.owed += row["partner_owed"].(int64)
			a.got += row["partner_got"].(int64)
			a.left += row["partner_left"].(int64)
		}
	}
	sum := &aggregate{name: "TỔNG CỘNG"}
	byProject := map[uuid.UUID]*aggregate{}
	byMember := map[string]*aggregate{}
	for _, project := range report["projects"].([]map[string]any) {
		id := project["id"].(uuid.UUID)
		if len(selectedProjects) == 0 || selectedProjects[id] {
			byProject[id] = &aggregate{name: project["name"].(string), partner: project["partner"].(string)}
		}
	}
	detailHeader := header("Mã lead / đơn", "Dự án", "Chiến dịch", "Đối tác", "Thành viên", "TeamLead", "AM", "Ngày duyệt", "Giá trị đơn", "Hoa hồng", "Đã thanh toán hoa hồng", "Chưa thanh toán hoa hồng", "Trạng thái hoa hồng", "Trạng thái lead")
	if admin {
		detailHeader = append(detailHeader, header("Đối tác phải trả", "Đối tác đã trả", "Đối tác còn lại", "Mức hoa hồng", "HH Pub", "HH TeamLead", "HH AM", "HH HOD", "Tổng HH Pub + quản lý")...)
	}
	// The whole commission by who gets it (owner, 2026-11-16), admin only like the partner columns.
	bonusKeys := []string{"pub_bonus", "tl_bonus", "am_bonus", "hod_bonus", "bonus_total"}
	bonusSum := make([]int64, len(bonusKeys))
	bonusOf := func(row map[string]any, k string) int64 { v, _ := row[k].(int64); return v }
	details := [][]xlsxCell{detailHeader}
	for _, row := range rows {
		add(sum, row)
		id := row["project_id"].(uuid.UUID)
		if a := byProject[id]; a != nil {
			add(a, row)
		}
		memberKey := fmt.Sprint(row["sale_id"])
		a := byMember[memberKey]
		if a == nil {
			a = &aggregate{name: row["sale_name"].(string)}
			byMember[memberKey] = a
		}
		add(a, row)
		order := row["order"].(string)
		if order == "" {
			order = fmt.Sprint(row["id"])
		}
		cells := []xlsxCell{text(order), text(row["project_name"]), text(row["campaign_code"]), text(row["partner"]), text(row["sale_name"]), text(row["tl_name"]), text(row["am_name"]), text(row["approved_at"].(time.Time).In(vnZone).Format("02/01/2006")), num(row["sale_amount"].(int64)), num(row["mine_total"].(int64)), num(row["mine_paid"].(int64)), num(row["mine_unpaid"].(int64)), text(stateLabels[row["commission_state"].(string)]), text(row["status_label"])}
		if admin {
			cells = append(cells, num(row["partner_owed"].(int64)), num(row["partner_got"].(int64)), num(row["partner_left"].(int64)), text(row["level"]))
			for i, k := range bonusKeys {
				v := bonusOf(row, k)
				bonusSum[i] += v
				cells = append(cells, num(v))
			}
		}
		details = append(details, cells)
	}
	totals := func(a *aggregate) []xlsxCell {
		cells := []xlsxCell{num(a.count), num(a.total), num(a.paid), num(a.unpaid)}
		if admin {
			cells = append(cells, num(a.owed), num(a.got), num(a.left))
		}
		return cells
	}
	aggregateSheet := func(name string, list []*aggregate, project bool) xlsxSheet {
		labels := []string{"Thành viên"}
		widths := []float64{38}
		if project {
			labels = []string{"Dự án", "Đối tác"}
			widths = append(widths, 28)
		}
		labels = append(labels, "Lead đã duyệt", "Hoa hồng", "Đã thanh toán hoa hồng", "Chưa thanh toán hoa hồng")
		widths = append(widths, 18, 24, 28, 28)
		if admin {
			labels = append(labels, "Đối tác phải trả", "Đối tác đã trả", "Đối tác còn lại")
			widths = append(widths, 24, 24, 24)
		}
		data := [][]xlsxCell{header(labels...)}
		sort.Slice(list, func(i, j int) bool { return list[i].name < list[j].name })
		for _, a := range append(list, sum) {
			cells := []xlsxCell{text(a.name)}
			if project {
				cells = append(cells, text(a.partner))
			}
			data = append(data, append(cells, totals(a)...))
		}
		return xlsxSheet{Name: name, Rows: data, Widths: widths, Freeze: true}
	}
	projectList := make([]*aggregate, 0, len(byProject))
	for _, a := range byProject {
		projectList = append(projectList, a)
	}
	members := make([]*aggregate, 0, len(byMember))
	for _, a := range byMember {
		members = append(members, a)
	}
	period := fmt.Sprintf("%v đến %v (tháng duyệt)", report["from"], report["to"])
	if report["period"] == "all" {
		period = "Tất cả thời gian"
	}
	overview := [][]xlsxCell{header("BÁO CÁO ĐỐI SOÁT", "Giá trị"), {text("Kỳ báo cáo"), text(period)}, {text("Thời điểm lấy số liệu"), text(report["generated_at"].(time.Time).In(vnZone).Format("02/01/2006 15:04:05 MST"))}, {text("Phạm vi"), text("Theo quyền tài khoản xuất báo cáo; chỉ lead đã duyệt")}, {text("Dự án trong danh mục đã chọn"), num(int64(len(projectList)))}, {text("Lead đã duyệt"), num(sum.count)}, {text("Tổng hoa hồng"), num(sum.total)}, {text("Hoa hồng đã thanh toán"), num(sum.paid)}, {text("Hoa hồng chưa thanh toán"), num(sum.unpaid)}, {text("Cách tính"), text("Hoa hồng đã trả lấy từ sổ chi (settled), độc lập với tiền đối tác thanh toán.")}, {text("Dự án có 0 lead"), text("Không có lead đã duyệt khớp kỳ và bộ lọc; không đồng nghĩa dự án bị thiếu.")}}
	for _, filter := range filters {
		overview = append(overview, []xlsxCell{text("Điều kiện lọc"), text(filter)})
	}
	totalCells := []xlsxCell{text("TỔNG CỘNG"), {}, {}, {}, {}, {}, {}, {}, {}, num(sum.total), num(sum.paid), num(sum.unpaid), {}, {}}
	if admin {
		totalCells = append(totalCells, num(sum.owed), num(sum.got), num(sum.left), xlsxCell{})
		for _, v := range bonusSum {
			totalCells = append(totalCells, num(v))
		}
		overview = append(overview, []xlsxCell{text("HH Pub / TeamLead / AM / HOD"), text(fmt.Sprintf("%d / %d / %d / %d (tổng %d) — theo bảng hoa hồng và Khoán / Chia", bonusSum[0], bonusSum[1], bonusSum[2], bonusSum[3], bonusSum[4]))})
	}
	details = append(details, totalCells)
	return writeXLSX([]xlsxSheet{{Name: "Tong quan", Widths: []float64{40, 100}, Rows: overview}, aggregateSheet("Theo du an", projectList, true), aggregateSheet("Theo thanh vien", members, false), {Name: "Chi tiet lead", Widths: []float64{34, 38, 28, 28, 28, 28, 28, 18, 24, 24, 28, 28, 26, 26, 24, 24, 24, 16, 20, 20, 20, 20, 26}, Rows: details, Freeze: true}})
}
