package server

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// The app side of the service agreement (contracts.go): the member sees where their contract stands and opens the
// contract site to sign it; the admin asks members to sign, reminds, cancels, makes a contract again after a mistake,
// and approves a signed one by uploading the copy the company signed with its digital signature.

// fillFor: what one contract version shows. A signed version shows exactly what was signed; one not signed yet
// shows the member as they are now.
func (s *Server) fillFor(ctx context.Context, tenant uuid.UUID, c memberContract) (contractFill, error) {
	f := contractFill{A: s.contractPartyA(ctx, tenant), Template: c.Template}
	if c.wasSigned() {
		f.Number, f.B, f.Date = c.Number, c.PartyB, c.SignedAt.In(vnZone).Format("02/01/2006")
		f.Signed = &c
		f.Company = companySignOf(c)
		if f.Company != nil {
			if code := s.docCodeFor(ctx, tenant, "contract", c.ID.String()); code != "" {
				f.Company.Verify = verifyLink(s.publicBase(ctx), code)
			}
		}
		return f, nil
	}
	b, err := s.partyBOf(ctx, tenant, c.PublisherID)
	if err != nil {
		return f, err
	}
	f.Number, f.B = contractNumber(b.IDNumber), b
	return f, nil
}

// contractJSON: one version for the screens.
func (s *Server) contractJSON(ctx context.Context, tenant uuid.UUID, c memberContract) (map[string]any, error) {
	f, err := s.fillFor(ctx, tenant, c)
	if err != nil {
		return nil, err
	}
	out := map[string]any{
		"id": c.ID, "version": c.Version, "number": f.Number, "status": c.Status, "party_b": f.B,
		"requested_at": c.RequestedAt, "close_reason": c.CloseReason, "company_signed": c.CompanyFile != "",
		"company_file_name": c.CompanyFileName, "company_signer": c.CompanySigner,
	}
	if c.Status == "requested" {
		out["missing"] = f.B.missing()
	}
	if c.wasSigned() {
		out["signed_at"], out["signed_name"], out["signed_email"] = c.SignedAt, c.SignedName, maskEmail(c.SignedEmail)
		out["ip"], out["device"], out["digest"] = c.IP, c.Device, c.Digest
	}
	if !c.ClosedAt.IsZero() {
		out["closed_at"], out["closed_by"] = c.ClosedAt, c.ClosedBy
	}
	if !c.ApprovedAt.IsZero() {
		out["approved_at"], out["approved_by"] = c.ApprovedAt, c.ApprovedBy
	}
	return out, nil
}

func maskEmail(e string) string {
	at := strings.LastIndex(e, "@")
	if at <= 0 {
		return e
	}
	local := []rune(e[:at])
	keep := 2
	if len(local) <= 2 {
		keep = 1
	}
	return string(local[:keep]) + strings.Repeat("•", 5) + e[at:]
}

