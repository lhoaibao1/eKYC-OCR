package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Extra SMTP accounts (owner, 2026-09-30): besides the main SMTP (set on the sign-up settings page), an admin can
// add more senders and pick, for each kind of mail, which one sends it — e.g. account mail from no-reply@, member
// invitations from hr@. A kind with no choice, or whose sender is gone or incomplete, uses the main SMTP.

const (
	smtpProfilesKey = "smtp_profiles"
	smtpRoutesKey   = "smtp_routes"
	smtpProfilesMax = 5
)

type smtpProfile struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	smtpConfig
}

// mailKinds are the mails that can be routed, in the order the settings page lists them.
var mailKinds = []struct{ Key, Label string }{
	{"verify", "Xác nhận đăng ký"},
	{"exists", "Báo email đã có tài khoản"},
	{"reset", "Đặt lại mật khẩu"},
	{"invite", "Mời thành viên đặt mật khẩu"},
	{"email_change", "Xác nhận đổi email"},
	{"contract_otp", "Mã ký hợp đồng"},
	{"contract_request", "Yêu cầu ký hợp đồng"},
}

func validMailKind(k string) bool {
	for _, m := range mailKinds {
		if m.Key == k {
			return true
		}
	}
	return false
}

func (s *Server) smtpProfiles(ctx context.Context) []smtpProfile {
	out := []smtpProfile{}
	if raw, _ := s.lite.TenantSetting(ctx, uuid.Nil, smtpProfilesKey); raw != "" {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	return out
}

func (s *Server) smtpRoutes(ctx context.Context) map[string]string {
	out := map[string]string{}
	if raw, _ := s.lite.TenantSetting(ctx, uuid.Nil, smtpRoutesKey); raw != "" {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	return out
}

// smtpFor is the sender for one kind of mail: its chosen extra SMTP when that one is complete, else main.
func (s *Server) smtpFor(ctx context.Context, kind string, main smtpConfig) smtpConfig {
	id := s.smtpRoutes(ctx)[kind]
	if id == "" {
		return main
	}
	for _, p := range s.smtpProfiles(ctx) {
		if p.ID == id && p.ready() {
			return p.smtpConfig
		}
	}
	return main
}

// sendKind sends one kind of mail in the background through the sender chosen for it.
func (s *Server) sendKind(kind string, main smtpConfig, msg mailMessage) {
	s.sendAsync(s.smtpFor(context.Background(), kind, main), msg)
}

type smtpProfileView struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Main        bool   `json:"main"`
	Provider    string `json:"provider"`
	HasAPIKey   bool   `json:"has_api_key"`
	Purpose     string `json:"purpose"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Security    string `json:"security"`
	Username    string `json:"username"`
	HasPassword bool   `json:"has_password"`
	FromEmail   string `json:"from_email"`
	FromName    string `json:"from_name"`
	ReplyTo     string `json:"reply_to"`
	Ready       bool   `json:"ready"`
}

func (s *Server) getSMTPProfiles(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	ctx := r.Context()
	view := func(id, name string, main bool, c smtpConfig) smtpProfileView {
		provider := c.Provider
		if provider == "" {
			provider = "smtp"
		}
		return smtpProfileView{ID: id, Name: name, Main: main, Provider: provider, HasAPIKey: c.APIKey != "", Purpose: c.Purpose,
			Host: c.Host, Port: c.Port, Security: c.Security, Username: c.Username, HasPassword: c.Password != "",
			FromEmail: c.FromEmail, FromName: c.FromName, ReplyTo: c.ReplyTo, Ready: c.ready()}
	}
	mainCfg, _ := s.smtpConfig(ctx)
	views := []smtpProfileView{view("main", "Chính", true, mainCfg)}
	for _, p := range s.smtpProfiles(ctx) {
		views = append(views, view(p.ID, p.Name, false, p.smtpConfig))
	}
	kinds := make([]map[string]string, 0, len(mailKinds))
	for _, k := range mailKinds {
		kinds = append(kinds, map[string]string{"key": k.Key, "label": k.Label})
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"profiles": views, "routes": s.smtpRoutes(ctx), "kinds": kinds})
}

func (s *Server) saveSMTPProfiles(ctx context.Context, list []smtpProfile) error {
	raw, _ := json.Marshal(list)
	return s.lite.SaveTenantSetting(ctx, uuid.Nil, smtpProfilesKey, string(raw))
}

// putSMTPProfile: POST /smtp-profiles (new) or PUT /smtp-profiles/{pid}. An empty password keeps the saved one.
func (s *Server) putSMTPProfile(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	var body smtpProfile
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	body.Host = strings.TrimSpace(body.Host)
	body.Username = strings.TrimSpace(body.Username)
	body.FromEmail = strings.TrimSpace(body.FromEmail)
	body.FromName = strings.TrimSpace(body.FromName)
	body.ReplyTo = strings.TrimSpace(body.ReplyTo)
	body.Purpose = strings.TrimSpace(body.Purpose)
	body.APIKey = strings.TrimSpace(body.APIKey)
	body.Password = strings.ReplaceAll(body.Password, " ", "") // Gmail shows app passwords in groups of four
	id := chi.URLParam(r, "pid")
	if id == "main" {
		body.Name = "Chính"
	}
	if body.Provider != "brevo_api" {
		body.Provider = "smtp"
	}
	if len(body.Purpose) > 300 {
		badRequest(w, r, "công dụng tối đa 300 ký tự")
		return
	}
	if body.Host != "" && (strings.ContainsAny(body.Host, " /:@\r\n") || len(body.Host) > 253) {
		badRequest(w, r, "máy chủ SMTP không hợp lệ")
		return
	}
	if body.Security == "none" && body.Host != "" && body.Host != "127.0.0.1" && body.Host != "localhost" {
		badRequest(w, r, "chỉ máy chủ nội bộ mới được gửi không mã hóa")
		return
	}
	// Keys that only work with one server: catch the mix-ups before they turn into "535 credentials invalid".
	if body.Provider == "smtp" && body.Password != "" {
		switch {
		case strings.HasPrefix(body.Password, "xkeysib-"):
			badRequest(w, r, "đây là Brevo API key — chọn kiểu Brevo API và dán vào ô API key; ô mật khẩu SMTP cần SMTP key (xsmtpsib-…)")
			return
		case strings.HasPrefix(body.Password, "xsmtpsib-") && body.Host != "smtp-relay.brevo.com":
			badRequest(w, r, "SMTP key của Brevo chỉ dùng với máy chủ smtp-relay.brevo.com (bấm nút Brevo SMTP)")
			return
		case strings.HasPrefix(body.Password, "re_") && body.Host != "smtp.resend.com":
			badRequest(w, r, "API key của Resend chỉ dùng với máy chủ smtp.resend.com (bấm nút Resend)")
			return
		}
	}
	if body.Provider == "smtp" && body.Host == "smtp-relay.brevo.com" && (body.Username == "resend" || (body.Username != "" && !strings.Contains(body.Username, "@"))) {
		badRequest(w, r, "tài khoản SMTP của Brevo là mục Login dạng …@smtp-brevo.com trong trang SMTP & API của Brevo")
		return
	}
	if body.Name == "" || len(body.Name) > 60 {
		badRequest(w, r, "đặt tên cho SMTP (tối đa 60 ký tự)")
		return
	}
	if body.Security != "starttls" && body.Security != "tls" && body.Security != "none" {
		body.Security = "starttls"
	}
	if body.Port < 0 || body.Port > 65535 {
		badRequest(w, r, "cổng không hợp lệ")
		return
	}
	for _, e := range []string{body.FromEmail, body.ReplyTo} {
		if e == "" {
			continue
		}
		if _, ok := validSignupEmail(e); !ok {
			badRequest(w, r, "email người gửi không hợp lệ")
			return
		}
	}
	if err := headerSafe(body.Host, body.Username, body.FromEmail, body.FromName, body.ReplyTo); err != nil {
		badRequest(w, r, err.Error())
		return
	}
	ctx := r.Context()
	if id == "main" {
		prev, _ := s.smtpConfig(ctx)
		if body.Password == "" {
			body.Password = prev.Password
		}
		if body.APIKey == "" {
			body.APIKey = prev.APIKey
		}
		raw, _ := json.Marshal(body.smtpConfig)
		if err := s.lite.SaveTenantSetting(ctx, uuid.Nil, smtpSettingKey, string(raw)); err != nil {
			writeInternal(w, r, err)
			return
		}
		s.getSMTPProfiles(w, r)
		return
	}
	list := s.smtpProfiles(ctx)
	if id == "" {
		if len(list) >= smtpProfilesMax {
			badRequest(w, r, "tối đa 5 SMTP phụ")
			return
		}
		body.ID = uuid.NewString()
		list = append(list, body)
	} else {
		found := false
		for i := range list {
			if list[i].ID == id {
				if body.Password == "" {
					body.Password = list[i].Password
				}
				if body.APIKey == "" {
					body.APIKey = list[i].APIKey
				}
				body.ID = id
				list[i] = body
				found = true
			}
		}
		if !found {
			platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "not found")
			return
		}
	}
	if err := s.saveSMTPProfiles(ctx, list); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.getSMTPProfiles(w, r)
}

func (s *Server) deleteSMTPProfile(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	ctx := r.Context()
	id := chi.URLParam(r, "pid")
	if id == "main" {
		badRequest(w, r, "không xóa được kênh gửi chính")
		return
	}
	list := s.smtpProfiles(ctx)
	kept := list[:0]
	for _, p := range list {
		if p.ID != id {
			kept = append(kept, p)
		}
	}
	if err := s.saveSMTPProfiles(ctx, kept); err != nil {
		writeInternal(w, r, err)
		return
	}
	routes := s.smtpRoutes(ctx)
	for k, v := range routes {
		if v == id {
			delete(routes, k) // back to the main SMTP
		}
	}
	raw, _ := json.Marshal(routes)
	_ = s.lite.SaveTenantSetting(ctx, uuid.Nil, smtpRoutesKey, string(raw))
	s.getSMTPProfiles(w, r)
}

// putSMTPRoutes: PUT /smtp-routes {kind: profile id | ""}.
func (s *Server) putSMTPRoutes(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	var body map[string]string
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	ctx := r.Context()
	known := map[string]bool{}
	for _, p := range s.smtpProfiles(ctx) {
		known[p.ID] = true
	}
	clean := map[string]string{}
	for k, v := range body {
		if !validMailKind(k) {
			badRequest(w, r, "unknown mail kind")
			return
		}
		if v == "" {
			continue
		}
		if !known[v] {
			badRequest(w, r, "SMTP không tồn tại")
			return
		}
		clean[k] = v
	}
	raw, _ := json.Marshal(clean)
	if err := s.lite.SaveTenantSetting(ctx, uuid.Nil, smtpRoutesKey, string(raw)); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.getSMTPProfiles(w, r)
}

// testSMTPProfile: POST /smtp-profiles/{pid}/test {to} — sends a test mail through that extra SMTP.
func (s *Server) testSMTPProfile(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	var body struct {
		To string `json:"to"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	to, ok := validSignupEmail(body.To)
	if !ok {
		badRequest(w, r, "email is invalid")
		return
	}
	if !signupLimiter.allow("test:"+s.tenantOf(r).String(), 10, 10*time.Minute) {
		tooMany(w, r)
		return
	}
	ctx := r.Context()
	var cfg *smtpProfile
	if chi.URLParam(r, "pid") == "main" {
		m, _ := s.smtpConfig(ctx)
		cfg = &smtpProfile{ID: "main", Name: "Chính", smtpConfig: m}
	}
	for _, p := range s.smtpProfiles(ctx) {
		if p.ID == chi.URLParam(r, "pid") {
			p := p
			cfg = &p
		}
	}
	if cfg == nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "not found")
		return
	}
	brand := s.loadAppearance(ctx).ProductName
	test := mailTemplate{Subject: "Thư thử từ {{thuong_hieu}}", Heading: "Gửi mail đã chạy", Body: "SMTP “" + cfg.Name + "” hoạt động.", Footer: "Thư thử từ trang Cài đặt."}
	if err := sendMail(ctx, cfg.smtpConfig, renderMail(test, s.mailFrame(ctx), to, "", map[string]string{"thuong_hieu": brand})); err != nil {
		platformhttp.WriteError(w, r, http.StatusBadGateway, "smtp_failed", trim(err.Error(), 300))
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]bool{"ok": true})
}
