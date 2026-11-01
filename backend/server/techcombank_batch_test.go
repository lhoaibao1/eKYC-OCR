package server

import (
	"regexp"
	"testing"
	"time"
)

// Techcombank batch file (owner, 2026-10-31): the Mixed template's 8 columns, the bank as its 8-digit code.
func TestTechcombankBatchSheet(t *testing.T) {
	lines := []orderLine{
		{Code: "RD260011", AccountName: "Nguyễn Văn Đông", AccountNumber: " 1968633361 ", BankName: "Vietcombank", Net: 2739996, Open: true},
		{Code: "RD260012", AccountName: "Bùi Văn Long", AccountNumber: "0969965366", BankName: "MB", Net: 45000, Open: true},
		{Code: "RD260013", AccountName: "Trần Thị Mai", AccountNumber: "123", BankName: "CBBank", Net: 1000, Open: true},
		{Code: "RD260014", AccountName: "Bỏ qua", AccountNumber: "9", BankName: "VCB", Net: 1, Open: false, Status: "rejected"},
	}
	batch, missing := techcombankBatchSheet("LC-2026/10-001", "59949999", lines)
	if len(batch.Rows) != 4 || len(batch.Rows[0]) != 8 {
		t.Fatalf("rows %d, cols %d", len(batch.Rows), len(batch.Rows[0]))
	}
	r1 := batch.Rows[1]
	want := []string{"LC202610001001", "59949999", "2739996", "NGUYEN VAN DONG", "1968633361", "", "01203001", "VCB"}
	for i, w := range want {
		if w != "" && r1[i].Text != w {
			t.Fatalf("col %d = %q, want %q", i, r1[i].Text, w)
		}
	}
	if got := batch.Rows[2]; got[6].Text != "01311003" || got[7].Text != "MBB" {
		t.Fatalf("MB row %+v", got)
	}
	if batch.Rows[3][6].Text != "" || len(missing.Rows) != 2 {
		t.Fatalf("a bank without a Techcombank code must be left empty and listed: %+v / %d", batch.Rows[3][6], len(missing.Rows))
	}
	if d := batch.Rows[1][5].Text; d != "3RDHub Vietnam TT hoa hong LC 2026 10 001 RD260011" {
		t.Fatalf("description %q", d)
	}
}

func TestTechcombankFileName(t *testing.T) {
	name := tcbFileName("LC-202610-001", time.Date(2026, 10, 31, 10, 53, 0, 0, vnZone))
	if name != "LC202610001_TCB_20261031_105300.xlsx" || !regexp.MustCompile(`^[A-Za-z0-9_]+\.xlsx$`).MatchString(name) {
		t.Fatal(name)
	}
}
