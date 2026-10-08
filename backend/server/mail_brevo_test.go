package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSendBrevo(t *testing.T) {
	var got map[string]any
	var key string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key = r.Header.Get("api-key")
		_ = json.NewDecoder(r.Body).Decode(&got)
		if key != "xkeysib-good" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":"unauthorized","message":"Key not found"}`))
			return
		}
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()
	old := brevoEndpoint
	brevoEndpoint = srv.URL
	defer func() { brevoEndpoint = old }()

	cfg := smtpConfig{Provider: "brevo_api", APIKey: "xkeysib-good", FromEmail: "no-reply@example.test", FromName: "Hub", ReplyTo: "hr@example.test"}
	msg := mailMessage{To: "a@example.test", Subject: "Xin chào", HTML: "<p>hi</p>", Text: "hi"}
	if err := sendMail(context.Background(), cfg, msg); err != nil {
		t.Fatal(err)
	}
	if got["subject"] != "Xin chào" || got["htmlContent"] != "<p>hi</p>" || got["sender"].(map[string]any)["email"] != "no-reply@example.test" {
		t.Fatalf("payload: %v", got)
	}
	cfg.APIKey = "wrong"
	if err := sendMail(context.Background(), cfg, msg); err == nil || !strings.Contains(err.Error(), "Key not found") {
		t.Fatalf("want the Brevo error, got %v", err)
	}
	if (smtpConfig{Provider: "brevo_api", FromEmail: "x@y.z"}).ready() {
		t.Fatal("no API key must not be ready")
	}
}
