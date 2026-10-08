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
	"sync"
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
	notifyWG  sync.WaitGroup // Zalo messages still being sent
	live      *liveHub       // pages waiting for "data changed" events (live.go)
	log       *slog.Logger
	pool      *pgxpool.Pool
	q         *dbgen.Queries
	cfg       config.Config
	dummyHash string
	blobs     *artifact.Local
	signer    *signing.Signer
	lite      *liteDB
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
	lite, err := openLite("data/hub.sqlite")
	if err != nil {
		return nil, err
	}
	if err := lite.seed(context.Background(), pool); err != nil {
		return nil, err
	}
	if err := ensureAppearanceColumns(context.Background(), pool); err != nil {
		return nil, err
	}
	if err := ensureAccessLog(context.Background(), pool); err != nil {
		return nil, err
	}
	(&Server{pool: pool}).ensureClickLinkKey(context.Background())  // tracking links moved to SQLite
	(&Server{pool: pool}).ensureSplitEarnings(context.Background()) // migrations/0016: one order, several earnings
	(&Server{pool: pool}).ensureWallet(context.Background())        // migrations/0018: balances from the owner's files, withdrawals
	if err := ensureTenantRoles(context.Background(), lite, pool); err != nil {
		return nil, err
	}
	if err := ensureMemberNumbers(context.Background(), lite, pool); err != nil {
		return nil, err
	}
	if err := ensurePostbackCatalog(context.Background(), lite); err != nil {
		return nil, err
	}
	return &Server{log: log, pool: pool, q: dbgen.New(pool), cfg: cfg, dummyHash: dummy, blobs: blobs, signer: signer, lite: lite, live: newLiveHub()}, nil
}