func writeDocx(w http.ResponseWriter, name string, data []byte) {
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.docx"`, strings.ReplaceAll(name, "/", "-")))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

// serveContract writes one version: the company-signed copy when asked and present, else the filled .docx
// (marked "KÝ TẠI ĐÂY" for the screen while it waits for the member).
func (s *Server) serveContract(w http.ResponseWriter, r *http.Request, tenant uuid.UUID, c memberContract) {
	if r.URL.Query().Get("signed") == "1" && c.CompanyFile != "" {
		data, _, err := s.getFile(r.Context(), areaContracts, c.CompanyFile)
		if err != nil {
			writeInternal(w, r, err)
			return
		}
		kind := "application/pdf"
		if strings.HasSuffix(c.CompanyFile, ".docx") {
			kind = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
		}
		w.Header().Set("Content-Type", kind)
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-da-duyet%s"`, strings.ReplaceAll(c.Number, "/", "-"), filepath.Ext(c.CompanyFile)))
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(data)
		return
	}
	f, err := s.fillFor(r.Context(), tenant, c)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	f.Marker = r.URL.Query().Get("view") == "1" && c.Status == "requested"
	data, err := renderContractDocx(f)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	name := "Hop-dong-" + f.Number
	if c.Version > 1 {
		name += fmt.Sprintf("-lan-%d", c.Version)
	}
	// ?format=pdf: the same contract as PDF, to sign with MISA eSign (owner, 2026-10-20).
	if r.URL.Query().Get("format") == "pdf" {
		pdfs, err := docxToPDF(r.Context(), [][]byte{data})
		if err != nil {
			writeInternal(w, r, err)
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.pdf"`, strings.ReplaceAll(name, "/", "-")))
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(pdfs[0])
		return
	}
	writeDocx(w, name, data)
}

// GET /contract-docs/pending.zip — every contract the member signed and the company has not approved yet, as one
// .zip of PDF files (.docx with ?format=docx) (owner, 2026-10-14: "admin k tải được hđ về thì làm sao ký?"): the company signs them in one go.
func (s *Server) pendingContractsZip(w http.ResponseWriter, r *http.Request) {
	if !s.contractAdmin(w, r) {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	rows, err := s.lite.db.QueryContext(ctx, `SELECT `+contractDocCols+` FROM contract_doc WHERE tenant_id = ? AND status = 'signed' ORDER BY signed_at`, tenant.String())
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	var docs []memberContract
	for rows.Next() {
		c, err := scanContract(rows)
		if err != nil {
			rows.Close()
			writeInternal(w, r, err)
			return
		}
		docs = append(docs, c)
	}
	rows.Close()
	if len(docs) == 0 {
		platformhttp.WriteError(w, r, http.StatusNotFound, "none", "Không có hợp đồng nào đang chờ công ty duyệt")
		return
	}
	// PDF by default, for MISA eSign (owner, 2026-10-20); ?format=docx keeps the Word files.
	asPDF := r.URL.Query().Get("format") != "docx"
	names := make([]string, 0, len(docs))
	files := make([][]byte, 0, len(docs))
	for _, c := range docs {
		f, err := s.fillFor(ctx, tenant, c)
		if err != nil {
			writeInternal(w, r, err)
			return
		}
		data, err := renderContractDocx(f)
		if err != nil {
			writeInternal(w, r, err)
			return
		}
		name := "Hop-dong-" + strings.ReplaceAll(f.Number, "/", "-")
		if c.Version > 1 {
			name += fmt.Sprintf("-lan-%d", c.Version)
		}
		if c.PartyB.Name != "" {
			name += "-" + slugName(c.PartyB.Name)
		}
		names = append(names, name)
		files = append(files, data)
	}
	ext := ".docx"
	if asPDF {
		pdfs, err := docxToPDF(ctx, files)
		if err != nil {
			writeInternal(w, r, err)
			return
		}
		files, ext = pdfs, ".pdf"
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for i, name := range names {
		fw, err := zw.Create(name + ext)
		if err != nil {
			writeInternal(w, r, err)
			return
		}
		_, _ = fw.Write(files[i])
	}
	if err := zw.Close(); err != nil {
		writeInternal(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="hop-dong-cho-duyet-%s.zip"`, time.Now().In(vnZone).Format("20060102")))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(buf.Bytes())
}

// slugName: "Nguyễn Văn A" → "Nguyen-Van-A" for file names.
func slugName(name string) string {
	return strings.Join(strings.Fields(asciiFold(name)), "-")
}

// ---- member, in the app ----

// GET /contract — the member's current contract ({status: "none"} when they were never asked to sign).
func (s *Server) getContract(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tenant := s.tenantOf(r)
	pub, ok := s.selfPublisher(ctx)
	if !ok {
		platformhttp.WriteData(w, http.StatusOK, map[string]any{"status": "none"})
		return
	}
	c, ok, err := s.currentContract(ctx, tenant, pub)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if !ok {
		platformhttp.WriteData(w, http.StatusOK, map[string]any{"status": "none"})
		return
	}
	view, err := s.contractJSON(ctx, tenant, c)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, view)
}

// GET /contract/file — the member's current contract (?signed=1: the company-signed copy).
func (s *Server) contractFile(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tenant := s.tenantOf(r)
	pub, ok := s.selfPublisher(ctx)
	c, found, err := s.currentContract(ctx, tenant, pub)
	if !ok || err != nil || !found {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "Chưa có hợp đồng")
		return
	}
	s.serveContract(w, r, tenant, c)
}

// POST /contract/handoff — a one-time link to the contract site, only while the member is asked to sign.
func (s *Server) contractHandoff(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tenant := s.tenantOf(r)
	uid, _ := platformhttp.UserID(ctx)
	pub, ok := s.selfPublisher(ctx)
	if !ok {
		platformhttp.WriteError(w, r, http.StatusForbidden, "no_member", "tài khoản này không có hồ sơ thành viên")
		return
	}
	c, found, err := s.currentContract(ctx, tenant, pub)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if !found || c.Status != "requested" {
		platformhttp.WriteError(w, r, http.StatusConflict, "not_requested", "Không có hợp đồng nào đang chờ bạn ký")
		return
	}
	b, err := s.partyBOf(ctx, tenant, pub)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if miss := b.missing(); len(miss) > 0 {
		platformhttp.WriteError(w, r, http.StatusUnprocessableEntity, "incomplete", "Hồ sơ còn thiếu: "+strings.Join(miss, ", "))
		return
	}
	if !signupLimiter.allow("contract-handoff:"+uid.String(), 20, time.Hour) {
		tooMany(w, r)
		return
	}
	token, err := newLinkToken()
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	now := time.Now()
	_, _ = s.lite.db.ExecContext(ctx, `DELETE FROM contract_handoff WHERE expires_at < ? OR (tenant_id = ? AND publisher_id = ?)`, now.Unix(), tenant.String(), pub.String())
	if _, err := s.lite.db.ExecContext(ctx, `INSERT INTO contract_handoff (token_hash, tenant_id, publisher_id, user_id, expires_at) VALUES (?,?,?,?,?)`,
		tokenHex(token), tenant.String(), pub.String(), uid.String(), now.Add(handoffTTL).Unix()); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"url": s.econtractLink(r, token)})
}

// ---- admin ----

func (s *Server) contractAdmin(w http.ResponseWriter, r *http.Request) bool {
	if !s.isUnitAdmin(r) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "Chỉ admin quản lý được hợp đồng")
		return false
	}
	return true
}

// adminName: who did it, for the history.
func (s *Server) adminName(r *http.Request) string {
	uid, _ := platformhttp.UserID(r.Context())
	if u, err := s.q.GetUserByID(r.Context(), uid); err == nil {
		if u.DisplayName != "" {
			return u.DisplayName
		}
		return u.Email
	}
	return ""
}

// eKYCDone: the member finished identity checks (approved), or the unit exempts them from eKYC. Only they are asked
// to sign (owner, 2026-10-11: "những user đã ekyc rồi mới nằm bên chờ/yêu cầu ký").
func (s *Server) eKYCDone(ctx context.Context, tenant, pub uuid.UUID) bool {
	var status, email string
	if err := s.pool.QueryRow(ctx, `SELECT status, email FROM publishers WHERE id = $1 AND tenant_id = $2`, pub, tenant).Scan(&status, &email); err != nil {
		return false
	}
	if status == "approved" {
		return true
	}
	var uid uuid.UUID
	return s.pool.QueryRow(ctx, `SELECT id FROM users WHERE lower(email) = lower($1)`, email).Scan(&uid) == nil && s.lite.kycExemptSet(ctx, tenant)[uid]
}

// GET /contracts — the members who finished eKYC (and anyone who already has a contract), with their current one.
func (s *Server) listContracts(w http.ResponseWriter, r *http.Request) {
	if !s.contractAdmin(w, r) {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	rows, err := s.pool.Query(ctx, `SELECT p.id, p.name, p.status, coalesce(u.id::text, '') FROM publishers p LEFT JOIN users u ON lower(u.email) = lower(p.email) WHERE p.tenant_id = $1 ORDER BY p.name`, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	type pubRow struct {
		id                 uuid.UUID
		name, status, user string
	}
	var pubs []pubRow
	var ids []uuid.UUID
	for rows.Next() {
		var p pubRow
		if err := rows.Scan(&p.id, &p.name, &p.status, &p.user); err != nil {
			rows.Close()
			writeInternal(w, r, err)
			return
		}
		pubs = append(pubs, p)
		ids = append(ids, p.id)
	}
	rows.Close()
	profiles, err := s.memberProfiles(ctx, ids)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	current, versions, err := s.contractsByMember(ctx, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	exempt := s.lite.kycExemptSet(ctx, tenant)
	out := make([]map[string]any, 0, len(pubs))
	for _, p := range pubs {
		uid, _ := uuid.Parse(p.user)
		_, has := current[p.id]
		if p.status == "disabled" || (!has && p.status != "approved" && !exempt[uid]) {
			continue
		}
		pr := profiles[p.id]
		b := contractPartyB{Name: p.name, DateOfBirth: pr.DateOfBirth, IDNumber: pr.IDNumber, IDIssueDate: pr.IDIssueDate, IDIssuePlace: pr.IDIssuePlace,
			Address: pr.Address, Phone: pr.Phone, AccountName: pr.BankAccountName, AccountNumber: pr.BankAccountNumber, Bank: pr.BankName}
		miss := b.missing()
		row := map[string]any{"publisher_id": p.id, "name": p.name, "code": s.memberCodeOf(ctx, tenant, p.id), "number": contractNumber(pr.IDNumber),
			"id_number": pr.IDNumber, "status": "none", "missing": miss, "missing_text": strings.Join(miss, ", "), "profile": map[bool]string{true: "complete", false: "incomplete"}[len(miss) == 0],
			"versions": versions[p.id]}
		if c, ok := current[p.id]; ok {
			row["status"], row["contract_id"], row["version"] = c.Status, c.ID, c.Version
			row["requested_at"], row["close_reason"], row["company_signed"] = c.RequestedAt, c.CloseReason, c.CompanyFile != ""
			if c.wasSigned() {
				row["number"], row["signed_at"], row["ip"], row["device"] = c.Number, c.SignedAt, c.IP, c.Device
			}
			if !c.ApprovedAt.IsZero() {
				row["approved_at"] = c.ApprovedAt
			}
		}
		out = append(out, row)
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

// GET /contracts/party-a
func (s *Server) getContractPartyA(w http.ResponseWriter, r *http.Request) {
	if !s.contractAdmin(w, r) {
		return
	}
	a := s.contractPartyA(r.Context(), s.tenantOf(r))
	// template: the version new requests use (fixed in code; owner, 2026-12-10: shown on Định danh & Hợp đồng).
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"party_a": a, "ready": a.TaxCode != "" && a.AccountNumber != "" && a.Bank != "", "template": contractTemplateNow})
}

func publisherParam(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	pub, err := uuid.Parse(chi.URLParam(r, "publisher"))
	if err != nil {
		badRequest(w, r, "mã thành viên không hợp lệ")
		return pub, false
	}
	return pub, true
}

// GET /contracts/{publisher}/history
func (s *Server) contractHistoryHTTP(w http.ResponseWriter, r *http.Request) {
	if !s.contractAdmin(w, r) {
		return
	}
	pub, ok := publisherParam(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	list, err := s.contractHistory(ctx, tenant, pub)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(list))
	for _, c := range list {
		v, err := s.contractJSON(ctx, tenant, c)
		if err != nil {
			writeInternal(w, r, err)
			return
		}
		out = append(out, v)
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

// newContractVersion asks the member to sign a new version and tells them.
func (s *Server) newContractVersion(r *http.Request, tenant, pub uuid.UUID) (memberContract, error) {
	return s.askToSign(r.Context(), tenant, pub, s.adminName(r), s.appBase(r))
}

// askToSign: a new version on the current template, then the member is told (app, phone, Zalo, email).
func (s *Server) askToSign(ctx context.Context, tenant, pub uuid.UUID, by, appBase string) (memberContract, error) {
	var next int
	if err := s.lite.db.QueryRowContext(ctx, `SELECT coalesce(max(version), 0) + 1 FROM contract_doc WHERE tenant_id = ? AND publisher_id = ?`, tenant.String(), pub.String()).Scan(&next); err != nil {
		return memberContract{}, err
	}
	c := memberContract{ID: uuid.New(), PublisherID: pub, Version: next, Status: "requested", Template: contractTemplateNow, RequestedAt: time.Now().UTC().Truncate(time.Second), RequestedBy: by}
	if _, err := s.lite.db.ExecContext(ctx, `INSERT INTO contract_doc (id, tenant_id, publisher_id, version, status, requested_at, requested_by, template) VALUES (?,?,?,?,?,?,?,?)`,
		c.ID.String(), tenant.String(), pub.String(), c.Version, c.Status, c.RequestedAt.Unix(), c.RequestedBy, c.Template); err != nil {
		return c, err
	}
	s.idLog(ctx, tenant, uuid.Nil, "contract.requested", pub, map[string]any{"version": c.Version, "template": c.Template}) // identity_log.go
	s.tellContractRequest(ctx, tenant, pub, appBase)
	return c, nil
}

// tellContractRequest: in the app, on the phone, on Zalo, and by email with a button to the contract page.
func (s *Server) tellContractRequest(ctx context.Context, tenant, pub uuid.UUID, appBase string) {
	uid, name := s.userOfPublisher(ctx, tenant, pub)
	if uid == uuid.Nil {
		return
	}
	b, _ := s.partyBOf(ctx, tenant, pub)
	link := appBase + "/account/contract"
	vars := map[string]string{"ten": name, "so_hop_dong": contractNumber(b.IDNumber), "link": link}
	s.notifyUsers(tenant, "contract_request", []uuid.UUID{uid}, vars)
	if user, err := s.q.GetUserByID(ctx, uid); err == nil && user.Email != "" {
		if _, mailCfg, open := s.resetOpen(ctx); open {
			mv := map[string]string{"thuong_hieu": s.loadAppearance(ctx).ProductName, "ten": name, "email": user.Email, "so_hop_dong": vars["so_hop_dong"]}
			s.sendKind("contract_request", mailCfg, renderMail(s.mailTemplates(ctx)["contract_request"], s.mailFrame(ctx), user.Email, link, mv))
		}
	}
}

// contractsToAsk: every member who finished eKYC (account approved), has a sign-in account and no contract open
// or signed (owner, 2026-10-14: "cho các user đã định danh ký hđ + thông báo email"). Members exempted from eKYC
// are left out.
func (s *Server) contractsToAsk(ctx context.Context, tenant uuid.UUID) ([]uuid.UUID, error) {
	if err := s.lite.ensureContracts(ctx); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT id FROM publishers WHERE tenant_id = $1 AND status = 'approved' ORDER BY name`, tenant)
	if err != nil {
		return nil, err
	}
	var pubs []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if rows.Scan(&id) == nil {
			pubs = append(pubs, id)
		}
	}
	rows.Close()
	var out []uuid.UUID
	for _, pub := range pubs {
		if c, found, err := s.currentContract(ctx, tenant, pub); err != nil {
			return nil, err
		} else if found && c.active() {
			continue
		}
		if uid, _ := s.userOfPublisher(ctx, tenant, pub); uid == uuid.Nil {
			continue // no sign-in account: they could not open the contract site
		}
		out = append(out, pub)
	}
	return out, nil
}

// askAll asks each in turn, 1.5 s apart so the mail server is not hit by everyone at once.
func (s *Server) askAll(ctx context.Context, tenant uuid.UUID, pubs []uuid.UUID, by, appBase string) (int, error) {
	n := 0
	for i, pub := range pubs {
		if i > 0 {
			time.Sleep(1500 * time.Millisecond)
		}
		if _, err := s.askToSign(ctx, tenant, pub, by, appBase); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// RequestAllContracts: bin/api contract-request-all.
func (s *Server) RequestAllContracts(ctx context.Context, tenant uuid.UUID, by, appBase string) (int, error) {
	pubs, err := s.contractsToAsk(ctx, tenant)
	if err != nil {
		return 0, err
	}
	return s.askAll(ctx, tenant, pubs, by, appBase)
}

// POST /contracts/request-all — the same from the Hợp đồng page: answers how many will be asked, then asks them
// in the background.
func (s *Server) requestAllContracts(w http.ResponseWriter, r *http.Request) {
	if !s.contractAdmin(w, r) {
		return
	}
	tenant := s.tenantOf(r)
	pubs, err := s.contractsToAsk(r.Context(), tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	by, base := s.adminName(r), s.appBase(r)
	bg := context.WithoutCancel(r.Context()) // the admin stays the actor of each request in the log (identity_log.go)
	goSafe("contracts_http:583", func() {
		if _, err := s.askAll(bg, tenant, pubs, by, base); err != nil {
			s.log.Warn("contract request-all", "err", err.Error())
		}
	})
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"requested": len(pubs)})
}

// POST /contracts/{publisher}/request — ask the member to sign (when nothing is open for them).
func (s *Server) requestContract(w http.ResponseWriter, r *http.Request) {
	if !s.contractAdmin(w, r) {
		return
	}
	pub, ok := publisherParam(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	if c, found, err := s.currentContract(ctx, tenant, pub); err != nil {
		writeInternal(w, r, err)
		return
	} else if found && c.active() {
		platformhttp.WriteError(w, r, http.StatusConflict, "open", "Thành viên này đã có hợp đồng đang hiệu lực hoặc đang chờ ký")
		return
	}
	if _, _, err := s.memberOfTenant(ctx, tenant, pub); err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "không tìm thấy thành viên")
		return
	}
	if !s.eKYCDone(ctx, tenant, pub) {
		platformhttp.WriteError(w, r, http.StatusUnprocessableEntity, "kyc_pending", "Thành viên chưa hoàn tất định danh (eKYC), chưa yêu cầu ký được")
		return
	}
	c, err := s.newContractVersion(r, tenant, pub)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusCreated, map[string]any{"id": c.ID, "version": c.Version})
}

func (s *Server) memberOfTenant(ctx context.Context, tenant, pub uuid.UUID) (string, string, error) {
	var name, status string
	err := s.pool.QueryRow(ctx, `SELECT name, status FROM publishers WHERE id = $1 AND tenant_id = $2`, pub, tenant).Scan(&name, &status)
	return name, status, err
}

// POST /contracts/{publisher}/remind — tell the member again (at most once every 10 minutes).
func (s *Server) remindContract(w http.ResponseWriter, r *http.Request) {
	if !s.contractAdmin(w, r) {
		return
	}
	pub, ok := publisherParam(w, r)
	if !ok {
		return
	}
	tenant := s.tenantOf(r)
	c, found, err := s.currentContract(r.Context(), tenant, pub)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if !found || c.Status != "requested" {
		platformhttp.WriteError(w, r, http.StatusConflict, "not_requested", "Không có hợp đồng nào đang chờ ký")
		return
	}
	if !signupLimiter.allow("contract-remind:"+pub.String(), 1, 10*time.Minute) {
		platformhttp.WriteError(w, r, http.StatusTooManyRequests, "wait", "Vừa nhắc rồi, đợi 10 phút rồi nhắc lại")
		return
	}
	s.tellContractRequest(r.Context(), tenant, pub, s.appBase(r))
	s.idLog(r.Context(), tenant, uuid.Nil, "contract.reminded", pub, map[string]any{"version": c.Version}) // identity_log.go
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"sent": true})
}

// closeContract ends one version (cancelled request or voided contract) and any open signing link.
func (s *Server) closeContract(r *http.Request, tenant uuid.UUID, c memberContract, status, reason string) error {
	ctx := r.Context()
	_, err := s.lite.db.ExecContext(ctx, `UPDATE contract_doc SET status = ?, closed_at = ?, closed_by = ?, close_reason = ? WHERE id = ? AND tenant_id = ?`,
		status, time.Now().Unix(), s.adminName(r), reason, c.ID.String(), tenant.String())
	if err == nil {
		s.revokeContractLinks(ctx, tenant, c.PublisherID)
		action, meta := "contract.cancelled", map[string]any{"version": c.Version}
		if status == "void" {
			action, meta["reason"] = "contract.reissued", reason
		}
		s.idLog(ctx, tenant, uuid.Nil, action, c.PublisherID, meta) // identity_log.go
	}
	return err
}

func (s *Server) revokeContractLinks(ctx context.Context, tenant, pub uuid.UUID) {
	for _, t := range []string{"contract_handoff", "contract_session", "contract_otp"} {
		_, _ = s.lite.db.ExecContext(ctx, `DELETE FROM `+t+` WHERE tenant_id = ? AND publisher_id = ?`, tenant.String(), pub.String())
	}
}

// POST /contracts/{publisher}/cancel — withdraw a request the member has not signed.
func (s *Server) cancelContract(w http.ResponseWriter, r *http.Request) {
	if !s.contractAdmin(w, r) {
		return
	}
	pub, ok := publisherParam(w, r)
	if !ok {
		return
	}
	tenant := s.tenantOf(r)
	c, found, err := s.currentContract(r.Context(), tenant, pub)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if !found || c.Status != "requested" {
		platformhttp.WriteError(w, r, http.StatusConflict, "not_requested", "Không có yêu cầu ký nào để hủy")
		return
	}
	if err := s.closeContract(r, tenant, c, "cancelled", "Hủy yêu cầu ký"); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"status": "cancelled"})
}

