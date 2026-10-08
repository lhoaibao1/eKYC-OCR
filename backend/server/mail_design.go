package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/internal/platform/http"
)

// How every system email looks: logo, colours, sender, signature, the shared footer and the "copy this link"
// line. Words per email live in mail_templates.go; this is the frame around them.

const mailDesignKey = "mail_design"

type mailDesign struct {
	LogoMode     string `json:"logo_mode"` // brand | custom | none
	LogoURL      string `json:"logo_url"`  // custom logo, a /api/v1/brand-assets/… path
	LogoWidth    int    `json:"logo_width"`
	Align        string `json:"align"` // left | center
	ShowBrand    bool   `json:"show_brand"`
	Accent       string `json:"accent"`
	Heading      string `json:"heading_color"`
	Text         string `json:"text_color"`
	Background   string `json:"background"`
	Card         string `json:"card"`
	Button       string `json:"button_color"`
	ButtonText   string `json:"button_text_color"`
	ButtonRadius int    `json:"button_radius"`
	Signature    string `json:"signature"`
	FooterNote   string `json:"footer_note"`
	ShowFallback bool   `json:"show_fallback"`
	FallbackText string `json:"fallback_text"`
}

func defaultMailDesign() mailDesign {
	return mailDesign{
		LogoMode: "brand", LogoWidth: 160, Align: "left", ShowBrand: false,
		Accent: "#c4952f", Heading: "#0f1733", Text: "#374151", Background: "#f4f6fb", Card: "#ffffff",
		Button: "#0d2a66", ButtonText: "#ffffff", ButtonRadius: 10,
		Signature:    "Trân trọng,\n{{thuong_hieu}}",
		FooterNote:   "",
		ShowFallback: true,
		FallbackText: "Nếu nút không bấm được, chép đường dẫn này vào trình duyệt:",
	}
}

func (s *Server) mailDesign(ctx context.Context) mailDesign {
	d := defaultMailDesign()
	raw, err := s.lite.TenantSetting(ctx, uuid.Nil, mailDesignKey)
	if err == nil && raw != "" {
		_ = json.Unmarshal([]byte(raw), &d) // missing keys keep their defaults
	}
	return d
}

func (d mailDesign) validate() error {
	for _, c := range []string{d.Accent, d.Heading, d.Text, d.Background, d.Card, d.Button, d.ButtonText} {
		if !colorRE.MatchString(c) || c == "" {
			return errors.New("colours must be #rrggbb")
		}
	}
	switch {
	case d.LogoMode != "brand" && d.LogoMode != "custom" && d.LogoMode != "none":
		return errors.New("logo mode must be brand, custom or none")
	case d.LogoMode == "custom" && !strings.HasPrefix(d.LogoURL, "/api/v1/brand-assets/"):
		return errors.New("upload a logo first")
	case d.LogoWidth < 40 || d.LogoWidth > 360:
		return errors.New("logo width must be 40 to 360 px")
	case d.Align != "left" && d.Align != "center":
		return errors.New("alignment must be left or center")
	case d.ButtonRadius < 0 || d.ButtonRadius > 30:
		return errors.New("button radius must be 0 to 30")
	case utf8.RuneCountInString(d.Signature) > 600 || utf8.RuneCountInString(d.FooterNote) > 800 || utf8.RuneCountInString(d.FallbackText) > 200:
		return errors.New("signature, footer or link text is too long")
	}
	return nil
}

// mailFrame is everything renderMail needs besides the words: design, brand name and absolute URLs.
type mailFrame struct {
	Brand   string
	Design  mailDesign
	LogoSrc string // absolute URL or ""
}

func (s *Server) mailFrame(ctx context.Context) mailFrame {
	look := s.loadAppearance(ctx)
	d := s.mailDesign(ctx)
	f := mailFrame{Brand: look.ProductName, Design: d}
	public, _, _ := s.resetOpen(ctx)
	src := ""
	switch d.LogoMode {
	case "brand":
		src = look.SidebarLogo
		if src == "" {
			src = look.LogoURL
		}
	case "custom":
		src = d.LogoURL
	}
	if src != "" && public != "" {
		f.LogoSrc = strings.TrimRight(public, "/") + src
	}
	return f
}

