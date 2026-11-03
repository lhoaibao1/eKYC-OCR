package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func aiTestStore(t *testing.T) *Server {
	t.Helper()
	l, err := openLite(filepath.Join(t.TempDir(), "ai.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.db.Close() })
	if err = l.ensureAI(context.Background()); err != nil {
		t.Fatal(err)
	}
	return &Server{lite: l}
}

func aiTestRequest(t, m uuid.UUID, path string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r = r.WithContext(platformhttp.WithTenant(r.Context(), t, m))
	return r
}

func TestAIDefaultDisabledAndNoSecretInView(t *testing.T) {
	s := aiTestStore(t)
	tenant, member := uuid.New(), uuid.New()
	r := aiTestRequest(tenant, member, "/ai/status")
	cfg, err := s.aiConfig(r.Context(), tenant)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Enabled || cfg.SealedKey != "" || cfg.Model != "openai/gpt-oss-120b" {
		t.Fatalf("unsafe defaults: %#v", cfg)
	}
	cfg.SealedKey = "sealed-primary-secret"
	cfg.RouterKey = "sealed-fallback-secret"
	b, _ := json.Marshal(aiConfigView(cfg))
	if strings.Contains(string(b), "secret") {
		t.Fatal("configuration view exposes credentials")
	}
	w := httptest.NewRecorder()
	s.getAIStatus(w, r)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "knowledge") || strings.Contains(w.Body.String(), "key_tail") {
		t.Fatal("member status contains admin settings")
	}
}

func TestAIQuotaIsolationAndAtomicTenantRollback(t *testing.T) {
	s := aiTestStore(t)
	ctx := context.Background()
	tenant, other, a, b := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	c := aiDefaults()
	c.UserLimit = 2
	c.DayLimit = 3
	for i := 0; i < 2; i++ {
		ok, err := s.lite.reserveAI(ctx, tenant, a, c)
		if !ok || err != nil {
			t.Fatal(ok, err)
		}
	}
	if ok, err := s.lite.reserveAI(ctx, tenant, a, c); ok || err != nil {
		t.Fatal("per-member cap bypassed", ok, err)
	}
	if ok, err := s.lite.reserveAI(ctx, tenant, b, c); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if ok, err := s.lite.reserveAI(ctx, tenant, b, c); ok || err != nil {
		t.Fatal("tenant cap bypassed", ok, err)
	}
	var count int
	if err := s.lite.db.QueryRowContext(ctx, `SELECT sum(used) FROM ai_usage WHERE tenant_id=?`, tenant.String()).Scan(&count); err != nil || count != 3 {
		t.Fatal("refused reservation was not rolled back", count, err)
	}
	if ok, err := s.lite.reserveAI(ctx, other, a, c); !ok || err != nil {
		t.Fatal("one tenant exhausted another's cap", ok, err)
	}
}

func TestAIQuotaConcurrentRequestsCannotOverspend(t *testing.T) {
	s := aiTestStore(t)
	tenant := uuid.New()
	cfg := aiDefaults()
	cfg.DayLimit = 3
	type result struct {
		ok  bool
		err error
	}
	done := make(chan result, 12)
	for i := 0; i < 12; i++ {
		go func() {
			ok, err := s.lite.reserveAI(context.Background(), tenant, uuid.New(), cfg)
			done <- result{ok, err}
		}()
	}
	allowed := 0
	for i := 0; i < 12; i++ {
		r := <-done
		if r.err != nil {
			t.Fatal(r.err)
		}
		if r.ok {
			allowed++
		}
	}
	if allowed != 3 {
		t.Fatalf("concurrent requests exceeded allowance: %d", allowed)
	}
}

func TestAISettingsKeysAreEncryptedTenantBoundAndAdminOnly(t *testing.T) {
	s := aiTestStore(t)
	s.cfg.ArtifactDir = filepath.Join(t.TempDir(), "artifacts")
	ctx := context.Background()
	tenant, admin, role := uuid.New(), uuid.New(), uuid.New()
	if err := s.lite.CreateRole(ctx, role, tenant, "AI Admin", "TENANT", false, []string{"settings.manage"}); err != nil {
		t.Fatal(err)
	}
	if err := s.lite.AssignRole(ctx, admin, role); err != nil {
		t.Fatal(err)
	}
	body := `{"enabled":true,"model":"openai/gpt-oss-120b","api_key":"gsk_private-test-key-1234567890","fallback_api_key":"sk-or-private-test-key-1234567890","knowledge":"Quy trình hỗ trợ","user_limit":10,"day_limit":50}`
	r := aiTestRequest(tenant, admin, "/ai/settings")
	r.Method = "PUT"
	r.Body = io.NopCloser(strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.putAISettings(w, r)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "private-test-key") {
		t.Fatal("API key returned to browser")
	}
	raw, err := s.lite.TenantSetting(ctx, tenant, aiSettingKey)
	if err != nil || strings.Contains(raw, "private-test-key") {
		t.Fatal("plain API key stored in SQLite", err)
	}
	cfg, err := s.aiConfig(ctx, tenant)
	if err != nil {
		t.Fatal(err)
	}
	key, err := s.aiKey(cfg)
	if err != nil || key != "gsk_private-test-key-1234567890" {
		t.Fatal("encrypted key cannot be read", err)
	}
	other, err := s.aiConfig(ctx, uuid.New())
	if err != nil || other.SealedKey != "" || other.Enabled {
		t.Fatal("configuration leaks between tenants", err)
	}
	w = httptest.NewRecorder()
	s.getAISettings(w, aiTestRequest(tenant, uuid.New(), "/ai/settings"))
	if w.Code != 403 {
		t.Fatal("member can read admin configuration", w.Code)
	}
	w = httptest.NewRecorder()
	unauthorized := aiTestRequest(tenant, uuid.New(), "/ai/settings")
	unauthorized.Method = "PUT"
	unauthorized.Body = io.NopCloser(strings.NewReader(body))
	s.putAISettings(w, unauthorized)
	if w.Code != 403 {
		t.Fatal("member can change configuration", w.Code)
	}
}

func TestAIConversationsBelongToMemberTenantAndCurrentPermissions(t *testing.T) {
	s := aiTestStore(t)
	ctx := context.Background()
	tenant, member, thread := uuid.New(), uuid.New(), uuid.New()
	r := aiTestRequest(tenant, member, "/")
	_, err := s.lite.db.ExecContext(ctx, `INSERT INTO ai_thread(id,tenant_id,member_id,access_key,title,mode,created_at,updated_at) VALUES(?,?,?,?,?,'coach',1,1)`, thread.String(), tenant.String(), member.String(), s.aiAccess(r), "private conversation")
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.lite.db.ExecContext(ctx, `INSERT INTO ai_message(thread_id,role,content,created_at) VALUES(?,'assistant','private financial answer',1)`, thread.String())
	if err != nil {
		t.Fatal(err)
	}
	if !s.aiThreadOK(r, thread.String()) {
		t.Fatal("owner cannot read own conversation")
	}
	if s.aiThreadOK(aiTestRequest(tenant, uuid.New(), "/"), thread.String()) {
		t.Fatal("another member can read the conversation")
	}
	if s.aiThreadOK(aiTestRequest(uuid.New(), member, "/"), thread.String()) {
		t.Fatal("another tenant can read the conversation")
	}
	_, err = s.lite.db.ExecContext(ctx, `INSERT INTO user_permission_overrides(tenant_user_id,permission_key,effect) VALUES(?,'conversions.read','allow')`, member.String())
	if err != nil {
		t.Fatal(err)
	}
	if s.aiThreadOK(r, thread.String()) {
		t.Fatal("changed permissions replay old financial context")
	}
	router := chi.NewRouter()
	router.Get("/ai/conversations/{id}", s.getAIThread)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, aiTestRequest(tenant, uuid.New(), "/ai/conversations/"+thread.String()))
	if w.Code != 404 || strings.Contains(w.Body.String(), "private financial") {
		t.Fatal("history endpoint leaks another member's transcript", w.Code, w.Body.String())
	}
}