// POST /contracts/{publisher}/reissue {reason} — the signed contract is wrong: it is voided (kept for the record)
// and the member is asked to sign a new one.
func (s *Server) reissueContract(w http.ResponseWriter, r *http.Request) {
	if !s.contractAdmin(w, r) {
		return
	}
	pub, ok := publisherParam(w, r)
	if !ok {
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "dữ liệu không hợp lệ")
		return
	}
	body.Reason = strings.TrimSpace(body.Reason)
	if body.Reason == "" || len([]rune(body.Reason)) > 300 {
		badRequest(w, r, "Ghi lý do tạo lại hợp đồng (tối đa 300 ký tự)")
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	c, found, err := s.currentContract(ctx, tenant, pub)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if !found || (c.Status != "signed" && c.Status != "approved") {
		platformhttp.WriteError(w, r, http.StatusConflict, "not_signed", "Chỉ tạo lại được hợp đồng đã ký")
		return
	}
	if err := s.closeContract(r, tenant, c, "void", body.Reason); err != nil {
		writeInternal(w, r, err)
		return
	}
	next, err := s.newContractVersion(r, tenant, pub)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"id": next.ID, "version": next.Version})
}

func contractIDParam(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		badRequest(w, r, "mã hợp đồng không hợp lệ")
		return id, false
	}
	return id, true
}

