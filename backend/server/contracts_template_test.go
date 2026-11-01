package server

import (
	"strings"
	"testing"
)

// v2 drops Party A's account row; v1 (what was signed before) keeps it; Party B's account lands in its own row.
func TestContractTemplateV2(t *testing.T) {
	old := contractTemplate
	contractTemplate = "../../config/contracts/affiliate-service-v1.docx"
	defer func() { contractTemplate = old }()
	b := contractPartyB{Name: "Nguyễn Văn A", AccountNumber: "0123456789", AccountName: "NGUYEN VAN A", Bank: "VCB"}
	a := contractPartyA{AccountNumber: "9999888877"}
	text := func(v string) string {
		blocks, err := contractBlocks(contractFill{Number: "PUCN/1", A: a, B: b, Template: v})
		if err != nil {
			t.Fatal(err)
		}
		var sb strings.Builder
		for _, bl := range blocks {
			sb.WriteString(bl.Text + "|" + strings.Join(bl.Cells, "|") + "\\n")
		}
		return sb.String()
	}
	v1, v2 := text("v1"), text("v2")
	if !strings.Contains(v1, "9999888877") || strings.Count(v1, "Số tài khoản / Account no.") != 2 {
		t.Fatalf("v1 changed")
	}
	if strings.Contains(v2, "9999888877") || strings.Count(v2, "Số tài khoản / Account no.") != 1 || !strings.Contains(v2, "0123456789") || strings.Contains(v2, "[Số tài khoản]") {
		t.Fatalf("v2 wrong:\\n%s", v2)
	}
}
