package server

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"github.com/google/uuid"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestEmberStreamPublicContentOnly(t *testing.T) {
	raw := "data: {\"choices\":[{\"delta\":{\"reasoning\":\"private reasoning\",\"content\":\"Ember \"}}]}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"đây\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n"
	var public strings.Builder
	turn, err := emberReadDelta(strings.NewReader(raw), func(s string) { public.WriteString(s) })
	if err != nil || public.String() != "Ember đây" || turn.Content != public.String() {
		t.Fatalf("unexpected answer: %q %v", public.String(), err)
	}
	if strings.Contains(public.String(), "private") {
		t.Fatal("reasoning leaked")
	}
}
func TestEmberStreamToolFragmentsAndTruncation(t *testing.T) {
	raw := "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"tool1\",\"function\":{\"name\":\"campaigns\",\"arguments\":\"{\"}}]}}]}\n\ndata: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"function\":{\"arguments\":\"}\"}}]},\"finish_reason\":\"tool_calls\"}]}\n"
	turn, err := emberReadDelta(strings.NewReader(raw), func(string) { t.Fatal("tool arguments emitted as answer") })
	if err != nil || len(turn.Calls) != 1 || turn.Calls[0].Function.Arguments != "{}" || turn.Calls[0].ID != "tool1" {
		t.Fatalf("tool fragments lost: %#v %v", turn, err)
	}
	if _, err = emberReadDelta(strings.NewReader("data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n"), func(string) {}); err == nil {
		t.Fatal("accepted truncated stream")
	}
}
func TestEmberModelsRotateAcrossConcurrentQuestions(t *testing.T) {
	tenant := uuid.NewString()
	counts := map[string]int{}
	var lock sync.Mutex
	var workers sync.WaitGroup
	for i := 0; i < 120; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			model := emberNextModel(tenant)
			lock.Lock()
			counts[model]++
			lock.Unlock()
		}()
	}
	workers.Wait()
	for _, model := range emberGroqModels {
		if counts[model.ID] != 40 {
			t.Fatalf("uneven rotation: %#v", counts)
		}
	}
	other := uuid.NewString()
	if got := emberNextModel(other); got != emberGroqModels[0].ID {
		t.Fatal("tenant rotation not isolated")
	}
}
func TestEmberClientCannotChooseModel(t *testing.T) {
	for _, model := range []string{"openai/gpt-oss-20b", "openrouter:paid/model", "invented:free"} {
		request := httptest.NewRequest("POST", "/ai/chat", strings.NewReader(`{"message":"Chào Ember","model":"`+model+`"}`))
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		(&Server{}).chatAI(response, request)
		if response.Code != 400 {
			t.Fatal("client override accepted", model, response.Code)
		}
	}
}

func TestEmberVoicePinnedTLSProxyAndPrivateCredential(t *testing.T) {
	s := aiTestStore(t)
	s.cfg.ArtifactDir = filepath.Join(t.TempDir(), "artifacts")
	token := strings.Repeat("voice-private-test", 3)
	calls := 0
	remote := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("missing private authentication")
			w.WriteHeader(401)
			return
		}
		if r.URL.Path == "/healthz" {
			w.Write([]byte(`{"ok":true}`))
			return
		}
		calls++
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		if body["voice"] != "gentle" {
			t.Error("voice selection lost")
		}
		w.Header().Set("Content-Type", "audio/wav")
		w.Write([]byte("RIFFtest-WAVE"))
	}))
	defer remote.Close()
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: remote.Certificate().Raw})
	ca := filepath.Join(t.TempDir(), "voice.crt")
	if err := os.WriteFile(ca, cert, 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.ConnectEmberVoice(context.Background(), remote.URL, ca, token); err != nil {
		t.Fatal(err)
	}
	raw, err := s.lite.TenantSetting(context.Background(), uuid.Nil, emberVoiceSetting)
	if err != nil || strings.Contains(raw, token) {
		t.Fatal("plain voice credential stored", err)
	}
	tenant, member := uuid.New(), uuid.New()
	cfg := aiDefaults()
	cfg.Enabled = true
	saved, _ := json.Marshal(cfg)
	s.lite.SaveTenantSetting(context.Background(), tenant, aiSettingKey, string(saved))
	r := aiTestRequest(tenant, member, "/ai/speech")
	r.Method = "POST"
	r.Header.Set("Content-Type", "application/json")
	r.Body = io.NopCloser(strings.NewReader(`{"text":"Ember đây","voice":"gentle"}`))
	w := httptest.NewRecorder()
	s.speakEmber(w, r)
	if w.Code != 200 || w.Body.String() != "RIFFtest-WAVE" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(w.Code, w.Body.String())
	}
	view := httptest.NewRecorder()
	s.getEmberVoices(view, aiTestRequest(tenant, member, "/ai/voices"))
	if strings.Contains(view.Body.String(), token) || strings.Contains(view.Body.String(), remote.URL) {
		t.Fatal("private service configuration leaked")
	}
	r = aiTestRequest(tenant, member, "/ai/speech")
	r.Method = "POST"
	r.Header.Set("Content-Type", "application/json")
	r.Body = io.NopCloser(strings.NewReader(`{"text":"hello","voice":"unlisted"}`))
	w = httptest.NewRecorder()
	s.speakEmber(w, r)
	if w.Code != 400 || calls != 1 {
		t.Fatal("invalid voice reached remote", w.Code, calls)
	}
	if err := s.ConnectEmberVoice(context.Background(), "http://127.0.0.1:1234", ca, token); err == nil {
		t.Fatal("accepted plaintext voice transport")
	}
}

