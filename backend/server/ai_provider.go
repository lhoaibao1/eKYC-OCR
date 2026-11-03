package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

type aiCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}
type aiTurn struct {
	Role    string   `json:"role"`
	Content string   `json:"content"`
	Calls   []aiCall `json:"tool_calls,omitempty"`
	CallID  string   `json:"tool_call_id,omitempty"`
}
type aiRemoteError struct{ Status int }

func (e aiRemoteError) Error() string { return "AI provider unavailable" }

var aiClient = &http.Client{Timeout: 40 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func aiComplete(ctx context.Context, client *http.Client, endpoint, key, model string, messages []aiTurn, tools bool) (aiTurn, error) {
	return aiCompleteStream(ctx, client, endpoint, key, model, messages, tools, nil)
}

func aiCompleteStream(ctx context.Context, client *http.Client, endpoint, key, model string, messages []aiTurn, tools bool, emit func(string)) (aiTurn, error) {
	payload := map[string]any{"model": model, "messages": messages, "max_tokens": 2000, "temperature": 0.3}
	toolset := aiToolsForMessages(messages)
	if len(toolset) == 2 {
		payload["max_tokens"] = 1200
	}
	if tools {
		payload["tools"] = toolset
		payload["tool_choice"] = "auto"
	}
	if strings.HasPrefix(endpoint, "https://api.groq.com/") && strings.HasPrefix(model, "openai/gpt-oss-") {
		payload["reasoning_effort"] = "low"
	}
	if strings.HasPrefix(endpoint, "https://api.groq.com/") && model == "qwen/qwen3.8-27b" {
		payload["reasoning_effort"] = "none"
	}
	if strings.HasPrefix(endpoint, "https://openrouter.ai/") {
		// This router serves only free models. Never provide a paid models array or paid automatic route.
		if model != "openrouter/free" && !strings.HasSuffix(model, ":free") {
			return aiTurn{}, errors.New("paid fallback is not allowed")
		}
		payload["provider"] = map[string]any{"require_parameters": true}
	}
	if emit != nil {
		payload["stream"] = true
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return aiTurn{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(b))
	if err != nil {
		return aiTurn{}, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return aiTurn{}, err
	}
	defer res.Body.Close()
	// Provider response bodies on failure can contain credentials or echoed prompts. Do not log or expose them.
	if res.StatusCode != 200 {
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
		return aiTurn{}, aiRemoteError{res.StatusCode}
	}
	if emit != nil {
		return emberReadDelta(res.Body, emit)
	}
	var data struct {
		Choices []struct {
			Message aiTurn `json:"message"`
		} `json:"choices"`
	}
	if err = json.NewDecoder(io.LimitReader(res.Body, 256<<10)).Decode(&data); err != nil {
		return aiTurn{}, errors.New("invalid AI response")
	}
	if len(data.Choices) != 1 {
		return aiTurn{}, errors.New("empty AI response")
	}
	out := aiNormalizeToolText(data.Choices[0].Message)
	out.Role = "assistant"
	if len(out.Calls) > 4 {
		return aiTurn{}, errors.New("too many AI tools")
	}
	return out, nil
}

func (s *Server) aiGenerate(ctx context.Context, c aiConfig, key string, messages []aiTurn, tools bool) (aiTurn, error) {
	return s.aiGenerateStream(ctx, c, key, messages, tools, nil)
}
func (s *Server) aiGenerateStream(ctx context.Context, c aiConfig, key string, messages []aiTurn, tools bool, emit func(string)) (aiTurn, error) {
	if c.StudioEndpoint != "" {
		return aiCompleteStream(ctx, emberStudioHTTP, c.StudioEndpoint+"/v1/chat/completions", c.StudioToken, c.Model, messages, tools, emit)
	}

	endpoint, model, credential := "https://api.groq.com/openai/v1/chat/completions", c.Model, key
	routerKey := ""
	if c.RouterKey != "" {
		if blob, e := base64.StdEncoding.DecodeString(c.RouterKey); e == nil {
			if b, e := s.openSecret(blob); e == nil {
				routerKey = string(b)
			}
		}
	}
	primaryRouter := strings.HasPrefix(model, "openrouter:")
	if primaryRouter {
		if routerKey == "" {
			return aiTurn{}, errors.New("missing OpenRouter key")
		}
		endpoint = "https://openrouter.ai/api/v1/chat/completions"
		model = strings.TrimPrefix(model, "openrouter:")
		credential = routerKey
	}
	emitted := false
	var callback func(string)
	if emit != nil {
		callback = func(text string) { emitted = true; emit(text) }
	}
	turn, err := aiCompleteStream(ctx, aiClient, endpoint, credential, model, messages, tools, callback)
	if err == nil || emitted || ctx.Err() != nil {
		return turn, err
	}
	var remote aiRemoteError
	if errors.As(err, &remote) && remote.Status != 429 && remote.Status != 408 && remote.Status != 404 && remote.Status < 500 {
		return turn, err
	}
	// Exhaust the remaining configured free models before giving up; never splice a second model into an answer already streaming.
	type candidate struct{ endpoint, key, model string }
	candidates := []candidate{}
	for _, alternative := range emberGroqModels {
		if !primaryRouter && alternative.ID == model {
			continue
		}
		candidates = append(candidates, candidate{"https://api.groq.com/openai/v1/chat/completions", key, alternative.ID})
	}
	if !primaryRouter && routerKey != "" {
		candidates = append(candidates, candidate{"https://openrouter.ai/api/v1/chat/completions", routerKey, "openrouter/free"})
	}
	for _, next := range candidates {
		turn, err = aiCompleteStream(ctx, aiClient, next.endpoint, next.key, next.model, messages, tools, callback)
		if err == nil || emitted || ctx.Err() != nil {
			return turn, err
		}
		if errors.As(err, &remote) && remote.Status != 429 && remote.Status != 408 && remote.Status != 404 && remote.Status < 500 {
			return turn, err
		}
	}
	return turn, err
}

func aiProviderFailure(w http.ResponseWriter, r *http.Request, err error) {
	var remote aiRemoteError
	if errors.As(err, &remote) && remote.Status == 429 {
		platformhttp.WriteError(w, r, 429, "ai_provider_quota", "Nhà cung cấp AI đang hết quota miễn phí. Hãy thử lại sau; hệ thống không chuyển sang model trả phí.")
		return
	}
	if errors.As(err, &remote) && (remote.Status == 401 || remote.Status == 403) {
		platformhttp.WriteError(w, r, 502, "ai_provider_auth", "Kết nối AI bị từ chối. Quản trị viên cần kiểm tra API key và quyền sử dụng model.")
		return
	}
	platformhttp.WriteError(w, r, 502, "ai_unavailable", "AI chưa trả lời được lúc này. Bạn thử lại sau nhé.")
}

func (s *Server) transcribeAI(w http.ResponseWriter, r *http.Request) {
	cfg, key, ok := s.aiReady(w, r)
	if !ok {
		return
	}
	release, ok := aiAcquire(w, r)
	if !ok {
		return
	}
	defer release()
	r.Body = http.MaxBytesReader(w, r.Body, 5<<20)
	if err := r.ParseMultipartForm(5 << 20); err != nil {
		badRequest(w, r, "Bản ghi âm vượt quá 5 MB hoặc không hợp lệ")
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	f, h, err := r.FormFile("audio")
	if err != nil {
		badRequest(w, r, "Thiếu bản ghi âm")
		return
	}
	defer f.Close()
	format := strings.ToLower(strings.Split(h.Header.Get("Content-Type"), ";")[0])
	ext := ""
	switch format {
	case "audio/webm", "video/webm":
		ext = "webm"
	case "audio/mp4", "video/mp4", "audio/x-m4a":
		ext = "m4a"
	case "audio/ogg":
		ext = "ogg"
	case "audio/wav", "audio/x-wav":
		ext = "wav"
	default:
		badRequest(w, r, "Định dạng ghi âm chưa được hỗ trợ")
		return
	}
	if !s.aiReserve(w, r, cfg) {
		return
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", "recording."+ext)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if _, err = io.Copy(part, io.LimitReader(f, 5<<20)); err != nil {
		badRequest(w, r, "Không đọc được ghi âm")
		return
	}
	_ = mw.WriteField("model", "whisper-large-v3")
	_ = mw.WriteField("language", "vi")
	_ = mw.WriteField("response_format", "verbose_json")
	_ = mw.WriteField("temperature", "0")
	terms := "Hội thoại tiếng Việt về affiliate: Ember, Publisher, traffic, lead, postback, hoa hồng, đối soát, AccessTrade, HyperLead, SFinance, VP, VPBank, vê pê, Shinhan, iOS, Android."
	if selected := strings.TrimSpace(r.FormValue("campaign_id")); selected != "" && s.can(r, "campaigns.read") {
		if rows, err := s.aiCampaigns(r, ""); err == nil {
			for _, row := range rows {
				if fmt.Sprint(row["id"]) == selected {
					terms += " Chiến dịch đang hỏi: " + aiText(fmt.Sprint(row["name"]), 100) + "."
					break
				}
			}
		}
	}
	_ = mw.WriteField("prompt", terms)
	_ = mw.Close()
	endpoint := "https://api.groq.com/openai/v1/audio/transcriptions"
	client := aiClient
	if cfg.StudioEndpoint != "" {
		endpoint = cfg.StudioEndpoint + "/v1/audio/transcriptions"
		key = cfg.StudioToken
		client = emberStudioHTTP
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, endpoint, &body)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	res, err := client.Do(req)
	if err != nil {
		aiProviderFailure(w, r, err)
		return
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		aiProviderFailure(w, r, aiRemoteError{res.StatusCode})
		return
	}
	var result aiTranscription
	if json.NewDecoder(io.LimitReader(res.Body, 32<<10)).Decode(&result) != nil {
		aiProviderFailure(w, r, errors.New("invalid transcription"))
		return
	}
	// Audio exists only in this request's memory; conversations save the recognized text, never the recording.
	w.Header().Set("Cache-Control", "no-store")
	text, uncertain := aiTranscriptionQuality(result)
	platformhttp.WriteData(w, 200, map[string]any{"text": text, "uncertain": uncertain})
}

// Low-confidence audio is shown for correction rather than silently becoming a different question.
type aiTranscription struct {
	Text     string `json:"text"`
	Segments []struct {
		NoSpeech    float64 `json:"no_speech_prob"`
		LogProb     float64 `json:"avg_logprob"`
		Compression float64 `json:"compression_ratio"`
	} `json:"segments"`
}

func aiTranscriptionQuality(result aiTranscription) (string, bool) {
	text := aiText(strings.TrimSpace(result.Text), 5000)
	uncertain := text == ""
	allSilent := len(result.Segments) > 0
	for _, segment := range result.Segments {
		if segment.NoSpeech < .8 {
			allSilent = false
		}
		if segment.NoSpeech > .5 || segment.LogProb < -1.05 || segment.Compression > 2.4 {
			uncertain = true
		}
	}
	if allSilent {
		return "", true
	}
	return text, uncertain
}
