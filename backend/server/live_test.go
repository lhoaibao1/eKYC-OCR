package server

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Only topics whose fingerprint moved are sent, the first look sends nothing, and every page of the unit hears it.
func TestLiveHubChanges(t *testing.T) {
	h := newLiveHub()
	tenant, other := uuid.New(), uuid.New()
	a, b, c := h.add(tenant), h.add(tenant), h.add(other)
	if got := h.changed(tenant, map[string]string{"orders": "1", "clicks": "1"}); got != nil {
		t.Fatalf("first look sent %v", got)
	}
	got := h.changed(tenant, map[string]string{"orders": "2", "clicks": "1"})
	if len(got) != 1 || got[0] != "orders" {
		t.Fatalf("changed %v, want [orders]", got)
	}
	h.send(tenant, got)
	for _, ch := range []chan []string{a, b} {
		if v := <-ch; v[0] != "orders" {
			t.Fatalf("page got %v", v)
		}
	}
	select {
	case v := <-c:
		t.Fatalf("other unit heard %v", v)
	default:
	}
	h.remove(tenant, a)
	h.remove(tenant, b)
	if len(h.tenants()) != 1 {
		t.Fatalf("watched units %v", h.tenants())
	}
}

// The stream announces itself, then passes each change on at once (flushed through the access-log wrapper).
func TestLiveStreamSendsChanges(t *testing.T) {
	s := &Server{live: newLiveHub()}
	tenant := uuid.New()
	h := platformhttp.AccessLog(slog.New(slog.NewTextHandler(io.Discard, nil)))(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.liveStream(w, r.WithContext(platformhttp.WithTenant(r.Context(), tenant, uuid.New())))
	}))
	srv := httptest.NewServer(h)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" || resp.Header.Get("X-Accel-Buffering") != "no" {
		t.Fatalf("headers %v", resp.Header)
	}
	rd := bufio.NewReader(resp.Body)
	readEvent := func() string {
		var lines []string
		for {
			line, err := rd.ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			if line == "\n" {
				return strings.Join(lines, "")
			}
			lines = append(lines, line)
		}
	}
	if ev := readEvent(); !strings.Contains(ev, "event: ready") {
		t.Fatalf("first event %q", ev)
	}
	s.live.send(tenant, []string{"orders"})
	if ev := readEvent(); !strings.Contains(ev, "event: change") || !strings.Contains(ev, `"orders"`) {
		t.Fatalf("change event %q", ev)
	}
}
