package server

import (
	"io"
	"net/http"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// zaloDataWebhook acknowledges Zalo's notice that a user revoked consent or asked to delete Mini App data.
func (s *Server) zaloDataWebhook(w http.ResponseWriter, r *http.Request) {
	_, _ = io.Copy(io.Discard, io.LimitReader(r.Body, 1<<20))
	platformhttp.WriteData(w, http.StatusOK, map[string]bool{"ok": true})
}
