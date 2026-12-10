package server

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Editable system emails. Admins change the words; the layout (logo colour, button, footer line) stays ours so
// every mail renders in common clients. Text is plain: blank lines split paragraphs, and {{variables}} are
// filled in and HTML-escaped when the mail is built.

const mailTemplatesKey = "mail_templates"

type mailTemplate struct {
	Subject string `json:"subject"`
	Heading string `json:"heading"`
	Body    string `json:"body"`
	Button  string `json:"button"`
	Footer  string `json:"footer"`
}

var mailTemplateKinds = []string{"verify", "reset", "exists", "invite", "email_change", "welcome", "contract_otp", "contract_request"}

func defaultMailTemplates() map[string]mailTemplate {
	return map[string]mailTemplate{
		"verify": {
			Subject: "Xác nhận email đăng ký {{thuong_hieu}}",
			Heading: "Xác nhận email của bạn",
			Body:    "Chào {{ten}},\n\nBấm nút dưới để xác nhận email và kích hoạt tài khoản {{thuong_hieu}}. Đường dẫn có hiệu lực {{thoi_han}}.",
			Button:  "Xác nhận email",
			Footer:  "Nếu bạn không đăng ký, hãy bỏ qua thư này.",
		},
		"reset": {
			Subject: "Đặt lại mật khẩu {{thuong_hieu}}",
			Heading: "Đặt lại mật khẩu",
			Body:    "Chào {{ten}},\n\nChúng tôi nhận được yêu cầu đặt lại mật khẩu cho tài khoản {{email}}. Bấm nút dưới để đặt mật khẩu mới. Đường dẫn có hiệu lực {{thoi_han}} và chỉ dùng được một lần.",
			Button:  "Đặt mật khẩu mới",
			Footer:  "Nếu bạn không yêu cầu, hãy bỏ qua thư này. Mật khẩu hiện tại vẫn giữ nguyên.",
		},
		"invite": {
			Subject: "Bạn được mời tham gia {{thuong_hieu}}",
			Heading: "Chào mừng bạn đến với {{thuong_hieu}}",
			Body:    "Chào {{ten}},\n\nQuản trị viên đã tạo tài khoản {{thuong_hieu}} cho bạn với email {{email}}. Bấm nút dưới để đặt mật khẩu và bắt đầu. Đường dẫn có hiệu lực {{thoi_han}}.",
			Button:  "Đặt mật khẩu",
			Footer:  "Nếu bạn không biết về tài khoản này, hãy bỏ qua thư này.",
		},
		// The admin asked the member to sign the service agreement (contracts_http.go).
		"contract_request": {
			Subject: "Yêu cầu ký Hợp đồng dịch vụ {{thuong_hieu}}",
			Heading: "Bạn có hợp đồng cần ký",
			Body:    "Chào {{ten}},\n\n{{thuong_hieu}} gửi bạn Hợp đồng dịch vụ số {{so_hop_dong}}. Bấm nút dưới để mở {{thuong_hieu}}, xem hợp đồng và ký điện tử bằng mã OTP gửi về email này.",
			Button:  "Xem và ký hợp đồng",
			Footer:  "Hợp đồng có hiệu lực từ ngày bạn ký; công ty ký số để duyệt sau đó.",
		},
		// Signing the service agreement (contracts.go): the code is the signature's confirmation.
		"contract_otp": {
			Subject: "Mã ký hợp đồng {{thuong_hieu}}: {{ma}}",
			Heading: "Mã xác nhận ký hợp đồng",
			Body:    "Chào {{ten}},\n\nMã xác nhận ký Hợp đồng dịch vụ số {{so_hop_dong}} của bạn là:\n\n{{ma}}\n\nMã dùng trong {{thoi_han}}. Nhập mã trên trang Hợp đồng để hoàn tất chữ ký điện tử. Không chia sẻ mã này cho bất kỳ ai.",
			Footer:  "Nếu bạn không yêu cầu ký hợp đồng, hãy bỏ qua thư này và đổi mật khẩu.",
		},
		"email_change": {
			Subject: "Xác nhận email mới cho {{thuong_hieu}}",
			Heading: "Xác nhận email mới",
			Body:    "Chào {{ten}},\n\nBạn vừa yêu cầu đổi email đăng nhập {{thuong_hieu}} từ {{email_cu}} sang {{email}}. Bấm nút dưới để xác nhận. Đường dẫn có hiệu lực {{thoi_han}}; chưa bấm thì email cũ vẫn dùng như bình thường.",
			Button:  "Xác nhận email mới",
			Footer:  "Nếu bạn không yêu cầu, hãy bỏ qua thư này.",
		},
		// Members moved from the old system (owner, 2026-10-03): sign-in name and a first password, then identity
		// (định danh) and Zalo for notifications.
		"welcome": {
			Subject: "Tài khoản {{thuong_hieu}} của bạn đã được khởi tạo",
			Heading: "Tài khoản đã được khởi tạo thành công",
			Body:    "Chào {{ten}},\n\nTài khoản {{thuong_hieu}} của bạn đã được khởi tạo thành công, giữ nguyên mã nhân viên {{ma_nv}}.\n\nTên đăng nhập: {{email}}\nMật khẩu: {{mat_khau}}\n\nVui lòng đăng nhập để định danh tài khoản và kết nối Zalo để nhận thông báo. Nên đổi mật khẩu ngay sau lần đăng nhập đầu.",
			Button:  "Đăng nhập",
			Footer:  "Không chia sẻ mật khẩu này cho bất kỳ ai.",
		},
		"exists": {
			Subject: "Bạn đã có tài khoản {{thuong_hieu}}",
			Heading: "Bạn đã có tài khoản",
			Body:    "Có người vừa đăng ký {{thuong_hieu}} bằng email {{email}}, nhưng email này đã có tài khoản. Bạn chỉ cần đăng nhập. Quên mật khẩu thì dùng mục Quên mật khẩu ở trang đăng nhập.",
			Button:  "Đăng nhập",
			Footer:  "Nếu không phải bạn, hãy bỏ qua thư này.",
		},
	}
}

