package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Outgoing mail over plain SMTP (Gmail app password, Brevo, Resend, a company server…). The settings live in
// SQLite next to the other install-wide settings; the password is write-only through the API.

const smtpSettingKey = "smtp_config"

type smtpConfig struct {
	// Provider: "" / "smtp" sends over SMTP; "brevo_api" sends through Brevo's HTTPS API with APIKey (no SMTP port).
	Provider  string `json:"provider,omitempty"`
	APIKey    string `json:"api_key,omitempty"`
	Purpose   string `json:"purpose,omitempty"` // what this sender is for, shown on the settings page
	Host      string `json:"host"`
	Port      int    `json:"port"`
	Security  string `json:"security"` // starttls | tls | none
	Username  string `json:"username"`
	Password  string `json:"password,omitempty"`
	FromEmail string `json:"from_email"`
	FromName  string `json:"from_name"`
	ReplyTo   string `json:"reply_to,omitempty"`
}

func (c smtpConfig) ready() bool {
	if c.Provider == "brevo_api" {
		return c.APIKey != "" && c.FromEmail != ""
	}
	return c.Host != "" && c.Port > 0 && c.FromEmail != ""
}

func (s *Server) smtpConfig(ctx context.Context) (smtpConfig, error) {
	var cfg smtpConfig
	raw, err := s.lite.TenantSetting(ctx, uuid.Nil, smtpSettingKey)
	if err != nil || raw == "" {
		return cfg, err
	}
	err = json.Unmarshal([]byte(raw), &cfg)
	return cfg, err
}

type mailMessage struct {
	To      string
	Subject string
	Text    string
	HTML    string
}

var errNoCRLF = errors.New("header values must not contain line breaks")

func headerSafe(values ...string) error {
	for _, v := range values {
		if strings.ContainsAny(v, "\r\n") {
			return errNoCRLF
		}
	}
	return nil
}

func buildMail(cfg smtpConfig, msg mailMessage) ([]byte, error) {
	if err := headerSafe(msg.To, msg.Subject, cfg.FromEmail, cfg.FromName, cfg.ReplyTo); err != nil {
		return nil, err
	}
	from := mail.Address{Name: cfg.FromName, Address: cfg.FromEmail}
	to := mail.Address{Address: msg.To}
	var id [12]byte
	_, _ = rand.Read(id[:])
	boundary := "hub-" + hex.EncodeToString(id[:])
	domain := cfg.FromEmail[strings.LastIndex(cfg.FromEmail, "@")+1:]

	var b bytes.Buffer
	fmt.Fprintf(&b, "From: %s\r\n", from.String())
	fmt.Fprintf(&b, "To: %s\r\n", to.String())
	if cfg.ReplyTo != "" {
		fmt.Fprintf(&b, "Reply-To: %s\r\n", (&mail.Address{Address: cfg.ReplyTo}).String())
	}
	fmt.Fprintf(&b, "Subject: %s\r\n", mime.QEncoding.Encode("utf-8", msg.Subject))
	fmt.Fprintf(&b, "Date: %s\r\n", time.Now().Format(time.RFC1123Z))
	fmt.Fprintf(&b, "Message-ID: <%s@%s>\r\n", hex.EncodeToString(id[:]), domain)
	b.WriteString("MIME-Version: 1.0\r\n")
	fmt.Fprintf(&b, "Content-Type: multipart/alternative; boundary=%q\r\n\r\n", boundary)
	for _, part := range []struct{ kind, body string }{{"text/plain", msg.Text}, {"text/html", msg.HTML}} {
		if part.body == "" {
			continue
		}
		fmt.Fprintf(&b, "--%s\r\nContent-Type: %s; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n", boundary, part.kind)
		w := quotedprintable.NewWriter(&b)
		if _, err := w.Write([]byte(part.body)); err != nil {
			return nil, err
		}
		if err := w.Close(); err != nil {
			return nil, err
		}
		b.WriteString("\r\n")
	}
	fmt.Fprintf(&b, "--%s--\r\n", boundary)
	return b.Bytes(), nil
}

func sendMail(ctx context.Context, cfg smtpConfig, msg mailMessage) error {
	if UATMode { // uat.go: UAT never e-mails real people
		return errors.New("UAT không gửi email")
	}
	if !cfg.ready() {
		return errors.New("smtp is not configured")
	}
	if _, err := mail.ParseAddress(msg.To); err != nil {
		return errors.New("bad recipient")
	}
	if cfg.Provider == "brevo_api" {
		return sendBrevo(ctx, cfg, msg)
	}
	body, err := buildMail(cfg, msg)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	addr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
	tlsCfg := &tls.Config{ServerName: cfg.Host, MinVersion: tls.VersionTLS12}
	dialer := &net.Dialer{Timeout: 15 * time.Second}
	var conn net.Conn
	if cfg.Security == "tls" {
		conn, err = (&tls.Dialer{NetDialer: dialer, Config: tlsCfg}).DialContext(ctx, "tcp", addr)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return err
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	c, err := smtp.NewClient(conn, cfg.Host)
	if err != nil {
		conn.Close()
		return err
	}
	defer c.Close()
	if cfg.Security == "starttls" {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return errors.New("server does not offer STARTTLS")
		}
		if err := c.StartTLS(tlsCfg); err != nil {
			return err
		}
	}
	if cfg.Username != "" {
		// net/smtp refuses PLAIN auth over an unencrypted link except to localhost, which is what we want.
		if err := c.Auth(smtp.PlainAuth("", cfg.Username, cfg.Password, cfg.Host)); err != nil {
			return err
		}
	}
	if err := c.Mail(cfg.FromEmail); err != nil {
		return err
	}
	if err := c.Rcpt(msg.To); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(body); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}
