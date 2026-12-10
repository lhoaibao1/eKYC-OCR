package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Bản quyền phần mềm (owner, 2026-10-22). 3RDVN issues a license file for a company that runs HUB — company, tax
// code, domain, users, modules, validity — signed with 3RDVN's key (sign_key.go). An installation checks a license file
// by its signature and dates. On this server a license is only shown and warned about, never enforced: nothing is
// locked when one expires (the owner's own live system must not lock itself).
const licenseFormat = "3rdvn-license-1"

type licensePayload struct {
	Format     string   `json:"format"`
	ID         string   `json:"id"`
	Company    string   `json:"company"`
	TaxCode    string   `json:"tax_code"`
	Domain     string   `json:"domain"`
	MaxUsers   int      `json:"max_users"` // 0 = no limit
	Modules    []string `json:"modules"`
	IssuedAt   string   `json:"issued_at"`   // YYYY-MM-DD
	ValidFrom  string   `json:"valid_from"`  // YYYY-MM-DD
	ValidUntil string   `json:"valid_until"` // YYYY-MM-DD, "" = no end
	Note       string   `json:"note"`
}

type licenseFile struct {
	Payload   licensePayload `json:"payload"`
	KeyID     string         `json:"key_id"`
	Signature string         `json:"signature"`
}

// licenseCheck: what a license file is worth today.
type licenseCheck struct {
	Valid    bool           `json:"valid"`
	Reason   string         `json:"reason"`
	DaysLeft *int           `json:"days_left"`
	Payload  licensePayload `json:"payload"`
	KeyID    string         `json:"key_id"`
}

func checkLicense(f licenseFile) licenseCheck {
	out := licenseCheck{Payload: f.Payload, KeyID: f.KeyID}
	msg, _ := json.Marshal(f.Payload)
	switch {
	case f.Payload.Format != licenseFormat:
		out.Reason = "Không phải file bản quyền 3RDVN"
	case !verifySigned(f.KeyID, msg, f.Signature):
		out.Reason = "Chữ ký không hợp lệ: file đã bị sửa hoặc không do 3RDVN cấp"
	default:
		today := time.Now().In(vnLocation()).Format("2006-01-02")
		switch {
		case f.Payload.ValidFrom != "" && today < f.Payload.ValidFrom:
			out.Reason = "Chưa tới ngày hiệu lực " + dmy(f.Payload.ValidFrom)
		case f.Payload.ValidUntil != "" && today > f.Payload.ValidUntil:
			out.Reason = "Đã hết hạn ngày " + dmy(f.Payload.ValidUntil)
		default:
			out.Valid, out.Reason = true, "Hợp lệ"
		}
		if f.Payload.ValidUntil != "" {
			end, _ := time.ParseInLocation("2006-01-02", f.Payload.ValidUntil, vnLocation())
			start, _ := time.ParseInLocation("2006-01-02", today, vnLocation())
			d := int(end.Sub(start).Hours() / 24)
			out.DaysLeft = &d
		}
	}
	return out
}

