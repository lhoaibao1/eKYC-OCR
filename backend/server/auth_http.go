package server

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/3rdvn/affiliate-saas/backend/internal/auth"
	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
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
	// Review 2026-11-02: password sign-in had no brute-force limit (only the 2FA step did). Per address and per email,
	// counted on every try, right or wrong.
	if !signupLimiter.allow("login-ip:"+platformhttp.ClientIP(r), 40, 10*time.Minute) || !signupLimiter.allow("login:"+email, 10, 15*time.Minute) {
		tooMany(w, r)
		return
	}
	user, err := s.q.GetUserByEmail(r.Context(), email)
	hash := s.dummyHash
	if err == nil {
		hash = user.PasswordHash
	}
	var pending pendingSignup
	var isPending bool
	if err != nil && isNotFound(err) {
		pending, isPending, _ = s.lite.PendingByEmail(r.Context(), email)
		if isPending {
			hash = pending.PasswordHash
		}
	}
	if isPending && auth.VerifyPassword(hash, body.Password) == nil {
		// Right password for a sign-up whose email is not confirmed yet.
		platformhttp.WriteError(w, r, http.StatusForbidden, "email_unverified", "confirm your email first")
		return
	}
	if auth.VerifyPassword(hash, body.Password) != nil || err != nil || user.Status != "active" {
		if err == nil { // someone tried this account with a wrong password, or it is locked
			s.logAccess(r, user.ID, "login_failed", "password", "")
		}
		platformhttp.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "invalid credentials")
		return
	}
	if s.twofaMode(r.Context()) != "off" && s.lite.totpEnabled(r.Context(), user.ID) {
		// Right password, but this account has a second step: no session yet, only a short-lived ticket.
		ticket, err := s.lite.newLoginTicket(r.Context(), user.ID)
		if err != nil {
			writeInternal(w, r, err)
			return
		}
		platformhttp.WriteData(w, http.StatusOK, map[string]any{"two_factor": true, "ticket": ticket})
		return
	}
	s.finishLogin(w, r, user)
}

// finishLogin opens the session after every check has passed and answers like a plain sign-in.
func (s *Server) finishLogin(w http.ResponseWriter, r *http.Request, user dbgen.User) {
	s.finishLoginAs(w, r, user, "auth.login")
}

// finishLoginAs is finishLogin with the audit action naming how the person signed in (password, passkey).
func (s *Server) finishLoginAs(w http.ResponseWriter, r *http.Request, user dbgen.User, action string) {
	token, err := s.startSession(w, r, user, action)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	role := ""
	if pu, err := s.q.GetPlatformUser(r.Context(), user.ID); err == nil {
		role = pu.Role
	}
	out := map[string]any{
		"user":          s.publicUser(user),
		"platform_role": role,
	}
	// Zalo Mini App cannot keep the session cookie, so that client receives the token.
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Client")), "zalo") {
		out["token"] = token
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	raw := ""
	if cookie, err := r.Cookie(sessionCookie); err == nil {
		raw = cookie.Value
	}
	if raw == "" {
		raw = bearerToken(r)
	}
	if raw != "" {
		var uid uuid.UUID
		if s.pool.QueryRow(r.Context(), `SELECT user_id FROM sessions WHERE token_hash = $1 AND revoked_at IS NULL`, hashToken(raw)).Scan(&uid) == nil {
			s.logAccess(r, uid, "logout", "", "")
		}
		_ = s.q.RevokeSession(r.Context(), hashToken(raw))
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
		"user":          s.publicUser(user),
		"platform_role": platformhttp.PlatformRole(r.Context()),
		"memberships":   out,
		"ui_pref":       s.lite.uiPref(r.Context(), uid),
		"session":       map[string]any{"idle_minutes": int(s.sessionPolicy(r.Context()).Idle / time.Minute), "max_hours": int(s.sessionPolicy(r.Context()).Max / time.Hour)},
	})
}

func (s *Server) publicUser(user dbgen.User) map[string]any {
	return map[string]any{"id": user.ID, "email": user.Email, "display_name": user.DisplayName, "status": user.Status, "avatar_url": s.avatarURL(user.ID)}
}

func trim(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
