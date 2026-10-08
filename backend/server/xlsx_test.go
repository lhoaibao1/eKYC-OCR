package server

import (
	"testing"
	"time"
)

func TestXLSXRoundTrip(t *testing.T) {
	data, err := writeXLSX([]xlsxSheet{
		{Name: "Khác", Rows: [][]xlsxCell{{{Text: "x"}}}},
		{Name: payoutSheet, Freeze: true, Widths: []float64{10, 10}, Rows: [][]xlsxCell{
			{{Text: "Mã NV", Style: 1}, {Text: "Số tiền thực chi *", Style: 1}, {Text: "Ngày chi * (dd/mm/yyyy)", Style: 1}},
			{{Text: "RD260001", Style: 4}, {Num: 1500000, IsNum: true, Style: 2}, {Num: 46302, IsNum: true, Style: 3}},
			{{Text: "Võ & <Nhơn>"}, {}, {Text: "07/10/2026"}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := readXLSX(data, payoutSheet)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[0][1].Text != "Số tiền thực chi *" || rows[1][0].Text != "RD260001" || rows[2][0].Text != "Võ & <Nhơn>" {
		t.Fatalf("rows %+v", rows)
	}
	if n, ok := xlsxMoney(rows[1][1]); !ok || n != 1500000 {
		t.Fatalf("money %d %v", n, ok)
	}
	if _, has := rows[2][1]; has {
		t.Fatal("an empty cell must not be read")
	}
	loc := vnLocation()
	if d, ok := xlsxDate(rows[1][2], loc); !ok || d.Format("2006-01-02") != "2026-10-07" {
		t.Fatalf("serial date %v %v", d, ok)
	}
	if d, ok := xlsxDate(rows[2][2], loc); !ok || d.Format("2006-01-02") != "2026-10-07" {
		t.Fatalf("text date %v %v", d, ok)
	}
	if _, err := readXLSX([]byte("not a zip"), payoutSheet); err == nil {
		t.Fatal("garbage must be refused")
	}
}

func TestXLSXMoneyAndDate(t *testing.T) {
	for in, want := range map[string]int64{"1.234.000": 1234000, "1,234,000 đ": 1234000, "500000": 500000, "2 000 000 VND": 2000000} {
		if n, ok := xlsxMoney(xlsxValue{Text: in}); !ok || n != want {
			t.Fatalf("%q → %d %v", in, n, ok)
		}
	}
	for _, bad := range []string{"-5", "abc", "1.5tr"} {
		if _, ok := xlsxMoney(xlsxValue{Text: bad}); ok {
			t.Fatalf("%q must be refused", bad)
		}
	}
	if _, ok := xlsxMoney(xlsxValue{Num: 12.5, IsNum: true}); ok {
		t.Fatal("fractional đồng must be refused")
	}
	loc := time.UTC
	for _, in := range []string{"7/10/2026", "07-10-2026", "2026-10-07"} {
		if d, ok := xlsxDate(xlsxValue{Text: in}, loc); !ok || d.Format("2006-01-02") != "2026-10-07" {
			t.Fatalf("%q → %v %v", in, d, ok)
		}
	}
	if xlsxColName(0) != "A" || xlsxColName(25) != "Z" || xlsxColName(26) != "AA" || xlsxColIndex("AB12") != 27 {
		t.Fatal("column names")
	}
}
