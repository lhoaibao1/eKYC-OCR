package server

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// A filled contract converts to a PDF (skipped where LibreOffice is not installed).
func TestContractPDF(t *testing.T) {
	if _, err := exec.LookPath("soffice"); err != nil {
		t.Skip("no soffice")
	}
	defer func(p string) { contractTemplate = p }(contractTemplate)
	contractTemplate = "../../config/contracts/affiliate-service-v1.docx"
	f := contractTestFill(true, contractPartyA{TaxCode: "0401234567"})
	f.Template = "v2"
	// Party A's automatic signature sits in its own cell, before the representative's name.
	f.Company = &companySign{Name: contractCompanyName, At: f.Signed.SignedAt.Add(time.Minute), Digest: companyDigest(f.Number, f.Signed.Digest, f.Signed.SignedAt)}
	docx, err := renderContractDocx(f)
	if err != nil {
		t.Fatal(err)
	}
	doc := documentXML(t, docx)
	a, b := strings.Index(doc, "Ký tự động ·"), strings.LastIndex(doc, ">"+contractCompanyRep+"</w:t>")
	if a < 0 || b < 0 || a > b || !strings.Contains(doc, "OTP email ·") {
		t.Fatalf("Party A signature missing or misplaced (%d, %d)", a, b)
	}
	pdfs, err := docxToPDF(context.Background(), [][]byte{docx, docx})
	if err != nil {
		t.Fatal(err)
	}
	if len(pdfs) != 2 || !bytes.HasPrefix(pdfs[0], []byte("%PDF")) || !bytes.HasPrefix(pdfs[1], []byte("%PDF")) {
		t.Fatalf("not PDFs: %d", len(pdfs))
	}
	if out := os.Getenv("CONTRACT_PDF_OUT"); out != "" {
		_ = os.WriteFile(out, pdfs[0], 0o644)
	}
}