func TestEmberAutomaticFallbackTriesRemainingModels(t *testing.T) {
	original := aiClient
	defer func() { aiClient = original }()
	seen := []string{}
	aiClient = &http.Client{Transport: aiRoundTrip(func(r *http.Request) (*http.Response, error) {
		var payload struct {
			Model string `json:"model"`
		}
		json.NewDecoder(r.Body).Decode(&payload)
		seen = append(seen, payload.Model)
		status, body := 429, `{"error":"quota"}`
		if len(seen) == 3 {
			status = 200
			body = `{"choices":[{"message":{"role":"assistant","content":"Ember đây"}}]}`
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
	})}
	cfg := aiDefaults()
	cfg.Model = emberGroqModels[0].ID
	answer, err := (&Server{}).aiGenerate(context.Background(), cfg, "test", nil, false)
	if err != nil || answer.Content != "Ember đây" || len(seen) != 3 {
		t.Fatal(seen, answer, err)
	}
	unique := map[string]bool{}
	for _, model := range seen {
		if unique[model] || !emberGroqAllowed(model) {
			t.Fatal("duplicate or unlisted fallback", seen)
		}
		unique[model] = true
	}
}
func TestEmberDoesNotSwitchModelsAfterPublicDelta(t *testing.T) {
	original := aiClient
	defer func() { aiClient = original }()
	calls := 0
	aiClient = &http.Client{Transport: aiRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("data: {\"choices\":[{\"delta\":{\"content\":\"Xin chào\"}}]}\n")), Header: http.Header{}}, nil
	})}
	cfg := aiDefaults()
	_, err := (&Server{}).aiGenerateStream(context.Background(), cfg, "test", nil, false, func(string) {})
	if err == nil || calls != 1 {
		t.Fatal("mixed models in partial answer", calls, err)
	}
}

