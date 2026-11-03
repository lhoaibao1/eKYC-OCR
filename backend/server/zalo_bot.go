package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"

	"fmt"
	"io"
	"math/big"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Zalo Bot (owner, 2026-09-30) — the channel for notifications. The bot token is write-only through the API.
// A person links their Zalo to their account: the app gives a short code, they send it to the bot, the webhook
// ties that Zalo chat to them. zaloBotNotify then sends them messages.
//
// HTTP API (Telegram-style): https://bot-api.zapps.me/bot<TOKEN>/<method>; webhook calls carry the secret we set
// in the X-Bot-Api-Secret-Token header.

const zaloBotKey = "zalo_bot"

var zaloBotBase = "https://bot-api.zaloplatforms.com/bot" // docs.zaloplatforms.com/docs/BOT/call_api
var zaloBotClient = &http.Client{Timeout: 20 * time.Second}
var zaloBotPollClient = &http.Client{Timeout: 45 * time.Second}

type zaloBotConfig struct {
	Token   string `json:"token"`
	Secret  string `json:"secret"`   // webhook secret we generate
	BotLink string `json:"bot_link"` // optional link people open to reach the bot (from Zalo Bot Creator)
	Name    string `json:"name"`     // bot display name, from getMe
	Account string `json:"account"`  // bot account name, from getMe
	Hooked  bool   `json:"hooked"`   // webhook registered
}

func (s *Server) zaloBotConfig(ctx context.Context) zaloBotConfig {
	var c zaloBotConfig
	if raw, _ := s.lite.TenantSetting(ctx, uuid.Nil, zaloBotKey); raw != "" {
		_ = json.Unmarshal([]byte(raw), &c)
	}
	return c
}

func (s *Server) saveZaloBot(ctx context.Context, c zaloBotConfig) error {
	raw, _ := json.Marshal(c)
	return s.lite.SaveTenantSetting(ctx, uuid.Nil, zaloBotKey, string(raw))
}

// zaloBotCall calls one bot method and decodes "result" into out (when out is not nil).
func zaloBotCall(ctx context.Context, token, method string, body any, out any) error {
	raw, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, zaloBotBase+token+"/"+method, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("content-type", "application/json")
	res, err := zaloBotClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	var env struct {
		OK          bool            `json:"ok"`
		Result      json.RawMessage `json:"result"`
		Description string          `json:"description"`
		ErrorCode   int             `json:"error_code"`
	}
	if err := json.Unmarshal(data, &env); err != nil {
		return fmt.Errorf("zalo bot %s: http %d", method, res.StatusCode)
	}
	if !env.OK {
		if env.Description == "" {
			env.Description = fmt.Sprintf("error %d", env.ErrorCode)
		}
		return fmt.Errorf("zalo bot %s: %s", method, env.Description)
	}
	if out != nil && len(env.Result) > 0 {
		return json.Unmarshal(env.Result, out)
	}
	return nil
}

func zaloBotSend(ctx context.Context, token, chatID, text string) error {
	return zaloBotSendMode(ctx, token, chatID, text, "")
}

// zaloBotSendMode sends text; mode "markdown" lets **bold** / _italic_ render (sendMessage parse_mode).
func zaloBotSendMode(ctx context.Context, token, chatID, text, mode string) error {
	if r := []rune(text); len(r) > 2000 {
		text = string(r[:2000])
	}
	body := map[string]string{"chat_id": chatID, "text": text}
	if mode != "" {
		body["parse_mode"] = mode
	}
	return zaloBotCall(ctx, token, "sendMessage", body, nil)
}

// ---- storage ----

var zaloBotReady sync.Map

