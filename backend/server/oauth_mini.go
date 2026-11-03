package server

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Google / Microsoft sign-in for the Zalo Mini App (owner, 2026-10-24: "Miniapp thì login k có ms và gg?"). Google
// refuses to sign in inside an app's web view, so the mini app opens /auth/oauth/{provider}/start?mini=<code> in the
// phone's browser with a random code of its own; when the provider sends the person back, the callback leaves the
// new session (or why it failed) under that code and shows "go back to Zalo". The mini app asks for it with
// GET /auth/oauth/mini/{code} until it is there; it can be taken once, within 10 minutes.

type miniResult struct {
	Token string `json:"token,omitempty"`
	Error string `json:"error,omitempty"`
	at    time.Time
}

type miniStore struct {
	mu   sync.Mutex
	rows map[string]miniResult
}

var miniHandoff = &miniStore{rows: map[string]miniResult{}}

func (m *miniStore) put(code string, r miniResult) {
	if hubRedis != nil { // kept in Redis when it runs (cache_redis.go), so an API restart does not lose it
		if raw, err := json.Marshal(r); err == nil {
			hubRedis.Set("hub:mini:"+code, raw, 10*time.Minute)
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	for k, v := range m.rows {
		if now.Sub(v.at) > 10*time.Minute {
			delete(m.rows, k)
		}
	}
	r.at = now
	m.rows[code] = r
}

func (m *miniStore) take(code string) (miniResult, bool) {
	if raw, ok := hubRedis.Take("hub:mini:" + code); ok {
		var r miniResult
		if json.Unmarshal(raw, &r) == nil {
			m.mu.Lock()
			delete(m.rows, code)
			m.mu.Unlock()
			return r, true
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.rows[code]
	if !ok || time.Since(r.at) > 10*time.Minute {
		return miniResult{}, false
	}
	delete(m.rows, code)
	return r, true
}

// miniCodeOK: 32–128 URL-safe characters, so a code cannot be guessed.
func miniCodeOK(code string) bool {
	if len(code) < 32 || len(code) > 128 {
		return false
	}
	for _, c := range code {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// GET /api/v1/auth/oauth/mini/{code} — {token} or {error} once the browser sign-in finished; 404 while waiting.
func (s *Server) oauthMiniResult(w http.ResponseWriter, r *http.Request) {
	code := chi.URLParam(r, "code")
	if !miniCodeOK(code) {
		platformhttp.WriteError(w, r, http.StatusBadRequest, "bad_code", "bad code")
		return
	}
	res, ok := miniHandoff.take(code)
	if !ok {
		platformhttp.WriteError(w, r, http.StatusNotFound, "pending", "not yet")
		return
	}
	platformhttp.WriteData(w, http.StatusOK, res)
}

// writeMiniDone: the page the phone's browser shows after a mini-app sign-in.
func writeMiniDone(w http.ResponseWriter, ok bool) {
	title, body := "Đăng nhập xong", "Quay lại Zalo, 3RDVN HUB sẽ tự vào tài khoản của bạn."
	if !ok {
		title, body = "Chưa đăng nhập được", "Tài khoản Google / Microsoft này chưa gắn với thành viên 3RDVN HUB. Quay lại Zalo để đăng nhập bằng email, hoặc nhắn hỗ trợ."
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(`<!doctype html><html lang="vi"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>` + title + `</title>
<style>body{margin:0;min-height:100vh;display:grid;place-items:center;background:#07060f;color:#f5f3ff;font:16px/1.5 system-ui,-apple-system,sans-serif}main{max-width:340px;padding:28px;text-align:center}h1{font-size:22px;margin:0 0 8px}p{color:#c9c6e0;margin:0}</style></head>
<body><main><h1>` + title + `</h1><p>` + body + `</p></main></body></html>`))
}
