package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func internalDoisoatDo(t *testing.T, path, remote string, hdr map[string]string) int {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.RemoteAddr = remote
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	mux := http.NewServeMux() // mounted like server.go does, so the prefix is stripped
	mux.Handle("/internal/doisoat/v1/", http.StripPrefix("/internal/doisoat/v1", (&Server{}).internalDoisoatRoutes()))
	mux.ServeHTTP(w, req)
	return w.Code
}

func TestInternalDoisoatDisabledIs404(t *testing.T) {
	t.Setenv("HUB_INTERNAL_DOISOAT_TOKEN", "")
	for _, p := range []string{"/ping", "/cases", "/users/x/access", "/nope"} {
		if c := internalDoisoatDo(t, "/internal/doisoat/v1"+p, "127.0.0.1:5000", map[string]string{"Authorization": "Bearer x"}); c != 404 {
			t.Fatalf("%s: got %d", p, c)
		}
	}
}

func TestInternalDoisoatTokenChecked(t *testing.T) {
	t.Setenv("HUB_INTERNAL_DOISOAT_TOKEN", "secret-token")
	if c := internalDoisoatDo(t, "/internal/doisoat/v1/ping", "127.0.0.1:5000", nil); c != 401 {
		t.Fatalf("no token: %d", c)
	}
	if c := internalDoisoatDo(t, "/internal/doisoat/v1/ping", "[::1]:5000", map[string]string{"Authorization": "Bearer wrong"}); c != 401 {
		t.Fatalf("wrong token: %d", c)
	}
}

func TestInternalDoisoatLoopbackOnly(t *testing.T) {
	t.Setenv("HUB_INTERNAL_DOISOAT_TOKEN", "secret-token")
	ok := map[string]string{"Authorization": "Bearer secret-token"}
	if c := internalDoisoatDo(t, "/internal/doisoat/v1/ping", "10.0.0.5:5000", ok); c != 404 {
		t.Fatalf("non-loopback: %d", c)
	}
	for _, h := range []string{"X-Forwarded-For", "X-Real-IP", "CF-Connecting-IP", "Forwarded"} {
		if c := internalDoisoatDo(t, "/internal/doisoat/v1/ping", "127.0.0.1:5000", map[string]string{"Authorization": "Bearer secret-token", h: "1.2.3.4"}); c != 404 {
			t.Fatalf("%s: %d", h, c)
		}
	}
}

func TestInternalDoisoatPing(t *testing.T) {
	t.Setenv("HUB_INTERNAL_DOISOAT_TOKEN", "secret-token")
	if c := internalDoisoatDo(t, "/internal/doisoat/v1/ping", "127.0.0.1:5000", map[string]string{"Authorization": "Bearer secret-token"}); c != 200 {
		t.Fatalf("ping: %d", c)
	}
}
