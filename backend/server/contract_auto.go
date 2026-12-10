package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Party A signs by itself (owner, 2026-10-20: "ký tự động giống bên B … tự xử và duyệt luôn", confirmed: Party A's
// automatic electronic signature, no MISA digital signature, approve the waiting ones too). Once a member has signed
// (OTP email), HUB writes the company representative's electronic signature into Party A's cell, keeps the PDF signed
// by both and marks the contract approved; the member is told. Uploading a MISA-signed file still works for a
// contract that is waiting.
const (
	contractAutoBy      = "Ký tự động"
	contractCompanyRep  = "LƯƠNG HOÀI BÃO" // Party A's representative as written in the template
	contractCompanyName = "Lương Hoài Bão"
)

// companySign: Party A's automatic signature on one contract.
type companySign struct {
	Name   string
	At     time.Time
	Digest string
	Verify string // "app…/xac-thuc/<code>" when the PDF is signed with 3RDVN's key (doc_sign.go)
}

// companyDigest fingerprints Party A's signature: the contract, what Party B signed, and when Party A signed.
func companyDigest(number, memberDigest string, at time.Time) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("A|%s|%s|%d", number, memberDigest, at.Unix())))
	return strings.ToUpper(hex.EncodeToString(sum[:]))
}

// companySignOf: Party A's automatic signature of an approved contract, or nil when the company approved another way.
func companySignOf(c memberContract) *companySign {
	if c.Status != "approved" || c.ApprovedBy != contractAutoBy || c.ApprovedAt.IsZero() {
		return nil
	}
	return &companySign{Name: contractCompanyName, At: c.ApprovedAt, Digest: companyDigest(c.Number, c.Digest, c.ApprovedAt)}
}

// signPartyA writes the automatic signature into Party A's cell, above the representative's name.
func signPartyA(doc string, a companySign) string {
	small := `<w:rPr><w:i/><w:color w:val="0F8A5F"/><w:sz w:val="18"/></w:rPr>`
	script := `<w:rPr><w:rFonts w:ascii="Segoe Script" w:hAnsi="Segoe Script" w:cs="Segoe Script"/><w:color w:val="1E1452"/><w:sz w:val="36"/></w:rPr>`
	return fillSignCell(doc, 0, []string{
		run(small, "✔ Đã ký điện tử / Electronically signed"),
		run(script, a.Name),
		run(small, companyLine(a)),
	})
}

func companyLine(a companySign) string {
	line := "Ký tự động · " + a.At.In(vnZone).Format("15:04 02/01/2006")
	if a.Verify != "" {
		return line + " · Xác thực: " + a.Verify
	}
	return line + " · Mã " + shortDigest(a.Digest)
}

var contractAutoMu sync.Mutex

// autoApproveContract signs one member-signed contract for Party A and approves it.
func (s *Server) autoApproveContract(ctx context.Context, tenant uuid.UUID, c memberContract) error {
	if c.Status != "signed" {
		return nil
	}
	at := time.Now().UTC().Truncate(time.Second)
	f, err := s.fillFor(ctx, tenant, c)
	if err != nil {
		return err
	}
	f.Company = &companySign{Name: contractCompanyName, At: at, Digest: companyDigest(c.Number, c.Digest, at)}
	// With 3RDVN's key the PDF is signed and carries the code to check it (doc_sign.go).
	code := ""
	if _, err := loadSignKey(); err == nil {
		code = newDocCode()
		f.Company.Verify = verifyLink(s.publicBase(ctx), code)
	}
	docx, err := renderContractDocx(f)
	if err != nil {
		return err
	}
	pdfs, err := docxToPDF(ctx, [][]byte{docx})
	if err != nil {
		return err
	}
	name := c.ID.String() + ".pdf"
	if err := s.putFile(ctx, areaContracts, name, pdfs[0], 0o640); err != nil {
		return err
	}
	if code != "" {
		title := "Hợp đồng " + maskNumber(c.Number)
		if c.Version > 1 {
			title += fmt.Sprintf(" lần %d", c.Version)
		}
		if _, err := s.signDocument(ctx, tenant, "contract", c.ID.String(), title, pdfs[0], code); err != nil {
			log.Printf("sign contract %s: %v", c.Number, err)
		}
	}
	fileName := "Hop-dong-" + strings.ReplaceAll(c.Number, "/", "-")
	if c.Version > 1 {
		fileName += fmt.Sprintf("-lan-%d", c.Version)
	}
	res, err := s.lite.db.ExecContext(ctx, `UPDATE contract_doc SET status = 'approved', approved_at = ?, approved_by = ?, company_file = ?, company_file_name = ?, company_signer = ? WHERE id = ? AND tenant_id = ? AND status = 'signed'`,
		at.Unix(), contractAutoBy, name, fileName+".pdf", contractCompanyRep+" · chữ ký điện tử tự động", c.ID.String(), tenant.String())
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	s.idLog(ctx, tenant, uuid.Nil, "contract.approved", c.PublisherID, map[string]any{"version": c.Version, "file": fileName + ".pdf", "auto": true}) // identity_log.go
	if uid, memberName := s.userOfPublisher(ctx, tenant, c.PublisherID); uid != uuid.Nil {
		s.notifyUsers(tenant, "contract_approved", []uuid.UUID{uid}, map[string]string{"ten": memberName, "so_hop_dong": c.Number, "link": s.publicBase(ctx) + "/account/contract"})
	}
	return nil
}

// autoApproveSigned signs and approves every contract waiting for the company, oldest first.
func (s *Server) autoApproveSigned(ctx context.Context) {
	contractAutoMu.Lock()
	defer contractAutoMu.Unlock()
	if err := s.lite.ensureContracts(ctx); err != nil {
		return
	}
	rows, err := s.lite.db.QueryContext(ctx, `SELECT tenant_id, `+contractDocCols+` FROM contract_doc WHERE status = 'signed' ORDER BY signed_at`)
	if err != nil {
		log.Printf("contract auto-approve: %v", err)
		return
	}
	type waiting struct {
		tenant uuid.UUID
		c      memberContract
	}
	var list []waiting
	for rows.Next() {
		var t string
		c, err := scanContract(prefixScanner{rows, &t})
		if err != nil {
			log.Printf("contract auto-approve: %v", err)
			continue
		}
		if id, err := uuid.Parse(t); err == nil {
			list = append(list, waiting{id, c})
		}
	}
	rows.Close()
	for _, w := range list {
		if err := s.autoApproveContract(ctx, w.tenant, w.c); err != nil {
			log.Printf("contract auto-approve %s: %v", w.c.Number, err)
		}
	}
}

// autoApproveSoon runs the approval in the background, outside the member's request.
func (s *Server) autoApproveSoon() { go s.autoApproveSigned(context.Background()) }

// prefixScanner reads one extra leading column (the tenant) before the contract's own.
type prefixScanner struct {
	row   rowScanner
	first *string
}

func (p prefixScanner) Scan(dest ...any) error { return p.row.Scan(append([]any{p.first}, dest...)...) }

// RunContractAutoApprove approves member-signed contracts right away and catches up every minute (a failed PDF run
// is tried again; contracts signed before this existed are approved on the first run).
func (s *Server) RunContractAutoApprove(ctx context.Context) {
	s.autoApproveSigned(ctx)
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.autoApproveSigned(ctx)
		}
	}
}