func (s *Server) mailTemplates(ctx context.Context) map[string]mailTemplate {
	out := defaultMailTemplates()
	raw, err := s.lite.TenantSetting(ctx, uuid.Nil, mailTemplatesKey)
	if err != nil || raw == "" {
		return out
	}
	var saved map[string]mailTemplate
	if json.Unmarshal([]byte(raw), &saved) != nil {
		return out
	}
	for kind, t := range saved {
		def, ok := out[kind]
		if !ok {
			continue
		}
		out[kind] = mergeTemplate(def, t)
	}
	return out
}

// mergeTemplate keeps the default for any field left empty.
func mergeTemplate(def, t mailTemplate) mailTemplate {
	pick := func(v, d string) string {
		if strings.TrimSpace(v) == "" {
			return d
		}
		return v
	}
	return mailTemplate{pick(t.Subject, def.Subject), pick(t.Heading, def.Heading), pick(t.Body, def.Body), pick(t.Button, def.Button), pick(t.Footer, def.Footer)}
}

func fillVars(text string, vars map[string]string) string {
	for k, v := range vars {
		text = strings.ReplaceAll(text, "{{"+k+"}}", v)
	}
	return text
}

// renderMail turns a template into a message inside the shared frame. link may be empty (no button).
func renderMail(t mailTemplate, f mailFrame, to, link string, vars map[string]string) mailMessage {
	if vars["thuong_hieu"] == "" {
		vars["thuong_hieu"] = f.Brand
	}
	subject := strings.Join(strings.Fields(fillVars(t.Subject, vars)), " ") // one line, always
	heading := fillVars(t.Heading, vars)
	body := strings.ReplaceAll(fillVars(t.Body, vars), "\r\n", "\n")
	footer := fillVars(t.Footer, vars)
	button := fillVars(t.Button, vars)

	text := heading + "\n\n" + body
	if link != "" {
		text += "\n\n" + button + ": " + link
	}
	if sig := strings.TrimSpace(fillVars(f.Design.Signature, vars)); sig != "" {
		text += "\n\n" + sig
	}
	for _, n := range []string{footer, fillVars(f.Design.FooterNote, vars)} {
		if n = strings.TrimSpace(n); n != "" {
			text += "\n\n" + n
		}
	}
	return mailMessage{To: to, Subject: subject, Text: text, HTML: mailLayout(f, heading, body, button, link, footer, vars)}
}

