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

// writeMiniDone: the page the phone's browser shows after a mini-app sign-in. It must say plainly how to get back
// (owner, 2026-12-01, screenshot of the bare "Đăng nhập xong" page: "Là sao nữa đây"): the brand, a clear sign of
// success or failure, and where to tap — iPhone shows "◀ Zalo" at the top left, Android uses its back button.
func writeMiniDone(w http.ResponseWriter, ok bool) {
	title := "Đăng nhập thành công"
	lead := "Bạn đã đăng nhập bằng Google / Microsoft. Giờ chỉ cần quay lại Zalo, 3RDHub sẽ tự vào tài khoản của bạn."
	icon := `<svg viewBox="0 0 24 24" width="30" height="30" aria-hidden="true"><path d="M5 12.5l4.2 4.2L19 7" fill="none" stroke="currentColor" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round"/></svg>`
	tone := "#22c55e"
	if !ok {
		title = "Chưa đăng nhập được"
		lead = "Tài khoản Google / Microsoft này chưa gắn với thành viên 3RDHub. Quay lại Zalo để đăng nhập bằng email, hoặc nhắn bộ phận hỗ trợ."
		icon = `<svg viewBox="0 0 24 24" width="30" height="30" aria-hidden="true"><path d="M12 7.5v6M12 17h.01" fill="none" stroke="currentColor" stroke-width="2.6" stroke-linecap="round"/></svg>`
		tone = "#f59e0b"
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(`<!doctype html><html lang="vi"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1,viewport-fit=cover"><meta name="theme-color" content="#0b1026"><title>` + title + ` · 3RDHub Vietnam</title>
<style>
*{box-sizing:border-box}
body{margin:0;min-height:100vh;display:grid;place-items:center;padding:24px 16px;background:radial-gradient(120% 80% at 50% 0%,#18224a 0%,#0b1026 55%,#070a18 100%);color:#f4f6ff;font:16px/1.55 system-ui,-apple-system,"Segoe UI",Roboto,sans-serif}
main{width:100%;max-width:380px;padding:28px 22px 24px;border:1px solid rgba(255,255,255,.09);border-radius:22px;background:rgba(255,255,255,.04);box-shadow:0 20px 60px rgba(0,0,0,.35);text-align:center}
.brand{font-weight:900;letter-spacing:.2px;font-size:17px;margin-bottom:22px}.brand b{color:#ff8a1f}
.mark{display:grid;place-items:center;width:62px;height:62px;margin:0 auto 16px;border-radius:50%;color:` + tone + `;background:color-mix(in srgb,` + tone + ` 16%,transparent);border:1px solid color-mix(in srgb,` + tone + ` 45%,transparent)}
h1{font-size:22px;line-height:1.3;margin:0 0 8px}
p{color:#c8cde6;margin:0}
.how{margin-top:20px;padding:14px 14px 12px;border-radius:14px;background:rgba(255,255,255,.05);text-align:left;font-size:14.5px;color:#dfe3f7}
.how strong{display:block;margin-bottom:6px;color:#fff;font-size:13px;letter-spacing:.3px;text-transform:uppercase;opacity:.75}
.how li{margin:4px 0}.how ul{margin:0;padding-left:18px}
.key{display:inline-block;padding:0 7px;border-radius:6px;background:rgba(255,255,255,.12);color:#fff;font-weight:700}
</style></head>
<body><main><div class="brand">3RDHub <b>Vietnam</b></div><div class="mark">` + icon + `</div><h1>` + title + `</h1><p>` + lead + `</p>
<div class="how"><strong>Cách quay lại Zalo</strong><ul><li>iPhone: bấm <span class="key">◀ Zalo</span> ở góc trên bên trái màn hình.</li><li>Android: bấm nút <span class="key">Quay lại</span> của điện thoại.</li></ul></div>
</main></body></html>`))
}