func TestEmberTranscriptionUncertainAudioNeedsReview(t *testing.T) {
	var clean aiTranscription
	json.Unmarshal([]byte(`{"text":"Chiến dịch VPBank","segments":[{"no_speech_prob":0.01,"avg_logprob":-0.2,"compression_ratio":1.2}]}`), &clean)
	text, review := aiTranscriptionQuality(clean)
	if text != "Chiến dịch VPBank" || review {
		t.Fatal(text, review)
	}
	var noisy aiTranscription
	json.Unmarshal([]byte(`{"text":"Chiến dịch VB","segments":[{"no_speech_prob":0.55,"avg_logprob":-1.4,"compression_ratio":1.2}]}`), &noisy)
	text, review = aiTranscriptionQuality(noisy)
	if text != "Chiến dịch VB" || !review {
		t.Fatal("uncertain words silently corrected or submitted", text, review)
	}
	var silence aiTranscription
	json.Unmarshal([]byte(`{"text":"Cảm ơn đã theo dõi","segments":[{"no_speech_prob":0.97,"avg_logprob":-2.1}]}`), &silence)
	if text, review = aiTranscriptionQuality(silence); text != "" || !review {
		t.Fatal("silence hallucination accepted", text, review)
	}
}
func TestEmberConversationKeepsRecentTurnsWithinBudget(t *testing.T) {
	history := []aiMessageView{}
	for i := 0; i < 12; i++ {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		history = append(history, aiMessageView{Role: role, Content: strings.Repeat("x", 500)})
	}
	history[10].Content = "Tôi hỏi VPBank"
	history[11].Content = "Anh/chị muốn biết điều kiện nào?"
	got := aiContextHistory(history, 3000)
	size := 0
	for _, m := range got {
		size += len([]rune(m.Content))
	}
	if size > 3000 || len(got) < 4 || got[len(got)-2].Content != "Tôi hỏi VPBank" {
		t.Fatal("lost recent context or exceeded budget", len(got), size)
	}
}
func TestEmberKnowledgeFindsShortCampaignAlias(t *testing.T) {
	raw := "Quy tắc chung: dùng chính sách thật.\n" + strings.Repeat("Thông tin chung cho Publisher. ", 220) + "\nHỎI ĐÁP VPBANK: kiểm tra bước hoàn tất trên trang offer."
	found := aiRelevantKnowledge(raw, "VP cần làm sao?")
	if !strings.Contains(found, "HỎI ĐÁP VPBANK") {
		t.Fatal("lost knowledge for spoken short campaign name")
	}
}

func TestEmberUnlimitedDailyUseKeepsUsageStats(t *testing.T) {
	s := aiTestStore(t)
	tenant, member := uuid.New(), uuid.New()
	cfg := aiDefaults()
	for i := 0; i < 350; i++ {
		ok, err := s.lite.reserveAI(context.Background(), tenant, member, cfg)
		if err != nil || !ok {
			t.Fatal("daily cap still active", i, err)
		}
	}
	var used int
	if err := s.lite.db.QueryRow(`SELECT sum(used) FROM ai_usage WHERE tenant_id=?`, tenant.String()).Scan(&used); err != nil || used != 350 {
		t.Fatal(used, err)
	}
	raw := `{"enabled":true,"user_limit":1,"day_limit":1}`
	s.lite.SaveTenantSetting(context.Background(), tenant, aiSettingKey, raw)
	loaded, err := s.aiConfig(context.Background(), tenant)
	if err != nil || loaded.UserLimit != 0 || loaded.DayLimit != 0 {
		t.Fatal("legacy caps not disabled", err)
	}
}
func TestEmberStudioConnectionSealsTokenAndProxies(t *testing.T) {
	s := aiTestStore(t)
	s.cfg.ArtifactDir = filepath.Join(t.TempDir(), "artifacts")
	token := strings.Repeat("studio-secret-", 4)
	remote := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("missing private Studio auth")
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/internal/routing" {
			w.Write([]byte(`{"models":["openai/gpt-oss-20b"],"local_enabled":true}`))
			return
		}
		if r.URL.Path != "/v1/chat/completions" {
			t.Error("unexpected proxy path", r.URL.Path)
		}
		w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"Ember từ Studio"}}]}`))
	}))
	defer remote.Close()
	original := emberStudioHTTP
	emberStudioHTTP = remote.Client()
	defer func() { emberStudioHTTP = original }()
	if err := s.ConnectEmberStudio(context.Background(), remote.URL, token); err != nil {
		t.Fatal(err)
	}
	raw, _ := s.lite.TenantSetting(context.Background(), uuid.Nil, emberStudioSetting)
	if strings.Contains(raw, token) {
		t.Fatal("plain bridge token in SQLite")
	}
	connected, secret, ok := s.emberStudio(context.Background())
	if !ok || secret != token {
		t.Fatal("cannot read sealed bridge")
	}
	cfg := aiDefaults()
	cfg.StudioEndpoint = connected.Endpoint
	cfg.StudioToken = secret
	answer, err := s.aiGenerate(context.Background(), cfg, "", nil, false)
	if err != nil || answer.Content != "Ember từ Studio" {
		t.Fatal(answer, err)
	}
	view, _ := json.Marshal(s.aiSettingsView(context.Background(), cfg))
	if strings.Contains(string(view), token) || !strings.Contains(string(view), remote.URL) {
		t.Fatal("incorrect management view")
	}
	if err := s.ConnectEmberStudio(context.Background(), "http://127.0.0.1", token); err == nil {
		t.Fatal("accepted plaintext Studio")
	}
}