// paragraphsHTML escapes text and keeps its paragraphs and line breaks.
func paragraphsHTML(text string) string {
	var b strings.Builder
	for _, para := range strings.Split(strings.TrimSpace(text), "\n\n") {
		para = strings.TrimSpace(para)
		if para == "" {
			continue
		}
		b.WriteString(`<p style="margin:0 0 12px">`)
		b.WriteString(strings.ReplaceAll(html.EscapeString(para), "\n", "<br>"))
		b.WriteString(`</p>`)
	}
	return b.String()
}

func sampleVars(brand string) map[string]string {
	return map[string]string{"thuong_hieu": brand, "ten": "Nguyễn Văn A", "email": "nguyenvana@example.com", "thoi_han": "24 giờ", "ma": "582014", "so_hop_dong": "PUCN/079096001234"}
}

// ---- admin API ----

func (s *Server) getMailTemplates(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"templates": s.mailTemplates(r.Context()), "defaults": defaultMailTemplates()})
}

func validTemplate(t mailTemplate) error {
	switch {
	case strings.ContainsAny(t.Subject, "\r\n"):
		return errors.New("subject must be one line")
	case utf8.RuneCountInString(t.Subject) > 150 || utf8.RuneCountInString(t.Heading) > 150:
		return errors.New("subject and heading are limited to 150 characters")
	case utf8.RuneCountInString(t.Body) > 3000:
		return errors.New("body is limited to 3000 characters")
	case utf8.RuneCountInString(t.Button) > 40 || strings.ContainsAny(t.Button, "\r\n"):
		return errors.New("button text is limited to 40 characters on one line")
	case utf8.RuneCountInString(t.Footer) > 400:
		return errors.New("footer is limited to 400 characters")
	}
	return nil
}

