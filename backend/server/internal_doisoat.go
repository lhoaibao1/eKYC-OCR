package server

import (
	"context"
	"crypto/subtle"
	"net"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Internal API for the separate Đối soát app (owner, 2026-11-03; docs/DOISOAT_TACH_RIENG.md §4-§5), mounted at
// /internal/doisoat/v1 outside /api/v1 and outside the user auth, because it has its own guard.
//
// OFF by default: it answers only when the environment variable HUB_INTERNAL_DOISOAT_TOKEN is non-empty (read on
// every request). That value is the shared machine-to-machine bearer token (one per environment, kept in secrets/,
// never logged). While it is empty every path under /internal/ answers the same 404 as an unknown route.
// It is also loopback only: the nginx of every public host must answer 404 on /internal/ as well.

const internalDoisoatPrefix = "/internal/doisoat/v1"

// doisoatAccessPermission: who may sign in to the Đối soát app (granted to Admin only; roles_fixed.go gives Admin all).
const doisoatAccessPermission = "doisoat.access"

// Wrong-token attempts per minute before everyone is slowed to 429.
var internalDoisoatLimiter = &windowLimiter{hits: map[string][]time.Time{}}

type internalActingKey struct{}

func (s *Server) internalDoisoatRoutes() http.Handler {
	r := chi.NewRouter()
	r.Use(s.internalDoisoatGuard)
	r.Get("/ping", func(w http.ResponseWriter, r *http.Request) {
		env := "prod"
		if DoisoatApp {
			env = "doisoat"
		} else if UATMode {
			env = "uat"
		}
		platformhttp.WriteData(w, http.StatusOK, map[string]any{"ok": true, "env": env})
	})
	r.Get("/users/{id}/access", s.idUserAccess)
	r.Get("/cases", s.idCases)
	return r
}

func internalDoisoatLoopback(r *http.Request) bool {
	for _, h := range []string{"X-Forwarded-For", "X-Real-IP", "CF-Connecting-IP", "Forwarded"} {
		if r.Header.Get(h) != "" {
			return false
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (s *Server) internalDoisoatGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := os.Getenv("HUB_INTERNAL_DOISOAT_TOKEN")
		if token == "" || !internalDoisoatLoopback(r) {
			http.NotFound(w, r) // exactly like an unknown route
			return
		}
		got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
			if !internalDoisoatLimiter.allow("bad-token", 30, time.Minute) {
				tooMany(w, r)
				return
			}
			time.Sleep(300 * time.Millisecond)
			platformhttp.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "invalid token")
			return
		}
		if raw := strings.TrimSpace(r.Header.Get("X-Acting-User")); raw != "" {
			uid, err := uuid.Parse(raw)
			if err != nil {
				badRequest(w, r, "X-Acting-User must be a UUID")
				return
			}
			ctx := platformhttp.WithUser(r.Context(), uid)
			ctx = context.WithValue(ctx, internalActingKey{}, uid)
			// Same context a signed-in request has, so s.can / s.dataScope work for that person.
			if tenant, member, ok := s.internalMembership(r, uid); ok {
				ctx = platformhttp.WithTenant(ctx, tenant, member)
			}
			r = r.WithContext(ctx)
		}
		next.ServeHTTP(w, r)
	})
}

// internalActingUser: the person named in X-Acting-User, if any.
func internalActingUser(r *http.Request) (uuid.UUID, bool) {
	id, ok := r.Context().Value(internalActingKey{}).(uuid.UUID)
	return id, ok
}

// internalMembership: the person's active tenant membership (X-Tenant-ID picks one if there are several).
func (s *Server) internalMembership(r *http.Request, uid uuid.UUID) (tenant, member uuid.UUID, ok bool) {
	if s.q == nil {
		return
	}
	rows, err := s.q.ListMembershipsByUser(r.Context(), uid)
	if err != nil {
		return
	}
	want, _ := uuid.Parse(strings.TrimSpace(r.Header.Get("X-Tenant-ID")))
	for _, m := range rows {
		if m.Status == "active" && m.TenantStatus == "active" && (want == uuid.Nil || m.TenantID == want) {
			return m.TenantID, m.ID, true
		}
	}
	return
}

// GET /users/{id}/access — may this person enter the Đối soát app, and with what rights and data scope.
func (s *Server) idUserAccess(w http.ResponseWriter, r *http.Request) {
	uid, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		badRequest(w, r, "id must be a UUID")
		return
	}
	out := map[string]any{"allowed": false, "role": "", "permissions": []string{}, "scope_all": false, "name": "", "email": ""}
	user, err := s.q.GetUserByID(r.Context(), uid)
	if err != nil {
		platformhttp.WriteData(w, http.StatusOK, out) // unknown person: simply not allowed
		return
	}
	out["name"], out["email"] = user.DisplayName, user.Email
	tenant, member, ok := s.internalMembership(r, uid)
	if !ok || user.Status != "active" {
		platformhttp.WriteData(w, http.StatusOK, out)
		return
	}
	ctx := platformhttp.WithTenant(platformhttp.WithUser(r.Context(), uid), tenant, member)
	r = r.WithContext(ctx)
	decisions, scope, err := s.authz(r)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	perms := []string{}
	for key, d := range decisions {
		if d.Allowed {
			perms = append(perms, key)
		}
	}
	sort.Strings(perms)
	out["permissions"], out["scope"] = perms, scope
	var roles []string
	if rows, err := s.lite.db.QueryContext(ctx, `SELECT r.name FROM user_roles ur JOIN roles r ON r.id = ur.role_id WHERE ur.tenant_user_id = ? ORDER BY r.name`, member.String()); err == nil {
		for rows.Next() {
			var n string
			if rows.Scan(&n) == nil {
				roles = append(roles, n)
			}
		}
		rows.Close()
	}
	out["role"] = strings.Join(roles, ", ")
	out["scope_all"] = s.dataScope(r).All
	out["allowed"] = decisions[doisoatAccessPermission].Allowed
	platformhttp.WriteData(w, http.StatusOK, out)
}
