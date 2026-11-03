package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

func TestZaloBotLink(t *testing.T) {
	s, _, _ := bootSignupServer(t)
	ctx := context.Background()
	var mu sync.Mutex
	var sent []string
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		sent = append(sent, r.URL.Path+" "+string(b))
		mu.Unlock()
		_, _ = w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer fake.Close()
	old := zaloBotBase
	zaloBotBase = fake.URL + "/bot"
	defer func() { zaloBotBase = old }()
	if err := s.saveZaloBot(ctx, zaloBotConfig{Token: "tok", Secret: "sec", Name: "Bot"}); err != nil {
		t.Fatal(err)
	}
	user := uuid.New()
	// a code for this user
	req := httptest.NewRequest(http.MethodPost, "/", nil).WithContext(platformhttp.WithUser(ctx, user))
	rec := httptest.NewRecorder()
	s.newZaloCode(rec, req)
	var out struct {
		Data struct{ Code string } `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if !strings.HasPrefix(out.Data.Code, "3RD-") {
		t.Fatalf("code: %s", rec.Body.String())
	}
	hook := func(secret, text string) int {
		body := `{"ok":true,"result":{"event_name":"message.text.received","message":{"from":{"id":"u1","display_name":"Lan"},"chat":{"id":"chat-9","chat_type":"PRIVATE"},"text":` + strconvQuote(text) + `}}}`
		r := httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(body))
		r.Header.Set("X-Bot-Api-Secret-Token", secret)
		w := httptest.NewRecorder()
		s.zaloBotWebhook(w, r)
		return w.Code
	}
	if hook("wrong", out.Data.Code) != http.StatusUnauthorized {
		t.Fatal("a wrong secret must be refused")
	}
	if hook("sec", "mã của tôi: "+strings.ToLower(out.Data.Code)) != 200 {
		t.Fatal("webhook")
	}
	var chat string
	for i := 0; i < 50 && chat == ""; i++ {
		time.Sleep(20 * time.Millisecond)
		_ = s.lite.db.QueryRowContext(ctx, `SELECT chat_id FROM zalo_bot_link WHERE user_id = ?`, user.String()).Scan(&chat)
	}
	if chat != "chat-9" {
		t.Fatalf("not linked: %q", chat)
	}
	if !s.zaloBotNotify(ctx, user, "xin chào") {
		t.Fatal("notify")
	}
	for i := 0; i < 50; i++ { // the "linked" confirmation goes out in the background
		mu.Lock()
		n := len(sent)
		mu.Unlock()
		if n >= 2 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(sent) < 2 || !strings.Contains(strings.Join(sent, "\n"), "Đã liên kết") {
		t.Fatalf("sent: %v", sent)
	}
}

func strconvQuote(s string) string { b, _ := json.Marshal(s); return string(b) }

func TestZaloBotPollParses(t *testing.T) {
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true,"result":{"event_name":"message.text.received","message":{"from":{"id":"u1","display_name":"Lan"},"chat":{"id":"c1","chat_type":"PRIVATE"},"text":"3RD-ABC234"}}}`))
	}))
	defer fake.Close()
	old := zaloBotBase
	zaloBotBase = fake.URL + "/bot"
	defer func() { zaloBotBase = old }()
	got, err := zaloBotPoll(context.Background(), "tok")
	if err != nil || len(got) != 1 || got[0].Message.Chat.ID != "c1" || got[0].Message.Text != "3RD-ABC234" {
		t.Fatalf("%v %+v", err, got)
	}
}

