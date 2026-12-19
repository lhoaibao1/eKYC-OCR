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
	"github.com/3rdvn/affiliate-saas/backend/internal/platform/config"
	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	"github.com/3rdvn/affiliate-saas/backend/internal/signing"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

const sessionCookie = "saas_session"

type Server struct {
	notifyWG  sync.WaitGroup // Zalo messages still being sent
	resyncing sync.Map       // project id → a sync started by a status-map change is running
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
	(&Server{pool: pool}).ensureClickLinkKey(context.Background())    // tracking links moved to SQLite
	(&Server{pool: pool}).ensureSplitEarnings(context.Background())   // migrations/0016: one order, several earnings
	(&Server{pool: pool}).ensureLostOrderFiles(context.Background())  // proof images for lost-order tickets
	(&Server{pool: pool}).ensureWallet(context.Background())          // migrations/0018: balances from the owner's files, withdrawals
	(&Server{pool: pool}).ensureReferralRewards(context.Background()) // migrations/0026: Mời CTV
	(&Server{pool: pool}).ensureStatusHistory(context.Background())   // order status log (trigger) for the order detail
	(&Server{pool: pool}).ensureInbox(context.Background())           // in-app notifications with links, phone push subscriptions
	(&Server{pool: pool}).ensureHubHidden(context.Background())       // migrations/0032: campaigns hidden from HUB (Admin's B2B)
	if err := ensureTenantRoles(context.Background(), lite, pool); err != nil {
		return nil, err
	}
	if err := ensureMemberNumbers(context.Background(), lite, pool); err != nil {
		return nil, err
	}
	if err := ensurePostbackCatalog(context.Background(), lite); err != nil {
		return nil, err
	}
	if err := lite.ensureContracts(context.Background()); err != nil { // contract_doc.template (2026-10-14) before anyone reads it
		return nil, err
	}
	srv := &Server{log: log, pool: pool, q: dbgen.New(pool), cfg: cfg, dummyHash: dummy, blobs: blobs, signer: signer, lite: lite, live: newLiveHub()}
	if cfg.AppEnv != "test" {
		goSafe("hot indexes", func() { srv.ensureHotIndexes(context.Background()) }) // migrations/0025
	}
	return srv, nil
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
	r.Mount("/internal/doisoat/v1", s.internalDoisoatRoutes()) // Đối soát app only; off unless HUB_INTERNAL_DOISOAT_TOKEN is set
	// Tích hợp API: Partner accounts read their orders with an API key, Authorization: Token (partner_api.go).
	r.Route("/api/partner/v1", func(r chi.Router) {
		r.Use(s.partnerAuth)
		r.Get("/ping", s.partnerPing)
		r.Get("/conversions", s.partnerConversions)
		r.Get("/orders", s.partnerConversions) // same as /conversions, for partners who call them orders
		r.Get("/campaigns", s.partnerCampaigns)
	})
	r.Route("/api/v1", func(r chi.Router) {
		r.Post("/auth/login", s.login)
		r.Post("/auth/login/2fa", s.login2FA)
		r.Post("/auth/passkey/start", s.passkeyLoginStart)
		r.Post("/auth/passkey/finish", s.passkeyLoginFinish)
		r.Post("/auth/passkey/known", s.passkeyKnown)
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
		r.Get("/auth/oauth/mini/{code}", s.oauthMiniResult)
		r.Get("/track/{code}", s.trackClick)
		r.Get("/intake/{click}", s.getIntakeForm)
		r.Post("/intake/{click}", s.submitIntakeForm)
		r.Get("/domain-probe", s.domainProbe)
		r.Get("/postbacks/{token}", s.receivePostback)
		r.Post("/postbacks/{token}", s.receivePostback)
		r.Get("/open/ping", s.openPing)
		r.Get("/app/release", s.appRelease)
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
		r.Get("/zalo/oa/callback", s.zaloOACallbackHTTP)
		r.Get("/public/zalo-oa/token", s.sharedZaloOAToken)
		r.Get("/doisoat/look", s.getDoisoatLook)
		r.Get("/brand-assets/{name}", s.getBrandAsset)
		r.Get("/brand", s.getBrandKit)
		r.Get("/pwa/manifest.webmanifest", s.pwaManifest)
		r.Get("/pwa/apple-touch-icon.png", s.pwaIcon)
		r.Get("/pwa/favicon", s.pwaFavicon)
		r.Get("/pwa/icon-{size}.png", s.pwaIcon)
		r.Get("/pwa/boot-{w}-{h}-{s}.png", s.pwaBoot)
		r.Get("/campaign-art/{name}", s.getCampaignArt)
		r.Get("/share-meta", s.getShareMeta)
		r.Get("/features", s.getFeatures)
		// Public check of a document 3RDVN signed (doc_sign.go).
		r.Get("/verify/{code}", s.verifyDocument)
		r.Post("/verify/{code}/file", s.verifyDocumentFile)
		// The eKYC site: a one-time link opens an eKYC-only session (see ekyc_http.go).
		r.Post("/ekyc/open", s.ekycOpen)
		r.Post("/ekyc/test/link", s.ekycTest(s.ekycTestLink))
		r.Get("/ekyc/test/results", s.ekycTest(s.ekycTestResults))
		r.Post("/ekyc/test/reset", s.ekycTest(s.ekycTestReset))
		// The contract site: a one-time link opens a signing session for one member (econtract_http.go).
		r.Post("/econtract/open", s.econtractOpen)
		r.Get("/econtract/me", s.econtractMe)
		r.Get("/econtract/file", s.econtractFile)
		r.Post("/econtract/otp", s.econtractOTP)
		r.Post("/econtract/sign", s.econtractSign)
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
			r.Post("/auth/identities/zalo/mini", s.linkOwnZaloMini)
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
				r.Get("/ai/status", s.getAIStatus)
				r.Put("/ai/persona", s.putAIPersona)
				r.Get("/ai/models", s.getEmberModels)
				r.Get("/ai/reports.xlsx", s.exportAIReport)
				r.Get("/ai/voices", s.getEmberVoices)
				r.Post("/ai/speech", s.speakEmber)
				r.Get("/ai/settings", s.getAISettings)
				r.Put("/ai/settings", s.putAISettings)
				r.Get("/ai/conversations", s.listAIThreads)
				r.Get("/ai/conversations/{id}", s.getAIThread)
				r.Delete("/ai/conversations/{id}", s.deleteAIThread)
				r.Post("/ai/chat", s.chatAI)
				r.Post("/ai/transcribe", s.transcribeAI)
				r.Get("/live", s.liveStream)
				r.Get("/account", s.getAccount)
				r.Post("/account/avatar", s.putOwnAvatar)
				r.Delete("/account/avatar", s.deleteOwnAvatar)
				r.Get("/account/referral", s.myReferral)
				r.Get("/account/referral/people", s.myReferralPeople) // Mời CTV (referral_reward.go)
				r.Get("/reconcile", s.getReconcile)
				r.Post("/reconcile/export", s.exportReconciliation)
				r.Get("/reconcile/publishers", s.reconcilePublishers)
				r.Post("/reconcile/assign", s.assignReconcilePublisher)
				r.Get("/reconcile/payments", s.listPartnerPayments)
				r.Get("/reconcile/cases/{id}/history", s.reconcileCaseHistory)
				r.Get("/reconcile/cases/{id}/assignments", s.caseAssignments)
				r.Get("/reconcile/commission-table", s.commissionTable)
				r.Get("/reconcile/commission-people", s.commissionPeople)
				r.Get("/reconcile/conversions", s.reconcileConversions)
				r.Post("/reconcile/conversions", s.createManualCase)
				r.Get("/reconcile/conversions/params", s.manualCaseParams)
				r.Get("/reconcile/conversions/clicks", s.manualCaseClicks)
				r.Post("/reconcile/import/inspect", s.inspectReportImport)
				r.Post("/reconcile/import/run", s.runReportImport)
				r.Patch("/reconcile/conversions/{id}", s.editCase)
				r.Get("/reconcile/cases/{id}/edits", s.caseEdits)
				r.Get("/reconcile/search", s.reconcileSearch)
				r.Get("/reconcile/logs", s.reconcileLogs)
				r.Post("/reconcile/payments", s.recordPartnerPayments)
				r.Delete("/reconcile/payments/{id}", s.deletePartnerPayment)
				r.Get("/finance/receipts", s.listReceipts)
				r.Post("/finance/receipts", s.createReceipt)
				r.Post("/finance/receipts/{id}/allocate", s.allocateReceipt)
				r.Get("/finance/receipts/{id}/allocations", s.receiptAllocations)
				r.Get("/finance/receipts/{id}/history", s.receiptHistory)
				r.Delete("/finance/receipts/{id}", s.deleteReceipt)
				r.Get("/finance/member-statements", s.listMemberStatements)
				r.Post("/finance/member-statements", s.makeMemberStatements)
				r.Get("/finance/member-statements/docs", s.listMemberStatementDocs)
				r.Post("/finance/member-statements/lock", s.lockMemberStatements)
				r.Post("/finance/member-statements/unlock", s.unlockMemberStatements)
				r.Post("/finance/member-statements/send", s.sendMemberStatements)
				r.Get("/finance/member-statements/{id}", s.getMemberStatement)
				r.Put("/finance/member-statements/{id}", s.updateMemberStatement)
				r.Get("/finance/member-statements/{id}/mail", s.previewMemberMail)
				r.Post("/finance/member-statements/{id}/rates", s.setMemberRates)
				r.Get("/finance/statements", s.listStatements)
				r.Post("/finance/statements", s.createStatement)
				r.Get("/finance/statements/{id}/items", s.statementItems)
				r.Get("/finance/statements/{id}/history", s.statementHistory)
				r.Get("/finance/statements/{id}/export", s.exportStatement)
				r.Post("/finance/statements/{id}/refresh", s.refreshStatement)
				r.Get("/finance/taxes", s.financeTaxReport)
				r.Put("/finance/statements/{id}", s.updateStatement)
				r.Delete("/finance/statements/{id}", s.deleteStatement)
				r.Post("/finance/statements/{id}/unlock", s.unlockStatement)
				r.Post("/finance/statements/{id}/receive", s.receiveStatement)
				r.Post("/finance/statements/{id}/move", s.moveStatementCase)
				r.Post("/finance/statements/{id}/moves/{move}/undo", s.undoCaseMove)
				r.Post("/finance/statements/{id}/adjustments", s.addStatementAdjustment)
				r.Delete("/finance/statements/{id}/adjustments/{adj}", s.deleteStatementAdjustment)
				r.Post("/finance/files", s.uploadFinanceFile)
				r.Get("/finance/files/{id}", s.getFinanceFile)
				r.Delete("/finance/files/{id}", s.deleteFinanceFile)
				r.Get("/finance/settings", s.getFinanceSettings)
				r.Put("/finance/settings", s.putFinanceSettings)
				r.Get("/finance/payout-plans", s.listPayoutPlans)
				r.Put("/finance/payout-plans/{project}", s.putPayoutPlan)
				r.Put("/finance/payout-plans/campaign/{campaign}", s.putCampaignPayoutPlan)
				r.Put("/doisoat/look", s.putDoisoatLook)
				r.Get("/finance/payout-candidates", s.payoutCandidates)
				r.Get("/finance/orders", s.listPaymentOrders)
				r.Post("/finance/orders", s.createPaymentOrder)
				r.Get("/finance/orders/{id}/lines", s.paymentOrderLines)
				r.Get("/finance/orders/{id}/bank-file", s.paymentOrderBankFile)
				r.Get("/finance/orders/{id}/history", s.paymentOrderHistory)
				r.Post("/finance/orders/{id}/submit", s.submitPaymentOrder)
				r.Post("/finance/orders/{id}/approve", s.approvePaymentOrder)
				r.Post("/finance/orders/{id}/reject", s.rejectPaymentOrder)
				r.Post("/finance/orders/{id}/cancel", s.cancelPaymentOrder)
				r.Post("/finance/orders/{id}/paid", s.payPaymentOrder)
				r.Post("/account/referral/invite", s.rotateMyInvite)
				r.Put("/account", s.putAccount)
				r.Get("/account/consents", s.myConsents) // Sự đồng ý xử lý dữ liệu cá nhân (consent.go)
				r.Post("/account/consents", s.giveConsent)
				r.Get("/contract", s.getContract)
				r.Get("/contract/file", s.contractFile)
				r.Post("/contract/handoff", s.contractHandoff)
				r.Get("/contracts", s.listContracts)
				r.Get("/contracts/{publisher}/history", s.contractHistoryHTTP)
				r.Post("/contracts/request-all", s.requestAllContracts)
				r.Post("/contracts/{publisher}/request", s.requestContract)
				r.Post("/contracts/{publisher}/remind", s.remindContract)
				r.Post("/contracts/{publisher}/cancel", s.cancelContract)
				r.Post("/contracts/{publisher}/reissue", s.reissueContract)
				r.Get("/contract-docs/pending.zip", s.pendingContractsZip)
				r.Post("/contract-docs/approve-batch", s.approveContractsBatch)
				r.Get("/contract-docs/{id}/file", s.contractDocFile)
				r.Post("/contract-docs/{id}/approve", s.approveContract)
				r.Get("/contracts/party-a", s.getContractPartyA)
				r.Put("/contracts/party-a", s.putContractPartyA)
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
				r.Get("/account/passkeys", s.listPasskeys)
				r.Post("/account/passkeys/start", s.passkeyRegisterStart)
				r.Post("/account/passkeys", s.passkeyRegisterFinish)
				r.Delete("/account/passkeys/{id}", s.deletePasskey)
				r.Get("/ekyc-settings", s.getEKYCSettings)
				r.Get("/identity-log", s.identityLog) // Nhật ký định danh & hợp đồng (identity_log.go, owner 2026-12-10)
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
				r.Get("/my-columns", s.getMyColumns)
				r.Put("/my-columns/{table}", s.putMyColumns)
				r.Delete("/my-columns/{table}", s.deleteMyColumns)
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
				r.Get("/zalo-oa", s.getZaloOA)
				r.Put("/zalo-oa", s.putZaloOA)
				r.Post("/zalo-oa/connect", s.connectZaloOA)
				r.Post("/zalo-oa/check", s.checkZaloOA)
				r.Delete("/zalo-oa/connection", s.disconnectZaloOA)
				r.Post("/zalo-oa/share-key", s.rotateZaloOAShareKey)
				r.Delete("/zalo-oa/share-key", s.revokeZaloOAShareKey)
				r.Get("/promo-banners", s.getPromoBanners)
				r.Put("/promo-banners", s.putPromoBanners)
				r.Post("/promo-banners/image", s.uploadPromoImage)
				r.Get("/share-meta/settings", s.getShareMetaSettings)
				r.Put("/share-meta/settings", s.putShareMetaSettings)
				r.Post("/share-meta/image", s.uploadPromoImage)
				r.Post("/share-meta/preview", s.previewShareMeta)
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
				r.Post("/appearance/app-asset", s.uploadAppAsset)
				r.Delete("/appearance/app-asset", s.uploadAppAsset)
				r.Put("/branding", s.putTenantBranding)
				r.Get("/domains", s.listTenantDomains)
				r.Post("/domains", s.createTenantDomain)
				r.Get("/notifications", s.listInbox)
				r.Get("/notifications/unread", s.unreadInbox)
				r.Post("/notifications/read-all", s.readAllInbox)
				r.Post("/notifications/{id}/read", s.readInbox)
				r.Get("/push", s.pushInfo)
				r.Post("/push/subscribe", s.pushSubscribe)
				r.Post("/push/unsubscribe", s.pushUnsubscribe)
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
				r.Post("/advertisers", s.adminOwned(s.createAdvertiser))
				r.Get("/advertisers/{id}", s.getAdvertiser)
				r.Put("/advertisers/{id}", s.adminOwned(s.updateAdvertiser))
				r.Delete("/advertisers/{id}", s.adminOwned(s.deleteAdvertiser))
				r.Get("/advertisers/{id}/profile", s.getAdvertiserProfile)
				r.Put("/advertisers/{id}/profile", s.adminOwned(s.putAdvertiserProfile))
				r.Post("/advertisers/{id}/logo", s.adminOwned(s.uploadAdvertiserLogo))
				r.Delete("/advertisers/{id}/logo", s.adminOwned(s.uploadAdvertiserLogo))
				r.Get("/postback-templates/{source}", s.getPostbackCatalog)
				r.Get("/projects", s.listProjects)
				r.Post("/projects", s.adminOwned(s.createProject))
				r.Get("/projects/{id}", s.getProject)
				r.Put("/projects/{id}", s.adminOwned(s.updateProject))
				r.Delete("/projects/{id}", s.adminOwned(s.deleteProject))
				r.Put("/projects/{id}/integration", s.adminOwned(s.putIntegration))
				r.Get("/projects/{id}/config", s.getProjectConfig)
				r.Get("/projects/{id}/integration", s.getIntegration)
				r.Get("/projects/{id}/report", s.getProjectReport)
				r.Put("/projects/{id}/report", s.adminOwned(s.putProjectReport))
				r.Get("/projects/{id}/status-map", s.getProjectStatusMap)
				r.Put("/projects/{id}/status-map", s.adminOwned(s.putProjectStatusMap))
				r.Get("/projects/{id}/billing", s.getProjectBilling)
				r.Put("/projects/{id}/billing", s.adminOwned(s.putProjectBilling))
				r.Get("/projects/{id}/billing/estimate", s.projectBillingEstimate)
				r.Get("/projects/{id}/sync", s.getPartnerSync)
				r.Put("/projects/{id}/sync", s.adminOwned(s.putPartnerSync))
				r.Post("/projects/{id}/sync/run", s.runPartnerSyncNow)
				r.Get("/projects/{id}/sync/merchants", s.syncMerchants)
				r.Patch("/projects/{id}/config/sync", s.adminOwned(s.patchProjectSyncConfig))
				r.Post("/projects/{id}/sync/preview", s.previewPartnerSync)
				r.Post("/projects/{id}/sync/test", s.testPartnerSync)
				r.Post("/campaigns/{id}/postback-test", s.testPostback)
				r.Get("/order-sources", s.integrationsOverview)
				// Tích hợp API — the Partner's own keys and postbacks (partner_api.go).
				r.Get("/integration", s.partnerOverview)
				r.Get("/integration/partners", s.listPartners)
				r.Post("/integration/partners", s.createPartner)
				r.Put("/integration/partners/{id}", s.updatePartner)
				r.Post("/integration/key", s.issuePartnerKey)
				r.Post("/integration/try", s.tryPartnerAPI)
				r.Get("/integration/postbacks", s.listPartnerHooks)
				r.Post("/integration/postbacks", s.createPartnerHook)
				r.Get("/integration/postbacks/{id}", s.getPartnerHook)
				r.Put("/integration/postbacks/{id}", s.updatePartnerHook)
				r.Delete("/integration/postbacks/{id}", s.deletePartnerHook)
				r.Post("/integration/postbacks/{id}/test", s.testPartnerHook)
				r.Get("/integration/postbacks/{id}/deliveries", s.listPartnerDeliveries)
				r.Post("/projects/{id}/sync/statuses", s.partnerStatusValues)
				r.Get("/campaigns/{id}/postback-link", s.getPostbackLink)
				r.Get("/search", s.searchHub)
				r.Get("/campaigns", s.listCampaigns)
				r.Get("/catalog-banners", s.listCatalogBanners)
				r.Get("/catalog-banner-style", s.getBannerStyle)
				r.Get("/catalog-industries", s.listIndustries)
				r.Post("/catalog-industries", s.createIndustry)
				r.Put("/catalog-industries/order", s.orderIndustries)
				r.Put("/campaign-order", s.putCampaignOrder)
				r.Put("/catalog-industries/{iid}", s.updateIndustry)
				r.Delete("/catalog-industries/{iid}", s.deleteIndustry)
				r.Post("/catalog-banners", s.createCatalogBanner)
				r.Delete("/catalog-banners/{bid}", s.deleteCatalogBanner)
				r.Put("/catalog-banners/{bid}/image", s.replaceCatalogBannerImage)
				r.Put("/catalog-banner-style", s.putBannerStyle)
				r.Post("/campaigns", s.adminOwned(s.createCampaign))
				r.Get("/campaigns/code/{code}", s.campaignByCode)
				r.Get("/campaigns/{id}", s.getCampaign)
				r.Put("/campaigns/{id}", s.adminOwned(s.updateCampaign))
				r.Post("/campaigns/{id}/status", s.adminOwned(s.setCampaignStatus))
				r.Put("/campaigns/{id}/offer", s.adminOwned(s.putCampaignOffer))
				r.Get("/pricing/members", s.listPricingMembers)
				r.Get("/pricing/members/{member}", s.getMemberPricing)
				r.Put("/pricing/members/{member}", s.putMemberPricing)
				r.Put("/pricing/bulk", s.putPricingBulk)
				r.Get("/commission-split", s.getCommissionSplit)
				r.Put("/commission-split/bulk", s.putCommissionSplitBulk)
				r.Put("/commission-split/{campaign}/{member}", s.putCommissionSplit)
				r.Delete("/commission-split/{campaign}/{member}", s.putCommissionSplit)
				r.Get("/my-rates", s.getMyRates)
				r.Get("/campaigns/{id}/field-map", s.getCampaignFieldMap)
				r.Put("/campaigns/{id}/field-map", s.adminOwned(s.putCampaignFieldMap))
				r.Post("/campaigns/{id}/banner", s.adminOwned(s.uploadCampaignBanner))
				r.Post("/campaigns/{id}/content-image", s.adminOwned(s.uploadContentImage))
				r.Delete("/campaigns/{id}/banner", s.adminOwned(s.deleteCampaignBanner))
				r.Put("/campaigns/{id}/banner/order", s.adminOwned(s.orderCampaignBanners))
				r.Post("/campaigns/{id}/token", s.adminOwned(s.rotatePostbackToken))
				r.Get("/campaigns/{id}/memberships", s.listMemberships)
				r.Get("/campaign-memberships", s.listAllMemberships)
				r.Put("/campaigns/{id}/memberships", s.upsertMembership)
				r.Get("/campaigns/{id}/join", s.campaignJoin)
				r.Get("/campaigns/{id}/comments", s.listComments)
				r.Post("/campaigns/{id}/comments", s.postComment)
				r.Delete("/campaigns/{id}/comments/{cid}", s.deleteComment)
				r.Put("/campaigns/{id}/rating", s.putRating)
				r.Get("/campaigns-joined", s.joinedCampaigns)
				r.Get("/campaigns-membership", s.myMemberships)
				r.Get("/approvals-summary", s.approvalsSummary)
				r.Post("/campaigns/{id}/join", s.campaignJoin)
				r.Get("/campaigns/{id}/postbacks", s.listPostbacks)
				r.Get("/publishers", s.listPublishers)
				r.Post("/publishers", s.createPublisher)
				r.Get("/publishers/{id}", s.getPublisher)
				r.Get("/publishers/{id}/profile", s.memberView)
				r.Put("/publishers/{id}", s.updatePublisher)
				r.Put("/publishers/{id}/no-tax", s.putMemberNoTax)
				r.Delete("/publishers/{id}", s.deletePublisher)
				r.Post("/publishers/{id}/2fa/reset", s.reset2FAFor)
				r.Post("/publishers/{id}/reset-link", s.adminResetLink)
				r.Post("/publishers/{id}/resend-mail", s.resendMemberMail)
				r.Put("/publishers/{id}/access", s.setMemberAccess)
				r.Get("/tracking-links", s.listTrackingLinks)
				r.Post("/tracking-links", s.createTrackingLink)
				r.Put("/tracking-links/{id}", s.setTrackingLinkStatus)
				r.Get("/clicks", s.listClicks)
				r.Get("/clicks/sources", s.clickSources)
				r.Get("/conversions", s.listConversions)
				r.Get("/conversions/{id}/history", s.conversionHistory)
				r.Get("/leads", s.listIntakeLeads)
				r.Put("/leads/{id}/status", s.processLead)
				r.Put("/leads/{id}/assign", s.assignIntakeLead)
				r.Get("/leads/assignees", s.listLeadAssignees)
				r.Put("/orders/{id}/level", s.setOrderLevel)
				r.Get("/deeplink-leads", s.listDeeplinkLeads)
				r.Get("/lost-orders", s.listLostOrders)
				r.Post("/lost-orders", s.createLostOrder)
				r.Put("/lost-orders/{id}", s.advanceLostOrder)
				r.Post("/lost-orders/{id}/files", s.uploadLostOrderFiles)
				r.Get("/lost-orders/{id}/files/{file}", s.getLostOrderFile)
				r.Get("/finance/earnings", s.listEarnings)
				r.Get("/finance/ledger", s.listLedgerHTTP)
				r.Get("/finance/balance", s.publisherBalance)
				r.Post("/finance/adjustments", s.createAdjustment)
				r.Get("/payouts", s.listPayoutSlips)
				r.Get("/payouts/template.xlsx", s.payoutTemplate)
				r.Post("/payouts/import", s.importPayouts)
				r.Post("/payouts/import-rows", s.importPayoutRows)
				r.Get("/wallet", s.getWallet)
				r.Post("/wallet/withdraw", s.requestWithdraw)
				r.Post("/wallet/withdrawals/{id}/cancel", s.cancelMyWithdrawal)
				r.Get("/wallet-admin", s.walletAdmin)
				r.Get("/withdrawals/bank-file.xlsx", s.withdrawalBankFile)
				r.Post("/withdrawals/{id}/paid", s.markWithdrawalPaid)
				r.Get("/withdrawals/for/{publisher}", s.withdrawForPreview) // Rút tiền hộ (withdraw_for_http.go)
				r.Post("/withdrawals/for/{publisher}", s.withdrawForHTTP)
				r.Post("/wallet-credits/release", s.releaseWalletCredits)
				// Bản quyền & chữ ký số 3RDVN (sign_key.go, license_http.go, doc_sign.go).
				r.Get("/signing", s.getSigning)
				r.Post("/signing/key", s.createSigningKey)
				r.Post("/signing/licenses", s.issueSoftwareLicense)
				r.Get("/signing/licenses/{id}/file", s.licenseFileDownload)
				r.Post("/signing/install", s.installLicense)
				r.Post("/withdrawals/{id}/send", s.sendWithdrawalHTTP)
				r.Get("/payout-gateway", s.getPayoutGateway)
				r.Put("/payout-gateway", s.putPayoutGateway)
				r.Post("/payout-gateway/test", s.testPayoutGateway)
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
				r.Get("/dashboard/overview", s.cachedGET(time.Minute, s.dashboardOverview))
				r.Get("/dashboard/series", s.cachedGET(time.Minute, s.dashboardSeries))
				r.Get("/dashboard/sales", s.cachedGET(time.Minute, s.dashboardSales))
				r.Get("/dashboard/lines", s.cachedGET(time.Minute, s.dashboardLines))
				r.Post("/export.xlsx", s.exportTable)
			})
		})
	})
	if EKYCApp {
		return ekycOnly(r)
	}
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
	// The person left the page before the answer: not a failure of ours, so no ERROR line and no 500 in the log
	// (Prod review, 2026-11-12). 499 = client closed the request.
	if errors.Is(err, context.Canceled) && r.Context().Err() != nil {
		w.WriteHeader(499)
		return
	}
	slog.Default().Error("request failed", "err", err.Error(), "request_id", platformhttp.RequestID(r.Context()))
	platformhttp.WriteError(w, r, http.StatusInternalServerError, "internal", "internal error")
}
