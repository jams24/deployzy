package api

import (
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
	"github.com/rs/zerolog"
	"github.com/serverme/serverme/server/internal/analytics"
	"github.com/serverme/serverme/server/internal/auth"
	"github.com/serverme/serverme/server/internal/billing"
	cf "github.com/serverme/serverme/server/internal/cloudflare"
	"github.com/serverme/serverme/server/internal/control"
	"github.com/serverme/serverme/server/internal/db"
	"github.com/serverme/serverme/server/internal/deploy"
	"github.com/serverme/serverme/server/internal/inspect"
	"github.com/serverme/serverme/server/internal/notify"
	"github.com/serverme/serverme/server/internal/tunnel"
)

// GoogleOAuthConfig holds Google OAuth credentials.
type GoogleOAuthConfig struct {
	ClientID     string
	ClientSecret string
	RedirectURL  string
	FrontendURL  string
}

// Server holds dependencies for API handlers.
type Server struct {
	db                  *db.DB
	jwt                 *auth.JWTManager
	registry            *tunnel.Registry
	inspect             *inspect.Store
	google              *GoogleOAuthConfig
	telegram            *notify.TelegramBot
	telegramBotUsername string
	emailSvc            *notify.EmailService
	billing             *billing.InventPay
	polar               *billing.Polar // nil when card payments not configured
	deployer            *deploy.Engine
	ctrlManager         *control.Manager
	cfDNS               *cf.Client           // nil when Cloudflare token not configured
	cfDomain            string               // base domain for auto-DNS (e.g. "deployzy.com")
	analytics           *analytics.Collector // records first-party (deployzy.com) pageviews
	log                 zerolog.Logger
	cliPending          sync.Map     // cli_state -> JWT token (set after OAuth, consumed by poll)
	selfProjectID       atomic.Value // cached reserved project id for first-party analytics
}

