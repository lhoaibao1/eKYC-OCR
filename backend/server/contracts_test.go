package server

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

func contractTestFill(signed bool, a contractPartyA) contractFill {
	b := contractPartyB{Name: "Nguyễn Văn A", DateOfBirth: "1996-04-12", IDNumber: "079096001234", IDIssueDate: "2021-06-20",
		IDIssuePlace: "Cục CS QLHC về TTXH", Address: "Phường Hòa Cường, TP Đà Nẵng", Phone: "0905123456", AccountName: "Nguyen Van A",
		AccountNumber: "0123456789", Bank: "Vietcombank", Branch: defaultBankBranch}
	f := contractFill{Number: contractNumber(b.IDNumber), A: a, B: b}
	if signed {
		at := time.Date(2026, 10, 11, 8, 42, 0, 0, time.UTC)
		f.Date = "11/10/2026"
		f.Signed = &memberContract{Number: f.Number, PartyB: b, SignedName: b.Name, SignedAt: at, Digest: contractDigest(f.Number, at, b)}
	}
	return f
}

func documentXML(t *testing.T, data []byte) string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("not a zip: %v", err)
	}
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			rc, _ := f.Open()
			raw, _ := io.ReadAll(rc)
			rc.Close()
			return string(raw)
		}
	}
	t.Fatal("no document.xml")
	return ""
}

func TestContractDocxFilled(t *testing.T) {
	defer func(p string) { contractTemplate = p }(contractTemplate)
	contractTemplate = "../../config/contracts/affiliate-service-v1.docx"

	data, err := renderContractDocx(contractTestFill(true, contractPartyA{TaxCode: "0401234567", AccountNumber: "999888777", Bank: "ACB - Đà Nẵng"}))
	if err != nil {
		t.Fatal(err)
	}
	doc := documentXML(t, data)
	dec := xml.NewDecoder(strings.NewReader(doc))
	for {
		if _, err := dec.Token(); err == io.EOF {
			break
		} else if err != nil {
			t.Fatalf("document.xml is broken: %v", err)
		}
	}
	text := paragraphText(doc)
	for _, want := range []string{"PUCN/079096001234", "NGUYỄN VĂN A", "12/04/1996", "20/06/2021", "Cục CS QLHC về TTXH", "0905123456",
		"NGUYEN VAN A", "0123456789", "Vietcombank", "Trụ sở chính", "Không có", "0401234567", "999888777", "ACB - Đà Nẵng",
		"Hôm nay, ngày 11/10/2026", "Today, on 11/10/2026", "Đã ký điện tử", "15:42 11/10/2026", "Nguyễn Văn A"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q", want)
		}
	}
	if i := strings.Index(text, "["); i >= 0 && strings.Contains(text, "[Số") {
		t.Errorf("a bracket is left: %q", text[i:i+40])
	}
	// Party A's account comes before Party B's.
	if strings.Index(text, "999888777") > strings.Index(text, "0123456789") {
		t.Error("Party A and B accounts swapped")
	}
}