// GET /contract-docs/{id}/file — any version (?view=1 for the screen, ?signed=1 the company-signed copy).
func (s *Server) contractDocFile(w http.ResponseWriter, r *http.Request) {
	if !s.contractAdmin(w, r) {
		return
	}
	id, ok := contractIDParam(w, r)
	if !ok {
		return
	}
	tenant := s.tenantOf(r)
	c, err := s.contractByID(r.Context(), tenant, id)
	if err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "không tìm thấy hợp đồng")
		return
	}
	s.serveContract(w, r, tenant, c)
}

func (s *Server) contractDir() string { return filepath.Join(filepath.Dir(s.brandDir()), "contracts") }

const maxCompanyFile = 20 << 20

// POST /contract-docs/{id}/approve (file) — the company signed the member's contract with its digital signature
// (in Word or a PDF tool, with its token) and uploads that copy: the contract becomes approved.
func (s *Server) approveContract(w http.ResponseWriter, r *http.Request) {
	if !s.contractAdmin(w, r) {
		return
	}
	id, ok := contractIDParam(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	c, err := s.contractByID(ctx, tenant, id)
	if err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "không tìm thấy hợp đồng")
		return
	}
	if c.Status != "signed" {
		platformhttp.WriteError(w, r, http.StatusConflict, "not_signed", "Chỉ duyệt được hợp đồng thành viên đã ký")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxCompanyFile+1<<20)
	file, header, err := r.FormFile("file")
	if err != nil {
		badRequest(w, r, "Chọn file hợp đồng đã ký số (.pdf hoặc .docx, tối đa 20 MB)")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxCompanyFile+1))
	if err != nil || len(data) > maxCompanyFile {
		badRequest(w, r, "File tối đa 20 MB")
		return
	}
	signer, msg := s.approveWith(ctx, tenant, c, data, header.Filename, s.adminName(r), s.appBase(r))
	if msg != "" {
		platformhttp.WriteError(w, r, http.StatusUnprocessableEntity, "no_signature", msg)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"status": "approved", "signer": signer})
}

