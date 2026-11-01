package server

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"html"
	"io"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Hợp đồng dịch vụ (owner, 2026-10-11). Members sign the owner's service agreement (the .docx kept at
// contractTemplate) as Party B:
//   - number PUCN/<CCCD>; a contract made again after a mistake keeps the number and counts as "lần N";
//   - Party B filled from the member record (name, eKYC identity, phone, bank; branch "Trụ sở chính");
//   - the signature is the member's own name, confirmed with a 6-digit code mailed to their sign-in email, on the
//     contract site (econtract.3rdvn.io.vn, econtract_http.go), never inside the app;
//   - the contract date is the moment the member signs; what was signed (Party B, number, date) is frozen then.
// Nobody signs unless the admin asks them to (Yêu cầu ký): the member is told in the app, on Zalo and by email.
// Statuses: requested → signed (Party B) → approved (the company uploaded the copy it signed with its own digital
// signature); a request can be cancelled; a signed contract can be voided with a reason and made again (ký lại).
// Party A's tax code / account / bank are filled by the owner later (settings key contractPartyAKey).
// A member asked to sign cannot withdraw until they have signed (wallet.go → requestWithdraw).

var contractTemplate = "config/contracts/affiliate-service-v1.docx"

// Template versions (owner, 2026-10-14: "bỏ dòng stk cty"): v2 drops Party A's account row. A contract keeps the
// template it was asked on, so what was signed on v1 still reads the same; new requests use contractTemplateNow.
const contractTemplateNow = "v2"

func contractTemplatePath(version string) string {
	if version == "" || version == "v1" {
		return contractTemplate
	}
	return strings.Replace(contractTemplate, "-v1.docx", "-"+version+".docx", 1)
}

const (
	contractPrefix    = "PUCN/"
	contractPartyAKey = "contract_party_a"
	contractOTPTTL    = 10 * time.Minute
	contractOTPGap    = 60 * time.Second
	contractOTPTries  = 5
	defaultBankBranch = "Trụ sở chính"
)

type contractPartyA struct {
	TaxCode       string `json:"tax_code"`
	AccountNumber string `json:"account_number"`
	Bank          string `json:"bank"`
}

// contractPartyB: the member as the contract names them.
type contractPartyB struct {
	Name          string `json:"name"`
	DateOfBirth   string `json:"date_of_birth"` // yyyy-mm-dd
	IDNumber      string `json:"id_number"`
	IDIssueDate   string `json:"id_issue_date"` // yyyy-mm-dd
	IDIssuePlace  string `json:"id_issue_place"`
	Address       string `json:"address"`
	Phone         string `json:"phone"`
	AccountName   string `json:"account_name"`
	AccountNumber string `json:"account_number"`
	Bank          string `json:"bank"`
	Branch        string `json:"branch"`
	TaxCode       string `json:"tax_code"`
}

// missing: the fields a contract cannot be signed without (the tax code is "nếu có").
func (b contractPartyB) missing() []string {
	var out []string
	for _, f := range []struct{ v, label string }{
		{b.Name, "Họ và tên"}, {b.DateOfBirth, "Ngày sinh"}, {b.IDNumber, "Số CCCD"}, {b.IDIssueDate, "Ngày cấp CCCD"},
		{b.IDIssuePlace, "Nơi cấp CCCD"}, {b.Address, "Địa chỉ thường trú"}, {b.Phone, "Số điện thoại"},
		{b.AccountName, "Chủ tài khoản"}, {b.AccountNumber, "Số tài khoản"}, {b.Bank, "Ngân hàng"},
	} {
		if strings.TrimSpace(f.v) == "" {
			out = append(out, f.label)
		}
	}
	return out
}