func TestNotifyRules(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	ctx := context.Background()
	var mu sync.Mutex
	var sent []string
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		sent = append(sent, string(b))
		mu.Unlock()
		_, _ = w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer fake.Close()
	old := zaloBotBase
	zaloBotBase = fake.URL + "/bot"
	defer func() { zaloBotBase = old }()
	_ = s.saveZaloBot(ctx, zaloBotConfig{Token: "tok", Secret: "sec", Hooked: true})
	_ = s.lite.ensureZaloBot(ctx)
	user := uuid.New()
	_, _ = s.lite.db.ExecContext(ctx, `INSERT INTO zalo_bot_link(user_id, chat_id, linked_at) VALUES (?,?,?)`, user.String(), "chat-1", time.Now().Unix())
	raw, _ := json.Marshal(map[string]notifyRule{"kyc_rejected": {Enabled: false}, "kyc_approved": {Enabled: true, Template: "Chào {{ten}} từ {{thuong_hieu}}"}})
	_ = s.lite.SaveTenantSetting(ctx, tenant, notifyKey, string(raw))
	s.notifyUsers(tenant, "kyc_rejected", []uuid.UUID{user}, map[string]string{"ly_do": "x"})
	s.notifyUsers(tenant, "kyc_approved", []uuid.UUID{user}, map[string]string{"ten": "Lan"})
	for i := 0; i < 100; i++ {
		mu.Lock()
		n := len(sent)
		mu.Unlock()
		if n >= 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(150 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(sent) != 1 || !strings.Contains(sent[0], "Chào Lan từ") || !strings.Contains(sent[0], `"parse_mode":"markdown"`) {
		t.Fatalf("sent: %v", sent)
	}
	if vnd(1234567) != "1.234.567 đ" || vnd(500) != "500 đ" {
		t.Fatal(vnd(1234567))
	}
}

func TestZaloBotPhoneLink(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	ctx := context.Background()
	if err := s.lite.ensureFixedRoles(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var sent []string
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		sent = append(sent, string(b))
		mu.Unlock()
		_, _ = w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer fake.Close()
	old := zaloBotBase
	zaloBotBase = fake.URL + "/bot"
	defer func() { zaloBotBase = old }()
	cfg := zaloBotConfig{Token: "tok", Secret: "sec", Hooked: true}
	_ = s.saveZaloBot(ctx, cfg)
	var rid string
	_ = s.lite.db.QueryRowContext(ctx, `SELECT id FROM roles WHERE tenant_id = ? AND code = 'publisher'`, tenant.String()).Scan(&rid)
	email := "zphone-" + uuid.NewString()[:8] + "@example.test"
	phone := "09" + strings.ReplaceAll(uuid.NewString(), "-", "")[:8]
	for i := range phone { // make it digits only
		if phone[i] < '0' || phone[i] > '9' {
			phone = phone[:i] + "7" + phone[i+1:]
		}
	}
	if _, err := s.createPublisherAccount(ctx, tenant, "Zalo Phone", email, "password-123", uuid.MustParse(rid), "", memberProfile{}); err != nil {
		t.Fatal(err)
	}
	user, _ := s.q.GetUserByEmail(ctx, email)
	_, _ = s.lite.db.ExecContext(ctx, `INSERT INTO user_profiles(user_id, phone, id_number) VALUES (?,?,?) ON CONFLICT(user_id) DO UPDATE SET phone = excluded.phone, id_number = excluded.id_number`, user.ID.String(), phone, "079099019852")
	msg := func(text string) {
		u := zaloBotUpdate{}
		u.Message.Chat.ID = "chat-p"
		u.Message.Text = text
		s.handleZaloBotMessage(ctx, cfg, u)
	}
	linked := func() bool {
		var c string
		return s.lite.db.QueryRowContext(ctx, `SELECT chat_id FROM zalo_bot_link WHERE user_id = ?`, user.ID.String()).Scan(&c) == nil && c == "chat-p"
	}
	msg("+84 " + phone[1:])
	if linked() {
		t.Fatal("an identified member must confirm with the CCCD first")
	}
	msg("1111")
	if linked() {
		t.Fatal("wrong CCCD digits linked")
	}
	msg("9852")
	if !linked() {
		t.Fatalf("not linked after the right digits: %v", sent)
	}
	if vnMobile("84901234567") != "0901234567" || vnMobile("12345") != "" {
		t.Fatal("vnMobile")
	}
}
