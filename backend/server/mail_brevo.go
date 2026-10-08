package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Brevo has three kinds of keys; only two send mail from this app:
//   - SMTP key (xsmtpsib-…): used as the password of an ordinary SMTP sender (smtp-relay.brevo.com:587, login from
//     Brevo's SMTP page).
//   - API key (xkeysib-…): sender type "brevo_api" — mail goes out over HTTPS to the transactional API below, so a
//     host that blocks SMTP ports still delivers.
//   - MCP: connects an AI assistant to the Brevo account; the app does not use it.

var brevoEndpoint = "https://api.brevo.com/v3/smtp/email"

var brevoClient = &http.Client{Timeout: 30 * time.Second}

func sendBrevo(ctx context.Context, cfg smtpConfig, msg mailMessage) error {
	if err := headerSafe(msg.To, msg.Subject, cfg.FromEmail, cfg.FromName, cfg.ReplyTo); err != nil {
		return err
	}
	type addr struct {
		Email string `json:"email"`
		Name  string `json:"name,omitempty"`
	}
	payload := map[string]any{
		"sender":  addr{Email: cfg.FromEmail, Name: cfg.FromName},
		"to":      []addr{{Email: msg.To}},
		"subject": msg.Subject,
	}
	if msg.HTML != "" {
		payload["htmlContent"] = msg.HTML
	}
	if msg.Text != "" {
		payload["textContent"] = msg.Text
	}
	if cfg.ReplyTo != "" {
		payload["replyTo"] = addr{Email: cfg.ReplyTo}
	}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, brevoEndpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("api-key", cfg.APIKey)
	req.Header.Set("accept", "application/json")
	req.Header.Set("content-type", "application/json")
	res, err := brevoClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode/100 == 2 {
		return nil
	}
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 2048))
	var out struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &out) == nil && out.Message != "" {
		return fmt.Errorf("brevo %d: %s", res.StatusCode, out.Message)
	}
	if res.StatusCode == http.StatusUnauthorized {
		return errors.New("brevo 401: API key sai hoặc đã bị thu hồi")
	}
	return fmt.Errorf("brevo %d", res.StatusCode)
}
