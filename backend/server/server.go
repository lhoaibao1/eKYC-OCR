package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/3rdvn/affiliate-saas/backend/internal/artifact"
	"github.com/3rdvn/affiliate-saas/backend/internal/auth"
	"github.com/3rdvn/affiliate-saas/backend/internal/signing"
	"github.com/3rdvn/affiliate-saas/internal/platform/config"
	platformhttp "github.com/3rdvn/affiliate-saas/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

const sessionCookie = "saas_session"

type Server struct {
	log       *slog.Logger
	pool      *pgxpool.Pool
	q         *dbgen.Queries
	cfg       config.Config
	dummyHash string
	blobs     *artifact.Local
	signer    *signing.Signer
}

func New(cfg config.Config, log *slog.Logger, pool *pgxpool.Pool) (*Server, error) {
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	dummy, err := auth.HashPassword("timing-pad-password")
	if err != nil {
		return nil, err
	}
	var blobs *artifact.Local
	if strings.TrimSpace(cfg.ArtifactDir) != "" {
		blobs, err = artifact.Open(cfg.ArtifactDir)
		if err != nil {
			return nil, err
		}
	}
	signer, err := signing.Load(cfg.SigningKeySource, cfg.SigningKeyID, cfg.SigningPrivateKey, cfg.SigningPrivateKeyFile)
	if err != nil {
		return nil, err
	}
	return &Server{log: log, pool: pool, q: dbgen.New(pool), cfg: cfg, dummyHash: dummy, blobs: blobs, signer: signer}, nil
}

func (s *Server) Handler() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Use(platformhttp.SecurityHeaders)
	r.Use(platformhttp.RequestIDMiddleware)
	r.Use(platformhttp.AccessLog(s.log))
	r.Get("/healthz", s.healthz)
	r.Get("/readyz", s.readyz)
	r.Route("/api/v1", func(r chi.Router) {
		r.Post("/auth/login", s.login)
		r.Post("/auth/logout", s.logout)
		r.Get("/track/{code}", s.trackClick)
		r.Get("/postbacks/{token}", s.receivePostback)
		r.Post("/postbacks/{token}", s.receivePostback)
		r.Get("/open/ping", s.openPing)
		r.Post("/open/instance/register", s.registerInstallation)
		r.Post("/open/instance/heartbeat", s.heartbeatInstallation)
		r.Put("/open/instance/version", s.reportInstallationVersion)
		r.Get("/open/instance/update-policy", s.installationUpdatePolicy)
		r.Get("/open/instance/update-download", s.downloadInstallation)
		r.Get("/open/release-key", s.releaseKey)
		r.Get("/open/conversions", s.openConversions)
		r.Get("/meta", s.publicMeta)
		r.Group(func(r chi.Router) {
			r.Use(s.requireSession)
			r.Get("/auth/me", s.me)
			r.Route("/control", func(r chi.Router) {
				r.Use(s.requirePlatform)
				r.Get("/modules", s.listModules)
				r.Get("/plans", s.listPlans)
				r.Post("/plans", s.createPlan)
				r.Get("/tenants", s.listTenants)
				r.Post("/tenants", s.createTenant)
				r.Post("/tenants/{id}/status", s.setTenantStatus)
				r.Get("/tenants/{id}/usage", s.controlTenantUsage)
				r.Get("/tenants/{id}/branding", s.getControlBranding)
				r.Put("/tenants/{id}/branding", s.putControlBranding)
				r.Post("/licenses", s.createLicense)
				r.Get("/api-licenses", s.listControlAPILicenses)
				r.Post("/api-licenses", s.controlCreateAPILicense)
				r.Put("/api-licenses/{id}", s.controlUpdateAPILicense)
				r.Post("/api-licenses/{id}/rotate", s.controlRotateAPILicense)
				r.Get("/domains", s.listControlDomains)
				r.Post("/domains", s.createControlDomain)
				r.Post("/domains/{id}/status", s.setDomainStatus)
				r.Post("/notifications", s.controlNotify)
				r.Get("/usage", s.listUsage)
				r.Get("/audit", s.listAudit)
				r.Get("/releases", s.listReleases)
				r.Post("/releases", s.createRelease)
				r.Get("/releases/{id}", s.getRelease)
				r.Put("/releases/{id}", s.updateRelease)
				r.Post("/releases/{id}/candidate", s.candidateRelease)
				r.Post("/releases/{id}/approve", s.approveRelease)
				r.Post("/releases/{id}/publish", s.publishRelease)
				r.Post("/releases/{id}/retire", s.retireRelease)
				r.Post("/releases/{id}/artifact", s.attachArtifact)
				r.Get("/releases/{id}/artifact", s.getArtifact)
				r.Get("/instances", s.listInstances)
				r.Post("/instances", s.registerInstance)
				r.Get("/instances/{id}", s.getInstance)
				r.Get("/instances/{id}/update-policy", s.instanceUpdatePolicy)
				r.Get("/instances/{id}/updates", s.listInstanceUpdates)
				r.Put("/instances/{id}", s.placeInstance)
				r.Put("/instances/{id}/version", s.setInstanceVersion)
				r.Post("/instances/{id}/heartbeat", s.heartbeatInstance)
				r.Post("/instances/{id}/suspend", s.suspendInstance)
				r.Post("/instances/{id}/revoke", s.revokeInstance)
			})
			r.Route("/tenant", func(r chi.Router) {
				r.Use(s.requireTenant)
				r.Get("/context", s.tenantContext)
				r.Get("/authz", s.tenantAuthz)
				r.Get("/members", s.listMembers)
				r.Post("/members", s.createMember)
				r.Put("/members/{memberID}/roles", s.setMemberRoles)
				r.Put("/members/{memberID}/overrides", s.setOverride)
				r.Get("/roles", s.listRoles)
				r.Post("/roles", s.createRole)
				r.Get("/modules/{module}", s.moduleProbe)
				r.Get("/branding", s.getTenantBranding)
				r.Put("/branding", s.putTenantBranding)
				r.Get("/domains", s.listTenantDomains)
				r.Post("/domains", s.createTenantDomain)
				r.Get("/notifications", s.listNotifications)
				r.Post("/notifications/{id}/read", s.readNotification)
				r.Get("/audit", s.listTenantAudit)
				r.Get("/usage", s.tenantUsage)
				r.Get("/api-licenses", s.listAPILicenses)
				r.Post("/api-licenses", s.createAPILicense)
				r.Post("/api-licenses/{id}/revoke", s.revokeAPILicense)
				r.Get("/update", s.tenantUpdateStatus)
				r.Post("/update", s.tenantUpdateRun)
			})
			r.Group(func(r chi.Router) {
				r.Use(s.requireTenant)
				r.Get("/advertisers", s.listAdvertisers)
				r.Post("/advertisers", s.createAdvertiser)
				r.Get("/advertisers/{id}", s.getAdvertiser)
				r.Put("/advertisers/{id}", s.updateAdvertiser)
				r.Get("/projects", s.listProjects)
				r.Post("/projects", s.createProject)
				r.Get("/projects/{id}", s.getProject)
				r.Put("/projects/{id}", s.updateProject)
				r.Put("/projects/{id}/integration", s.putIntegration)
				r.Get("/campaigns", s.listCampaigns)
				r.Post("/campaigns", s.createCampaign)
				r.Get("/campaigns/{id}", s.getCampaign)
				r.Put("/campaigns/{id}", s.updateCampaign)
				r.Post("/campaigns/{id}/token", s.rotatePostbackToken)
				r.Get("/campaigns/{id}/memberships", s.listMemberships)
				r.Put("/campaigns/{id}/memberships", s.upsertMembership)
				r.Get("/campaigns/{id}/postbacks", s.listPostbacks)
				r.Get("/publishers", s.listPublishers)
				r.Post("/publishers", s.createPublisher)
				r.Get("/publishers/{id}", s.getPublisher)
				r.Put("/publishers/{id}", s.updatePublisher)
				r.Get("/tracking-links", s.listTrackingLinks)
				r.Post("/tracking-links", s.createTrackingLink)
				r.Put("/tracking-links/{id}", s.setTrackingLinkStatus)
				r.Get("/clicks", s.listClicks)
				r.Get("/conversions", s.listConversions)
				r.Get("/leads", s.listLeads)
				r.Get("/finance/earnings", s.listEarnings)
				r.Get("/finance/ledger", s.listLedgerHTTP)
				r.Get("/finance/balance", s.publisherBalance)
				r.Post("/finance/adjustments", s.createAdjustment)
				r.Get("/payouts", s.listPayouts)
				r.Post("/payouts", s.createPayout)
				r.Get("/reports/summary", s.reportSummary)
			})
		})
	})
	return r
}

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	platformhttp.WriteData(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) readyz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.pool.Ping(ctx); err != nil {
		platformhttp.WriteError(w, r, http.StatusServiceUnavailable, "not_ready", "database unavailable")
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]string{"status": "ready"})
}