// memberContract: one version of a member's contract.
type memberContract struct {
	ID              uuid.UUID      `json:"id"`
	PublisherID     uuid.UUID      `json:"publisher_id"`
	Version         int            `json:"version"`
	Number          string         `json:"number"`
	Status          string         `json:"status"`   // requested | signed | approved | void | cancelled
	Template        string         `json:"template"` // v1 | v2 (contractTemplatePath)
	PartyB          contractPartyB `json:"party_b"`
	RequestedAt     time.Time      `json:"requested_at"`
	RequestedBy     string         `json:"requested_by"`
	SignedName      string         `json:"signed_name"`
	SignedAt        time.Time      `json:"signed_at"`
	SignedEmail     string         `json:"signed_email"`
	IP              string         `json:"ip"`
	Device          string         `json:"device"`
	Digest          string         `json:"digest"`
	ClosedAt        time.Time      `json:"closed_at"`
	ClosedBy        string         `json:"closed_by"`
	CloseReason     string         `json:"close_reason"`
	ApprovedAt      time.Time      `json:"approved_at"`
	ApprovedBy      string         `json:"approved_by"`
	CompanyFile     string         `json:"-"`
	CompanyFileName string         `json:"company_file_name"`
	CompanySigner   string         `json:"company_signer"`
}

func (c memberContract) active() bool {
	return c.Status == "requested" || c.Status == "signed" || c.Status == "approved"
}

func (c memberContract) wasSigned() bool { return !c.SignedAt.IsZero() }

