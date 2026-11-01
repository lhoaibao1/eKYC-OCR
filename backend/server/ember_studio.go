package server

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
)

const emberStudioSetting = "ember_studio_v1"

type emberStudioConfig struct {
	Endpoint string `json:"endpoint"`
	Secret   string `json:"secret"`
}

var emberStudioHTTP = func() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if os.Getenv("HUB_ENV") == "uat" {
		// UAT itself keeps loopback-only egress. This dedicated CONNECT bridge permits only the pinned Studio.
		proxy, _ := url.Parse("http://127.0.0.1:31448")
		transport.Proxy = http.ProxyURL(proxy)
	}
	transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	return &http.Client{Transport: transport, Timeout: 150 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}()

func (s *Server) emberStudio(ctx context.Context) (emberStudioConfig, string, bool) {
	var cfg emberStudioConfig
	raw, err := s.lite.TenantSetting(ctx, uuid.Nil, emberStudioSetting)
	if err != nil || raw == "" || json.Unmarshal([]byte(raw), &cfg) != nil || cfg.Endpoint == "" {
		return cfg, "", false
	}
	encrypted, err := base64.StdEncoding.DecodeString(cfg.Secret)
	if err != nil {
		return cfg, "", false
	}
	token, err := s.openSecret(encrypted)
	return cfg, string(token), err == nil && len(token) > 0
}

// Operator connection step: the bridge token is read from stdin by the CLI and sealed at rest.
func (s *Server) ConnectEmberStudio(ctx context.Context, endpoint, token string) error {
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.Path != "" {
		return errors.New("Studio endpoint must be an HTTPS origin")
	}
	if len(token) < 32 || strings.ContainsAny(token, " \r\n\t") {
		return errors.New("invalid Studio credential")
	}
	request, err := http.NewRequestWithContext(ctx, "GET", endpoint+"/internal/routing", nil)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := emberStudioHTTP.Do(request)
	if err != nil {
		return errors.New("cannot reach Studio over verified TLS")
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return errors.New("Studio refused the bridge credential")
	}
	var body struct {
		Models []string `json:"models"`
		Local  bool     `json:"local_enabled"`
	}
	if json.NewDecoder(io.LimitReader(response.Body, 8192)).Decode(&body) != nil {
		return errors.New("invalid Studio routing response")
	}
	sealed, err := s.sealSecret([]byte(token))
	if err != nil {
		return err
	}
	cfg := emberStudioConfig{Endpoint: strings.TrimRight(endpoint, "/"), Secret: base64.StdEncoding.EncodeToString(sealed)}
	raw, _ := json.Marshal(cfg)
	return s.lite.SaveTenantSetting(ctx, uuid.Nil, emberStudioSetting, string(raw))
}
func (s *Server) aiSettingsView(ctx context.Context, cfg aiConfig) map[string]any {
	value := aiConfigView(cfg)
	if studio, _, ok := s.emberStudio(ctx); ok {
		value["studio_connected"] = true
		value["management_url"] = studio.Endpoint
		value["configured"] = true
	}
	return value
}