// NewRouter creates the REST API router.
func NewRouter(database *db.DB, jwtMgr *auth.JWTManager, registry *tunnel.Registry, inspectStore *inspect.Store, google *GoogleOAuthConfig, telegramBot *notify.TelegramBot, telegramUsername string, emailSvc *notify.EmailService, billingClient *billing.InventPay, polarClient *billing.Polar, deployEngine *deploy.Engine, ctrlManager *control.Manager, cfClient *cf.Client, cfDomain string, analyticsCollector *analytics.Collector, log zerolog.Logger) http.Handler {
	s := &Server{
		db:                  database,
		jwt:                 jwtMgr,
		registry:            registry,
		inspect:             inspectStore,
		google:              google,
		telegram:            telegramBot,
		telegramBotUsername: telegramUsername,
		emailSvc:            emailSvc,
		billing:             billingClient,
		polar:               polarClient,
		deployer:            deployEngine,
		ctrlManager:         ctrlManager,
		cfDNS:               cfClient,
		cfDomain:            cfDomain,
		analytics:           analyticsCollector,
		log:                 log.With().Str("component", "api").Logger(),
	}

	// Optional emails sent by the deploy engine get signed unsubscribe links.
	if deployEngine != nil {
		deployEngine.UnsubURL = s.unsubURL
	}
	// New-repo watcher: emails users when a repo appears on their GitHub.
	if emailSvc != nil && deployEngine != nil && deployEngine.GitHub != nil {
		go s.runRepoWatcher()
	}

	// Safety net for card payments: applies paid Polar orders a webhook missed.
	if polarClient != nil {
		go s.runPolarReconciler()
	}
	// Same safety net for crypto: applies InventPay payments a webhook missed.
	if billingClient != nil {
		go s.runInventPayReconciler()
	}

	r := chi.NewRouter()

	// Global middleware
	r.Use(chimw.RequestID)
	r.Use(chimw.RealIP)
	r.Use(chimw.Recoverer)
	// 30s request timeout for normal endpoints, but NOT the AI routes: the agent
	// builds & self-repairs apps (minutes) and streams over SSE — a blanket
	// timeout cancels the request context mid-build ("the agent had a problem")
	// and http.TimeoutHandler buffers the response, breaking streaming entirely.
	timeout30 := chimw.Timeout(30 * time.Second)
	r.Use(func(next http.Handler) http.Handler {
		wrapped := timeout30(next)
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if strings.HasPrefix(req.URL.Path, "/api/v1/ai/") {
				next.ServeHTTP(w, req) // no timeout — long-running / streaming
				return
			}
			wrapped.ServeHTTP(w, req)
		})
	})
	r.Use(corsMiddleware)

	// Rate limiters for unauthenticated endpoints — blocks brute-force
	// password attempts and signup spam from a single IP. Per-IP, sliding
	// 1-minute window, 10 hits max (generous enough for legit users that
	// mistyped a password a few times).
	authRateLimiter := newIPRateLimiter(10, 1*time.Minute)

	// Public routes
	r.Route("/api/v1", func(r chi.Router) {
		// Auth (no auth required) — rate limited per IP
		r.Group(func(r chi.Router) {
			r.Use(rateLimitMiddleware(authRateLimiter))
			r.Post("/auth/register", s.handleRegister)
			r.Post("/auth/login", s.handleLogin)
			r.Post("/auth/verify-email", s.handleVerifyEmail)
			r.Post("/auth/resend-verification", s.handleResendVerification)
			// Public abuse reporting (phishing/malware/spam/illegal content).
			r.Post("/abuse-report", s.handleSubmitAbuseReport)
		})

		// First-party website analytics beacon (deployzy.com). Public + cookieless;
		// the marketing site posts a pageview here. Lightly IP-rate-limited.
		r.With(rateLimitMiddleware(newIPRateLimiter(120, time.Minute))).
			Post("/analytics/collect", s.handleCollectSelfAnalytics)

		// Docs "Was this page helpful?" votes (public, anonymous, IP-rate-limited).
		r.With(rateLimitMiddleware(newIPRateLimiter(20, time.Minute))).
			Post("/docs/feedback", s.handleDocsFeedback)

		// Google OAuth
		r.Get("/auth/google", s.handleGoogleLogin)
		r.Get("/auth/google/callback", s.handleGoogleCallback)
		// One-click email unsubscribe (signed link; GET confirms, POST applies).
		r.With(rateLimitMiddleware(newIPRateLimiter(30, time.Minute))).
			Get("/email/unsubscribe", s.handleEmailUnsubscribe)
		r.With(rateLimitMiddleware(newIPRateLimiter(30, time.Minute))).
			Post("/email/unsubscribe", s.handleEmailUnsubscribe)

		// GitHub sign-in / sign-up (shares the /github/callback route).
		r.Get("/auth/github", s.handleGitHubLoginStart)
		r.Get("/auth/poll/{state}", s.handleAuthPoll)

		// Health
		r.Get("/health", s.handleHealth)

		// Public pricing — the enforced plan_limits so the dashboard billing page
		// and the landing page render live numbers (admin edits reflect instantly).
		r.Get("/plans", s.handlePublicPlans)

		// Protected routes
		r.Group(func(r chi.Router) {
			r.Use(auth.SmartAuthMiddleware(jwtMgr, database))

			// Scope guards: read < deploy < full. JWT sessions are full; API
			// keys carry their own scope. GETs need only read (the floor, so no
			// guard); mutations need deploy; account/key/billing/team management
			// needs full so a leaked deploy key can't escalate or nuke the account.
			deployScope := auth.RequireScope("deploy")
			fullScope := auth.RequireScope("full")

			// User
			r.Get("/users/me", s.handleGetMe)
			r.Get("/wrapped", s.handleWrapped)
			r.Get("/users/me/limits", s.handleGetMyLimits)
			r.With(fullScope).Put("/users/me", s.handleUpdateMe)
			r.With(fullScope).Delete("/users/me", s.handleDeleteMe)
			r.With(fullScope).Post("/users/me/password", s.handleChangePassword)

			// Dashboard onboarding (product tour + setup checklist)
			r.Get("/onboarding", s.handleGetOnboarding)
			r.With(fullScope).Post("/onboarding", s.handleUpdateOnboarding)

			// Referrals
			r.Get("/referrals", s.handleGetReferrals)

			// Webhooks (account-level outgoing webhooks)
			r.Get("/webhooks", s.handleListWebhooks)
			r.With(fullScope).Post("/webhooks", s.handleCreateWebhook)
			r.With(fullScope).Put("/webhooks/{id}", s.handleUpdateWebhook)
			r.With(fullScope).Delete("/webhooks/{id}", s.handleDeleteWebhook)
			r.With(fullScope).Post("/webhooks/{id}/test", s.handleTestWebhook)

			// API Keys
			r.Get("/api-keys", s.handleListAPIKeys)
			r.With(fullScope).Post("/api-keys", s.handleCreateAPIKey)
			r.With(fullScope).Delete("/api-keys/{id}", s.handleDeleteAPIKey)

			// Domains
			r.Get("/domains", s.handleListDomains)
			r.With(deployScope).Post("/domains", s.handleCreateDomain)
			r.With(deployScope).Delete("/domains/{id}", s.handleDeleteDomain)
			r.With(deployScope).Post("/domains/{id}/verify", s.handleVerifyDomain)
			r.With(deployScope).Put("/domains/{id}/bind", s.handleBindDomain)

			// Tunnels
			r.Get("/tunnels", s.handleListTunnels)

			// Inspection
			r.Get("/tunnels/{url}/requests", s.handleListRequests)
			r.Get("/tunnels/{url}/requests/{reqId}", s.handleGetRequest)
			r.Delete("/tunnels/{url}/requests", s.handleClearRequests)
			r.Post("/tunnels/{url}/replay/{reqId}", s.handleReplayRequest)

			// Analytics
			r.Get("/analytics", s.handleAnalytics)
			r.Get("/analytics/account", s.handleAccountAnalytics)

			// Teams (account-level → full)
			r.Get("/teams", s.handleListTeams)
			r.With(fullScope).Post("/teams", s.handleCreateTeam)
			r.Get("/teams/{teamId}", s.handleGetTeam)
			r.With(fullScope).Delete("/teams/{teamId}", s.handleDeleteTeam)
			r.With(fullScope).Post("/teams/{teamId}/invite", s.handleInviteMember)
			r.With(fullScope).Delete("/teams/{teamId}/invitations/{inviteId}", s.handleCancelInvitation)
			r.With(fullScope).Post("/invitations/{token}/accept", s.handleAcceptInvitation)
			r.With(fullScope).Delete("/teams/{teamId}/members/{userId}", s.handleRemoveMember)
			r.With(fullScope).Put("/teams/{teamId}/members/{userId}/role", s.handleUpdateMemberRole)

			// Telegram (account-level → full)
			r.With(fullScope).Post("/telegram/link", s.handleTelegramLinkCode)
			r.Get("/telegram/status", s.handleTelegramStatus)
			r.Get("/users/me/email-prefs", s.handleGetEmailPrefs)
			r.With(fullScope).Put("/users/me/email-prefs", s.handleUpdateEmailPrefs)
			r.With(fullScope).Put("/telegram/preferences", s.handleTelegramUpdatePrefs)
			r.With(fullScope).Delete("/telegram", s.handleTelegramDisconnect)

			// In-app notification feed (bell dropdown)
			r.Get("/notifications", s.handleListNotifications)
			r.Post("/notifications/read-all", s.handleMarkAllNotificationsRead)
			r.Post("/notifications/{id}/read", s.handleMarkNotificationRead)

			// Report a problem (in-app bug/feedback channel)
			r.Post("/feedback", s.handleCreateFeedback)

			// Billing (account-level → full)
			r.With(fullScope).Post("/billing/checkout", s.handleCreateCheckout)
			// AI credits (builder/agent metering + top-ups)
			r.Get("/ai/credits", s.handleGetAICredits)
			r.With(fullScope).Post("/ai/credits/topup", s.handleCreateCreditTopup)
			// Email verification API (metered by credits)
			r.Post("/email/verify", s.handleEmailVerify)
			r.Post("/email/verify/batch", s.handleEmailVerifyBatch)
			r.Get("/email/verify/usage", s.handleEmailVerifyUsage)
			// Per-user BYOK: bring your own AI provider key
			r.Get("/ai/keys", s.handleGetUserAIKeys)
			r.With(fullScope).Put("/ai/keys", s.handleSetUserAIKey)
			r.With(fullScope).Delete("/ai/keys/{provider}", s.handleDeleteUserAIKey)
			r.Get("/billing/status", s.handleBillingStatus)
			r.Get("/billing/check", s.handleCheckPayment)

			// GitHub (connection is account-level → full; repo/commit reads are read)
			r.Get("/github/status", s.handleGitHubStatus)
			r.With(fullScope).Post("/github/connect", s.handleGitHubSaveConnection)
			r.With(fullScope).Delete("/github", s.handleGitHubDisconnect)
			r.Get("/github/repos", s.handleGitHubRepos)
			r.Get("/github/commits", s.handleGitHubCommits)
			r.Get("/github/contents", s.handleGitHubContents)

			// Deploy / Projects
			r.Get("/projects", s.handleListProjects)
			r.With(deployScope, s.requireVerifiedEmail).Post("/projects", s.handleCreateProject)
			// AI builder: prompt -> generated site/code -> deployed. Counts as a project.
			r.With(deployScope, s.requireVerifiedEmail).Post("/ai/build", s.handleAIBuild)
			// Finishes a code-gen build that needed secrets: set env + deploy (with self-repair).
			r.With(deployScope, s.requireVerifiedEmail).Post("/ai/deploy", s.handleAIDeploy)
			// AI edits an already-deployed code-gen project (load files -> change -> redeploy).
			r.With(deployScope, s.requireVerifiedEmail).Post("/ai/edit", s.handleAIEdit)
			// Deployzy Agent: DeepSeek tool-calling loop grounded in the platform —
			// answers about the user's account + takes actions (build/edit/redeploy).
			r.With(deployScope, s.requireVerifiedEmail).Post("/ai/agent", s.handleAIAgent)
			// Streaming (SSE) agent: live tool-calls + streamed reply + build/fix logs in-chat.
			r.With(deployScope, s.requireVerifiedEmail).Post("/ai/agent/stream", s.handleAIAgentStream)
			r.Get("/projects/{projectId}", s.handleGetProject)
			r.With(deployScope).Put("/projects/{projectId}", s.handleUpdateProject)
			r.With(deployScope).Put("/projects/{projectId}/build-config", s.handleUpdateBuildConfig)
			r.With(deployScope).Put("/projects/{projectId}/labels", s.handleUpdateLabels)
			// Preview deployments (one-per-PR)
			r.Get("/projects/{projectId}/previews", s.handleListPreviews)
			r.With(deployScope).Put("/projects/{projectId}/preview-enabled", s.handleTogglePreviewEnabled)
			// Metrics
			r.Get("/projects/{projectId}/metrics", s.handleGetMetrics)
			r.Get("/projects/{projectId}/bandwidth", s.handleGetBandwidth)
			// Site analytics (server-side, cookieless)
			r.Get("/projects/{projectId}/analytics", s.handleSiteOverview)
			r.Get("/projects/{projectId}/analytics/top", s.handleSiteTop)
			// Cron jobs
			r.Get("/projects/{projectId}/crons", s.handleListCrons)
			r.With(deployScope).Post("/projects/{projectId}/crons", s.handleCreateCron)
			r.With(deployScope).Put("/projects/{projectId}/crons/{cronId}", s.handleUpdateCron)
			r.With(deployScope).Delete("/projects/{projectId}/crons/{cronId}", s.handleDeleteCron)
			r.With(deployScope).Post("/projects/{projectId}/upload", s.handleUploadProject)
			r.With(deployScope, s.requireVerifiedEmail).Post("/projects/{projectId}/deploy", s.handleDeployProject)
			r.With(deployScope).Post("/projects/{projectId}/move", s.handleMoveProject)
			r.With(deployScope).Put("/projects/{projectId}/auto-deploy", s.handleToggleAutoDeploy)
			r.With(deployScope).Post("/projects/{projectId}/stop", s.handleStopProject)
			r.With(deployScope).Delete("/projects/{projectId}", s.handleDeleteProject)
			r.Get("/projects/{projectId}/logs", s.handleGetDeployLogs)

			// Project Databases
			r.With(deployScope, s.requireVerifiedEmail).Post("/projects/{projectId}/database", s.handleCreateProjectDatabase)
			// Database editor — SQL runner + table browser (query mutates → deploy)
			r.With(deployScope).Post("/projects/{projectId}/database/query", s.handleProjectDatabaseQuery)
			r.Get("/projects/{projectId}/database/tables", s.handleProjectDatabaseTables)
			r.Get("/projects/{projectId}/database/tables/{table}/columns", s.handleProjectDatabaseTableColumns)
			r.Get("/projects/{projectId}/database/tables/{table}/rows", s.handleProjectDatabaseTableRows)
			r.With(deployScope).Post("/services/{serviceId}/query", s.handleServiceQuery)
			r.Get("/services/{serviceId}/tables", s.handleServiceTables)
			r.Get("/services/{serviceId}/tables/{table}/columns", s.handleServiceTableColumns)
			r.Get("/services/{serviceId}/tables/{table}/rows", s.handleServiceTableRows)
			// Redis browser
			r.Get("/services/{serviceId}/redis/keys", s.handleRedisKeys)
			r.Post("/services/{serviceId}/redis/exec", s.handleRedisExec)
			r.Get("/services/{serviceId}/redis/value", s.handleRedisGetValue)
			r.With(deployScope).Put("/services/{serviceId}/redis/value", s.handleRedisSetValue)
			r.With(deployScope).Delete("/services/{serviceId}/redis/value", s.handleRedisDelValue)
			// MongoDB browser
			r.Get("/services/{serviceId}/mongo/collections", s.handleMongoCollections)
			r.Get("/services/{serviceId}/mongo/documents", s.handleMongoDocs)
			r.With(deployScope).Post("/services/{serviceId}/mongo/documents", s.handleMongoInsertDoc)
			r.With(deployScope).Put("/services/{serviceId}/mongo/documents", s.handleMongoUpdateDoc)
			r.With(deployScope).Delete("/services/{serviceId}/mongo/documents", s.handleMongoDeleteDoc)
			r.Post("/services/{serviceId}/mongo/shell", s.handleMongoShell)
			r.Get("/projects/{projectId}/database", s.handleGetProjectDatabase)
			r.With(deployScope).Delete("/projects/{projectId}/database", s.handleDeleteProjectDatabase)

			// Database Backups
			r.With(deployScope).Post("/projects/{projectId}/backups", s.handleCreateBackup)
			r.Get("/projects/{projectId}/backups", s.handleListBackups)
			r.Get("/projects/{projectId}/backups/{backupId}/download", s.handleDownloadBackup)
			r.With(deployScope).Post("/projects/{projectId}/backups/{backupId}/restore", s.handleRestoreBackup)
			r.With(deployScope).Delete("/projects/{projectId}/backups/{backupId}", s.handleDeleteBackup)
			r.Get("/projects/{projectId}/backup-schedule", s.handleGetBackupSchedule)
			r.With(deployScope).Put("/projects/{projectId}/backup-schedule", s.handleUpdateBackupSchedule)

			// Subdomains
			r.Get("/subdomains", s.handleListSubdomains)
			r.With(deployScope).Post("/subdomains", s.handleAddSubdomain)
			r.With(deployScope).Delete("/subdomains", s.handleReleaseSubdomain)
			r.Get("/subdomains/check", s.handleCheckSubdomain)

			// Unified database list — standalone services + per-project DBs
			// (used by the Services page since we removed the project-level DB UI).
			r.Get("/databases", s.handleListAllDatabases)

			// Standalone Services (databases, Redis, etc.)
			r.Get("/services", s.handleListServices)
			r.With(deployScope, s.requireVerifiedEmail).Post("/services", s.handleCreateService)
			r.Get("/services/{serviceId}", s.handleGetService)
			r.With(deployScope).Delete("/services/{serviceId}", s.handleDeleteService)
			r.With(deployScope).Post("/services/{serviceId}/move", s.handleMoveService)
			r.Get("/services/{serviceId}/backup", s.handleServiceBackup)

			// Sandboxes — on-demand isolated containers with a web shell.
			r.Get("/sandboxes", s.handleListSandboxes)
			r.With(deployScope, s.requireVerifiedEmail).Post("/sandboxes", s.handleCreateSandbox)
			r.Get("/sandboxes/{sandboxId}", s.handleGetSandbox)
			r.With(deployScope).Post("/sandboxes/{sandboxId}/stop", s.handleStopSandbox)
			r.With(deployScope).Post("/sandboxes/{sandboxId}/start", s.handleStartSandbox)
			r.With(deployScope).Delete("/sandboxes/{sandboxId}", s.handleDeleteSandbox)
			r.Get("/sandboxes/{sandboxId}/ports", s.handleSandboxPorts)
			r.With(deployScope, s.requireVerifiedEmail).Post("/sandboxes/{sandboxId}/deploy", s.handleDeploySandbox)

			// Database migration (bring your own DB) — premium-gated in the handler
			r.With(deployScope).Post("/migrations", s.handleCreateMigration)
			r.Get("/migrations", s.handleListMigrations)
			r.Get("/migrations/{id}", s.handleGetMigration)

			// Templates — star and deploy require auth
			r.Post("/templates/{slug}/star", s.handleToggleTemplateStar)
			r.With(deployScope, s.requireVerifiedEmail).Post("/templates/{slug}/deploy", s.handleDeployFromTemplate)

			// Servers a user may deploy to (platform regions + own BYOC)
			r.Get("/servers/selectable", s.handleListSelectableServers)

			// User BYOC Servers (account-level infra → full)
			r.Get("/servers", s.handleListUserServers)
			r.With(fullScope).Post("/servers", s.handleAddUserServer)
			r.With(fullScope).Delete("/servers/{serverId}", s.handleDeleteUserServer)
			r.With(fullScope).Post("/servers/{serverId}/install-docker", s.handleInstallDocker)

			// Admin routes
			r.Route("/admin", func(r chi.Router) {
				r.Use(s.adminOnly)
				r.Get("/stats", s.handleAdminStats)
				r.Get("/reserved-names", s.handleAdminReservedNames)
				r.Post("/reserved-names", s.handleAdminAddReservedName)
				r.Delete("/reserved-names/{pattern}", s.handleAdminDeleteReservedName)
				r.Post("/reserved-names/reclaim", s.handleAdminReclaimName)
				r.Get("/overview", s.handleAdminOverview)
				r.Get("/insights", s.handleAdminInsights)
				r.Get("/users", s.handleAdminListUsers)
				r.Put("/users/{userId}", s.handleAdminUpdateUser)
				r.Delete("/users/{userId}", s.handleAdminDeleteUser)
				r.Get("/users/{userId}/credits", s.handleAdminGetUserCredits)
				r.Post("/users/{userId}/credits", s.handleAdminAdjustUserCredits)
				r.Post("/redeploy-all", s.handleAdminRedeployAll)

				// Payments console: revenue, webhook health, event log, Polar reconciliation
				r.Get("/payments/summary", s.handleAdminPaymentsSummary)
				r.Get("/payments/events", s.handleAdminPaymentEvents)
				r.Get("/payments/subscriptions", s.handleAdminPaymentSubscriptions)
				r.Get("/payments/polar", s.handleAdminPolarStatus)
				r.Post("/payments/polar/orders/{orderId}/apply", s.handleAdminApplyPolarOrder)
				r.Post("/payments/polar/events/{eventId}/redeliver", s.handleAdminRedeliverPolarEvent)

				// Infrastructure management
				r.Get("/servers", s.handleAdminListServers)
				r.Post("/servers", s.handleAdminAddServer)
				r.Delete("/servers/{serverId}", s.handleAdminDeleteServer)
				r.Put("/servers/{serverId}/status", s.handleAdminUpdateServerStatus)
				r.Put("/servers/{serverId}/selectable", s.handleAdminSetServerSelectable)
				r.Put("/servers/{serverId}/backups", s.handleAdminSetServerBackups)
				r.Put("/servers/{serverId}", s.handleAdminUpdateServer)
				// Live sessions
				r.Get("/sessions", s.handleAdminListSessions)
				r.Get("/tunnels/overview", s.handleAdminTunnelOverview)
				r.Get("/email-verify/analytics", s.handleAdminEmailVerifyAnalytics)
				r.Delete("/sessions/{clientId}", s.handleAdminKillSession)
				r.Delete("/tunnels/{encodedURL}", s.handleAdminKillTunnel)

				// Project management across all users
				r.Get("/projects", s.handleAdminListProjects)
				r.Get("/plans", s.handleAdminListPlans)
				r.Put("/plans/{plan}", s.handleAdminUpdatePlan)
				r.Get("/sandboxes", s.handleAdminListSandboxes)
				r.Get("/sandbox-trial", s.handleAdminGetSandboxTrial)
				r.Put("/sandbox-trial", s.handleAdminSetSandboxTrial)
				r.Get("/project-limits", s.handleAdminProjectLimits)
				r.Put("/project-limits", s.handleAdminSetProjectLimits)

				// Platform-wide build concurrency (protects the host)
				r.Get("/build-config", s.handleAdminGetBuildConfig)
				r.Put("/build-config", s.handleAdminSetBuildConfig)

				// Site-wide announcement banner
				r.Get("/announcement", s.handleAdminGetAnnouncement)
				r.Put("/announcement", s.handleAdminSetAnnouncement)

				// Problem reports / feedback
				r.Get("/feedback", s.handleAdminListFeedback)
				r.Post("/feedback/{id}/status", s.handleAdminSetFeedbackStatus)

				// VPN panel (TuTBot reseller) configuration
				// AI builder / agent LLM provider (pluggable: DeepSeek, OpenAI,
				// Anthropic, Moonshot/Kimi, Groq, OpenRouter, xAI… all OpenAI-compatible)
				r.Get("/ai/config", s.handleAdminGetAIConfig)
				r.Put("/ai/config", s.handleAdminSetAIConfig)
				r.Post("/ai/test", s.handleAdminTestAI)
				r.Get("/ai/usage", s.handleAdminAIUsage)

				r.Get("/vpn/config", s.handleAdminGetVPNConfig)
				r.Put("/vpn/config", s.handleAdminSetVPNConfig)
				r.Post("/vpn/test", s.handleAdminTestVPN)
				r.Get("/analytics", s.handleAdminAnalytics)
				// First-party (deployzy.com) website analytics.
				r.Get("/website/analytics", s.handleWebsiteAnalytics)
				r.Get("/website/analytics/top", s.handleWebsiteTop)
				r.Get("/density", s.handleAdminDensity)

				// IP bans
				// Abuse reports
				r.Get("/abuse-reports", s.handleAdminListAbuseReports)
				r.Post("/abuse-reports/{id}/status", s.handleAdminSetAbuseReportStatus)
				r.Post("/abuse-reports/{id}/suspend", s.handleAdminSuspendFromAbuseReport)
				r.Get("/abuse/scan", s.handleAdminAbuseScanStatus)
				r.Post("/abuse/scan", s.handleAdminAbuseScanNow)
				r.Put("/abuse/auto-suspend", s.handleAdminSetAbuseAutoSuspend)

				r.Get("/ip-bans", s.handleAdminListIPBans)
				r.Post("/ip-bans", s.handleAdminBanIP)
				r.Delete("/ip-bans/{ip}", s.handleAdminUnbanIP)
				r.Get("/projects/{projectId}/diagnostics", s.handleAdminProjectDiagnostics)
				r.Post("/projects/{projectId}/stop", s.handleAdminStopProject)
				r.Post("/projects/{projectId}/redeploy", s.handleAdminRedeployProject)
				r.Post("/projects/{projectId}/move", s.handleAdminMoveProject)
				r.Post("/projects/{projectId}/sleep", s.handleAdminSleepProject)
				r.Post("/projects/{projectId}/wake", s.handleAdminWakeProject)
				r.Delete("/projects/{projectId}", s.handleAdminDeleteProject)

				// Standalone databases/services across all users
				r.Get("/databases", s.handleAdminListServices)
				r.Delete("/databases/{serviceId}", s.handleAdminDeleteService)
				r.Post("/databases/{serviceId}/move", s.handleAdminMoveService)

				// Orphan container detection + reaping (report-only scan)
				r.Get("/orphans", s.handleAdminScanOrphans)
				r.Post("/orphans/reap", s.handleAdminReapOrphan)

				// SEO & LLM insight for deployzy.com (crawler + referral tracking)
				r.Get("/seo", s.handleAdminSEO)

				// Platform backups (admin only)
				r.Get("/backups", s.handleListPlatformBackups)
				r.Post("/backups/run", s.handleRunPlatformBackup)
				r.Delete("/backups/{timestamp}", s.handleDeletePlatformBackup)
				r.Get("/backups/file/{filename}", s.handleDownloadPlatformBackup)

				// Email broadcasts (admin only)
				r.Get("/broadcast/preview", s.handleAdminBroadcastPreview)
				r.Post("/broadcast", s.handleAdminBroadcast)
				// In-app bell broadcast (admin only) — reuses /broadcast/preview for counts
				r.Post("/notify-broadcast", s.handleAdminNotifyBroadcast)

				// Templates admin (admin only)
				r.Get("/templates", s.handleAdminListTemplates)
				r.Post("/templates", s.handleAdminCreateTemplate)
				r.Put("/templates/{templateId}", s.handleAdminUpdateTemplate)
				r.Delete("/templates/{templateId}", s.handleAdminDeleteTemplate)

				// Blog admin (admin only)
				r.Get("/blog/posts", s.handleAdminListBlogPosts)
				r.Get("/blog/posts/{id}", s.handleAdminGetBlogPost)
				r.Post("/blog/posts", s.handleAdminCreateBlogPost)
				r.Put("/blog/posts/{id}", s.handleAdminUpdateBlogPost)
				r.Delete("/blog/posts/{id}", s.handleAdminDeleteBlogPost)
				r.Post("/blog/posts/{id}/publish", s.handleAdminPublishBlogPost)
				r.Post("/blog/posts/{id}/unpublish", s.handleAdminUnpublishBlogPost)
				r.Post("/blog/upload", s.handleAdminUploadBlogImage)
			})
		})
	})

	// Sandbox AI gateway: authenticated by the sandbox token, not a session.
	r.Get("/api/v1/ai/sandbox/_providers", s.handleSandboxAIProviders)
	r.HandleFunc("/api/v1/ai/sandbox/{provider}/*", s.handleSandboxAIGateway)

	// Public site-wide announcement banner (no auth — shown across the app)
	r.Get("/api/v1/announcement", s.handleGetAnnouncement)
	r.Get("/_status", s.handleStatusPage) // public status page (status.deployzy.com)

	// Public blog routes (no auth)
	r.Get("/api/v1/blog/posts", s.handleListBlogPosts)
	r.Get("/api/v1/blog/posts/{slug}", s.handleGetBlogPost)

	// Templates — list/detail public with optional auth for star state; star/deploy require login
	r.With(auth.OptionalAuthMiddleware(jwtMgr, database)).Get("/api/v1/templates", s.handleListTemplates)
	r.Get("/api/v1/templates/categories", s.handleListTemplateCategories)
	r.With(auth.OptionalAuthMiddleware(jwtMgr, database)).Get("/api/v1/templates/{slug}", s.handleGetTemplate)
	r.Get("/api/v1/blog/images/{filename}", s.handleServeBlogImage)

	// Telegram webhook (public, no auth — Telegram sends here)
	r.Post("/api/v1/telegram/webhook", s.handleTelegramWebhook)

	// Billing webhooks (public — payment providers call these; both verify
	// signatures and reject unsigned payloads)
	r.Post("/api/v1/billing/webhook", s.handleBillingWebhook)
	r.Post("/api/v1/billing/webhook/polar", s.handlePolarWebhook)

	// GitHub (public routes)
	r.Get("/api/v1/github/connect", s.handleGitHubConnect)
	r.Get("/api/v1/github/callback", s.handleGitHubCallback)
	r.Post("/api/v1/github/webhook", s.handleGitHubWebhook)

	// WebSocket (separate auth via query param)
	r.Get("/api/v1/ws/traffic/{url}", s.handleTrafficWebSocket)
	r.Get("/api/v1/ws/projects/{projectId}/logs", s.handleProjectLogsWS)
	r.Get("/api/v1/ws/projects/{projectId}/terminal", s.handleProjectTerminalWS)
	r.Get("/api/v1/ws/sandboxes/{sandboxId}/terminal", s.handleSandboxTerminalWS)

	return r
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-API-Key")
		w.Header().Set("Access-Control-Max-Age", "86400")

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		next.ServeHTTP(w, r)
	})
}