func (l *liteDB) ensureContracts(ctx context.Context) error {
	_, err := l.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS contract_doc (
  id TEXT PRIMARY KEY,
  tenant_id TEXT NOT NULL,
  publisher_id TEXT NOT NULL,
  version INTEGER NOT NULL,
  number TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL,
  party_b TEXT NOT NULL DEFAULT '',
  requested_at INTEGER NOT NULL,
  requested_by TEXT NOT NULL DEFAULT '',
  signed_name TEXT NOT NULL DEFAULT '',
  signed_at INTEGER NOT NULL DEFAULT 0,
  signed_email TEXT NOT NULL DEFAULT '',
  ip TEXT NOT NULL DEFAULT '',
  device TEXT NOT NULL DEFAULT '',
  digest TEXT NOT NULL DEFAULT '',
  closed_at INTEGER NOT NULL DEFAULT 0,
  closed_by TEXT NOT NULL DEFAULT '',
  close_reason TEXT NOT NULL DEFAULT '',
  approved_at INTEGER NOT NULL DEFAULT 0,
  approved_by TEXT NOT NULL DEFAULT '',
  company_file TEXT NOT NULL DEFAULT '',
  company_file_name TEXT NOT NULL DEFAULT '',
  company_signer TEXT NOT NULL DEFAULT '',
  UNIQUE (tenant_id, publisher_id, version)
);
CREATE TABLE IF NOT EXISTS contract_otp (
  tenant_id TEXT NOT NULL,
  publisher_id TEXT NOT NULL,
  code_hash TEXT NOT NULL,
  expires_at INTEGER NOT NULL,
  sent_at INTEGER NOT NULL,
  tries INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (tenant_id, publisher_id)
);
CREATE TABLE IF NOT EXISTS contract_handoff (
  token_hash TEXT PRIMARY KEY,
  tenant_id TEXT NOT NULL,
  publisher_id TEXT NOT NULL,
  user_id TEXT NOT NULL,
  expires_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS contract_session (
  token_hash TEXT PRIMARY KEY,
  tenant_id TEXT NOT NULL,
  publisher_id TEXT NOT NULL,
  user_id TEXT NOT NULL,
  expires_at INTEGER NOT NULL
);`)
	if err != nil {
		return err
	}
	if _, err := l.db.ExecContext(ctx, `ALTER TABLE contract_doc ADD COLUMN template TEXT NOT NULL DEFAULT 'v1'`); err != nil && !strings.Contains(err.Error(), "duplicate column") {
		return err
	}
	return nil
}

const contractDocCols = `id, publisher_id, version, number, status, party_b, requested_at, requested_by, signed_name, signed_at, signed_email,
ip, device, digest, closed_at, closed_by, close_reason, approved_at, approved_by, company_file, company_file_name, company_signer, template`

type rowScanner interface{ Scan(...any) error }

func scanContract(row rowScanner) (memberContract, error) {
	var c memberContract
	var id, pub, partyB string
	var requested, signed, closed, approved int64
	err := row.Scan(&id, &pub, &c.Version, &c.Number, &c.Status, &partyB, &requested, &c.RequestedBy, &c.SignedName, &signed, &c.SignedEmail,
		&c.IP, &c.Device, &c.Digest, &closed, &c.ClosedBy, &c.CloseReason, &approved, &c.ApprovedBy, &c.CompanyFile, &c.CompanyFileName, &c.CompanySigner, &c.Template)
	if err != nil {
		return c, err
	}
	c.ID, _ = uuid.Parse(id)
	c.PublisherID, _ = uuid.Parse(pub)
	if partyB != "" {
		_ = json.Unmarshal([]byte(partyB), &c.PartyB)
	}
	at := func(v int64) time.Time {
		if v == 0 {
			return time.Time{}
		}
		return time.Unix(v, 0).UTC()
	}
	c.RequestedAt, c.SignedAt, c.ClosedAt, c.ApprovedAt = at(requested), at(signed), at(closed), at(approved)
	return c, nil
}

// contractHistory: every version of a member's contract, newest first.
func (s *Server) contractHistory(ctx context.Context, tenant, pub uuid.UUID) ([]memberContract, error) {
	if err := s.lite.ensureContracts(ctx); err != nil {
		return nil, err
	}
	rows, err := s.lite.db.QueryContext(ctx, `SELECT `+contractDocCols+` FROM contract_doc WHERE tenant_id = ? AND publisher_id = ? ORDER BY version DESC`, tenant.String(), pub.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []memberContract
	for rows.Next() {
		c, err := scanContract(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// currentContract: the contract that counts now (asked, signed or approved), else the latest one, else ok=false.
func (s *Server) currentContract(ctx context.Context, tenant, pub uuid.UUID) (memberContract, bool, error) {
	list, err := s.contractHistory(ctx, tenant, pub)
	if err != nil || len(list) == 0 {
		return memberContract{}, false, err
	}
	for _, c := range list {
		if c.active() {
			return c, true, nil
		}
	}
	return list[0], true, nil
}

func (s *Server) contractByID(ctx context.Context, tenant, id uuid.UUID) (memberContract, error) {
	if err := s.lite.ensureContracts(ctx); err != nil {
		return memberContract{}, err
	}
	return scanContract(s.lite.db.QueryRowContext(ctx, `SELECT `+contractDocCols+` FROM contract_doc WHERE tenant_id = ? AND id = ?`, tenant.String(), id.String()))
}

// contractsByMember: each member's current contract and how many versions they have.
func (s *Server) contractsByMember(ctx context.Context, tenant uuid.UUID) (map[uuid.UUID]memberContract, map[uuid.UUID]int, error) {
	if err := s.lite.ensureContracts(ctx); err != nil {
		return nil, nil, err
	}
	rows, err := s.lite.db.QueryContext(ctx, `SELECT `+contractDocCols+` FROM contract_doc WHERE tenant_id = ? ORDER BY version DESC`, tenant.String())
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	cur, count := map[uuid.UUID]memberContract{}, map[uuid.UUID]int{}
	for rows.Next() {
		c, err := scanContract(rows)
		if err != nil {
			return nil, nil, err
		}
		count[c.PublisherID]++
		if have, ok := cur[c.PublisherID]; !ok || (!have.active() && c.active()) {
			cur[c.PublisherID] = c
		}
	}
	return cur, count, rows.Err()
}

// contractHoldsWithdraw: the member was asked to sign and has not yet.
func (s *Server) contractHoldsWithdraw(ctx context.Context, tenant, pub uuid.UUID) (bool, error) {
	c, ok, err := s.currentContract(ctx, tenant, pub)
	return ok && c.Status == "requested", err
}

// partyBOf reads the member as they are now (publisher name + member record).
func (s *Server) partyBOf(ctx context.Context, tenant, pub uuid.UUID) (contractPartyB, error) {
	var name string
	if err := s.pool.QueryRow(ctx, `SELECT name FROM publishers WHERE id = $1 AND tenant_id = $2`, pub, tenant).Scan(&name); err != nil {
		return contractPartyB{}, err
	}
	profiles, err := s.memberProfiles(ctx, []uuid.UUID{pub})
	if err != nil {
		return contractPartyB{}, err
	}
	p := profiles[pub]
	return contractPartyB{
		Name: strings.TrimSpace(name), DateOfBirth: p.DateOfBirth, IDNumber: p.IDNumber, IDIssueDate: p.IDIssueDate,
		IDIssuePlace: p.IDIssuePlace, Address: p.Address, Phone: p.Phone, AccountName: p.BankAccountName,
		AccountNumber: p.BankAccountNumber, Bank: p.BankName, Branch: defaultBankBranch, TaxCode: p.TaxCode,
	}, nil
}

func contractNumber(idNumber string) string {
	if strings.TrimSpace(idNumber) == "" {
		return ""
	}
	return contractPrefix + strings.TrimSpace(idNumber)
}

func (s *Server) contractPartyA(ctx context.Context, tenant uuid.UUID) contractPartyA {
	var a contractPartyA
	if raw, _ := s.lite.TenantSetting(ctx, tenant, contractPartyAKey); raw != "" {
		_ = json.Unmarshal([]byte(raw), &a)
	}
	return a
}

// contractDigest fingerprints what the member signed: number, date and Party B.
func contractDigest(number string, at time.Time, b contractPartyB) string {
	raw, _ := json.Marshal(struct {
		Number string         `json:"number"`
		At     int64          `json:"at"`
		B      contractPartyB `json:"b"`
	}{number, at.Unix(), b})
	sum := sha256.Sum256(raw)
	return strings.ToUpper(hex.EncodeToString(sum[:]))
}

// dmy: yyyy-mm-dd (or a time) as dd/mm/yyyy.
func dmy(v string) string {
	if t, err := time.Parse("2006-01-02", strings.TrimSpace(v)); err == nil {
		return t.Format("02/01/2006")
	}
	return strings.TrimSpace(v)
}

// ---- filling the .docx ----

type contractFill struct {
	Number   string
	Date     string // dd/mm/yyyy, "" before signing
	A        contractPartyA
	B        contractPartyB
	Signed   *memberContract
	Company  *companySign // Party A's automatic electronic signature (contract_auto.go)
	Marker   bool         // unsigned, on screen: point at Party B's place to sign
	Template string       // v1 | v2
}

// queues: each bracket of the template in document order; the same bracket appears for Party A then Party B (the
// tax code, the account), and [dd/mm/yyyy] is the contract date (VN, EN), then the birth date, then the issue date.
// An empty value leaves the bracket in place (Party A before the owner fills it).
func (f contractFill) queues() map[string][]string {
	b := f.B
	upper := strings.ToUpper(b.Name)
	tax := b.TaxCode
	if tax == "" {
		tax = "Không có"
	}
	return map[string][]string{
		"[Số hợp đồng]":          {f.Number, f.Number, f.Number},
		"[Contract number]":      {f.Number, f.Number, f.Number},
		"[dd/mm/yyyy]":           {f.Date, f.Date, dmy(b.DateOfBirth), dmy(b.IDIssueDate)},
		"[MST]":                  {f.A.TaxCode, tax},
		"[Số tài khoản]":         accountQueue(f, b),
		"[Ngân hàng, chi nhánh]": {f.A.Bank},
		"[Bank, branch]":         {f.A.Bank},
		"[HỌ VÀ TÊN BÊN B]":      {upper},
		"[FULL NAME OF PARTY B]": {upper},
		"[Địa chỉ]":              {b.Address},
		"[Số CCCD]":              {b.IDNumber},
		"[Nơi cấp]":              {b.IDIssuePlace},
		"[Số điện thoại]":        {b.Phone},
		"[Tên chủ tài khoản]":    {strings.ToUpper(b.AccountName)},
		"[Ngân hàng]":            {b.Bank},
		"[Chi nhánh]":            {b.Branch},
		"[Ngày ký]":              {f.Date},
		"[Signing date]":         {f.Date},
	}
}

var (
	docxBlock = regexp.MustCompile(`(?s)<w:tbl>.*?</w:tbl>|<w:p[ >].*?</w:p>`)
	docxPara  = regexp.MustCompile(`(?s)<w:p[ >].*?</w:p>`)
	docxText  = regexp.MustCompile(`(?s)(<w:t(?: [^>]*)?>)([^<]*)(</w:t>)`)
	docxRow   = regexp.MustCompile(`(?s)<w:tr[ >].*?</w:tr>`)
	docxCell  = regexp.MustCompile(`(?s)<w:tc>.*?</w:tc>`)
)

// fillParagraph replaces the brackets of one paragraph, whatever runs Word split them into: the value goes into the
// run where the bracket starts (keeping its formatting), the rest of the bracket is cut from the following runs.
func fillParagraph(p string, take func(string) (string, bool), keys []string) string {
	from := 0
	for {
		nodes := docxText.FindAllStringSubmatchIndex(p, -1)
		var joined strings.Builder
		type span struct{ start, end, js int } // content start/end in p, start in joined
		spans := make([]span, 0, len(nodes))
		for _, n := range nodes {
			spans = append(spans, span{n[4], n[5], joined.Len()})
			joined.WriteString(p[n[4]:n[5]])
		}
		text := joined.String()
		at, key := -1, ""
		for _, k := range keys { // longest first, so "[Ngân hàng, chi nhánh]" wins over "[Ngân hàng]"
			if i := strings.Index(text[from:], k); i >= 0 && (at < 0 || from+i < at) {
				at, key = from+i, k
			}
		}
		if at < 0 {
			return p
		}
		value, ok := take(key)
		if !ok {
			from = at + len(key)
			continue
		}
		value = html.EscapeString(value)
		end := at + len(key)
		// Rewrite the runs from the back so earlier offsets stay valid.
		for i := len(spans) - 1; i >= 0; i-- {
			sp := spans[i]
			js, je := sp.js, sp.js+(sp.end-sp.start)
			if je <= at || js >= end {
				continue
			}
			content := p[sp.start:sp.end]
			var next string
			if js <= at { // the run where the bracket starts
				next = content[:at-js] + value
				if je > end {
					next += content[end-js:]
				}
			} else if je > end {
				next = content[end-js:]
			}
			p = p[:sp.start] + next + p[sp.end:]
			if js <= at {
				open := nodes[i][2]
				if tag := p[open:nodes[i][3]]; !strings.Contains(tag, "xml:space") {
					p = p[:open] + `<w:t xml:space="preserve">` + p[nodes[i][3]:]
				}
			}
		}
		from = at + len(value)
	}
}

func contractKeys(q map[string][]string) []string {
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return len(keys[i]) > len(keys[j]) })
	return keys
}

// fillDocument fills document.xml: brackets, then the Party B signature cell when signed.
func fillDocument(doc string, f contractFill) string {
	q := f.queues()
	keys := contractKeys(q)
	take := func(k string) (string, bool) {
		list := q[k]
		if len(list) == 0 {
			return "", false
		}
		v := list[0]
		q[k] = list[1:]
		return v, strings.TrimSpace(v) != ""
	}
	doc = docxPara.ReplaceAllStringFunc(doc, func(p string) string { return fillParagraph(p, take, keys) })
	switch {
	case f.Signed != nil:
		doc = signPartyB(doc, *f.Signed)
		if f.Company != nil {
			doc = signPartyA(doc, *f.Company)
		}
	case f.Marker:
		doc = fillPartyBCell(doc, []string{"", run(`<w:rPr><w:b/><w:color w:val="C00000"/><w:highlight w:val="yellow"/><w:sz w:val="26"/></w:rPr>`, "▶ KÝ TẠI ĐÂY / SIGN HERE ◀"), "", run(nameProps(doc), strings.ToUpper(f.B.Name))})
	}
	return doc
}

// signPartyB writes the electronic signature into Party B's (empty) cell of the signature table: how it was signed,
// the name written as a signature, when and with what, and the member's name in the same style as Party A's
// representative.
func signPartyB(doc string, c memberContract) string {
	small := `<w:rPr><w:i/><w:color w:val="0F8A5F"/><w:sz w:val="18"/></w:rPr>`
	script := `<w:rPr><w:rFonts w:ascii="Segoe Script" w:hAnsi="Segoe Script" w:cs="Segoe Script"/><w:color w:val="1E1452"/><w:sz w:val="36"/></w:rPr>`
	return fillPartyBCell(doc, []string{
		run(small, "✔ Đã ký điện tử / Electronically signed"),
		run(script, c.SignedName),
		run(small, "OTP email · "+c.SignedAt.In(vnZone).Format("15:04 02/01/2006")+" · Mã "+shortDigest(c.Digest)),
		run(nameProps(doc), strings.ToUpper(c.SignedName)),
	})
}

// nameProps: the run style of Party A's representative name in the signature table, used for Party B's name too.
func nameProps(doc string) string {
	at := strings.LastIndex(doc, ">LƯƠNG HOÀI BÃO</w:t>")
	if at < 0 {
		return ""
	}
	start := strings.LastIndex(doc[:at], "<w:r>")
	if start < 0 {
		return ""
	}
	r := doc[start:at]
	if i, j := strings.Index(r, "<w:rPr>"), strings.Index(r, "</w:rPr>"); i >= 0 && j > i {
		return r[i : j+len("</w:rPr>")]
	}
	return ""
}

// fillPartyBCell puts one run into each empty paragraph of Party B's signature cell, in order ("" leaves one empty).
func fillPartyBCell(doc string, lines []string) string { return fillSignCell(doc, 1, lines) }

// fillSignCell: the same for one cell of the signature row (0 = Party A, 1 = Party B).
func fillSignCell(doc string, idx int, lines []string) string {
	head := strings.Index(doc, "ĐẠI DIỆN BÊN B")
	if head < 0 {
		return doc
	}
	rowStart := strings.Index(doc[head:], "<w:tr ")
	if rowStart < 0 {
		return doc
	}
	rowStart += head
	rowEnd := strings.Index(doc[rowStart:], "</w:tr>")
	if rowEnd < 0 {
		return doc
	}
	rowEnd += rowStart
	row := doc[rowStart:rowEnd]
	cells := docxCell.FindAllStringIndex(row, -1)
	if len(cells) <= idx {
		return doc
	}
	cell := row[cells[idx][0]:cells[idx][1]]
	n := 0
	cell = docxPara.ReplaceAllStringFunc(cell, func(p string) string {
		if n >= len(lines) || strings.Contains(p, "<w:t") {
			return p
		}
		if lines[n] != "" {
			p = strings.Replace(centerParagraph(p), "</w:p>", lines[n]+"</w:p>", 1)
		}
		n++
		return p
	})
	row = row[:cells[idx][0]] + cell + row[cells[idx][1]:]
	return doc[:rowStart] + row + doc[rowEnd:]
}

// centerParagraph centres a signature line (Party A's empty lines in the template are not centred, Party B's are);
// <w:jc> goes before the paragraph's <w:rPr>, where the schema wants it.
func centerParagraph(p string) string {
	end := strings.Index(p, "</w:pPr>")
	if end < 0 {
		head := strings.Index(p, ">")
		if head < 0 {
			return p
		}
		return p[:head+1] + `<w:pPr><w:jc w:val="center"/></w:pPr>` + p[head+1:]
	}
	ppr := p[:end]
	if strings.Contains(ppr, "<w:jc ") {
		return p
	}
	at := end
	if i := strings.Index(ppr, "<w:rPr>"); i >= 0 {
		at = i
	} else if i := strings.Index(ppr, "<w:rPr/>"); i >= 0 {
		at = i
	}
	return p[:at] + `<w:jc w:val="center"/>` + p[at:]
}

func run(props, text string) string {
	return `<w:r>` + props + `<w:t xml:space="preserve">` + html.EscapeString(text) + `</w:t></w:r>`
}

func shortDigest(d string) string {
	if len(d) <= 12 {
		return d
	}
	return d[:6] + "…" + d[len(d)-6:]
}

// accountQueue: v1 has Party A's account then Party B's; v2 only Party B's.
func accountQueue(f contractFill, b contractPartyB) []string {
	if f.Template == "" || f.Template == "v1" {
		return []string{f.A.AccountNumber, b.AccountNumber}
	}
	return []string{b.AccountNumber}
}

// renderContractDocx: the template with everything filled in, as a .docx.
func renderContractDocx(f contractFill) ([]byte, error) {
	src, err := zip.OpenReader(contractTemplatePath(f.Template))
	if err != nil {
		return nil, err
	}
	defer src.Close()
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for _, file := range src.File {
		rc, err := file.Open()
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return nil, err
		}
		if file.Name == "word/document.xml" {
			data = []byte(fillDocument(string(data), f))
		}
		header := file.FileHeader
		w, err := zw.CreateHeader(&header)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(data); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// contractBlock: one piece of the agreement for reading on screen (a paragraph, or a table row's cells).
type contractBlock struct {
	Text   string   `json:"text,omitempty"`
	Cells  []string `json:"cells,omitempty"`
	Center bool     `json:"center,omitempty"`
	Bold   bool     `json:"bold,omitempty"`
}

func paragraphText(p string) string {
	var b strings.Builder
	for _, m := range docxText.FindAllStringSubmatch(p, -1) {
		b.WriteString(html.UnescapeString(m[2]))
	}
	return b.String()
}

// contractBlocks reads the filled agreement as text blocks, in order.
func contractBlocks(f contractFill) ([]contractBlock, error) {
	src, err := zip.OpenReader(contractTemplatePath(f.Template))
	if err != nil {
		return nil, err
	}
	defer src.Close()
	var doc string
	for _, file := range src.File {
		if file.Name == "word/document.xml" {
			rc, err := file.Open()
			if err != nil {
				return nil, err
			}
			data, err := io.ReadAll(rc)
			rc.Close()
			if err != nil {
				return nil, err
			}
			doc = fillDocument(string(data), f)
		}
	}
	var out []contractBlock
	for _, part := range docxBlock.FindAllString(doc, -1) {
		if strings.HasPrefix(part, "<w:tbl>") {
			for _, row := range docxRow.FindAllString(part, -1) {
				var cells []string
				for _, cell := range docxCell.FindAllString(row, -1) {
					var lines []string
					for _, p := range docxPara.FindAllString(cell, -1) {
						if t := strings.TrimSpace(paragraphText(p)); t != "" {
							lines = append(lines, t)
						}
					}
					cells = append(cells, strings.Join(lines, "\n"))
				}
				if strings.TrimSpace(strings.Join(cells, "")) != "" {
					out = append(out, contractBlock{Cells: cells})
				}
			}
			continue
		}
		t := strings.TrimSpace(paragraphText(part))
		if t == "" {
			continue
		}
		out = append(out, contractBlock{Text: t, Center: strings.Contains(part, `<w:jc w:val="center"/>`), Bold: strings.Contains(part, "<w:b/>")})
	}
	return out, nil
}
