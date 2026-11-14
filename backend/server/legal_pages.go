package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Public legal pages (/privacy, /terms). Google's OAuth consent screen needs a privacy policy link to publish.
// The defaults describe what this install actually collects; the owner reviews and edits them in Settings.
// Text is plain: blank lines split paragraphs, a line starting with "## " is a heading, "- " a bullet.

const legalKey = "legal_pages"

type legalPage struct {
	Title     string `json:"title"`
	Body      string `json:"body"`
	UpdatedAt string `json:"updated_at"`
}

func defaultLegalPages() map[string]legalPage {
	return map[string]legalPage{
		"privacy": {Title: "Chính sách bảo vệ dữ liệu cá nhân", UpdatedAt: legalUpdated, Body: privacyText},
		"terms":   {Title: "Điều khoản sử dụng", UpdatedAt: legalUpdated, Body: termsText},
	}
}

// The operator as the service contract names it (config/contracts, Party A); the tax code comes from the contract
// settings (contract_party_a) once the owner fills it, and its line is left out until then.
const legalCompany = "3RDVN TECHNOLOGY COMPANY"
const legalAddress = "Tổ 10 Tỉnh Thủy, Phường Quảng Phú, Thành phố Đà Nẵng"
const legalEmail = "info@3rdvn.io.vn"
const legalWebsite = "https://3rdvn.io.vn"

func (s *Server) legalOperator(ctx context.Context) string {
	lines := []string{"- Tên: " + legalCompany, "- Địa chỉ: " + legalAddress}
	var raw string
	_ = s.lite.db.QueryRowContext(ctx, `SELECT value FROM tenant_setting WHERE key = ? AND value <> '' LIMIT 1`, contractPartyAKey).Scan(&raw)
	var a contractPartyA
	if raw != "" && json.Unmarshal([]byte(raw), &a) == nil && strings.TrimSpace(a.TaxCode) != "" {
		lines = append(lines, "- Mã số thuế: "+strings.TrimSpace(a.TaxCode))
	}
	lines = append(lines, "- Email: "+legalEmail, "- Website: "+legalWebsite)
	return strings.Join(lines, "\n")
}

func (s *Server) legalPages(ctx context.Context) map[string]legalPage {
	out := defaultLegalPages()
	raw, err := s.lite.TenantSetting(ctx, uuid.Nil, legalKey)
	if err == nil && raw != "" {
		var saved map[string]legalPage
		if json.Unmarshal([]byte(raw), &saved) == nil {
			for k, p := range saved {
				if _, ok := out[k]; ok && strings.TrimSpace(p.Body) != "" {
					out[k] = p
				}
			}
		}
	}
	return out
}

// legalContact is the contact line: the Reply-To address if set, else the sender address.
func (s *Server) legalContact(ctx context.Context) string {
	m, _ := s.smtpConfig(ctx)
	switch {
	case m.ReplyTo != "":
		return "Email: " + m.ReplyTo
	case m.FromEmail != "" && !strings.HasPrefix(m.FromEmail, "no-reply@") && !strings.HasPrefix(m.FromEmail, "noreply@"):
		return "Email: " + m.FromEmail
	}
	return "Email: " + legalEmail
}

func (s *Server) getLegalPage(w http.ResponseWriter, r *http.Request) {
	kind := chi.URLParam(r, "kind")
	p, ok := s.legalPages(r.Context())[kind]
	if !ok {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "page not found")
		return
	}
	vars := map[string]string{"thuong_hieu": s.loadAppearance(r.Context()).ProductName, "lien_he": s.legalContact(r.Context()), "doanh_nghiep": s.legalOperator(r.Context())}
	platformhttp.WriteData(w, http.StatusOK, map[string]string{
		"title": fillVars(p.Title, vars), "body": fillVars(p.Body, vars), "updated_at": p.UpdatedAt,
	})
}

func (s *Server) getLegalSettings(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"pages": s.legalPages(r.Context()), "defaults": defaultLegalPages()})
}

func (s *Server) putLegalSettings(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	var body struct {
		Pages map[string]legalPage `json:"pages"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	current := s.legalPages(r.Context())
	defs := defaultLegalPages()
	stored := map[string]legalPage{}
	today := time.Now().Format("02/01/2006")
	for kind, p := range body.Pages {
		if _, ok := defs[kind]; !ok {
			badRequest(w, r, "unknown page")
			return
		}
		p.Title = strings.TrimSpace(p.Title)
		if p.Title == "" || utf8.RuneCountInString(p.Title) > 120 || utf8.RuneCountInString(p.Body) > 30000 || strings.TrimSpace(p.Body) == "" {
			badRequest(w, r, "title and content are required (content up to 30000 characters)")
			return
		}
		p.UpdatedAt = current[kind].UpdatedAt
		if p.Title != current[kind].Title || p.Body != current[kind].Body {
			p.UpdatedAt = today
		}
		stored[kind] = p
	}
	for kind, p := range current { // keep pages not sent in this request
		if _, sent := stored[kind]; !sent {
			stored[kind] = p
		}
	}
	raw, _ := json.Marshal(stored)
	if err := s.lite.SaveTenantSetting(r.Context(), uuid.Nil, legalKey, string(raw)); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.getLegalSettings(w, r)
}