func TestAIRangeAndToolRejectsArbitraryCommands(t *testing.T) {
	for _, pair := range [][2]string{{"2026-01-02", "2026-01-01"}, {"2026-01-01", "2026-07-01"}, {"yesterday", "today"}} {
		if _, err := aiRange(pair[0], pair[1]); err == nil {
			t.Fatal("accepted invalid date range", pair)
		}
	}
	s := aiTestStore(t)
	r := aiTestRequest(uuid.New(), uuid.New(), "/")
	for _, call := range [][2]string{{"sql", `{"query":"SELECT * FROM users"}`}, {"performance", `{"url":"http://127.0.0.1/admin"}`}, {"campaign_policy", `{"campaign_id":"../secret"}`}} {
		result, source := s.aiTool(r, call[0], call[1])
		raw, _ := json.Marshal(result)
		if source != nil || !strings.Contains(string(raw), "error") {
			t.Fatal("unsafe tool accepted", call, string(raw))
		}
	}
}

func TestAIKnowledgeRetrievesRelevantTailWithinContextBudget(t *testing.T) {
	note := "Quy tắc chung: số liệu phải lấy từ HUB.\n" + strings.Repeat("Hướng dẫn chung của đơn vị. ", 280) + "\nQUY TRÌNH ĐỔI EMAIL: vào tài khoản, xác nhận email mới."
	got := aiRelevantKnowledge(note, "Tôi cần quy trình đổi email")
	if !strings.Contains(got, "QUY TRÌNH ĐỔI EMAIL") || !strings.Contains(got, "Quy tắc chung") {
		t.Fatal("relevant knowledge was truncated away")
	}
	if len([]rune(got)) > 3500 {
		t.Fatal("retrieval exceeded context budget")
	}
}

