package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Signed documents (owner, 2026-10-22): HUB signs the documents it makes — a contract it approves (contract_auto.go)
// and the payout slip of a paid withdrawal (wallet.go) — with 3RDVN's key. Each gets a short code; anyone can open
// /xac-thuc/<code> to see that 3RDVN signed it, when, and its fingerprint, and can drop the file there to check it is
// the very same file. The public page shows the kind of document and a masked number only, never personal data.
//
// This is 3RDVN's own electronic signature (a key HUB made), not a CA digital signature (MISA/VNPT): it proves the
// document came from HUB unchanged, it is not a certificate-backed signature under the e-transaction decree.
const docSignFormat = "3RDVN-DOC-1"

func (l *liteDB) ensureDocSignatures(ctx context.Context) error {
	_, err := l.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS doc_signature (
  code TEXT PRIMARY KEY, tenant_id TEXT NOT NULL, doc_type TEXT NOT NULL, doc_ref TEXT NOT NULL, title TEXT NOT NULL,
  sha256 TEXT NOT NULL, signed_at INTEGER NOT NULL, key_fp TEXT NOT NULL, signature TEXT NOT NULL)`)
	if err == nil {
		_, err = l.db.ExecContext(ctx, `CREATE INDEX IF NOT EXISTS doc_signature_ref ON doc_signature(tenant_id, doc_type, doc_ref)`)
	}
	return err
}

var docTypeLabel = map[string]string{"contract": "Hợp đồng dịch vụ", "payout_slip": "Phiếu chi hoa hồng"}

// newDocCode: 10 characters, no look-alikes (0/O, 1/I).
func newDocCode() string {
	const alphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"
	var raw [10]byte
	_, _ = rand.Read(raw[:])
	var b strings.Builder
	for _, c := range raw {
		b.WriteByte(alphabet[int(c)%len(alphabet)])
	}
	return b.String()
}

func docMessage(code, docType, ref, title, sum string, at int64) []byte {
	return []byte(strings.Join([]string{docSignFormat, code, docType, ref, title, sum, fmt.Sprint(at)}, "|"))
}

// signDocument signs content under code (a new one when ""); no key yet means nothing is signed ("", nil).
func (s *Server) signDocument(ctx context.Context, tenant uuid.UUID, docType, ref, title string, content []byte, code string) (string, error) {
	k, err := loadSignKey()
	if err == errNoSignKey {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if err := s.lite.ensureDocSignatures(ctx); err != nil {
		return "", err
	}
	if code == "" {
		code = newDocCode()
	}
	sum := sha256.Sum256(content)
	hexSum := hex.EncodeToString(sum[:])
	at := time.Now().Unix()
	sig := k.Sign(docMessage(code, docType, ref, title, hexSum, at))
	_, err = s.lite.db.ExecContext(ctx, `INSERT INTO doc_signature (code, tenant_id, doc_type, doc_ref, title, sha256, signed_at, key_fp, signature) VALUES (?,?,?,?,?,?,?,?,?)`,
		code, tenant.String(), docType, ref, title, hexSum, at, k.Fingerprint(), sig)
	if err != nil {
		return "", err
	}
	return code, nil
}

type signedDoc struct {
	Code     string `json:"code"`
	DocType  string `json:"doc_type"`
	Label    string `json:"label"`
	Ref      string `json:"-"`
	Title    string `json:"title"`
	SHA256   string `json:"sha256"`
	SignedAt int64  `json:"signed_at"`
	KeyFP    string `json:"key_fp"`
	Valid    bool   `json:"valid"`
	sig      string
}

func (s *Server) docByCode(ctx context.Context, code string) (signedDoc, bool) {
	var d signedDoc
	if s.lite.ensureDocSignatures(ctx) != nil {
		return d, false
	}
	err := s.lite.db.QueryRowContext(ctx, `SELECT code, doc_type, doc_ref, title, sha256, signed_at, key_fp, signature FROM doc_signature WHERE code = ?`, strings.ToUpper(strings.TrimSpace(code))).
		Scan(&d.Code, &d.DocType, &d.Ref, &d.Title, &d.SHA256, &d.SignedAt, &d.KeyFP, &d.sig)
	if err != nil {
		return d, false
	}
	d.Label = docTypeLabel[d.DocType]
	d.Valid = verifySigned(d.KeyFP, docMessage(d.Code, d.DocType, d.Ref, d.Title, d.SHA256, d.SignedAt), d.sig)
	return d, true
}

func (s *Server) recentSignedDocs(ctx context.Context, tenant uuid.UUID, n int) []signedDoc {
	out := []signedDoc{}
	if s.lite.ensureDocSignatures(ctx) != nil {
		return out
	}
	rows, err := s.lite.db.QueryContext(ctx, `SELECT code FROM doc_signature WHERE tenant_id = ? ORDER BY signed_at DESC LIMIT ?`, tenant.String(), n)
	if err != nil {
		return out
	}
	var codes []string
	for rows.Next() {
		var c string
		if rows.Scan(&c) == nil {
			codes = append(codes, c)
		}
	}
	rows.Close()
	for _, c := range codes {
		if d, ok := s.docByCode(ctx, c); ok {
			out = append(out, d)
		}
	}
	return out
}

// GET /verify/{code} — public: is this a document 3RDVN signed?
func (s *Server) verifyDocument(w http.ResponseWriter, r *http.Request) {
	d, ok := s.docByCode(r.Context(), chi.URLParam(r, "code"))
	w.Header().Set("Cache-Control", "no-store")
	if !ok {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "Không có chứng từ nào mang mã này")
		return
	}
	platformhttp.WriteData(w, http.StatusOK, d)
}

// POST /verify/{code}/file — public: is this file the one signed under the code?
func (s *Server) verifyDocumentFile(w http.ResponseWriter, r *http.Request) {
	d, ok := s.docByCode(r.Context(), chi.URLParam(r, "code"))
	if !ok {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "Không có chứng từ nào mang mã này")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 25<<20)
	file, _, err := r.FormFile("file")
	if err != nil {
		badRequest(w, r, "Chọn file cần kiểm tra")
		return
	}
	defer file.Close()
	h := sha256.New()
	if _, err := io.Copy(h, file); err != nil {
		badRequest(w, r, "Không đọc được file")
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"match": hex.EncodeToString(h.Sum(nil)) == d.SHA256, "valid": d.Valid})
}

// verifyLink: where a document's code is checked (shown on the document itself, without the scheme).
func verifyLink(base, code string) string {
	return strings.TrimPrefix(strings.TrimPrefix(strings.TrimRight(base, "/"), "https://"), "http://") + "/xac-thuc/" + code
}

// docCodeFor: the code a document was signed under, "" when it was not.
func (s *Server) docCodeFor(ctx context.Context, tenant uuid.UUID, docType, ref string) string {
	if s.lite.ensureDocSignatures(ctx) != nil {
		return ""
	}
	var code string
	_ = s.lite.db.QueryRowContext(ctx, `SELECT code FROM doc_signature WHERE tenant_id = ? AND doc_type = ? AND doc_ref = ? ORDER BY signed_at DESC LIMIT 1`, tenant.String(), docType, ref).Scan(&code)
	return code
}

// maskNumber hides most digits of a contract number (PUCN/079096001234 → PUCN/•••••••••234).
func maskNumber(n string) string {
	prefix, digits, ok := strings.Cut(n, "/")
	if !ok || len(digits) <= 4 {
		return n
	}
	return prefix + "/" + strings.Repeat("•", len(digits)-3) + digits[len(digits)-3:]
}

// signPayoutSlip signs the record of a paid withdrawal (best effort: a failure is logged, the payment stands).
func (s *Server) signPayoutSlip(ctx context.Context, tenant uuid.UUID, id uuid.UUID, member string, amount, tax, net int64, paidAt time.Time, note string) {
	content := []byte(fmt.Sprintf("payout_slip|%s|%s|%d|%d|%d|%s|%s", id, member, amount, tax, net, paidAt.UTC().Format(time.RFC3339), note))
	title := fmt.Sprintf("Chi %s ngày %s", vnd(net), paidAt.In(vnLocation()).Format("02/01/2006"))
	if _, err := s.signDocument(ctx, tenant, "payout_slip", id.String(), title, content, ""); err != nil {
		log.Printf("sign payout slip %s: %v", id, err)
	}
}