func (l *liteDB) ensureZaloBot(ctx context.Context) error {
	if _, ok := zaloBotReady.Load(l.db); ok {
		return nil
	}
	_, err := l.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS zalo_bot_link (user_id TEXT PRIMARY KEY, chat_id TEXT NOT NULL, zalo_name TEXT NOT NULL DEFAULT '', linked_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS zalo_bot_code (code TEXT PRIMARY KEY, user_id TEXT NOT NULL, expires_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS zalo_bot_pending (chat_id TEXT PRIMARY KEY, user_id TEXT NOT NULL, id_tail TEXT NOT NULL, tries INTEGER NOT NULL DEFAULT 0, expires_at INTEGER NOT NULL);`)
	if err == nil {
		zaloBotReady.Store(l.db, struct{}{})
	}
	return err
}

// zaloBotNotify sends a message to a person who linked their Zalo. It reports whether it was sent.
// Use it for notifications (orders, payouts, approvals…); failures are logged, never fatal.
func (s *Server) zaloBotNotify(ctx context.Context, user uuid.UUID, text string) bool {
	return s.zaloBotDeliver(ctx, user, text, "")
}

func (s *Server) zaloBotNotifyMarkdown(ctx context.Context, user uuid.UUID, text string) bool {
	return s.zaloBotDeliver(ctx, user, text, "markdown")
}

func (s *Server) zaloBotDeliver(ctx context.Context, user uuid.UUID, text, mode string) bool {
	if UATMode { // uat.go: UAT never messages real people
		return false
	}
	c := s.zaloBotConfig(ctx)
	if c.Token == "" || s.lite.ensureZaloBot(ctx) != nil {
		return false
	}
	var chat string
	if s.lite.db.QueryRowContext(ctx, `SELECT chat_id FROM zalo_bot_link WHERE user_id = ?`, user.String()).Scan(&chat) != nil {
		return false
	}
	if err := zaloBotSendMode(ctx, c.Token, chat, text, mode); err != nil {
		s.log.Warn("zalo bot send failed", "err", err)
		return false
	}
	s.log.Info("zalo bot sent", "user", user.String()[:8])
	return true
}

// ---- admin settings ----

func (s *Server) zaloBotView(ctx context.Context) map[string]any {
	c := s.zaloBotConfig(ctx)
	linked := 0
	if s.lite.ensureZaloBot(ctx) == nil {
		_ = s.lite.db.QueryRowContext(ctx, `SELECT count(*) FROM zalo_bot_link`).Scan(&linked)
	}
	return map[string]any{"has_token": c.Token != "", "name": c.Name, "account": c.Account, "bot_link": c.BotLink, "hooked": c.Hooked, "linked_members": linked}
}

func (s *Server) getZaloBot(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	platformhttp.WriteData(w, http.StatusOK, s.zaloBotView(r.Context()))
}

// putZaloBot: PUT /zalo-bot {token?, bot_link?} — checks the token with getMe and registers the webhook.
func (s *Server) putZaloBot(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	var body struct {
		Token   *string `json:"token"`
		BotLink *string `json:"bot_link"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	ctx := r.Context()
	c := s.zaloBotConfig(ctx)
	if body.BotLink != nil {
		link := strings.TrimSpace(*body.BotLink)
		if link != "" && !strings.HasPrefix(link, "https://") {
			badRequest(w, r, "link mở bot phải bắt đầu bằng https://")
			return
		}
		c.BotLink = link
	}
	if body.Token != nil && strings.TrimSpace(*body.Token) != "" {
		c.Token = strings.TrimSpace(*body.Token)
		c.Hooked = false
	}
	if c.Token != "" {
		var me struct {
			AccountName string `json:"account_name"`
			DisplayName string `json:"display_name"`
		}
		if err := zaloBotCall(ctx, c.Token, "getMe", map[string]string{}, &me); err != nil {
			platformhttp.WriteError(w, r, http.StatusBadGateway, "zalo_bot", "token không dùng được: "+trim(err.Error(), 200))
			return
		}
		c.Name, c.Account = me.DisplayName, me.AccountName
		if c.Secret == "" {
			var b [24]byte
			_, _ = rand.Read(b[:])
			c.Secret = hex.EncodeToString(b[:])
		}
		// Messages are fetched by the poller (RunZaloBotPoller): no inbound call, so Cloudflare/WAF rules never
		// get in the way. The webhook endpoint stays for installs that prefer it (then clear the poller's mode).
		if err := zaloBotCall(ctx, c.Token, "deleteWebhook", map[string]string{}, nil); err != nil {
			s.log.Warn("zalo bot deleteWebhook failed", "err", err)
		}
		c.Hooked = true
	}
	if err := s.saveZaloBot(ctx, c); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, s.zaloBotView(ctx))
}

// ---- a person's link ----

var linkCode = regexp.MustCompile(`(?i)\b(?:3RD[- ]?)?([A-Z0-9]{6})\b`)

func (s *Server) getOwnZalo(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid, _ := platformhttp.UserID(ctx)
	bot := s.zaloBotConfig(ctx)
	out := map[string]any{"enabled": bot.Token != "", "linked": false, "bot_name": bot.Name, "bot_link": bot.BotLink, "bot_account": bot.Account}
	// The phone they registered: the guide tells them exactly what to send the bot.
	if acc, _, err := s.lite.Account(ctx, uid); err == nil {
		out["phone"] = acc.Phone
	}
	if s.lite.ensureZaloBot(ctx) == nil {
		var name string
		var at int64
		if s.lite.db.QueryRowContext(ctx, `SELECT zalo_name, linked_at FROM zalo_bot_link WHERE user_id = ?`, uid.String()).Scan(&name, &at) == nil {
			out["linked"], out["zalo_name"], out["linked_at"] = true, name, at
		}
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

// newZaloCode: POST /account/zalo/code — a 6-character code, valid 15 minutes, to send to the bot.
func (s *Server) newZaloCode(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if s.zaloBotConfig(ctx).Token == "" {
		platformhttp.WriteError(w, r, http.StatusConflict, "zalo_bot_off", "Zalo Bot chưa được cấu hình")
		return
	}
	if err := s.lite.ensureZaloBot(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	uid, _ := platformhttp.UserID(ctx)
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	code := make([]byte, 6)
	for i := range code {
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		code[i] = alphabet[n.Int64()]
	}
	now := time.Now()
	_, _ = s.lite.db.ExecContext(ctx, `DELETE FROM zalo_bot_code WHERE user_id = ? OR expires_at < ?`, uid.String(), now.Unix())
	if _, err := s.lite.db.ExecContext(ctx, `INSERT INTO zalo_bot_code(code, user_id, expires_at) VALUES (?,?,?)`, string(code), uid.String(), now.Add(15*time.Minute).Unix()); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"code": "3RD-" + string(code), "expires_in": 900})
}

func (s *Server) unlinkOwnZalo(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid, _ := platformhttp.UserID(ctx)
	if s.lite.ensureZaloBot(ctx) == nil {
		_, _ = s.lite.db.ExecContext(ctx, `DELETE FROM zalo_bot_link WHERE user_id = ?`, uid.String())
	}
	s.getOwnZalo(w, r)
}

// testOwnZalo: POST /account/zalo/test — a test message to the person's own linked Zalo.
func (s *Server) testOwnZalo(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid, _ := platformhttp.UserID(ctx)
	if !signupLimiter.allow("zalotest:"+uid.String(), 5, 10*time.Minute) {
		tooMany(w, r)
		return
	}
	brand := s.loadAppearance(ctx).ProductName
	if !s.zaloBotNotify(ctx, uid, "🔔 "+brand+": thông báo thử. Bạn sẽ nhận thông báo của hệ thống tại đây.") {
		platformhttp.WriteError(w, r, http.StatusBadGateway, "zalo_bot", "chưa gửi được — kiểm tra đã liên kết Zalo và bot đang hoạt động")
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---- webhook ----

type zaloBotUpdate struct {
	EventName string `json:"event_name"`
	Message   struct {
		From struct {
			ID          string `json:"id"`
			DisplayName string `json:"display_name"`
		} `json:"from"`
		Chat struct {
			ID       string `json:"id"`
			ChatType string `json:"chat_type"`
		} `json:"chat"`
		Text string `json:"text"`
	} `json:"message"`
}

// zaloBotWebhook: POST /zalo/bot-webhook — messages people send to the bot. A link code ties that chat to them.
func (s *Server) zaloBotWebhook(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c := s.zaloBotConfig(ctx)
	got := r.Header.Get("X-Bot-Api-Secret-Token")
	if c.Token == "" || c.Secret == "" || subtle.ConstantTimeCompare([]byte(got), []byte(c.Secret)) != 1 {
		platformhttp.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "bad secret")
		return
	}
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	var env struct {
		OK     bool          `json:"ok"`
		Result zaloBotUpdate `json:"result"`
	}
	u := zaloBotUpdate{}
	if json.Unmarshal(raw, &env) == nil && env.Result.Message.Chat.ID != "" {
		u = env.Result
	} else if err := json.Unmarshal(raw, &u); err != nil {
		platformhttp.WriteData(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	chat := u.Message.Chat.ID
	if chat == "" {
		platformhttp.WriteData(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	// Answer after replying 200 so Zalo does not retry while we talk to it.
	platformhttp.WriteData(w, http.StatusOK, map[string]bool{"ok": true})
	goSafe("zalo bot message", func() { s.handleZaloBotMessage(context.Background(), c, u) })
}

func (s *Server) handleZaloBotMessage(ctx context.Context, c zaloBotConfig, u zaloBotUpdate) {
	chat, text := u.Message.Chat.ID, strings.TrimSpace(u.Message.Text)
	brand := s.loadAppearance(ctx).ProductName
	reply := func(msg string) {
		if err := zaloBotSend(ctx, c.Token, chat, msg); err != nil {
			s.log.Warn("zalo bot reply failed", "err", err)
		}
	}
	if s.lite.ensureZaloBot(ctx) != nil {
		return
	}
	if !signupLimiter.allow("zbot:"+chat, 12, 10*time.Minute) {
		return // someone hammering the bot (or guessing numbers): stay quiet for a while
	}
	link := func(userID string) {
		_, _ = s.lite.db.ExecContext(ctx, `DELETE FROM zalo_bot_pending WHERE chat_id = ?`, chat)
		if _, err := s.lite.db.ExecContext(ctx, `INSERT INTO zalo_bot_link(user_id, chat_id, zalo_name, linked_at) VALUES (?,?,?,?)
ON CONFLICT(user_id) DO UPDATE SET chat_id = excluded.chat_id, zalo_name = excluded.zalo_name, linked_at = excluded.linked_at`,
			userID, chat, u.Message.From.DisplayName, time.Now().Unix()); err != nil {
			reply("Chưa liên kết được, thử lại sau ít phút.")
			return
		}
		name := "bạn"
		if id, err := uuid.Parse(userID); err == nil {
			if user, err := s.q.GetUserByID(ctx, id); err == nil && user.DisplayName != "" {
				name = user.DisplayName
			}
		}
		reply("✅ Đã liên kết Zalo với tài khoản " + name + " trên " + brand + ". Từ giờ thông báo sẽ gửi về đây.\nKhông phải bạn? Vào web → Tài khoản → Thông báo Zalo để hủy liên kết.")
	}

	// 1. A link code from the web (still works).
	if m := linkCode.FindStringSubmatch(strings.ToUpper(text)); m != nil && strings.Contains(strings.ToUpper(text), "3RD") {
		var userID string
		if s.lite.db.QueryRowContext(ctx, `SELECT user_id FROM zalo_bot_code WHERE code = ? AND expires_at > ?`, m[1], time.Now().Unix()).Scan(&userID) != nil {
			reply("Mã không đúng hoặc đã hết hạn. Bạn có thể gửi luôn số điện thoại đã đăng ký để liên kết.")
			return
		}
		_, _ = s.lite.db.ExecContext(ctx, `DELETE FROM zalo_bot_code WHERE code = ?`, m[1])
		link(userID)
		return
	}
	digits := onlyDigits(text)

	// 2. Waiting for the last 4 digits of the CCCD to confirm a phone match.
	var pendUser, want string
	var tries int
	if s.lite.db.QueryRowContext(ctx, `SELECT user_id, id_tail, tries FROM zalo_bot_pending WHERE chat_id = ? AND expires_at > ?`, chat, time.Now().Unix()).Scan(&pendUser, &want, &tries) == nil && len(digits) == 4 && len(text) <= 8 {
		if subtle.ConstantTimeCompare([]byte(digits), []byte(want)) == 1 {
			link(pendUser)
			return
		}
		tries++
		if tries >= 3 {
			_, _ = s.lite.db.ExecContext(ctx, `DELETE FROM zalo_bot_pending WHERE chat_id = ?`, chat)
			reply("Sai quá 3 lần. Hãy liên kết bằng mã trên web: Tài khoản → Thông báo Zalo.")
			return
		}
		_, _ = s.lite.db.ExecContext(ctx, `UPDATE zalo_bot_pending SET tries = ? WHERE chat_id = ?`, tries, chat)
		reply(fmt.Sprintf("4 số cuối CCCD chưa đúng, thử lại (còn %d lần).", 3-tries))
		return
	}

	// 3. A phone number: find the account it belongs to.
	if phone := vnMobile(digits); phone != "" && len(text) <= 20 {
		matches := s.accountsByPhone(ctx, phone)
		switch {
		case len(matches) == 0:
			reply("Không tìm thấy tài khoản nào với số " + phone + " trên " + brand + ". Kiểm tra lại số đã đăng ký, hoặc lấy mã liên kết trên web (Tài khoản → Thông báo Zalo).")
		case len(matches) > 1:
			reply("Số này gắn với nhiều tài khoản. Hãy lấy mã liên kết trên web (Tài khoản → Thông báo Zalo) và gửi mã vào đây.")
		default:
			for userID, idNumber := range matches {
				if len(idNumber) >= 4 { // identified members confirm with their CCCD so nobody else receives their notices
					_, _ = s.lite.db.ExecContext(ctx, `INSERT INTO zalo_bot_pending(chat_id, user_id, id_tail, tries, expires_at) VALUES (?,?,?,0,?)
ON CONFLICT(chat_id) DO UPDATE SET user_id = excluded.user_id, id_tail = excluded.id_tail, tries = 0, expires_at = excluded.expires_at`,
						chat, userID, idNumber[len(idNumber)-4:], time.Now().Add(10*time.Minute).Unix())
					reply("Đã tìm thấy tài khoản. Để xác minh, hãy gửi 4 số cuối CCCD của bạn.")
					return
				}
				link(userID)
			}
		}
		return
	}

	// 4. Anything else.
	var linkedTo string
	if s.lite.db.QueryRowContext(ctx, `SELECT user_id FROM zalo_bot_link WHERE chat_id = ?`, chat).Scan(&linkedTo) == nil {
		reply("Zalo này đã liên kết với " + brand + ". Thông báo sẽ tự gửi về đây.")
		return
	}
	reply("Xin chào! Đây là bot thông báo của " + brand + ".\nĐể nhận thông báo, hãy gửi số điện thoại bạn đã đăng ký trên " + brand + " (ví dụ 0901234567).")
}

func onlyDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// vnMobile: a Vietnamese mobile number as 0xxxxxxxxx, or "" if the digits are not one.
func vnMobile(d string) string {
	if strings.HasPrefix(d, "84") && len(d) == 11 {
		d = "0" + d[2:]
	}
	if len(d) == 10 && d[0] == '0' {
		return d
	}
	return ""
}

// accountsByPhone: active logins whose account or member profile has this phone, with the CCCD number if known.
func (s *Server) accountsByPhone(ctx context.Context, phone string) map[string]string {
	out := map[string]string{}
	rows, err := s.lite.db.QueryContext(ctx, `SELECT user_id, phone, id_number FROM user_profiles WHERE phone <> ''`)
	if err == nil {
		for rows.Next() {
			var uid, p, idn string
			if rows.Scan(&uid, &p, &idn) == nil && vnMobile(onlyDigits(p)) == phone {
				out[uid] = idn
			}
		}
		rows.Close()
	}
	prow, err := s.pool.Query(ctx, `SELECT u.id::text, mp.phone, mp.id_number FROM member_profiles mp JOIN publishers p ON p.id = mp.id
JOIN users u ON lower(u.email) = lower(p.email) WHERE mp.phone <> '' AND u.status = 'active'`)
	if err == nil {
		for prow.Next() {
			var uid, p, idn string
			if prow.Scan(&uid, &p, &idn) == nil && vnMobile(onlyDigits(p)) == phone {
				if out[uid] == "" {
					out[uid] = idn
				}
			}
		}
		prow.Close()
	}
	for uid := range out { // only people who can sign in
		id, err := uuid.Parse(uid)
		if err != nil {
			delete(out, uid)
			continue
		}
		if user, err := s.q.GetUserByID(ctx, id); err != nil || user.Status != "active" {
			delete(out, uid)
		}
	}
	return out
}

// RunZaloBotPoller long-polls getUpdates and handles each message (link codes, help). It idles while no token is
// set and backs off on errors. One request at a time, so it costs nothing while nobody writes to the bot.
func (s *Server) RunZaloBotPoller(ctx context.Context) {
	for ctx.Err() == nil {
		c := s.zaloBotConfig(ctx)
		if c.Token == "" || !c.Hooked {
			sleepCtx(ctx, 30*time.Second)
			continue
		}
		updates, err := zaloBotPoll(ctx, c.Token)
		if err != nil {
			if !strings.Contains(err.Error(), "timeout") && ctx.Err() == nil {
				s.log.Warn("zalo bot poll failed", "err", err)
				sleepCtx(ctx, 15*time.Second)
			}
			continue
		}
		for _, u := range updates {
			if u.Message.Chat.ID != "" {
				s.handleZaloBotMessage(ctx, c, u)
			}
		}
	}
}

func zaloBotPoll(ctx context.Context, token string) ([]zaloBotUpdate, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, zaloBotBase+token+"/getUpdates", strings.NewReader(`{"timeout":30}`))
	if err != nil {
		return nil, err
	}
	req.Header.Set("content-type", "application/json")
	res, err := zaloBotPollClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 256<<10))
	var env struct {
		OK          bool            `json:"ok"`
		Result      json.RawMessage `json:"result"`
		Description string          `json:"description"`
	}
	if err := json.Unmarshal(data, &env); err != nil {
		return nil, fmt.Errorf("getUpdates: http %d", res.StatusCode)
	}
	if !env.OK {
		return nil, fmt.Errorf("getUpdates: %s", strings.ToLower(env.Description))
	}
	var list []zaloBotUpdate
	if json.Unmarshal(env.Result, &list) == nil {
		return list, nil
	}
	var one zaloBotUpdate
	if err := json.Unmarshal(env.Result, &one); err != nil {
		return nil, err
	}
	return []zaloBotUpdate{one}, nil
}

func sleepCtx(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}
