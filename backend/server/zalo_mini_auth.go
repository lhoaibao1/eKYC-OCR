package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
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
	me, ok := s.zaloMiniProfile(w, r, body.AccessToken)
	if !ok {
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

type zaloMiniMe struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Error   int    `json:"error"`
	Message string `json:"message"`
}

// zaloMiniProfile reads the Zalo account behind a Mini App access token (getAccessToken). On failure it has
// already written the error.
func (s *Server) zaloMiniProfile(w http.ResponseWriter, r *http.Request, accessToken string) (zaloMiniMe, bool) {
	var me zaloMiniMe
	accessToken = strings.TrimSpace(accessToken)
	cfg, err := s.oauthConfig(r.Context())
	if err != nil || !cfg.ready("zalo") {
		platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "Zalo chưa được bật")
		return me, false
	}
	mac := hmac.New(sha256.New, []byte(cfg.Zalo.ClientSecret))
	_, _ = mac.Write([]byte(accessToken))
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, zaloProfileURL, nil)
	if err != nil {
		writeInternal(w, r, err)
		return me, false
	}
	req.Header.Set("access_token", accessToken)
	req.Header.Set("appsecret_proof", hex.EncodeToString(mac.Sum(nil)))
	if err := zaloJSON(req, &me); err != nil || me.Error != 0 || me.ID == "" {
		platformhttp.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "không đọc được tài khoản Zalo")
		return me, false
	}
	return me, true
}

// linkOwnZaloMini: POST /auth/identities/zalo/mini — "Liên kết tài khoản" in the Mini App, after the person has
// signed in (Zalo review 2026-10-26, policy 6.5: no "Đăng nhập bằng Zalo" button on the sign-in screen). Binds the
// Zalo account of this Mini App session to the signed-in HUB user; from then on the Mini App opens signed in.
func (s *Server) linkOwnZaloMini(w http.ResponseWriter, r *http.Request) {
	var body struct {
		AccessToken string `json:"access_token"`
	}
	if err := platformhttp.Decode(r, &body); err != nil || strings.TrimSpace(body.AccessToken) == "" {
		badRequest(w, r, "missing access token")
		return
	}
	me, ok := s.zaloMiniProfile(w, r, body.AccessToken)
	if !ok {
		return
	}
	uid, _ := platformhttp.UserID(r.Context())
	if err := s.lite.LinkIdentity(r.Context(), "zalo", me.ID, uid, ""); err != nil {
		if errors.Is(err, errIdentityTaken) {
			platformhttp.WriteError(w, r, http.StatusConflict, "conflict", "Zalo này đã liên kết với tài khoản HUB khác.")
			return
		}
		writeInternal(w, r, err)
		return
	}
	s.listOwnIdentities(w, r)
}
