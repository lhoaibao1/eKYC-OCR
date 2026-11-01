package server

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"path"
	"strconv"
	"strings"
	"time"
)

// A small .xlsx reader and writer (no dependency): enough for the payout file the owner fills in by hand —
// plain cells, one header row, text / number / date cells.

// xlsxCell is one cell to write: Text, or Num when IsNum, with a style (see xlsxStyles). A Formula (without "=")
// is written with Num as its value until the spreadsheet recalculates.
type xlsxCell struct {
	Text    string
	Num     float64
	IsNum   bool
	Style   int
	Formula string
}

type xlsxSheet struct {
	Name   string
	Widths []float64 // column widths in characters
	Rows   [][]xlsxCell
	Freeze bool // keep the first row in view
}

// Styles: 0 plain, 1 header, 2 money "#,##0", 3 date dd/mm/yyyy, 4 text "@", 5 note (grey, wrapped).
const xlsxStyles = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
<numFmts count="1"><numFmt numFmtId="164" formatCode="dd/mm/yyyy"/></numFmts>
<fonts count="3"><font><sz val="11"/><name val="Calibri"/></font><font><b/><sz val="11"/><name val="Calibri"/></font><font><sz val="10"/><color rgb="FF6B7280"/><name val="Calibri"/></font></fonts>
<fills count="3"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill><fill><patternFill patternType="solid"><fgColor rgb="FFE8E3FF"/><bgColor indexed="64"/></patternFill></fill></fills>
<borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders>
<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>
<cellXfs count="6">
<xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/>
<xf numFmtId="0" fontId="1" fillId="2" borderId="0" xfId="0" applyFont="1" applyFill="1" applyAlignment="1"><alignment wrapText="1" vertical="center"/></xf>
<xf numFmtId="3" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/>
<xf numFmtId="164" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/>
<xf numFmtId="49" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/>
<xf numFmtId="0" fontId="2" fillId="0" borderId="0" xfId="0" applyFont="1" applyAlignment="1"><alignment wrapText="1" vertical="top"/></xf>
</cellXfs>
</styleSheet>`

func xlsxColName(i int) string {
	name := ""
	for i++; i > 0; i = (i - 1) / 26 {
		name = string(rune('A'+(i-1)%26)) + name
	}
	return name
}

func xlsxEscape(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// writeXLSX builds a workbook with the given sheets.
func writeXLSX(sheets []xlsxSheet) ([]byte, error) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	put := func(name, body string) error {
		w, err := z.Create(name)
		if err != nil {
			return err
		}
		_, err = io.WriteString(w, body)
		return err
	}
	var ct, wb, rels strings.Builder
	ct.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>`)
	wb.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets>`)
	rels.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`)
	for i, sh := range sheets {
		n := i + 1
		fmt.Fprintf(&ct, `<Override PartName="/xl/worksheets/sheet%d.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`, n)
		fmt.Fprintf(&wb, `<sheet name="%s" sheetId="%d" r:id="rId%d"/>`, xlsxEscape(sh.Name), n, n)
		fmt.Fprintf(&rels, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet%d.xml"/>`, n, n)
		var s strings.Builder
		s.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)
		if sh.Freeze {
			s.WriteString(`<sheetViews><sheetView workbookViewId="0"><pane ySplit="1" topLeftCell="A2" activePane="bottomLeft" state="frozen"/></sheetView></sheetViews>`)
		}
		if len(sh.Widths) > 0 {
			s.WriteString("<cols>")
			for c, wd := range sh.Widths {
				fmt.Fprintf(&s, `<col min="%d" max="%d" width="%.1f" customWidth="1"/>`, c+1, c+1, wd)
			}
			s.WriteString("</cols>")
		}
		s.WriteString("<sheetData>")
		for r, row := range sh.Rows {
			fmt.Fprintf(&s, `<row r="%d">`, r+1)
			for c, cell := range row {
				ref := xlsxColName(c) + strconv.Itoa(r+1)
				style := ""
				if cell.Style > 0 {
					style = fmt.Sprintf(` s="%d"`, cell.Style)
				}
				switch {
				case cell.Formula != "":
					fmt.Fprintf(&s, `<c r="%s"%s><f>%s</f><v>%s</v></c>`, ref, style, xlsxEscape(cell.Formula), strconv.FormatFloat(cell.Num, 'f', -1, 64))
				case cell.IsNum:
					fmt.Fprintf(&s, `<c r="%s"%s><v>%s</v></c>`, ref, style, strconv.FormatFloat(cell.Num, 'f', -1, 64))
				case cell.Text != "":
					fmt.Fprintf(&s, `<c r="%s"%s t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`, ref, style, xlsxEscape(cell.Text))
				case cell.Style > 0:
					fmt.Fprintf(&s, `<c r="%s"%s/>`, ref, style)
				}
			}
			s.WriteString("</row>")
		}
		s.WriteString("</sheetData></worksheet>")
		if err := put(fmt.Sprintf("xl/worksheets/sheet%d.xml", n), s.String()); err != nil {
			return nil, err
		}
	}
	ct.WriteString("</Types>")
	wb.WriteString(`</sheets><calcPr calcId="191029" fullCalcOnLoad="1"/></workbook>`)
	rels.WriteString(`<Relationship Id="rIdStyles" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>`)
	for name, body := range map[string]string{
		"[Content_Types].xml":        ct.String(),
		"_rels/.rels":                `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`,
		"xl/workbook.xml":            wb.String(),
		"xl/_rels/workbook.xml.rels": rels.String(),
		"xl/styles.xml":              xlsxStyles,
	} {
		if err := put(name, body); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// xlsxValue is a read cell: its text, and whether it was a number (then Num holds it).
type xlsxValue struct {
	Text  string
	Num   float64
	IsNum bool
}

var errNotXLSX = errors.New("không đọc được file Excel (.xlsx)")

// readXLSX returns the rows of the sheet called want, else the first sheet. Each row maps column index → value.
func readXLSX(data []byte, want string) ([]map[int]xlsxValue, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, errNotXLSX
	}
	files := map[string]*zip.File{}
	for _, f := range z.File {
		files[f.Name] = f
	}
	read := func(name string) ([]byte, error) {
		f, ok := files[name]
		if !ok {
			return nil, errNotXLSX
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		return io.ReadAll(io.LimitReader(rc, 50<<20))
	}
	var shared []string
	if raw, err := read("xl/sharedStrings.xml"); err == nil {
		var sst struct {
			SI []struct {
				T string `xml:"t"`
				R []struct {
					T string `xml:"t"`
				} `xml:"r"`
			} `xml:"si"`
		}
		if xml.Unmarshal(raw, &sst) == nil {
			for _, si := range sst.SI {
				t := si.T
				for _, r := range si.R {
					t += r.T
				}
				shared = append(shared, t)
			}
		}
	}
	// Which sheet: by name from the workbook, through its relationship.
	sheetPath := ""
	if raw, err := read("xl/workbook.xml"); err == nil {
		var wb struct {
			Sheets []struct {
				Name string `xml:"name,attr"`
				RID  string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
			} `xml:"sheets>sheet"`
		}
		var rels struct {
			Rel []struct {
				ID     string `xml:"Id,attr"`
				Target string `xml:"Target,attr"`
			} `xml:"Relationship"`
		}
		rawRels, _ := read("xl/_rels/workbook.xml.rels")
		if xml.Unmarshal(raw, &wb) == nil && xml.Unmarshal(rawRels, &rels) == nil && len(wb.Sheets) > 0 {
			pick := wb.Sheets[0]
			for _, sh := range wb.Sheets {
				if strings.EqualFold(strings.TrimSpace(sh.Name), want) {
					pick = sh
				}
			}
			for _, rel := range rels.Rel {
				if rel.ID == pick.RID {
					t := strings.TrimPrefix(rel.Target, "/")
					if !strings.HasPrefix(t, "xl/") {
						t = path.Join("xl", t)
					}
					sheetPath = t
				}
			}
		}
	}
	if sheetPath == "" {
		sheetPath = "xl/worksheets/sheet1.xml"
	}
	raw, err := read(sheetPath)
	if err != nil {
		return nil, errNotXLSX
	}
	var ws struct {
		Rows []struct {
			C []struct {
				R  string `xml:"r,attr"`
				T  string `xml:"t,attr"`
				V  string `xml:"v"`
				IS struct {
					T string `xml:"t"`
					R []struct {
						T string `xml:"t"`
					} `xml:"r"`
				} `xml:"is"`
			} `xml:"c"`
		} `xml:"sheetData>row"`
	}
	if err := xml.Unmarshal(raw, &ws); err != nil {
		return nil, errNotXLSX
	}
	out := make([]map[int]xlsxValue, 0, len(ws.Rows))
	for _, row := range ws.Rows {
		cells := map[int]xlsxValue{}
		for i, c := range row.C {
			col := i
			if c.R != "" {
				col = xlsxColIndex(c.R)
			}
			var v xlsxValue
			switch c.T {
			case "s":
				if n, err := strconv.Atoi(strings.TrimSpace(c.V)); err == nil && n >= 0 && n < len(shared) {
					v.Text = shared[n]
				}
			case "inlineStr":
				v.Text = c.IS.T
				for _, r := range c.IS.R {
					v.Text += r.T
				}
			case "str", "b", "e":
				v.Text = c.V
			default:
				v.Text = c.V
				if f, err := strconv.ParseFloat(strings.TrimSpace(c.V), 64); err == nil {
					v.Num, v.IsNum = f, true
				}
			}
			v.Text = strings.TrimSpace(v.Text)
			if v.Text != "" {
				cells[col] = v
			}
		}
		out = append(out, cells)
	}
	return out, nil
}

func xlsxColIndex(ref string) int {
	n := 0
	for _, ch := range ref {
		if ch < 'A' || ch > 'Z' {
			break
		}
		n = n*26 + int(ch-'A'+1)
	}
	return n - 1
}

// xlsxDate reads a date cell: an Excel serial number, or text dd/mm/yyyy, d/m/yyyy, yyyy-mm-dd.
func xlsxDate(v xlsxValue, loc *time.Location) (time.Time, bool) {
	if v.IsNum && v.Num > 20000 && v.Num < 80000 {
		days := math.Floor(v.Num)
		return time.Date(1899, 12, 30, 0, 0, 0, 0, loc).AddDate(0, 0, int(days)), true
	}
	s := strings.TrimSpace(v.Text)
	for _, layout := range []string{"02/01/2006", "2/1/2006", "02-01-2006", "2-1-2006", "2006-01-02", "02.01.2006"} {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// xlsxMoney reads a whole-đồng amount: a number cell, or text like "1.234.000", "1,234,000 đ".
func xlsxMoney(v xlsxValue) (int64, bool) {
	if v.IsNum {
		if v.Num < 0 || v.Num != math.Trunc(v.Num) {
			return 0, false
		}
		return int64(v.Num), true
	}
	s := strings.NewReplacer(".", "", ",", "", " ", "", "đ", "", "Đ", "", "VND", "", "vnd", "", " ", "").Replace(v.Text)
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}