// approveWith checks the company's digital signature on a signed contract's file, keeps the file and marks the
// contract approved; the member is told. A refusal comes back as the message to show.
func (s *Server) approveWith(ctx context.Context, tenant uuid.UUID, c memberContract, data []byte, fileName, by, appBase string) (string, string) {
	ext := strings.ToLower(filepath.Ext(fileName))
	signer, found := digitalSignature(ext, data)
	if !found {
		return "", noDigitalSignatureMsg
	}
	name := c.ID.String() + ext
	if err := s.putFile(ctx, areaContracts, name, data, 0o640); err != nil {
		return "", "Không lưu được file"
	}
	res, err := s.lite.db.ExecContext(ctx, `UPDATE contract_doc SET status = 'approved', approved_at = ?, approved_by = ?, company_file = ?, company_file_name = ?, company_signer = ? WHERE id = ? AND tenant_id = ? AND status = 'signed'`,
		time.Now().Unix(), by, name, trim(fileName, 200), trim(signer, 200), c.ID.String(), tenant.String())
	if err != nil {
		return "", "Không lưu được"
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return "", "Hợp đồng không còn ở trạng thái chờ duyệt"
	}
	s.idLog(ctx, tenant, uuid.Nil, "contract.approved", c.PublisherID, map[string]any{"version": c.Version, "file": trim(fileName, 200)}) // identity_log.go
	if uid, memberName := s.userOfPublisher(ctx, tenant, c.PublisherID); uid != uuid.Nil {
		s.notifyUsers(tenant, "contract_approved", []uuid.UUID{uid}, map[string]string{"ten": memberName, "so_hop_dong": c.Number, "link": appBase + "/account/contract"})
	}
	return signer, ""
}

