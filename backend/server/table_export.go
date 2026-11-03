package server

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Xuất Excel (owner, 2026-10-08: "chưa có xuất report xuống"): any table on screen can be downloaded as .xlsx. The
// page sends what the person is looking at — the rows after their filters, the columns they see, in that order —
// and gets the workbook back. Nothing is read here that the page did not already have.
//
//	POST /export.xlsx {name, columns: ["Mã đơn", …], rows: [["DH1", 150000, …], …]}
//
// Numbers stay numbers (money can be summed in Excel); everything else is text.

const (
	exportMaxRows  = 100000
	exportMaxCells = 3000000
)

var exportNameRe = regexp.MustCompile(`[^\p{L}\p{N}]+`)

func (s *Server) exportTable(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name    string              `json:"name"`
		Columns []string            `json:"columns"`
		Rows    [][]json.RawMessage `json:"rows"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 200<<20)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		badRequest(w, r, "dữ liệu xuất không đọc được")
		return
	}
	if len(body.Columns) == 0 || len(body.Columns) > 200 || len(body.Rows) > exportMaxRows || len(body.Rows)*len(body.Columns) > exportMaxCells {
		badRequest(w, r, "bảng quá lớn để xuất (tối đa 100.000 dòng)")
		return
	}
	header := make([]xlsxCell, len(body.Columns))
	widths := make([]float64, len(body.Columns))
	for i, c := range body.Columns {
		header[i] = xlsxCell{Text: c, Style: 1}
		widths[i] = float64(min(48, max(10, len([]rune(c))+4)))
	}
	rows := [][]xlsxCell{header}
	for _, raw := range body.Rows {
		line := make([]xlsxCell, len(body.Columns))
		for i := 0; i < len(body.Columns) && i < len(raw); i++ {
			var n float64
			if json.Unmarshal(raw[i], &n) == nil {
				line[i] = xlsxCell{Num: n, IsNum: true}
				if n == float64(int64(n)) && (n >= 1000 || n <= -1000) {
					line[i].Style = 2 // #,##0
				}
				continue
			}
			var text string
			if json.Unmarshal(raw[i], &text) == nil {
				line[i] = xlsxCell{Text: text}
				if l := float64(len([]rune(text)) + 2); l > widths[i] {
					widths[i] = min(60, l)
				}
			}
		}
		rows = append(rows, line)
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		name = "Báo cáo"
	}
	sheet := []rune(exportNameRe.ReplaceAllString(name, " "))
	if len(sheet) > 31 { // Excel's limit for a sheet name
		sheet = sheet[:31]
	}
	data, err := writeXLSX([]xlsxSheet{{Name: strings.TrimSpace(string(sheet)), Widths: widths, Rows: rows, Freeze: true}})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	file := strings.Trim(strings.ToLower(exportNameRe.ReplaceAllString(asciiFold(name), "-")), "-")
	if file == "" {
		file = "bao-cao"
	}
	file += "-" + time.Now().In(vnLocation()).Format("2006-01-02-1504") + ".xlsx"
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="`+file+`"`)
	w.Header().Set("Cache-Control", "no-store")
	ctx := r.Context()
	actor, _ := platformhttp.UserID(ctx)
	meta, _ := json.Marshal(map[string]any{"rows": len(body.Rows), "columns": len(body.Columns)})
	if s.q != nil {
		_ = s.q.InsertTenantAudit(ctx, dbgen.InsertTenantAuditParams{
			TenantID: s.tenantOf(r), ActorUserID: pgUUID(actor), Action: "report.export", Target: name, Metadata: string(meta), RequestID: platformhttp.RequestID(ctx),
		})
	}
	_, _ = w.Write(data)
}

// asciiFold drops Vietnamese marks for file names: "Đơn hàng" → "Don hang".
func asciiFold(s string) string {
	var b strings.Builder
	for _, r := range s {
		if f, ok := vnFold[r]; ok {
			b.WriteRune(f)
		} else if r < 128 {
			b.WriteRune(r)
		} else {
			b.WriteRune(' ')
		}
	}
	return b.String()
}

var vnFold = func() map[rune]rune {
	m := map[rune]rune{'đ': 'd', 'Đ': 'D'}
	for base, all := range map[rune]string{
		'a': "àáảãạăằắẳẵặâầấẩẫậ", 'e': "èéẻẽẹêềếểễệ", 'i': "ìíỉĩị", 'o': "òóỏõọôồốổỗộơờớởỡợ", 'u': "ùúủũụưừứửữự", 'y': "ỳýỷỹỵ",
		'A': "ÀÁẢÃẠĂẰẮẲẴẶÂẦẤẨẪẬ", 'E': "ÈÉẺẼẸÊỀẾỂỄỆ", 'I': "ÌÍỈĨỊ", 'O': "ÒÓỎÕỌÔỒỐỔỖỘƠỜỚỞỠỢ", 'U': "ÙÚỦŨỤƯỪỨỬỮỰ", 'Y': "ỲÝỶỸỴ",
	} {
		for _, r := range all {
			m[r] = base
		}
	}
	return m
}()