func (s *Server) requireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookie)
		if err != nil || cookie.Value == "" {
			platformhttp.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "sign in required")
			return
		}
		sess, err := s.q.GetActiveSession(r.Context(), hashToken(cookie.Value))
		if err != nil {
			platformhttp.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "sign in required")
			return
		}
		user, err := s.q.GetUserByID(r.Context(), sess.UserID)
		if err != nil || user.Status != "active" {
			platformhttp.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "sign in required")
			return
		}
		ctx := platformhttp.WithUser(r.Context(), user.ID)
		if pu, err := s.q.GetPlatformUser(r.Context(), user.ID); err == nil {
			ctx = platformhttp.WithPlatformRole(ctx, pu.Role)
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *Server) requirePlatform(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if platformhttp.PlatformRole(r.Context()) == "" {
			platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "control plane only")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func platformAllows(role, action string) bool {
	switch role {
	case "owner":
		return true
	case "operator":
		switch action {
		case "tenants.read", "tenants.write", "licenses.write", "licenses.read", "modules.read", "usage.read", "audit.read", "plans.read", "domains.read", "domains.write", "api_licenses.write", "releases.read", "releases.write", "instances.read", "instances.write":
			return true
		}
	case "billing":
		switch action {
		case "plans.read", "plans.write", "usage.read", "licenses.read", "modules.read", "tenants.read":
			return true
		}
	case "support":
		return strings.HasSuffix(action, ".read")
	}
	return false
}

func (s *Server) requireAction(w http.ResponseWriter, r *http.Request, action string) bool {
	if platformAllows(platformhttp.PlatformRole(r.Context()), action) {
		return true
	}
	platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing control-plane permission")
	return false
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func newToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func (s *Server) setSessionCookie(w http.ResponseWriter, token string, exp time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.cfg.AppEnv == "production",
		Expires:  exp,
	})
}

func clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: "", Path: "/", HttpOnly: true,
		MaxAge: -1, Expires: time.Unix(0, 0),
	})
}

func conflict(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

func checkViolation(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23514"
}

func badRequest(w http.ResponseWriter, r *http.Request, msg string) {
	platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", msg)
}

func writeInternal(w http.ResponseWriter, r *http.Request, err error) {
	slog.Default().Error("request failed", "err", err.Error(), "request_id", platformhttp.RequestID(r.Context()))
	platformhttp.WriteError(w, r, http.StatusInternalServerError, "internal", "internal error")
}