// mailLayout builds the HTML: a table layout with inline styles so it holds up in Gmail and Outlook.
func mailLayout(f mailFrame, heading, body, buttonText, buttonURL, footer string, vars map[string]string) string {
	d := f.Design
	e := html.EscapeString
	align := d.Align
	var b strings.Builder
	fmt.Fprintf(&b, `<!doctype html><html><body style="margin:0;background:%s;font-family:Arial,Helvetica,sans-serif;color:%s">`, d.Background, d.Text)
	fmt.Fprintf(&b, `<table role="presentation" width="100%%" cellpadding="0" cellspacing="0" style="background:%s;padding:32px 12px"><tr><td align="center">`, d.Background)
	fmt.Fprintf(&b, `<table role="presentation" width="100%%" cellpadding="0" cellspacing="0" style="max-width:560px;background:%s;border-radius:16px;padding:32px">`, d.Card)
	if f.LogoSrc != "" {
		fmt.Fprintf(&b, `<tr><td align="%s" style="padding-bottom:20px"><img src="%s" width="%d" alt="%s" style="display:block;width:%dpx;max-width:100%%;height:auto;border:0"></td></tr>`,
			align, e(f.LogoSrc), d.LogoWidth, e(f.Brand), d.LogoWidth)
	}
	if d.ShowBrand {
		fmt.Fprintf(&b, `<tr><td align="%s" style="font-size:13px;font-weight:700;letter-spacing:.08em;color:%s;text-transform:uppercase;padding-bottom:12px">%s</td></tr>`, align, d.Accent, e(f.Brand))
	}
	fmt.Fprintf(&b, `<tr><td align="%s" style="font-size:22px;font-weight:700;color:%s;padding-bottom:12px">%s</td></tr>`, align, d.Heading, e(heading))
	fmt.Fprintf(&b, `<tr><td align="%s" style="font-size:15px;line-height:1.6;color:%s;padding-bottom:8px">%s</td></tr>`, align, d.Text, paragraphsHTML(body))
	if buttonURL != "" {
		fmt.Fprintf(&b, `<tr><td align="%s" style="padding:8px 0 24px"><a href="%s" style="display:inline-block;background:%s;color:%s;text-decoration:none;font-weight:600;padding:13px 26px;border-radius:%dpx">%s</a></td></tr>`,
			align, e(buttonURL), d.Button, d.ButtonText, d.ButtonRadius, e(buttonText))
		if d.ShowFallback {
			fmt.Fprintf(&b, `<tr><td align="%s" style="font-size:12px;color:#6b7280;padding-bottom:20px">%s<br><a href="%s" style="word-break:break-all;color:%s">%s</a></td></tr>`,
				align, e(fillVars(d.FallbackText, vars)), e(buttonURL), d.Button, e(buttonURL))
		}
	}
	if sig := strings.TrimSpace(fillVars(d.Signature, vars)); sig != "" {
		fmt.Fprintf(&b, `<tr><td align="%s" style="font-size:14px;line-height:1.6;color:%s;padding-bottom:20px">%s</td></tr>`, align, d.Text, strings.ReplaceAll(e(sig), "\n", "<br>"))
	}
	notes := []string{}
	for _, n := range []string{footer, fillVars(d.FooterNote, vars)} {
		if n = strings.TrimSpace(n); n != "" {
			notes = append(notes, strings.ReplaceAll(e(n), "\n", "<br>"))
		}
	}
	if len(notes) > 0 {
		fmt.Fprintf(&b, `<tr><td align="%s" style="font-size:12px;line-height:1.6;color:#9ca3af;border-top:1px solid #eef0f5;padding-top:16px">%s</td></tr>`, align, strings.Join(notes, "<br><br>"))
	}
	b.WriteString(`</table></td></tr></table></body></html>`)
	return b.String()
}

// ---- admin API ----

type mailDesignView struct {
	Design    mailDesign `json:"design"`
	Defaults  mailDesign `json:"defaults"`
	FromName  string     `json:"from_name"`
	From      string     `json:"from_email"`
	ReplyTo   string     `json:"reply_to"`
	BrandLogo string     `json:"brand_logo"`
	PublicURL string     `json:"public_url"`
}