func (l *liteDB) ensureLicenses(ctx context.Context) error {
	_, err := l.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS license_issued (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL, company TEXT NOT NULL, file TEXT NOT NULL, created_at INTEGER NOT NULL, created_by TEXT NOT NULL DEFAULT '')`)
	return err
}

const installedLicenseKey = "installed_license"

// signingAtHub: this is Admin with the people sync on (owner, 2026-12-10: "eKYC và Hợp đồng là cài đặt và config luôn
// á m ơi"). 3RDVN's key, the licences issued and the one installed are HUB's (its key never leaves HUB): Admin shows
// HUB's key fingerprint and signed documents (imported) and refuses making a key, issuing or installing a licence.
var signingAtHub = func() bool { return false }

const signingAtHubMsg = "Làm việc này tại HUB"

func signingRefused(w http.ResponseWriter, r *http.Request) bool {
	if signingAtHub() {
		platformhttp.WriteError(w, r, http.StatusConflict, "hub_only", signingAtHubMsg)
		return true
	}
	return false
}

// GET /signing — the key, this system's license and the licenses issued.
func (s *Server) getSigning(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	out := map[string]any{"key": nil, "installed": nil, "issued": []any{}, "documents": []any{}}
	if signingAtHub() {
		// HUB's key as its signed documents name it; the public key, licences issued and installed stay on HUB.
		out["hub_only"], out["message"] = true, "Khóa ký, bản quyền đã cấp và bản quyền đã cài nằm trên HUB; ở đây chỉ xem."
		var fp string
		if s.lite.ensureDocSignatures(ctx) == nil {
			_ = s.lite.db.QueryRowContext(ctx, `SELECT key_fp FROM doc_signature WHERE tenant_id = ? ORDER BY signed_at DESC LIMIT 1`, tenant.String()).Scan(&fp)
		}
		if fp != "" {
			out["key"] = map[string]string{"fingerprint": fp, "public_key": ""}
		}
		out["documents"] = s.recentSignedDocs(ctx, tenant, 50)
		platformhttp.WriteData(w, http.StatusOK, out)
		return
	}
	if k, err := loadSignKey(); err == nil {
		out["key"] = map[string]string{"fingerprint": k.Fingerprint(), "public_key": k.PublicB64()}
	} else if err != errNoSignKey {
		out["key_error"] = err.Error()
	}
	if raw, _ := s.lite.TenantSetting(ctx, tenant, installedLicenseKey); raw != "" {
		var f licenseFile
		if json.Unmarshal([]byte(raw), &f) == nil {
			out["installed"] = checkLicense(f)
		}
	}
	if s.lite.ensureLicenses(ctx) == nil {
		rows, err := s.lite.db.QueryContext(ctx, `SELECT id, file, created_at, created_by FROM license_issued WHERE tenant_id = ? ORDER BY created_at DESC`, tenant.String())
		if err == nil {
			var list []any
			for rows.Next() {
				var id, file, by string
				var at int64
				if rows.Scan(&id, &file, &at, &by) == nil {
					var f licenseFile
					_ = json.Unmarshal([]byte(file), &f)
					list = append(list, map[string]any{"id": id, "created_at": at, "created_by": by, "check": checkLicense(f)})
				}
			}
			rows.Close()
			if list != nil {
				out["issued"] = list
			}
		}
	}
	out["documents"] = s.recentSignedDocs(ctx, tenant, 50)
	platformhttp.WriteData(w, http.StatusOK, out)
}

// POST /signing/key — make 3RDVN's key (once).
func (s *Server) createSigningKey(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	if signingRefused(w, r) {
		return
	}
	k, err := createSignKey()
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	_ = s.auditTenant(r, "signing.key_created", k.Fingerprint())
	s.getSigning(w, r)
}

// POST /licenses — issue a license.
func (s *Server) issueSoftwareLicense(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	if signingRefused(w, r) {
		return
	}
	var body licensePayload
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	k, err := loadSignKey()
	if err != nil {
		badRequest(w, r, "Tạo khóa ký 3RDVN trước khi cấp bản quyền")
		return
	}
	for _, f := range []*string{&body.Company, &body.TaxCode, &body.Domain, &body.Note, &body.ValidFrom, &body.ValidUntil} {
		*f = strings.TrimSpace(*f)
		if utf8.RuneCountInString(*f) > 300 {
			badRequest(w, r, "mỗi ô tối đa 300 ký tự")
			return
		}
	}
	if body.Company == "" {
		badRequest(w, r, "Nhập tên công ty")
		return
	}
	for _, d := range []string{body.ValidFrom, body.ValidUntil} {
		if d != "" {
			if _, err := time.Parse("2006-01-02", d); err != nil {
				badRequest(w, r, "Ngày không đúng định dạng")
				return
			}
		}
	}
	if body.ValidUntil != "" && body.ValidFrom != "" && body.ValidUntil < body.ValidFrom {
		badRequest(w, r, "Ngày hết hạn trước ngày hiệu lực")
		return
	}
	if body.MaxUsers < 0 {
		body.MaxUsers = 0
	}
	if body.Modules == nil {
		body.Modules = []string{}
	}
	var raw [8]byte
	_, _ = rand.Read(raw[:])
	today := time.Now().In(vnLocation()).Format("2006-01-02")
	body.Format, body.ID, body.IssuedAt = licenseFormat, "LIC-"+strings.ToUpper(hex.EncodeToString(raw[:])), today
	if body.ValidFrom == "" {
		body.ValidFrom = today
	}
	msg, _ := json.Marshal(body)
	f := licenseFile{Payload: body, KeyID: k.Fingerprint(), Signature: k.Sign(msg)}
	file, _ := json.MarshalIndent(f, "", "  ")
	ctx := r.Context()
	if err := s.lite.ensureLicenses(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	if _, err := s.lite.db.ExecContext(ctx, `INSERT INTO license_issued (id, tenant_id, company, file, created_at, created_by) VALUES (?,?,?,?,?,?)`,
		body.ID, s.tenantOf(r).String(), body.Company, string(file), time.Now().Unix(), s.adminName(r)); err != nil {
		writeInternal(w, r, err)
		return
	}
	_ = s.auditTenant(r, "license.issued", body.ID+" "+body.Company)
	platformhttp.WriteData(w, http.StatusCreated, map[string]any{"id": body.ID, "check": checkLicense(f)})
}

// GET /licenses/{id}/file — the signed license file.
func (s *Server) licenseFileDownload(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	var file, company string
	if err := s.lite.db.QueryRowContext(r.Context(), `SELECT file, company FROM license_issued WHERE id = ? AND tenant_id = ?`, chi.URLParam(r, "id"), s.tenantOf(r).String()).Scan(&file, &company); err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "not found")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="ban-quyen-%s-%s.3rdlic"`, slugName(company), chi.URLParam(r, "id")))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, file)
}

// POST /license/install (file) — check a license file and keep it as this system's license; ?check=1 only checks.
func (s *Server) installLicense(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	if signingRefused(w, r) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var raw []byte
	if file, _, err := r.FormFile("file"); err == nil {
		raw, _ = io.ReadAll(io.LimitReader(file, 1<<20))
		file.Close()
	}
	var f licenseFile
	if len(raw) == 0 || json.Unmarshal(raw, &f) != nil {
		badRequest(w, r, "Chọn file bản quyền (.3rdlic)")
		return
	}
	res := checkLicense(f)
	if r.URL.Query().Get("check") != "1" && res.Valid {
		clean, _ := json.Marshal(f)
		if err := s.lite.SaveTenantSetting(r.Context(), s.tenantOf(r), installedLicenseKey, string(clean)); err != nil {
			writeInternal(w, r, err)
			return
		}
		_ = s.auditTenant(r, "license.installed", f.Payload.ID)
	}
	platformhttp.WriteData(w, http.StatusOK, res)
}
