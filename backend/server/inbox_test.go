package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// An event lands in the inbox of the person it is for (with the page it opens), counts as unread, can be read;
// someone else never sees it. No Zalo needed.
func TestInboxDelivery(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	ctx := context.Background()
	s.ensureInbox(ctx)
	mkUser := func() uuid.UUID {
		var id uuid.UUID
		email := "inbox-" + uuid.NewString()[:8] + "@example.test"
		if err := s.pool.QueryRow(ctx, `INSERT INTO users (email, display_name, password_hash, status) VALUES ($1, 'Inbox', 'x', 'active') RETURNING id`, email).Scan(&id); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_, _ = s.pool.Exec(ctx, `DELETE FROM notifications WHERE user_id = $1`, id)
			_, _ = s.pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, id)
		})
		return id
	}
	me, other := mkUser(), mkUser()

	s.notifyUsers(tenant, "wallet_credited", []uuid.UUID{me}, map[string]string{"ky": "T10/2026", "so_tien": "1.000.000 đ"})
	s.notifyWG.Wait()

	call := func(user uuid.UUID, h http.HandlerFunc, method, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil).WithContext(platformhttp.WithTenant(platformhttp.WithUser(ctx, user), tenant, uuid.New()))
		rec := httptest.NewRecorder()
		h(rec, req)
		return rec
	}
	var list struct{ Data []inboxRow }
	rec := call(me, s.listInbox, http.MethodGet, "/api/v1/tenant/notifications")
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || rec.Code != 200 {
		t.Fatalf("list %d %s", rec.Code, rec.Body.String())
	}
	var mine *inboxRow
	for i := range list.Data {
		if list.Data[i].Kind == "wallet_credited" {
			mine = &list.Data[i]
		}
	}
	if mine == nil || mine.Link != "/payment/wallet" || mine.Title != "Hoa hồng vào số dư" || mine.ReadAt != nil {
		t.Fatalf("entry %+v", mine)
	}
	if time.Since(mine.CreatedAt) > time.Minute {
		t.Fatalf("created %v", mine.CreatedAt)
	}
	var count struct{ Data struct{ Count int } }
	_ = json.Unmarshal(call(me, s.unreadInbox, http.MethodGet, "/x").Body.Bytes(), &count)
	if count.Data.Count != 1 {
		t.Fatalf("unread %d", count.Data.Count)
	}
	// someone else sees none of it
	var theirs struct{ Data []inboxRow }
	_ = json.Unmarshal(call(other, s.listInbox, http.MethodGet, "/x").Body.Bytes(), &theirs)
	for _, n := range theirs.Data {
		if n.ID == mine.ID {
			t.Fatal("another person sees my notification")
		}
	}
	call(me, s.readAllInbox, http.MethodPost, "/x")
	_ = json.Unmarshal(call(me, s.unreadInbox, http.MethodGet, "/x").Body.Bytes(), &count)
	if count.Data.Count != 0 {
		t.Fatalf("after read-all %d", count.Data.Count)
	}
}
