package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"

	platformhttp "github.com/3rdvn/affiliate-saas/internal/platform/http"
)

// zaloMiniLogin signs in a Mini App only when this Zalo account was already linked
// from the HUB account page. It never creates a user.
func (s *Server) zaloMiniLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		AccessToken string `json:"access_token"`
	}
	if err := platformhttp.Decode(r, &body); err != nil || strings.TrimSpace(body.AccessToken) == "" {
		badRequest(w, r, "missing access token")
		return
	}
	cfg, err := s.oauthConfig(r.Context())
	if err != nil || !cfg.ready("zalo") {
		platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "Zalo chưa được bật")
		return
	}
	mac := hmac.New(sha256.New, []byte(cfg.Zalo.ClientSecret))
	_, _ = mac.Write([]byte(strings.TrimSpace(body.AccessToken)))
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, zaloProfileURL, nil)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	req.Header.Set("access_token", strings.TrimSpace(body.AccessToken))
	req.Header.Set("appsecret_proof", hex.EncodeToString(mac.Sum(nil)))
	var me struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Error   int    `json:"error"`
		Message string `json:"message"`
	}
	if err := zaloJSON(req, &me); err != nil || me.Error != 0 || me.ID == "" {
		platformhttp.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "không đọc được tài khoản Zalo")
		return
	}
	userID, found, err := s.lite.IdentityUser(r.Context(), "zalo", me.ID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if !found {
		platformhttp.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "Zalo này chưa liên kết. Đăng nhập bằng email của HUB.")
		return
	}
	user, err := s.q.GetUserByID(r.Context(), userID)
	if err != nil || user.Status != "active" {
		platformhttp.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "tài khoản không dùng được")
		return
	}
	token, err := s.startSession(w, r, user, "auth.login.zalo.mini")
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{
		"token": token,
		"user":  s.publicUser(user),
		"name":  me.Name,
	})
}