const noDigitalSignatureMsg = "File này chưa có chữ ký số. Ký số bằng chữ ký của công ty (MISA eSign / token) rồi tải lên lại."

var (
	contractNoInName  = regexp.MustCompile(`(?i)PUCN[-_/ .]?(\d{9,12})`)
	contractLanInName = regexp.MustCompile(`(?i)lan[-_ ]?(\d{1,3})`)
)

// POST /contract-docs/approve-batch — many files the company signed at once (owner, 2026-10-16: "chữ ký số bên
// MISA ký từ xa… ký hàng loạt"): each file, or each file inside a .zip, is matched to the contract waiting for
// approval by the number in its name (Hop-dong-PUCN-<CCCD>[-lan-N]…, as the .zip download names them) or, for
// Word, the number written in it; checked for a digital signature, then approved. One result per file.
func (s *Server) approveContractsBatch(w http.ResponseWriter, r *http.Request) {
	if !s.contractAdmin(w, r) {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	files, ok := contractUploads(w, r)
	if !ok {
		return
	}
	by, base := s.adminName(r), s.appBase(r)
	out, err := s.matchContractUploads(ctx, tenant, files, func(c memberContract, f contractUpload) (string, string) {
		return s.approveWith(ctx, tenant, c, f.data, f.name, by, base)
	})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

type contractUpload struct {
	name string
	data []byte
}

type contractBatchResult struct {
	File   string `json:"file"`
	Number string `json:"number,omitempty"`
	Member string `json:"member,omitempty"`
	OK     bool   `json:"ok"`
	Note   string `json:"note,omitempty"`
}

// contractUploads: the files of an approve-batch request, each .zip opened; ok false: the request was answered.
// (Shared with Admin, which queues the matches for HUB — owner, 2026-12-10, admin_apply_commands.go.)
func contractUploads(w http.ResponseWriter, r *http.Request) ([]contractUpload, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, 300<<20)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		badRequest(w, r, "Tổng dung lượng tối đa 300 MB")
		return nil, false
	}
	var files []contractUpload
	for _, fh := range r.MultipartForm.File["files"] {
		f, err := fh.Open()
		if err != nil {
			continue
		}
		data, _ := io.ReadAll(io.LimitReader(f, maxCompanyFile*15+1))
		f.Close()
		if strings.EqualFold(filepath.Ext(fh.Filename), ".zip") {
			zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
			if err != nil {
				files = append(files, contractUpload{fh.Filename, nil})
				continue
			}
			for _, zf := range zr.File {
				ext := strings.ToLower(filepath.Ext(zf.Name))
				if zf.FileInfo().IsDir() || (ext != ".pdf" && ext != ".docx") || strings.HasPrefix(filepath.Base(zf.Name), ".") {
					continue
				}
				rc, err := zf.Open()
				if err != nil {
					continue
				}
				b, _ := io.ReadAll(io.LimitReader(rc, maxCompanyFile+1))
				rc.Close()
				files = append(files, contractUpload{filepath.Base(zf.Name), b})
			}
			continue
		}
		files = append(files, contractUpload{fh.Filename, data})
	}
	if len(files) == 0 {
		badRequest(w, r, "Chọn các file đã ký số (.pdf, .docx hoặc một file .zip)")
		return nil, false
	}
	return files, true
}

