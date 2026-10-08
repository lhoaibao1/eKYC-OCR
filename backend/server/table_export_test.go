package server

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestExportTable(t *testing.T) {
	s := &Server{}
	body := `{"name":"Đơn hàng","columns":["Mã đơn","Hoa hồng","Trạng thái"],"rows":[["at:1",1544000,"Đã duyệt"],["DH2",12.5,"Từ chối"]]}`
	rec := httptest.NewRecorder()
	s.exportTable(rec, httptest.NewRequest("POST", "/export.xlsx", strings.NewReader(body)))
	if rec.Code != 200 || !strings.Contains(rec.Header().Get("Content-Disposition"), `filename="don-hang-`) {
		t.Fatalf("status %d, %q", rec.Code, rec.Header().Get("Content-Disposition"))
	}
	rows, err := readXLSX(rec.Body.Bytes(), "Đơn hàng")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[0][1].Text != "Hoa hồng" || !rows[1][1].IsNum || rows[1][1].Num != 1544000 || rows[1][2].Text != "Đã duyệt" || rows[2][1].Num != 12.5 {
		t.Fatalf("rows %+v", rows)
	}
	rec = httptest.NewRecorder()
	s.exportTable(rec, httptest.NewRequest("POST", "/export.xlsx", strings.NewReader(`{"columns":[],"rows":[]}`)))
	if rec.Code != 400 {
		t.Fatalf("empty export: %d", rec.Code)
	}
}
