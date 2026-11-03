package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	"github.com/google/uuid"
)

const emberVoiceSetting = "ember_voice_service_v1"

type emberVoiceConfig struct {
	Endpoint string `json:"endpoint"`
	CA       string `json:"ca"`
	Secret   string `json:"secret"`
}

//go:embed ember_voices.json
var emberVoiceCatalog []byte
var emberVoices = func() []map[string]string {
	var entries map[string]struct {
		Name   string `json:"name"`
		Kind   string `json:"kind"`
		Engine string `json:"engine"`
	}
	if err := json.Unmarshal(emberVoiceCatalog, &entries); err != nil {
		panic(err)
	}
	ids := []string{"hoaimy", "namminh", "ava", "emma", "andrew", "brian", "seraphina", "vivienne", "remy", "florian", "ember", "gentle", "warm"}
	voices := make([]map[string]string, 0, len(ids))
	for _, id := range ids {
		voice := entries[id]
		voices = append(voices, map[string]string{"id": id, "name": voice.Name, "kind": voice.Kind, "online": strconv.FormatBool(voice.Engine == "edge")})
	}
	return voices
}()

var emberVoiceClients sync.Map
var emberSpeechSlots = make(chan struct{}, 3)

func emberVoiceClient(c emberVoiceConfig) (*http.Client, error) {
	hash := sha256.Sum256([]byte(c.Endpoint + c.CA))
	if cached, ok := emberVoiceClients.Load(hash); ok {
		return cached.(*http.Client), nil
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM([]byte(c.CA)) {
		return nil, errors.New("invalid voice certificate")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if os.Getenv("HUB_ENV") == "uat" {
		proxy, _ := url.Parse("http://127.0.0.1:31448")
		transport.Proxy = http.ProxyURL(proxy)
	}
	transport.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	transport.MaxIdleConnsPerHost = 4
	client := &http.Client{Timeout: 25 * time.Second, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	emberVoiceClients.Store(hash, client)
	return client, nil
}
func (s *Server) emberVoiceConfig(ctx context.Context) (emberVoiceConfig, error) {
	var c emberVoiceConfig
	raw, err := s.lite.TenantSetting(ctx, uuid.Nil, emberVoiceSetting)
	if err != nil {
		return c, err
	}
	if raw == "" {
		return c, errors.New("voice service not connected")
	}
	err = json.Unmarshal([]byte(raw), &c)
	return c, err
}
func (s *Server) emberVoiceToken(c emberVoiceConfig) (string, error) {
	b, e := base64.StdEncoding.DecodeString(c.Secret)
	if e != nil {
		return "", e
	}
	b, e = s.openSecret(b)
	return string(b), e
}

// Operator-only connection step. The private token is read through stdin, never a command-line argument or UI.
func (s *Server) ConnectEmberVoice(ctx context.Context, endpoint, caFile, token string) error {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" {
		return errors.New("voice endpoint must be an HTTPS origin")
	}
	if len(token) < 32 || strings.ContainsAny(token, "\r\n\t ") {
		return errors.New("invalid voice credential")
	}
	ca, err := os.ReadFile(caFile)
	if err != nil {
		return err
	}
	c := emberVoiceConfig{Endpoint: strings.TrimRight(endpoint, "/"), CA: string(ca)}
	client, err := emberVoiceClient(c)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "GET", c.Endpoint+"/healthz", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := client.Do(req)
	if err != nil {
		return errors.New("cannot reach voice service over verified TLS")
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1024))
	if res.StatusCode != 200 {
		return errors.New("voice service refused connection")
	}
	blob, err := s.sealSecret([]byte(token))
	if err != nil {
		return err
	}
	c.Secret = base64.StdEncoding.EncodeToString(blob)
	raw, _ := json.Marshal(c)
	return s.lite.SaveTenantSetting(ctx, uuid.Nil, emberVoiceSetting, string(raw))
}

func (s *Server) getEmberVoices(w http.ResponseWriter, r *http.Request) {
	_, err := s.emberVoiceConfig(r.Context())
	w.Header().Set("Cache-Control", "no-store")
	platformhttp.WriteData(w, 200, map[string]any{"ready": err == nil, "voices": emberVoices})
}

func (s *Server) speakEmber(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.aiConfig(r.Context(), s.tenantOf(r))
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if !cfg.Enabled {
		platformhttp.WriteError(w, r, 503, "ai_disabled", "Ember chưa được bật")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var in struct {
		Text  string  `json:"text"`
		Voice string  `json:"voice"`
		Speed float64 `json:"speed"`
	}
	if platformhttp.Decode(r, &in) != nil || strings.TrimSpace(in.Text) == "" || utf8.RuneCountInString(in.Text) > 1200 {
		badRequest(w, r, "Đoạn đọc không hợp lệ")
		return
	}
	if in.Voice == "" {
		in.Voice = "hoaimy"
	}
	valid := false
	for _, v := range emberVoices {
		valid = valid || v["id"] == in.Voice
	}
	if !valid {
		badRequest(w, r, "Giọng nói không hợp lệ")
		return
	}
	if in.Speed == 0 {
		in.Speed = 1
	}
	if in.Speed < .7 || in.Speed > 1.5 {
		badRequest(w, r, "Tốc độ đọc không hợp lệ")
		return
	}
	select {
	case emberSpeechSlots <- struct{}{}:
		defer func() { <-emberSpeechSlots }()
	default:
		platformhttp.WriteError(w, r, 429, "voice_busy", "Giọng nói đang bận. Đợi chút rồi gọi Ember lại nhé.")
		return
	}
	c, err := s.emberVoiceConfig(r.Context())
	if err != nil {
		platformhttp.WriteError(w, r, 503, "voice_unavailable", "Chưa kết nối máy chủ giọng nói Ember")
		return
	}
	token, err := s.emberVoiceToken(c)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	client, err := emberVoiceClient(c)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	data, _ := json.Marshal(in)
	req, err := http.NewRequestWithContext(r.Context(), "POST", c.Endpoint+"/v1/speech", bytes.NewReader(data))
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		platformhttp.WriteError(w, r, 503, "voice_unavailable", "Giọng nói chưa sẵn sàng. Câu trả lời vẫn ở đây, đọc trước giúp Ember nhé.")
		return
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || res.ContentLength > 4<<20 {
		platformhttp.WriteError(w, r, 503, "voice_unavailable", "Giọng nói đang bận. Đợi chút rồi gọi Ember lại nhé.")
		return
	}
	contentType := res.Header.Get("Content-Type")
	if contentType != "audio/wav" && contentType != "audio/mpeg" {
		platformhttp.WriteError(w, r, 502, "voice_unavailable", "Giọng nói trả về định dạng không phù hợp")
		return
	}
	w.Header().Set("Content-Type", contentType)
	if res.Header.Get("X-Ember-Voice-Fallback") == "1" {
		w.Header().Set("X-Ember-Voice-Fallback", "1")
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = io.Copy(w, io.LimitReader(res.Body, 4<<20))
}