// matchContractUploads matches each file to the contract waiting for the company (by its number) and calls approve
// for a match; approve answers (note when done, refusal to show).
func (s *Server) matchContractUploads(ctx context.Context, tenant uuid.UUID, files []contractUpload, approve func(memberContract, contractUpload) (string, string)) ([]contractBatchResult, error) {
	// The contracts waiting for the company, by number.
	rows, err := s.lite.db.QueryContext(ctx, `SELECT `+contractDocCols+` FROM contract_doc WHERE tenant_id = ? AND status = 'signed'`, tenant.String())
	if err != nil {
		return nil, err
	}
	waiting := map[string][]memberContract{}
	for rows.Next() {
		if c, err := scanContract(rows); err == nil {
			waiting[c.Number] = append(waiting[c.Number], c)
		}
	}
	rows.Close()
	out := []contractBatchResult{}
	for _, f := range files {
		res := contractBatchResult{File: f.name}
		switch {
		case f.data == nil:
			res.Note = "Không mở được file .zip"
		case len(f.data) > maxCompanyFile:
			res.Note = "File quá 20 MB"
		default:
			digits := ""
			if m := contractNoInName.FindStringSubmatch(f.name); m != nil {
				digits = m[1]
			} else if strings.EqualFold(filepath.Ext(f.name), ".docx") {
				if m := contractNoInName.FindStringSubmatch(docxPlainText(f.data)); m != nil {
					digits = m[1]
				}
			}
			if digits == "" {
				res.Note = "Không tìm thấy số hợp đồng (PUCN-…) trong tên file"
				break
			}
			res.Number = contractPrefix + digits
			list := waiting[res.Number]
			if m := contractLanInName.FindStringSubmatch(f.name); m != nil && len(list) > 1 {
				var pick []memberContract
				for _, c := range list {
					if fmt.Sprint(c.Version) == m[1] {
						pick = append(pick, c)
					}
				}
				list = pick
			}
			if len(list) != 1 {
				if len(list) == 0 {
					res.Note = "Không có hợp đồng số này đang chờ duyệt (đã duyệt rồi, hoặc thành viên chưa ký)"
				} else {
					res.Note = "Có nhiều bản cùng số; đặt tên file có -lan-N"
				}
				break
			}
			c := list[0]
			res.Member = c.PartyB.Name
			note, msg := approve(c, f)
			if msg != "" {
				res.Note = msg
				break
			}
			res.OK, res.Note = true, note
			delete(waiting, res.Number)
		}
		out = append(out, res)
	}
	return out, nil
}