func TestContractDraftKeepsPartyABrackets(t *testing.T) {
	defer func(p string) { contractTemplate = p }(contractTemplate)
	contractTemplate = "../../config/contracts/affiliate-service-v1.docx"

	blocks, err := contractBlocks(contractTestFill(false, contractPartyA{}))
	if err != nil {
		t.Fatal(err)
	}
	var all []string
	for _, b := range blocks {
		all = append(all, b.Text, strings.Join(b.Cells, "|"))
	}
	text := strings.Join(all, "\n")
	for _, want := range []string{"[MST]", "[Ngân hàng, chi nhánh]", "Số: PUCN/079096001234", "12/04/1996", "Ngày sinh / Date of birth|12/04/1996"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(text, "Đã ký điện tử") || strings.Contains(text, "KÝ TẠI ĐÂY") {
		t.Error("an unsigned download shows a signature or the on-screen marker")
	}
	f := contractTestFill(false, contractPartyA{})
	f.Marker = true
	marked, err := contractBlocks(f)
	if err != nil {
		t.Fatal(err)
	}
	var seen bool
	for _, b := range marked {
		if len(b.Cells) == 2 && strings.Contains(b.Cells[1], "KÝ TẠI ĐÂY") && strings.Contains(b.Cells[1], "NGUYỄN VĂN A") {
			seen = true
		}
	}
	if p := nameProps(documentXMLFromBlocksTemplate(t)); !strings.HasPrefix(p, "<w:rPr>") || strings.Count(p, "<w:rPr>") != 1 {
		t.Errorf("name style is not one run's style: %.80q", p)
	}
	if !seen {
		t.Error("the on-screen copy does not mark Party B's place to sign")
	}
	if strings.Contains(text, "[Số CCCD]") || strings.Contains(text, "[HỌ VÀ TÊN BÊN B]") {
		t.Error("Party B left blank")
	}
}

func TestContractPartyBMissing(t *testing.T) {
	b := contractTestFill(false, contractPartyA{}).B
	if m := b.missing(); len(m) != 0 {
		t.Fatalf("complete record reported missing %v", m)
	}
	b.Bank, b.TaxCode = "", ""
	if m := b.missing(); len(m) != 1 || m[0] != "Ngân hàng" {
		t.Fatalf("got %v", m)
	}
	if maskEmail("nguyenvana@gmail.com") != "ng•••••@gmail.com" {
		t.Fatal(maskEmail("nguyenvana@gmail.com"))
	}
}

func documentXMLFromBlocksTemplate(t *testing.T) string {
	t.Helper()
	data, err := renderContractDocx(contractTestFill(false, contractPartyA{}))
	if err != nil {
		t.Fatal(err)
	}
	return documentXML(t, data)
}

func TestContractFlow(t *testing.T) {
	defer func(p string) { contractTemplate = p }(contractTemplate)
	contractTemplate = "../../config/contracts/affiliate-service-v1.docx"
	s, _, tenant := bootSignupServer(t)
	ctx := context.Background()
	email := "contract-" + uuid.NewString()[:8] + "@example.test"
	var uid, pub uuid.UUID
	if err := s.pool.QueryRow(ctx, `INSERT INTO users (email, display_name, password_hash, status) VALUES ($1, 'Ký Thử', 'x', 'active') RETURNING id`, email).Scan(&uid); err != nil {
		t.Fatal(err)
	}
	if err := s.pool.QueryRow(ctx, `INSERT INTO publishers (tenant_id, name, email, status) VALUES ($1, 'Nguyễn Ký Thử', $2, 'approved') RETURNING id`, tenant, email).Scan(&pub); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `INSERT INTO member_profiles (publisher_id, phone, id_number, date_of_birth, id_issue_date, id_issue_place, address, bank_name, bank_account_number, bank_account_name)
VALUES ($1, '0905123456', '079096009999', '1996-04-12', '2021-06-20', 'Cục CS QLHC về TTXH', 'Đà Nẵng', 'Vietcombank', '0123456789', 'NGUYEN KY THU')`, pub); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM member_profiles WHERE publisher_id = $1`, pub)
		_, _ = s.pool.Exec(ctx, `DELETE FROM publishers WHERE id = $1`, pub)
		_, _ = s.pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid)
		for _, t := range []string{"contract_doc", "contract_otp", "contract_handoff", "contract_session"} {
			_, _ = s.lite.db.Exec(`DELETE FROM `+t+` WHERE publisher_id = ?`, pub.String())
		}
	})
	admin := platformhttp.WithPlatformRole(platformhttp.WithTenant(platformhttp.WithUser(ctx, uuid.New()), tenant, uuid.New()), "owner")
	member := platformhttp.WithTenant(platformhttp.WithUser(ctx, uid), tenant, uuid.New())
	call := func(h http.HandlerFunc, c context.Context, body any, params map[string]string, header map[string]string) *httptest.ResponseRecorder {
		t.Helper()
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, "/x", bytes.NewReader(raw))
		rc := chi.NewRouteContext()
		for k, v := range params {
			rc.URLParams.Add(k, v)
		}
		req = req.WithContext(context.WithValue(c, chi.RouteCtxKey, rc))
		for k, v := range header {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h(rec, req)
		return rec
	}
	p := map[string]string{"publisher": pub.String()}
	// Nobody signs unless asked; nothing is held.
	if rec := call(s.contractHandoff, member, nil, nil, nil); rec.Code != http.StatusConflict {
		t.Fatalf("handoff without a request: %d", rec.Code)
	}
	if rec := call(s.requestContract, member, nil, p, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("a member asked for a contract: %d", rec.Code)
	}
	if rec := call(s.requestContract, admin, nil, p, nil); rec.Code != http.StatusCreated {
		t.Fatalf("request: %d %s", rec.Code, rec.Body.String())
	}
	if rec := call(s.requestContract, admin, nil, p, nil); rec.Code != http.StatusConflict {
		t.Fatalf("a second open request: %d", rec.Code)
	}
	if held, _ := s.contractHoldsWithdraw(ctx, tenant, pub); !held {
		t.Fatal("an asked, unsigned member must not withdraw")
	}
	sign := func() {
		t.Helper()
		rec := call(s.contractHandoff, member, nil, nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("handoff: %d %s", rec.Code, rec.Body.String())
		}
		var link struct{ Data struct{ URL string } }
		_ = json.Unmarshal(rec.Body.Bytes(), &link)
		token := link.Data.URL[strings.Index(link.Data.URL, "token=")+6:]
		rec = call(s.econtractOpen, ctx, map[string]string{"token": token}, nil, nil)
		var opened struct{ Data struct{ Session string } }
		_ = json.Unmarshal(rec.Body.Bytes(), &opened)
		if rec.Code != http.StatusOK || opened.Data.Session == "" {
			t.Fatalf("open: %d %s", rec.Code, rec.Body.String())
		}
		if rec := call(s.econtractOpen, ctx, map[string]string{"token": token}, nil, nil); rec.Code != http.StatusUnauthorized {
			t.Fatalf("a link must work once: %d", rec.Code)
		}
		h := map[string]string{"X-Contract-Token": opened.Data.Session}
		if _, err := s.lite.db.Exec(`INSERT OR REPLACE INTO contract_otp (tenant_id, publisher_id, code_hash, expires_at, sent_at, tries) VALUES (?,?,?,?,0,0)`,
			tenant.String(), pub.String(), hashOTP(pub, "123456"), time.Now().Add(time.Minute).Unix()); err != nil {
			t.Fatal(err)
		}
		if rec := call(s.econtractSign, ctx, map[string]any{"code": "000000", "agree": true}, nil, h); rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("wrong code: %d", rec.Code)
		}
		if rec := call(s.econtractSign, ctx, map[string]any{"code": "123456", "agree": true}, nil, h); rec.Code != http.StatusOK {
			t.Fatalf("sign: %d %s", rec.Code, rec.Body.String())
		}
	}
	sign()
	c, _, _ := s.currentContract(ctx, tenant, pub)
	if c.Status != "signed" || c.Number != "PUCN/079096009999" || c.PartyB.AccountNumber != "0123456789" || c.SignedName != "Nguyễn Ký Thử" {
		t.Fatalf("signed contract: %+v", c)
	}
	if held, _ := s.contractHoldsWithdraw(ctx, tenant, pub); held {
		t.Fatal("a signed member must withdraw")
	}
	// Wrong details: void with a reason, sign again.
	if rec := call(s.reissueContract, admin, map[string]string{"reason": " "}, p, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("reissue without a reason: %d", rec.Code)
	}
	if rec := call(s.reissueContract, admin, map[string]string{"reason": "Sai số tài khoản"}, p, nil); rec.Code != http.StatusOK {
		t.Fatalf("reissue: %d %s", rec.Code, rec.Body.String())
	}
	list, _ := s.contractHistory(ctx, tenant, pub)
	if len(list) != 2 || list[0].Version != 2 || list[0].Status != "requested" || list[1].Status != "void" || list[1].CloseReason != "Sai số tài khoản" || !list[1].wasSigned() {
		t.Fatalf("history after reissue: %+v", list)
	}
	if rec := call(s.approveContract, admin, nil, map[string]string{"id": list[0].ID.String()}, nil); rec.Code != http.StatusConflict {
		t.Fatalf("approving an unsigned contract: %d", rec.Code)
	}
	if rec := call(s.cancelContract, admin, nil, p, nil); rec.Code != http.StatusOK {
		t.Fatalf("cancel: %d", rec.Code)
	}
	if held, _ := s.contractHoldsWithdraw(ctx, tenant, pub); held {
		t.Fatal("a cancelled request must not hold withdrawals")
	}
	if rec := call(s.requestContract, admin, nil, p, nil); rec.Code != http.StatusCreated {
		t.Fatalf("request again: %d", rec.Code)
	}
	sign()
	if c, _, _ := s.currentContract(ctx, tenant, pub); c.Version != 3 || c.Status != "signed" {
		t.Fatalf("third version: %+v", c)
	}
}

func TestDigitalSignature(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("word/document.xml")
	_, _ = w.Write([]byte("<w:document/>"))
	_ = zw.Close()
	if _, ok := digitalSignature(".docx", buf.Bytes()); ok {
		t.Fatal("an unsigned docx passed")
	}
	buf.Reset()
	zw = zip.NewWriter(&buf)
	w, _ = zw.Create("_xmlsignatures/sig1.xml")
	_, _ = w.Write([]byte(`<Signature xmlns="http://www.w3.org/2000/09/xmldsig#"><SignatureValue>abc</SignatureValue></Signature>`))
	_ = zw.Close()
	if _, ok := digitalSignature(".docx", buf.Bytes()); !ok {
		t.Fatal("a signed docx was refused")
	}
	if _, ok := digitalSignature(".pdf", []byte("%PDF-1.7 plain")); ok {
		t.Fatal("an unsigned pdf passed")
	}
	if name, ok := digitalSignature(".pdf", []byte("%PDF-1.7 << /Type /Sig /Name (CONG TY 3RDVN) /ByteRange [0 10 20 30] >>")); !ok || name != "CONG TY 3RDVN" {
		t.Fatalf("signed pdf: %q %v", name, ok)
	}
}
