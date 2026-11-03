package server

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	"github.com/google/uuid"
)

// AI configuration and conversations are content in SQLite. Every read of money or events still goes through
// the existing, permission-checked Postgres reports. No model is given database credentials or write tools.
const aiSettingKey = "ai_assistant_v1"

type aiConfig struct {
	Enabled        bool   `json:"enabled"`
	Model          string `json:"model"`
	SealedKey      string `json:"sealed_key,omitempty"`
	KeyTail        string `json:"key_tail,omitempty"`
	RouterKey      string `json:"router_key,omitempty"`
	RouterTail     string `json:"router_tail,omitempty"`
	Knowledge      string `json:"knowledge"`
	UserLimit      int    `json:"user_limit"`
	DayLimit       int    `json:"day_limit"`
	StudioEndpoint string `json:"-"`
	StudioToken    string `json:"-"`
}

func aiDefaults() aiConfig {
	return aiConfig{Model: "openai/gpt-oss-120b"}
}

func (l *liteDB) ensureAI(ctx context.Context) error {
	_, err := l.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS ai_thread (
 id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL, member_id TEXT NOT NULL, access_key TEXT NOT NULL,
 title TEXT NOT NULL, mode TEXT NOT NULL, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS ai_thread_owner ON ai_thread(tenant_id, member_id, updated_at);
CREATE TABLE IF NOT EXISTS ai_message (
 id INTEGER PRIMARY KEY AUTOINCREMENT, thread_id TEXT NOT NULL, role TEXT NOT NULL,
 content TEXT NOT NULL, sources TEXT NOT NULL DEFAULT '[]', created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS ai_message_thread ON ai_message(thread_id,id);
CREATE TABLE IF NOT EXISTS ai_persona_pref (
 tenant_id TEXT NOT NULL, member_id TEXT NOT NULL, user_id TEXT NOT NULL, address_mode TEXT NOT NULL DEFAULT 'auto',
 PRIMARY KEY(tenant_id,member_id)
);
CREATE TABLE IF NOT EXISTS ai_usage (
 tenant_id TEXT NOT NULL, member_id TEXT NOT NULL, day TEXT NOT NULL, used INTEGER NOT NULL,
 PRIMARY KEY(tenant_id,member_id,day)
);`)
	return err
}

func (s *Server) aiConfig(ctx context.Context, tenant uuid.UUID) (aiConfig, error) {
	cfg := aiDefaults()
	raw, err := s.lite.TenantSetting(ctx, tenant, aiSettingKey)
	if err != nil {
		return cfg, err
	}
	if raw != "" {
		err = json.Unmarshal([]byte(raw), &cfg)
	}
	cfg.UserLimit = 0
	cfg.DayLimit = 0 // Owner: no daily HUB allowance, including previously saved configurations.
	return cfg, err
}

func (s *Server) aiKey(cfg aiConfig) (string, error) {
	b, err := base64.StdEncoding.DecodeString(cfg.SealedKey)
	if err != nil || len(b) == 0 {
		return "", errors.New("missing AI key")
	}
	b, err = s.openSecret(b)
	return string(b), err
}

func aiNow() time.Time {
	loc, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	if err != nil {
		loc = time.FixedZone("ICT", 7*3600)
	}
	return time.Now().In(loc)
}

func aiOwner(r *http.Request) (uuid.UUID, uuid.UUID) {
	t, _ := platformhttp.TenantID(r.Context())
	m, _ := platformhttp.TenantUserID(r.Context())
	return t, m
}

// Conversation context is invalidated when permissions or data scope change, rather than replaying a former
// admin's reports to an account that has since become a Publisher.
func (s *Server) aiLegacyAccess(r *http.Request) string {
	p := map[string]bool{}
	for _, k := range []string{"campaigns.read", "conversions.read", "clicks.read", "leads.read", "wallet.withdraw", "payments.manage", "settings.manage"} {
		p[k] = s.can(r, k)
	}
	b, _ := json.Marshal(struct {
		Scope       dataScope
		Permissions map[string]bool
	}{s.dataScope(r), p})
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// Version the action grants without discarding conversations created before Ember gained actions.
func (s *Server) aiAccess(r *http.Request) string {
	raw, _ := json.Marshal(map[string]any{"base": s.aiLegacyAccess(r), "reports": s.can(r, "reports.read"), "tracking": s.can(r, "tracking.manage")})
	sum := sha256.Sum256(raw)
	return "actions-v1:" + hex.EncodeToString(sum[:])
}
func (s *Server) aiMigrateAccess(r *http.Request) {
	tenant, member := aiOwner(r)
	// A legacy conversation contains only the original read-only tools. Only its same owner/scope may upgrade it.
	_, _ = s.lite.db.ExecContext(r.Context(), `UPDATE ai_thread SET access_key=? WHERE tenant_id=? AND member_id=? AND access_key=?`, s.aiAccess(r), tenant.String(), member.String(), s.aiLegacyAccess(r))
}

func aiConfigView(c aiConfig) map[string]any {
	return map[string]any{"enabled": c.Enabled, "configured": c.SealedKey != "", "provider": "groq", "model": c.Model,
		"key_tail": c.KeyTail, "fallback_configured": c.RouterKey != "", "fallback_tail": c.RouterTail, "knowledge": c.Knowledge, "user_limit": c.UserLimit, "day_limit": c.DayLimit, "unlimited": true}
}

func (s *Server) getAISettings(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") || !s.tenantWide(w, r) {
		if !s.can(r, "settings.manage") {
			platformhttp.WriteError(w, r, 403, "forbidden", "Không có quyền cấu hình AI")
		}
		return
	}
	cfg, err := s.aiConfig(r.Context(), s.tenantOf(r))
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	platformhttp.WriteData(w, 200, s.aiSettingsView(r.Context(), cfg))
}

func (s *Server) putAISettings(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") || !s.tenantWide(w, r) {
		if !s.can(r, "settings.manage") {
			platformhttp.WriteError(w, r, 403, "forbidden", "Không có quyền cấu hình AI")
		}
		return
	}
	var in struct {
		Enabled        bool   `json:"enabled"`
		Model          string `json:"model"`
		APIKey         string `json:"api_key"`
		ClearKey       bool   `json:"clear_key"`
		RouterAPIKey   string `json:"fallback_api_key"`
		ClearRouterKey bool   `json:"clear_fallback_key"`
		Knowledge      string `json:"knowledge"`
		UserLimit      int    `json:"user_limit"`
		DayLimit       int    `json:"day_limit"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 40<<10)
	if platformhttp.Decode(r, &in) != nil {
		badRequest(w, r, "Cấu hình không hợp lệ")
		return
	}
	if !emberGroqAllowed(in.Model) {
		badRequest(w, r, "Chọn AI được hỗ trợ")
		return
	}
	if utf8.RuneCountInString(in.Knowledge) > 10000 {
		badRequest(w, r, "Hạn mức hoặc kiến thức bổ sung vượt giới hạn")
		return
	}
	tenant := s.tenantOf(r)
	cfg, err := s.aiConfig(r.Context(), tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if in.ClearKey {
		cfg.SealedKey = ""
		cfg.KeyTail = ""
	}
	key := strings.TrimSpace(in.APIKey)
	if key != "" {
		if len(key) < 20 || len(key) > 512 || strings.ContainsAny(key, "\r\n\t ") {
			badRequest(w, r, "API key không hợp lệ")
			return
		}
		blob, e := s.sealSecret([]byte(key))
		if e != nil {
			writeInternal(w, r, e)
			return
		}
		cfg.SealedKey = base64.StdEncoding.EncodeToString(blob)
		cfg.KeyTail = key[len(key)-4:]
	}
	if in.ClearRouterKey {
		cfg.RouterKey = ""
		cfg.RouterTail = ""
	}
	if key := strings.TrimSpace(in.RouterAPIKey); key != "" {
		if len(key) < 20 || len(key) > 512 || strings.ContainsAny(key, "\r\n\t ") {
			badRequest(w, r, "OpenRouter API key không hợp lệ")
			return
		}
		blob, e := s.sealSecret([]byte(key))
		if e != nil {
			writeInternal(w, r, e)
			return
		}
		cfg.RouterKey = base64.StdEncoding.EncodeToString(blob)
		cfg.RouterTail = key[len(key)-4:]
	}
	_, _, studioReady := s.emberStudio(r.Context())
	if in.Enabled && cfg.SealedKey == "" && !studioReady {
		badRequest(w, r, "Nhập API key Groq trước khi bật AI")
		return
	}
	cfg.Enabled = in.Enabled
	cfg.Model = in.Model
	cfg.Knowledge = strings.TrimSpace(in.Knowledge)
	cfg.UserLimit = 0
	cfg.DayLimit = 0
	b, _ := json.Marshal(cfg)
	if err := s.lite.SaveTenantSetting(r.Context(), tenant, aiSettingKey, string(b)); err != nil {
		writeInternal(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	platformhttp.WriteData(w, 200, s.aiSettingsView(r.Context(), cfg))
}

func (s *Server) aiReady(w http.ResponseWriter, r *http.Request) (aiConfig, string, bool) {
	cfg, err := s.aiConfig(r.Context(), s.tenantOf(r))
	if err != nil {
		writeInternal(w, r, err)
		return cfg, "", false
	}
	if !cfg.Enabled {
		platformhttp.WriteError(w, r, 503, "ai_disabled", "Trợ lý AI chưa được bật. Liên hệ quản trị viên để kết nối.")
		return cfg, "", false
	}
	if studio, token, ok := s.emberStudio(r.Context()); ok {
		cfg.StudioEndpoint = studio.Endpoint
		cfg.StudioToken = token
		return cfg, "", true
	}
	key, err := s.aiKey(cfg)
	if err != nil {
		platformhttp.WriteError(w, r, 503, "ai_not_configured", "Kết nối AI chưa sẵn sàng. Quản trị viên cần kiểm tra API key.")
		return cfg, "", false
	}
	return cfg, key, true
}

// SQLite reserves both limits in one transaction so simultaneous members cannot race a shared allowance.
func (l *liteDB) reserveAI(ctx context.Context, tenant, member uuid.UUID, c aiConfig) (bool, error) {
	if err := l.ensureAI(ctx); err != nil {
		return false, err
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	day := aiNow().Format("2006-01-02")
	res, err := tx.ExecContext(ctx, `INSERT INTO ai_usage(tenant_id,member_id,day,used) VALUES(?,?,?,1)
ON CONFLICT(tenant_id,member_id,day) DO UPDATE SET used=used+1 WHERE ? <= 0 OR used < ?`, tenant.String(), member.String(), day, c.UserLimit, c.UserLimit)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil || n == 0 {
		return false, err
	}
	var total int
	if err = tx.QueryRowContext(ctx, `SELECT coalesce(sum(used),0) FROM ai_usage WHERE tenant_id=? AND day=?`, tenant.String(), day).Scan(&total); err != nil {
		return false, err
	}
	if c.DayLimit > 0 && total > c.DayLimit {
		return false, nil
	}
	return true, tx.Commit()
}

func (s *Server) getAIStatus(w http.ResponseWriter, r *http.Request) {
	tenant, member := aiOwner(r)
	cfg, err := s.aiConfig(r.Context(), tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if err = s.lite.ensureAI(r.Context()); err != nil {
		writeInternal(w, r, err)
		return
	}
	var used int
	err = s.lite.db.QueryRowContext(r.Context(), `SELECT coalesce(sum(used),0) FROM ai_usage WHERE tenant_id=? AND member_id=? AND day=?`, tenant.String(), member.String(), aiNow().Format("2006-01-02")).Scan(&used)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	view := map[string]any{"enabled": cfg.Enabled, "configured": cfg.SealedKey != "", "used": used, "limit": 0, "unlimited": true, "can_configure": s.can(r, "settings.manage") && s.dataScope(r).All, "persona": s.aiPersona(r)}
	if studio, _, ok := s.emberStudio(r.Context()); ok {
		view["configured"] = true
		view["studio_connected"] = true
		if view["can_configure"] == true {
			view["management_url"] = studio.Endpoint
		}
	}
	platformhttp.WriteData(w, 200, view)
}

var aiBusy sync.Map

// Bound the memory and upstream connections used by this feature on the shared application VPS.
var aiSlots = make(chan struct{}, 4)

func aiAcquire(w http.ResponseWriter, r *http.Request) (func(), bool) {
	select {
	case aiSlots <- struct{}{}:
		return func() { <-aiSlots }, true
	default:
		platformhttp.WriteError(w, r, http.StatusTooManyRequests, "ai_busy", "Trợ lý đang bận. Bạn thử lại sau một chút nhé.")
		return nil, false
	}
}

func (s *Server) aiReserve(w http.ResponseWriter, r *http.Request, c aiConfig) bool {
	t, m := aiOwner(r)
	ok, err := s.lite.reserveAI(r.Context(), t, m, c)
	if err != nil {
		writeInternal(w, r, err)
		return false
	}
	if !ok {
		platformhttp.WriteError(w, r, 429, "ai_quota", "Đã dùng hết hạn mức AI hôm nay. Bạn có thể tiếp tục vào ngày mai.")
		return false
	}
	return true
}