type aiRoundTrip func(*http.Request) (*http.Response, error)

func (f aiRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAIProviderFreeFallbackContract(t *testing.T) {
	called := 0
	client := &http.Client{Transport: aiRoundTrip(func(r *http.Request) (*http.Response, error) {
		called++
		if r.URL.Host != "openrouter.ai" || r.Header.Get("Authorization") != "Bearer test-secret" {
			t.Fatal("incorrect provider auth")
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["model"] != "openrouter/free" || body["models"] != nil {
			t.Fatal("fallback can select a paid model", body)
		}
		if len(body["tools"].([]any)) != len(aiTools()) {
			t.Fatal("tool definitions missing")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"choices":[{"message":{"role":"assistant","content":"Xin chào"}}]}`)), Header: http.Header{}}, nil
	})}
	turn, err := aiComplete(context.Background(), client, "https://openrouter.ai/api/v1/chat/completions", "test-secret", "openrouter/free", []aiTurn{{Role: "user", Content: "Xin chào"}}, true)
	if err != nil || turn.Content != "Xin chào" {
		t.Fatal(turn, err)
	}
	if _, err = aiComplete(context.Background(), client, "https://openrouter.ai/api/v1/chat/completions", "test-secret", "paid/model", nil, true); err == nil || called != 1 {
		t.Fatal("paid fallback reached network")
	}
}

func TestAIProviderErrorsDoNotExposeUpstreamSecrets(t *testing.T) {
	client := &http.Client{Transport: aiRoundTrip(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 429, Body: io.NopCloser(strings.NewReader(`{"error":"test-secret and private prompt"}`)), Header: http.Header{}}, nil
	})}
	_, err := aiComplete(context.Background(), client, "https://api.groq.com/openai/v1/chat/completions", "test-secret", "openai/gpt-oss-120b", nil, true)
	var remote aiRemoteError
	if !errors.As(err, &remote) || remote.Status != 429 {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	aiProviderFailure(w, httptest.NewRequest("POST", "/", nil), err)
	if w.Code != 429 || strings.Contains(w.Body.String(), "test-secret") || strings.Contains(w.Body.String(), "private prompt") {
		t.Fatal("provider failure leaks upstream body", w.Code, w.Body.String())
	}
}
