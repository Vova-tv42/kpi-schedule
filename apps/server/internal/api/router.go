package api

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"kpi-schedule-bot/server/internal/ratelimit"
	"kpi-schedule-bot/server/internal/telemetry"
)

type handlers struct {
	svc                 *Service
	internalToken       string
	telemetry           *telemetry.Client
	pairCodeFailLimiter *ratelimit.WindowLimiter
	userSyncLimiter     *ratelimit.WindowLimiter
}

// RouterOpts holds optional dependencies and configuration for NewRouterWithOpts.
type RouterOpts struct {
	TelegramWebhookHandler http.HandlerFunc
	CronHandler            *CronHandler
	AdminSecret            string
	Telemetry              *telemetry.Client
	TrustedIPHeader        string
}

// NewRouter builds the full /api/v1 route tree. Optional telegramWebhookHandler
// mounts the POST /api/v1/telegram/webhook route outside of IP rate limiting.
func NewRouter(svc *Service, internalToken string, telegramWebhookHandler ...http.HandlerFunc) http.Handler {
	var webhook http.HandlerFunc
	if len(telegramWebhookHandler) > 0 {
		webhook = telegramWebhookHandler[0]
	}
	return NewRouterWithOpts(svc, internalToken, RouterOpts{
		TelegramWebhookHandler: webhook,
	})
}

// NewRouterWithOpts builds the route tree with explicit options.
func NewRouterWithOpts(svc *Service, internalToken string, opts RouterOpts) http.Handler {
	h := &handlers{
		svc:                 svc,
		internalToken:       internalToken,
		telemetry:           opts.Telemetry,
		pairCodeFailLimiter: ratelimit.NewWindowLimiter(5, 5*time.Minute),
		userSyncLimiter:     ratelimit.NewWindowLimiter(10, 5*time.Minute),
	}
	r := chi.NewRouter()

	r.Use(middleware.RequestID)
	r.Use(corsMiddleware())
	// Resolve the real client IP from a reverse-proxy header only when
	// explicitly configured (e.g. Fly-Client-IP on Fly.io). Otherwise read
	// the raw TCP peer so untrusted clients cannot spoof forwarding headers.
	if opts.TrustedIPHeader != "" {
		r.Use(middleware.ClientIPFromHeader(opts.TrustedIPHeader))
	} else {
		r.Use(middleware.ClientIPFromRemoteAddr)
	}
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)

	r.Get("/healthz", h.getHealthz)

	r.Route("/api/v1", func(r chi.Router) {
		// Telegram webhook route (public, authenticity verified via secret token header).
		// Must NOT be wrapped by ipRateLimitMiddleware — Telegram edge IPs are shared across all users.
		if opts.TelegramWebhookHandler != nil {
			r.Post("/telegram/webhook", opts.TelegramWebhookHandler)
		}

		// Cron webhook route (authenticity verified via cron token).
		if opts.CronHandler != nil {
			r.HandleFunc("/cron/lesson-alerts", opts.CronHandler.HandleLessonAlerts)
		}

		// Protected admin dashboard routes (require X-Admin-Secret).
		// Must NOT be wrapped by ipRateLimitMiddleware — dashboard requests proxy from single server IP.
		r.Route("/admin", func(r chi.Router) {
			adminSecret := opts.AdminSecret
			if adminSecret == "" {
				adminSecret = internalToken
			}
			r.Use(adminTokenMiddleware(adminSecret))

			r.Get("/stats", h.getAdminStats)
			r.Get("/tables", h.getAdminTables)
			r.Get("/tables/{table}", h.getAdminTableRows)

			// Reading the issue queue and its threads is available to every
			// admin role; only writes are gated below.
			r.Get("/issues", h.getAdminIssues)
			r.Get("/issues/{id}", h.getAdminIssue)

			r.Group(func(r chi.Router) {
				r.Use(adminWritePermissionMiddleware())
				r.Put("/tables/{table}/row", h.putAdminTableRow)
				r.Post("/query", h.postAdminQuery)
				r.Patch("/issues/{id}/status", h.patchAdminIssueStatus)
				r.Patch("/issues/{id}/thread", h.patchAdminIssueThread)
				r.Post("/issues/{id}/comments", h.postAdminIssueComment)
				r.Delete("/issues/{id}", h.deleteAdminIssue)
			})
		})

		// Public extension and console script endpoints (authenticated via pair_code or user_token in payload/header).
		// Guarded by a NAT-friendly per-IP DoS backstop; pairing brute-force and per-user sync caps run in handlers.
		r.Group(func(r chi.Router) {
			r.Use(publicIPRateLimitMiddleware())

			r.Post("/auth/pair/verify", h.postAuthPairVerify)
			r.Post("/schedule/sync", h.postScheduleSync)
			r.Post("/schedule/raw-sync", h.postScheduleRawSync)
		})

		// Protected internal routes (require X-Internal-Token, e.g. for bot / admin calls).
		// Exempt from public IP rate limiting because callers authenticate with a high-entropy shared secret.
		r.Group(func(r chi.Router) {
			r.Use(internalTokenMiddleware(internalToken))

			r.Route("/auth", func(r chi.Router) {
				r.Post("/pair/generate", h.postAuthPairGenerate)
				r.Get("/status/{telegramId}", h.getAuthStatus)
				r.Delete("/unlink/{telegramId}", h.deleteAuthUnlink)
			})

			r.Route("/schedule", func(r chi.Router) {
				r.Get("/today", h.getScheduleToday)
				r.Get("/tomorrow", h.getScheduleTomorrow)
				r.Get("/date", h.getScheduleDate)
				r.Get("/week", h.getScheduleWeek)
			})

			r.Get("/groups", h.getGroups)
			r.Get("/time/current", h.getTimeCurrent)
		})
	})

	return r
}