// docxPlainText: the words of a .docx, for finding its contract number.
func docxPlainText(data []byte) string {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return ""
	}
	for _, f := range zr.File {
		if f.Name != "word/document.xml" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return ""
		}
		defer rc.Close()
		b, _ := io.ReadAll(io.LimitReader(rc, 10<<20))
		return paragraphText(string(b))
	}
	return ""
}

var (
	pdfSigName  = regexp.MustCompile(`/Name\s*\(([^)]{1,160})\)`)
	xmlCert     = regexp.MustCompile(`(?s)<(?:\w+:)?X509Certificate>([^<]+)</(?:\w+:)?X509Certificate>`)
	xmlSigValue = regexp.MustCompile(`<(?:\w+:)?SignatureValue`)
)

// digitalSignature: does the file carry a digital signature, and who signed it (as far as the file says).
// PDF: a signature dictionary with its byte range. Word: a signature part under _xmlsignatures/ with the
// signer's certificate.
func digitalSignature(ext string, data []byte) (string, bool) {
	switch ext {
	case ".pdf":
		if !bytes.HasPrefix(data, []byte("%PDF")) || !bytes.Contains(data, []byte("/ByteRange")) ||
			!(bytes.Contains(data, []byte("/Type /Sig")) || bytes.Contains(data, []byte("/Type/Sig"))) {
			return "", false
		}
		if m := pdfSigName.FindSubmatch(data); m != nil {
			return strings.TrimSpace(string(m[1])), true
		}
		return "", true
	case ".docx":
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return "", false
		}
		for _, f := range zr.File {
			if !strings.HasPrefix(f.Name, "_xmlsignatures/") || !strings.HasSuffix(f.Name, ".xml") || f.UncompressedSize64 > 2<<20 {
				continue
			}
			rc, err := f.Open()
			if err != nil {
				continue
			}
			raw, _ := io.ReadAll(rc)
			rc.Close()
			if !xmlSigValue.Match(raw) {
				continue
			}
			signer := ""
			if m := xmlCert.FindSubmatch(raw); m != nil {
				if der, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(string(m[1])), "")); err == nil {
					if cert, err := x509.ParseCertificate(der); err == nil {
						signer = cert.Subject.CommonName
					}
				}
			}
			return signer, true
		}
	}
	return "", false
}

// PUT /contracts/party-a — Party A's tax code, account and bank, filled into every contract.
func (s *Server) putContractPartyA(w http.ResponseWriter, r *http.Request) {
	if !s.contractAdmin(w, r) {
		return
	}
	var a contractPartyA
	if err := platformhttp.Decode(r, &a); err != nil {
		badRequest(w, r, "dữ liệu không hợp lệ")
		return
	}
	a.TaxCode, a.AccountNumber, a.Bank = strings.TrimSpace(a.TaxCode), strings.TrimSpace(a.AccountNumber), strings.TrimSpace(a.Bank)
	if len(a.TaxCode) > 20 || len(a.AccountNumber) > 30 || len([]rune(a.Bank)) > 120 {
		badRequest(w, r, "thông tin quá dài")
		return
	}
	raw, _ := json.Marshal(a)
	was := s.contractPartyA(r.Context(), s.tenantOf(r))
	if err := s.lite.SaveTenantSetting(r.Context(), s.tenantOf(r), contractPartyAKey, string(raw)); err != nil {
		writeInternal(w, r, err)
		return
	}
	if was != a { // which fields changed, not their values (identity_log.go)
		var changed []string
		for _, f := range [][3]string{{"tax_code", was.TaxCode, a.TaxCode}, {"account_number", was.AccountNumber, a.AccountNumber}, {"bank", was.Bank, a.Bank}} {
			if f[1] != f[2] {
				changed = append(changed, f[0])
			}
		}
		s.idLog(r.Context(), s.tenantOf(r), uuid.Nil, "contract.party_a_changed", uuid.Nil, map[string]any{"fields": changed})
	}
	platformhttp.WriteData(w, http.StatusOK, a)
}