func (s *Server) putMailTemplates(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	var body struct {
		Templates map[string]mailTemplate `json:"templates"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	clean, err := cleanMailTemplates(body.Templates)
	if err != nil {
		badRequest(w, r, err.Error())
		return
	}
	was := s.mailTemplates(r.Context())
	if err := s.lite.SaveTenantSetting(r.Context(), uuid.Nil, mailTemplatesKey, mailTemplatesValue(clean)); err != nil {
		writeInternal(w, r, err)
		return
	}
	// The contract mails changed: one line in the identity log (owner, 2026-12-10, identity_log.go).
	now := s.mailTemplates(r.Context())
	var changed []string
	for _, kind := range mailTemplateKinds {
		if strings.HasPrefix(kind, "contract_") && was[kind] != now[kind] {
			changed = append(changed, kind)
		}
	}
	if len(changed) > 0 {
		s.idLog(r.Context(), s.tenantOf(r), uuid.Nil, "contract.template_changed", uuid.Nil, map[string]any{"templates": changed})
	}
	s.getMailTemplates(w, r)
}

// cleanMailTemplates checks the templates sent and keeps only what differs from the default (what is stored); Admin
// checks a change the same way before sending it to HUB (shadow_hub_commands.go).
func cleanMailTemplates(in map[string]mailTemplate) (map[string]mailTemplate, error) {
	defs := defaultMailTemplates()
	clean := map[string]mailTemplate{}
	for kind, t := range in {
		def, ok := defs[kind]
		if !ok {
			return nil, errors.New("unknown template")
		}
		if err := validTemplate(t); err != nil {
			return nil, err
		}
		if merged := mergeTemplate(def, t); merged != def { // store only what differs from the default
			clean[kind] = merged
		}
	}
	return clean, nil
}

// mailTemplatesValue: the stored setting ("" = all defaults).
func mailTemplatesValue(clean map[string]mailTemplate) string {
	if len(clean) == 0 {
		return ""
	}
	raw, _ := json.Marshal(clean)
	return string(raw)
}

// savedMailTemplates: the stored changes as a map (empty when none), what Admin's command compares on.
func (s *Server) savedMailTemplates(ctx context.Context) (map[string]mailTemplate, error) {
	out := map[string]mailTemplate{}
	raw, err := s.lite.TenantSetting(ctx, uuid.Nil, mailTemplatesKey)
	if err != nil || raw == "" {
		return out, err
	}
	_ = json.Unmarshal([]byte(raw), &out)
	return out, nil
}

// previewMailTemplate renders an unsaved template with sample values; with "to" it also sends it.
func (s *Server) previewMailTemplate(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	var body struct {
		Kind     string       `json:"kind"`
		Template mailTemplate `json:"template"`
		Design   *mailDesign  `json:"design"` // unsaved design from the design editor
		To       string       `json:"to"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	def, ok := defaultMailTemplates()[body.Kind]
	if !ok {
		badRequest(w, r, "unknown template")
		return
	}
	if err := validTemplate(body.Template); err != nil {
		badRequest(w, r, err.Error())
		return
	}
	frame := s.mailFrame(r.Context())
	if body.Design != nil {
		if err := body.Design.validate(); err != nil {
			badRequest(w, r, err.Error())
			return
		}
		frame.Design = *body.Design
		public, _, _ := s.resetOpen(r.Context())
		look := s.loadAppearance(r.Context())
		src := map[string]string{"brand": look.SidebarLogo, "custom": body.Design.LogoURL}[body.Design.LogoMode]
		if src == "" && body.Design.LogoMode == "brand" {
			src = look.LogoURL
		}
		frame.LogoSrc = ""
		if src != "" {
			frame.LogoSrc = strings.TrimRight(public, "/") + src
		}
	}
	vars := sampleVars(frame.Brand)
	if body.Kind == "reset" {
		vars["thoi_han"] = "1 giờ"
	}
	if body.Kind == "invite" {
		vars["thoi_han"] = "72 giờ"
	}
	if body.Kind == "email_change" {
		vars["thoi_han"] = "1 giờ"
		vars["email_cu"] = "email-cu@example.com"
	}
	// A real-looking link on this site, so the preview shows exactly what people will get.
	public, _, _ := s.resetOpen(r.Context())
	path := map[string]string{"verify": "/verify-email?token=", "reset": "/reset-password?token=", "invite": "/reset-password?token=", "email_change": "/confirm-email?token=", "exists": "/auth/login"}[body.Kind]
	link := strings.TrimRight(public, "/") + path
	if strings.HasSuffix(path, "=") {
		link += "3f9c2a7e5b1d4c8a9e6f0b2d7a4c1e8f"
	}
	msg := renderMail(mergeTemplate(def, body.Template), frame, "", link, vars)
	if body.To != "" {
		to, ok := validSignupEmail(body.To)
		if !ok {
			badRequest(w, r, "email is invalid")
			return
		}
		if !signupLimiter.allow("test:"+s.tenantOf(r).String(), 10, 10*time.Minute) {
			tooMany(w, r)
			return
		}
		m, err := s.smtpConfig(r.Context())
		if err != nil {
			writeInternal(w, r, err)
			return
		}
		m = s.smtpFor(r.Context(), body.Kind, m) // the test goes out the way real mail of this kind would
		msg.To = to
		msg.Subject = "[Thử] " + msg.Subject
		if err := sendMail(r.Context(), m, msg); err != nil {
			platformhttp.WriteError(w, r, http.StatusBadGateway, "smtp_failed", trim(err.Error(), 300))
			return
		}
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]string{"subject": msg.Subject, "html": msg.HTML})
}