func (s *Server) mailDesignView(ctx context.Context) mailDesignView {
	m, _ := s.smtpConfig(ctx)
	look := s.loadAppearance(ctx)
	logo := look.SidebarLogo
	if logo == "" {
		logo = look.LogoURL
	}
	public, _, _ := s.resetOpen(ctx)
	return mailDesignView{Design: s.mailDesign(ctx), Defaults: defaultMailDesign(), FromName: m.FromName, From: m.FromEmail, ReplyTo: m.ReplyTo, BrandLogo: logo, PublicURL: public}
}

func (s *Server) getMailDesign(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	platformhttp.WriteData(w, http.StatusOK, s.mailDesignView(r.Context()))
}

func (s *Server) putMailDesign(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	var body struct {
		Design   mailDesign `json:"design"`
		FromName string     `json:"from_name"`
		From     string     `json:"from_email"`
		ReplyTo  string     `json:"reply_to"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	d := body.Design
	for _, c := range []*string{&d.Accent, &d.Heading, &d.Text, &d.Background, &d.Card, &d.Button, &d.ButtonText} {
		*c = strings.ToLower(strings.TrimSpace(*c))
	}
	if err := d.validate(); err != nil {
		badRequest(w, r, err.Error())
		return
	}
	ctx := r.Context()
	m, err := s.smtpConfig(ctx)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	m.FromName = strings.TrimSpace(body.FromName)
	m.FromEmail = platformhttp.NormalizeEmail(body.From)
	m.ReplyTo = platformhttp.NormalizeEmail(body.ReplyTo)
	if headerSafe(m.FromName) != nil || utf8.RuneCountInString(m.FromName) > 80 {
		badRequest(w, r, "sender name, username or password is invalid")
		return
	}
	for _, addr := range []string{m.FromEmail, m.ReplyTo} {
		if addr != "" {
			if _, ok := validSignupEmail(addr); !ok {
				badRequest(w, r, "sender email is invalid")
				return
			}
		}
	}
	raw, _ := json.Marshal(d)
	if err := s.lite.SaveTenantSetting(ctx, uuid.Nil, mailDesignKey, string(raw)); err != nil {
		writeInternal(w, r, err)
		return
	}
	rawMail, _ := json.Marshal(m)
	if err := s.lite.SaveTenantSetting(ctx, uuid.Nil, smtpSettingKey, string(rawMail)); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, s.mailDesignView(ctx))
}

// uploadMailLogo stores a logo for emails, scaled down to 720px wide so the mail stays light.
func (s *Server) uploadMailLogo(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, brandMaxBytes+64<<10)
	if err := r.ParseMultipartForm(brandMaxBytes); err != nil {
		platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "image must be 5 MB or smaller")
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "file is required")
		return
	}
	defer file.Close()
	buf, err := io.ReadAll(io.LimitReader(file, brandMaxBytes+1))
	if err != nil || len(buf) == 0 || len(buf) > brandMaxBytes {
		platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "image must be 5 MB or smaller")
		return
	}
	switch sniffImage(buf) {
	case "png", "jpg", "gif":
	default:
		platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "only png, jpeg or gif")
		return
	}
	img, _, err := image.Decode(bytes.NewReader(buf))
	if err != nil || img.Bounds().Dx() < 1 || img.Bounds().Dx() > 8000 || img.Bounds().Dy() > 8000 {
		platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "image could not be read")
		return
	}
	var out bytes.Buffer
	if err := png.Encode(&out, scaleToWidth(img, 720)); err != nil {
		writeInternal(w, r, err)
		return
	}
	var name [16]byte
	if _, err := rand.Read(name[:]); err != nil {
		writeInternal(w, r, err)
		return
	}
	file2 := hex.EncodeToString(name[:]) + ".png"
	dir := s.brandDir()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := os.WriteFile(filepath.Join(dir, file2), out.Bytes(), 0o640); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]string{"url": "/api/v1/brand-assets/" + file2})
}
