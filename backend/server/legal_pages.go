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
		"privacy": {
			Title:     "Chính sách bảo mật",
			UpdatedAt: "28/09/2026",
			Body: `{{thuong_hieu}} ("chúng tôi") tôn trọng quyền riêng tư của người dùng. Trang này nói rõ chúng tôi thu thập thông tin gì, dùng để làm gì và bạn có quyền gì.

## 1. Thông tin chúng tôi thu thập
- Khi đăng ký: họ tên, email, số điện thoại, mã giới thiệu (nếu có) và mật khẩu (chỉ lưu dạng đã mã hóa một chiều).
- Khi đăng nhập bằng Google hoặc Microsoft: địa chỉ email, tên hiển thị và mã định danh tài khoản do Google/Microsoft cung cấp. Chúng tôi không nhận mật khẩu Google/Microsoft của bạn.
- Thông tin bạn tự nhập trong mục Tài khoản: thông tin thanh toán, định danh, hợp đồng.
- Dữ liệu hoạt động tiếp thị liên kết: lượt click, đơn hàng, hoa hồng và thanh toán liên quan đến tài khoản của bạn.
- Cookie phiên đăng nhập để giữ bạn đăng nhập. Chúng tôi không dùng cookie quảng cáo.

## 2. Mục đích sử dụng
- Tạo, xác thực và quản lý tài khoản.
- Ghi nhận click, đơn hàng; tính, đối soát và thanh toán hoa hồng.
- Gửi email hệ thống như xác nhận đăng ký và đặt lại mật khẩu.
- Bảo vệ hệ thống, phát hiện gian lận và tuân thủ pháp luật.

## 3. Dữ liệu từ Google và Microsoft
Thông tin nhận từ Google hoặc Microsoft chỉ dùng để đăng nhập và liên kết với tài khoản của bạn. Chúng tôi không dùng thông tin này cho quảng cáo, không bán và không chuyển cho bên thứ ba. Việc sử dụng thông tin nhận từ Google API tuân thủ Chính sách dữ liệu người dùng của Google API Services, bao gồm các yêu cầu về Sử dụng giới hạn (Limited Use).

## 4. Chia sẻ thông tin
Chúng tôi không bán thông tin cá nhân. Thông tin chỉ được chia sẻ với nhà cung cấp dịch vụ giúp vận hành hệ thống (ví dụ dịch vụ gửi email) trong phạm vi cần thiết, hoặc khi pháp luật yêu cầu.

## 5. Lưu trữ và bảo mật
Dữ liệu được lưu trên máy chủ của chúng tôi, truyền qua kết nối mã hóa (HTTPS). Mật khẩu được mã hóa một chiều. Chúng tôi giữ dữ liệu trong thời gian tài khoản còn hoạt động và theo thời hạn pháp luật yêu cầu với dữ liệu đối soát, thanh toán.

## 6. Quyền của bạn
Bạn có thể xem và sửa thông tin trong mục Tài khoản, gỡ liên kết Google/Microsoft bất cứ lúc nào, và yêu cầu xóa tài khoản bằng cách liên hệ với chúng tôi.

## 7. Thay đổi chính sách
Khi chính sách thay đổi, chúng tôi cập nhật trang này và ngày cập nhật bên dưới.

## 8. Liên hệ
{{lien_he}}`,
		},
		"terms": {
			Title:     "Điều khoản sử dụng",
			UpdatedAt: "28/09/2026",
			Body: `Khi tạo tài khoản hoặc sử dụng {{thuong_hieu}}, bạn đồng ý với các điều khoản dưới đây.

## 1. Tài khoản
- Bạn cung cấp thông tin đúng và cập nhật khi thay đổi.
- Bạn tự bảo quản mật khẩu và chịu trách nhiệm về hoạt động trên tài khoản của mình.

## 2. Hoạt động tiếp thị liên kết
- Chỉ quảng bá chiến dịch theo đúng quy định của từng chiến dịch.
- Không tạo click, đơn hàng giả hoặc dùng bất kỳ hình thức gian lận nào. Hoa hồng từ hoạt động gian lận sẽ bị hủy.
- Hoa hồng được ghi nhận, đối soát và thanh toán theo chính sách của từng chiến dịch.

## 3. Tạm khóa và chấm dứt
Chúng tôi có thể tạm khóa hoặc chấm dứt tài khoản vi phạm điều khoản hoặc quy định chiến dịch.

## 4. Thay đổi điều khoản
Khi điều khoản thay đổi, chúng tôi cập nhật trang này và ngày cập nhật bên dưới.

## 5. Liên hệ
{{lien_he}}`,
		},
	}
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
	return "Liên hệ quản trị viên của " + s.loadAppearance(ctx).ProductName + "."
}

func (s *Server) getLegalPage(w http.ResponseWriter, r *http.Request) {
	kind := chi.URLParam(r, "kind")
	p, ok := s.legalPages(r.Context())[kind]
	if !ok {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "page not found")
		return
	}
	vars := map[string]string{"thuong_hieu": s.loadAppearance(r.Context()).ProductName, "lien_he": s.legalContact(r.Context())}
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