func (s *Server) Handler() http.Handler {
	r := chi.NewRouter()
	r.Use(zaloCORS)
	r.Use(middleware.Recoverer)
	r.Use(platformhttp.SecurityHeaders)
	r.Use(platformhttp.RequestIDMiddleware)
	r.Use(platformhttp.AccessLog(s.log))
	r.Get("/healthz", s.healthz)
	r.Get("/readyz", s.readyz)
	r.Route("/api/v1", func(r chi.Router) {
		r.Post("/auth/login", s.login)
		r.Post("/auth/login/2fa", s.login2FA)
		r.Post("/auth/zalo/mini", s.zaloMiniLogin)
		r.Post("/auth/logout", s.logout)
		r.Get("/auth/oauth/providers", s.oauthProviders)
		r.Get("/auth/sso/pending", s.getSSOPending)
		r.Delete("/auth/sso/pending", s.cancelSSOPending)
		r.Post("/auth/sso/complete", s.completeSSOSignup)
		r.Get("/auth/signup", s.signupStatus)
		r.Post("/auth/signup", s.signup)
		r.Post("/auth/signup/resend", s.resendSignup)
		r.Get("/auth/signup/confirm", s.checkSignupToken)
		r.Post("/auth/signup/confirm", s.confirmSignup)
		r.Get("/auth/signup/referrer", s.lookupReferral)
		r.Get("/auth/password/forgot", s.passwordResetStatus)
		r.Post("/auth/password/forgot", s.forgotPassword)
		r.Get("/auth/password/reset", s.checkResetToken)
		r.Post("/auth/password/reset", s.resetPassword)
		r.Get("/auth/email-change", s.checkEmailChange)
		r.Post("/auth/email-change", s.confirmEmailChange)
		r.Get("/auth/oauth/{provider:google|microsoft|zalo}/start", s.oauthStart)
		r.Get("/auth/oauth/{provider:google|microsoft|zalo}/callback", s.oauthCallback)
		r.Get("/auth/oauth/zalo/site-verify/{code}", s.zaloSiteVerify)
		r.Get("/track/{code}", s.trackClick)
		r.Get("/domain-probe", s.domainProbe)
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
		r.Get("/appearance", s.getPublicAppearance)
		r.Get("/ref/banks", s.refBanks)
		r.Get("/ref/provinces", s.refProvincesList)
		r.Get("/ref/provinces/{code}/wards", s.refWardsList)
		r.Get("/ref/id-issuers", s.refIDIssuers)
		r.Get("/ref/address", s.refConvertAddress)
		// The same reference lists for the eKYC site, which only reaches /api/v1/ekyc/.
		r.Get("/ekyc/ref/provinces", s.refProvincesList)
		r.Get("/ekyc/ref/provinces/{code}/wards", s.refWardsList)
		r.Get("/ekyc/ref/id-issuers", s.refIDIssuers)
		r.Get("/ekyc/ref/address", s.refConvertAddress)
		r.Get("/legal/{kind:privacy|terms}", s.getLegalPage)
		r.Get("/zalo/data-webhook", s.zaloDataWebhook)
		r.Post("/zalo/data-webhook", s.zaloDataWebhook)
		r.Post("/zalo/bot-webhook", s.zaloBotWebhook)
		r.Get("/brand-assets/{name}", s.getBrandAsset)
		r.Get("/campaign-art/{name}", s.getCampaignArt)
		// The eKYC site: a one-time link opens an eKYC-only session (see ekyc_http.go).
		r.Post("/ekyc/open", s.ekycOpen)
		r.Group(func(r chi.Router) {
			r.Use(s.ekycAuth)
			r.Get("/ekyc/me", s.ekycMe)
			r.Post("/ekyc/challenge", s.ekycChallenge)
			r.Post("/ekyc/phone-link", s.ekycPhoneLink)
			r.Post("/ekyc/progress", s.ekycProgress)
			r.Post("/ekyc/phone-link/cancel", s.ekycPhoneCancel)
			r.Post("/ekyc/submit", s.submitKYC)
		})
		r.Group(func(r chi.Router) {
			r.Use(s.requireSession)
			r.Get("/auth/me", s.me)
			r.Post("/session/touch", s.touchSession)
			r.Put("/auth/ui-pref", s.putUIPref)
			r.Get("/avatars/{userID}", s.getAvatar)
			r.Get("/auth/identities", s.listOwnIdentities)
			r.Delete("/auth/identities/{provider}", s.unlinkOwnIdentity)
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
				r.Get("/live", s.liveStream)
				r.Get("/account", s.getAccount)
				r.Post("/account/avatar", s.putOwnAvatar)
				r.Delete("/account/avatar", s.deleteOwnAvatar)
				r.Get("/account/referral", s.myReferral)
				r.Put("/account", s.putAccount)
				r.Post("/account/password", s.changeOwnPassword)
				r.Post("/account/email", s.requestEmailChange)
				r.Post("/account/visit", s.recordVisit)
				r.Get("/account/access", s.ownAccess)
				r.Get("/account/kyc", s.getOwnKYC)
				r.Post("/account/kyc/handoff", s.kycHandoff)
				r.Post("/account/kyc/handoff/cancel", s.kycHandoffCancel)
				r.Get("/twofa-settings", s.getTwofaSettings)
				r.Put("/twofa-settings", s.putTwofaSettings)
				r.Get("/session-settings", s.getSessionSettings)
				r.Put("/session-settings", s.putSessionSettings)
				r.Get("/account/2fa", s.get2FA)
				r.Post("/account/2fa/setup", s.setup2FA)
				r.Post("/account/2fa/enable", s.enable2FA)
				r.Post("/account/2fa/disable", s.disable2FA)
				r.Post("/account/2fa/recovery", s.newRecoveryCodes)
				r.Get("/ekyc-settings", s.getEKYCSettings)
				r.Put("/ekyc-settings", s.putEKYCSettings)
				r.Get("/account/kyc/{side:front|back|portrait|portrait_left|portrait_right|step_[0-9]}", s.ownKYCImage)
				r.Get("/kyc", s.listKYC)
				r.Get("/kyc/{userID}/{side:front|back|portrait|portrait_left|portrait_right|step_[0-9]}", s.kycImage)
				r.Post("/kyc/{userID}/review", s.reviewKYC)
				r.Post("/kyc/{userID}/request", s.requestKYC)
				r.Post("/kyc/{userID}/exempt", s.exemptKYC)
				r.Post("/account/api-key", s.rotateOwnAPIKey)
				r.Delete("/account/api-key", s.revokeOwnAPIKey)
				r.Get("/permissions", s.listPermissionKeys)
				r.Get("/authz", s.tenantAuthz)
				r.Get("/members", s.listMembers)
				r.Post("/members", s.createMember)
				r.Put("/members/{memberID}/roles", s.setMemberRoles)
				r.Put("/members/{memberID}/overrides", s.putMemberOverrides)
				r.Get("/groups", s.listGroups)
				r.Post("/groups", s.saveGroup)
				r.Put("/groups/{gid}", s.saveGroup)
				r.Delete("/groups/{gid}", s.deleteGroup)
				r.Get("/table-columns/{table}", s.getTableColumns)
				r.Put("/table-columns/{table}", s.putTableColumns)
				r.Get("/nav-layout", s.getNavLayout)
				r.Put("/nav-layout", s.putNavLayout)
				r.Get("/sign-in-settings", s.getOAuthSettings)
				r.Put("/sign-in-settings", s.putOAuthSettings)
				r.Get("/signup-settings", s.getSignupSettings)
				r.Put("/signup-settings", s.putSignupSettings)
				r.Post("/signup-settings/test-email", s.testSignupMail)
				r.Get("/zalo-bot", s.getZaloBot)
				r.Get("/domain-config", s.getDomains)
				r.Put("/domain-config", s.putDomains)
				r.Post("/domain-config/check", s.checkDomain)
				r.Get("/order-statuses", s.getOrderStatuses)
				r.Put("/order-statuses", s.putOrderStatuses)
				r.Get("/lead-fields", s.getLeadFields)
				r.Put("/lead-fields", s.putLeadFields)
				r.Get("/zalo-notify", s.getNotifySettings)
				r.Put("/zalo-notify", s.putNotifySettings)
				r.Post("/zalo-notify/test", s.testNotify)
				r.Put("/zalo-bot", s.putZaloBot)
				r.Get("/account/zalo", s.getOwnZalo)
				r.Post("/account/zalo/code", s.newZaloCode)
				r.Delete("/account/zalo", s.unlinkOwnZalo)
				r.Post("/account/zalo/test", s.testOwnZalo)
				r.Get("/smtp-profiles", s.getSMTPProfiles)
				r.Post("/smtp-profiles", s.putSMTPProfile)
				r.Put("/smtp-profiles/{pid}", s.putSMTPProfile)
				r.Delete("/smtp-profiles/{pid}", s.deleteSMTPProfile)
				r.Post("/smtp-profiles/{pid}/test", s.testSMTPProfile)
				r.Put("/smtp-routes", s.putSMTPRoutes)
				r.Get("/mail-templates", s.getMailTemplates)
				r.Put("/mail-templates", s.putMailTemplates)
				r.Post("/mail-templates/preview", s.previewMailTemplate)
				r.Get("/mail-design", s.getMailDesign)
				r.Get("/legal", s.getLegalSettings)
				r.Put("/legal", s.putLegalSettings)
				r.Put("/mail-design", s.putMailDesign)
				r.Post("/mail-design/logo", s.uploadMailLogo)
				r.Get("/roles", s.listRoles)
				r.Put("/roles/{roleID}", s.putRolePermissions)
				r.Get("/modules/{module}", s.moduleProbe)
				r.Get("/branding", s.getTenantBranding)
				r.Put("/appearance", s.putAppearance)
				r.Post("/appearance/asset", s.uploadBrandAsset)
				r.Delete("/appearance/asset", s.clearBrandAsset)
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
				r.Use(s.advertiserGuard) // role Advertiser: only their own advertiser, projects and campaigns
				r.Get("/advertisers", s.listAdvertisers)
				r.Post("/advertisers", s.createAdvertiser)
				r.Get("/advertisers/{id}", s.getAdvertiser)
				r.Put("/advertisers/{id}", s.updateAdvertiser)
				r.Delete("/advertisers/{id}", s.deleteAdvertiser)
				r.Get("/advertisers/{id}/profile", s.getAdvertiserProfile)
				r.Put("/advertisers/{id}/profile", s.putAdvertiserProfile)
				r.Post("/advertisers/{id}/logo", s.uploadAdvertiserLogo)
				r.Delete("/advertisers/{id}/logo", s.uploadAdvertiserLogo)
				r.Get("/postback-templates/{source}", s.getPostbackCatalog)
				r.Get("/projects", s.listProjects)
				r.Post("/projects", s.createProject)
				r.Get("/projects/{id}", s.getProject)
				r.Put("/projects/{id}", s.updateProject)
				r.Delete("/projects/{id}", s.deleteProject)
				r.Put("/projects/{id}/integration", s.putIntegration)
				r.Get("/projects/{id}/config", s.getProjectConfig)
				r.Get("/projects/{id}/integration", s.getIntegration)
				r.Get("/projects/{id}/report", s.getProjectReport)
				r.Put("/projects/{id}/report", s.putProjectReport)
				r.Get("/projects/{id}/status-map", s.getProjectStatusMap)
				r.Put("/projects/{id}/status-map", s.putProjectStatusMap)
				r.Get("/projects/{id}/billing", s.getProjectBilling)
				r.Put("/projects/{id}/billing", s.putProjectBilling)
				r.Get("/projects/{id}/billing/estimate", s.projectBillingEstimate)
				r.Get("/projects/{id}/sync", s.getPartnerSync)
				r.Put("/projects/{id}/sync", s.putPartnerSync)
				r.Post("/projects/{id}/sync/run", s.runPartnerSyncNow)
				r.Post("/projects/{id}/sync/preview", s.previewPartnerSync)
				r.Post("/projects/{id}/sync/statuses", s.partnerStatusValues)
				r.Get("/campaigns/{id}/postback-link", s.getPostbackLink)
				r.Get("/search", s.searchHub)
				r.Get("/campaigns", s.listCampaigns)
				r.Get("/catalog-banners", s.listCatalogBanners)
				r.Get("/catalog-banner-style", s.getBannerStyle)
				r.Get("/catalog-industries", s.listIndustries)
				r.Post("/catalog-industries", s.createIndustry)
				r.Put("/catalog-industries/order", s.orderIndustries)
				r.Put("/catalog-industries/{iid}", s.updateIndustry)
				r.Delete("/catalog-industries/{iid}", s.deleteIndustry)
				r.Post("/catalog-banners", s.createCatalogBanner)
				r.Delete("/catalog-banners/{bid}", s.deleteCatalogBanner)
				r.Put("/catalog-banners/{bid}/image", s.replaceCatalogBannerImage)
				r.Put("/catalog-banner-style", s.putBannerStyle)
				r.Post("/campaigns", s.createCampaign)
				r.Get("/campaigns/code/{code}", s.campaignByCode)
				r.Get("/campaigns/{id}", s.getCampaign)
				r.Put("/campaigns/{id}", s.updateCampaign)
				r.Post("/campaigns/{id}/status", s.setCampaignStatus)
				r.Put("/campaigns/{id}/offer", s.putCampaignOffer)
				r.Get("/pricing/members", s.listPricingMembers)
				r.Get("/pricing/members/{member}", s.getMemberPricing)
				r.Put("/pricing/members/{member}", s.putMemberPricing)
				r.Get("/commission-split", s.getCommissionSplit)
				r.Put("/commission-split/{campaign}/{member}", s.putCommissionSplit)
				r.Delete("/commission-split/{campaign}/{member}", s.putCommissionSplit)
				r.Get("/my-rates", s.getMyRates)
				r.Get("/campaigns/{id}/field-map", s.getCampaignFieldMap)
				r.Put("/campaigns/{id}/field-map", s.putCampaignFieldMap)
				r.Post("/campaigns/{id}/banner", s.uploadCampaignBanner)
				r.Post("/campaigns/{id}/content-image", s.uploadContentImage)
				r.Delete("/campaigns/{id}/banner", s.deleteCampaignBanner)
				r.Put("/campaigns/{id}/banner/order", s.orderCampaignBanners)
				r.Post("/campaigns/{id}/token", s.rotatePostbackToken)
				r.Get("/campaigns/{id}/memberships", s.listMemberships)
				r.Put("/campaigns/{id}/memberships", s.upsertMembership)
				r.Get("/campaigns/{id}/join", s.campaignJoin)
				r.Get("/campaigns/{id}/comments", s.listComments)
				r.Post("/campaigns/{id}/comments", s.postComment)
				r.Delete("/campaigns/{id}/comments/{cid}", s.deleteComment)
				r.Put("/campaigns/{id}/rating", s.putRating)
				r.Get("/campaigns-joined", s.joinedCampaigns)
				r.Post("/campaigns/{id}/join", s.campaignJoin)
				r.Get("/campaigns/{id}/postbacks", s.listPostbacks)
				r.Get("/publishers", s.listPublishers)
				r.Post("/publishers", s.createPublisher)
				r.Get("/publishers/{id}", s.getPublisher)
				r.Get("/publishers/{id}/profile", s.memberView)
				r.Put("/publishers/{id}", s.updatePublisher)
				r.Delete("/publishers/{id}", s.deletePublisher)
				r.Post("/publishers/{id}/2fa/reset", s.reset2FAFor)
				r.Post("/publishers/{id}/resend-mail", s.resendMemberMail)
				r.Put("/publishers/{id}/access", s.setMemberAccess)
				r.Get("/tracking-links", s.listTrackingLinks)
				r.Post("/tracking-links", s.createTrackingLink)
				r.Put("/tracking-links/{id}", s.setTrackingLinkStatus)
				r.Get("/clicks", s.listClicks)
				r.Get("/conversions", s.listConversions)
				r.Get("/leads", s.listLeads)
				r.Put("/leads/{id}/status", s.processLead)
				r.Get("/deeplink-leads", s.listDeeplinkLeads)
				r.Get("/upl", s.listUPL)
				r.Post("/upl", s.createUPL)
				r.Put("/upl/{id}", s.patchUPL)
				r.Get("/tktt", s.listTKTT)
				r.Post("/tktt", s.createTKTT)
				r.Put("/tktt/{id}", s.patchTKTT)
				r.Get("/lost-orders", s.listLostOrders)
				r.Post("/lost-orders", s.createLostOrder)
				r.Put("/lost-orders/{id}", s.advanceLostOrder)
				r.Get("/finance/earnings", s.listEarnings)
				r.Get("/finance/ledger", s.listLedgerHTTP)
				r.Get("/finance/balance", s.publisherBalance)
				r.Post("/finance/adjustments", s.createAdjustment)
				r.Get("/payouts", s.listPayoutSlips)
				r.Get("/payouts/template.xlsx", s.payoutTemplate)
				r.Post("/payouts/import", s.importPayouts)
				r.Get("/wallet", s.getWallet)
				r.Post("/wallet/withdraw", s.requestWithdraw)
				r.Post("/wallet/withdrawals/{id}/cancel", s.cancelMyWithdrawal)
				r.Get("/wallet-admin", s.walletAdmin)
				r.Post("/withdrawals/{id}/paid", s.markWithdrawalPaid)
				r.Post("/withdrawals/{id}/reject", s.rejectWithdrawal)
				r.Delete("/wallet-credits/{id}", s.deleteWalletCredit)
				r.Post("/payouts/run", s.runPayoutsNow)
				r.Get("/payouts/{id}", s.getPayoutSlip)
				r.Post("/payouts/{id}/paid", s.markPayoutPaid)
				r.Post("/payouts/{id}/cancel", s.cancelPayoutSlip)
				r.Delete("/payouts/{id}/lines/{earning}", s.removePayoutLine)
				r.Post("/payouts/release/{publisher}", s.releaseHeld)
				r.Get("/payout-settings", s.getPayoutSettings)
				r.Put("/payout-settings", s.putPayoutSettings)
				r.Get("/reports/summary", s.reportSummary)
				r.Get("/dashboard/overview", s.dashboardOverview)
				r.Get("/dashboard/series", s.dashboardSeries)
				r.Post("/export.xlsx", s.exportTable)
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
		raw := ""
		if cookie, err := r.Cookie(sessionCookie); err == nil {
			raw = cookie.Value
		}
		if raw == "" {
			raw = bearerToken(r)
		}
		if raw == "" {
			platformhttp.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "sign in required")
			return
		}
		sess, err := s.q.GetActiveSession(r.Context(), hashToken(raw))
		if err != nil {
			platformhttp.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "sign in required")
			return
		}
		if !s.checkIdle(w, r, sess.ID) {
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

func bearerToken(r *http.Request) string {
	h := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(h) < 8 || !strings.EqualFold(h[:7], "bearer ") {
		return ""
	}
	return strings.TrimSpace(h[7:])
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
