package server

import (
	"net/http"
	"time"

	"github.com/3rdvn/affiliate-saas/backend/internal/auth"
	platformhttp "github.com/3rdvn/affiliate-saas/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

type loginBody struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var body loginBody
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	email := platformhttp.NormalizeEmail(body.Email)
	user, err := s.q.GetUserByEmail(r.Context(), email)
	hash := s.dummyHash
	if err == nil {
		hash = user.PasswordHash
	}
	if auth.VerifyPassword(hash, body.Password) != nil || err != nil || user.Status != "active" {
		platformhttp.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "invalid credentials")
		return
	}
	token, err := newToken()
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	exp := time.Now().Add(7 * 24 * time.Hour)
	if _, err := s.q.CreateSession(r.Context(), dbgen.CreateSessionParams{
		UserID: user.ID, TokenHash: hashToken(token), ExpiresAt: pgTime(exp),
		UserAgent: trim(r.UserAgent(), 300), Ip: platformhttp.ClientIP(r),
	}); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.setSessionCookie(w, token, exp)
	role := ""
	if pu, err := s.q.GetPlatformUser(r.Context(), user.ID); err == nil {
		role = pu.Role
	}
	_ = s.q.InsertPlatformAudit(r.Context(), dbgen.InsertPlatformAuditParams{
		ActorUserID: pgUUID(user.ID), Action: "auth.login", Target: user.Email,
		Metadata: "{}", RequestID: platformhttp.RequestID(r.Context()),
	})
	platformhttp.WriteData(w, http.StatusOK, map[string]any{
		"user":          publicUser(user),
		"platform_role": role,
	})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(sessionCookie); err == nil && cookie.Value != "" {
		_ = s.q.RevokeSession(r.Context(), hashToken(cookie.Value))
	}
	clearSessionCookie(w)
	platformhttp.WriteData(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	uid, _ := platformhttp.UserID(r.Context())
	user, err := s.q.GetUserByID(r.Context(), uid)
	if err != nil {
		platformhttp.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "sign in required")
		return
	}
	memberships, err := s.q.ListMembershipsByUser(r.Context(), uid)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(memberships))
	for _, m := range memberships {
		out = append(out, map[string]any{
			"tenant_user_id": m.ID,
			"tenant_id":      m.TenantID,
			"slug":           m.Slug,
			"name":           m.Name,
			"status":         m.Status,
			"tenant_status":  m.TenantStatus,
		})
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{
		"user":          publicUser(user),
		"platform_role": platformhttp.PlatformRole(r.Context()),
		"memberships":   out,
	})
}

func publicUser(user dbgen.User) map[string]any {
	return map[string]any{"id": user.ID, "email": user.Email, "display_name": user.DisplayName, "status": user.Status}
}

func trim(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
