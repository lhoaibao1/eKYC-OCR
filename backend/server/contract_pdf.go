package server

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

// Contracts as PDF (owner, 2026-10-20: "xuất hđ xuống toàn docx sao ký"): the company signs with MISA eSign, which
// signs PDF files, so the admin downloads contracts as PDF. The filled .docx is turned into PDF by LibreOffice
// (headless, its own throw-away profile), one conversion at a time on this shared box; many files go in one run.
var contractPDFMu sync.Mutex

// docxToPDF converts .docx files to PDF, in the order given.
func docxToPDF(ctx context.Context, docs [][]byte) ([][]byte, error) {
	if len(docs) == 0 {
		return nil, nil
	}
	bin, err := exec.LookPath("soffice")
	if err != nil {
		bin = "/usr/bin/soffice"
		if _, statErr := os.Stat(bin); statErr != nil {
			return nil, fmt.Errorf("LibreOffice (soffice) is not installed")
		}
	}
	contractPDFMu.Lock()
	defer contractPDFMu.Unlock()
	dir, err := os.MkdirTemp("", "hub-contract-pdf-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	args := []string{"--headless", "--norestore", "--nologo", "-env:UserInstallation=file://" + filepath.Join(dir, "profile"), "--convert-to", "pdf", "--outdir", dir}
	for i, d := range docs {
		name := filepath.Join(dir, fmt.Sprintf("c%04d.docx", i))
		if err := os.WriteFile(name, d, 0o600); err != nil {
			return nil, err
		}
		args = append(args, name)
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(30+5*len(docs))*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = append(os.Environ(), "HOME="+dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("soffice: %v: %s", err, trim(string(out), 300))
	}
	pdfs := make([][]byte, len(docs))
	for i := range docs {
		data, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("c%04d.pdf", i)))
		if err != nil {
			return nil, fmt.Errorf("soffice made no PDF for file %d", i+1)
		}
		pdfs[i] = data
	}
	return pdfs, nil
}
