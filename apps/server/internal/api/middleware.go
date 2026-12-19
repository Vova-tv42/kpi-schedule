package api

import (
	"crypto/subtle"
	"math"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/httprate"

	"kpi-schedule-bot/server/internal/model"
)

// internalTokenMiddleware requires the X-Internal-Token header to match the
// configured secret. Applied to every /api/v1 route except /healthz.
func internalTokenMiddleware(expected string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token := r.Header.Get("X-Internal-Token")
			if expected == "" || subtle.ConstantTimeCompare([]byte(token), []byte(expected)) != 1 {
				model.WriteError(w, http.StatusUnauthorized, model.ErrUnauthorized, "missing or invalid X-Internal-Token header")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// adminTokenMiddleware requires the X-Admin-Secret header (or X-Internal-Token fallback)
// to match the configured secret.
func adminTokenMiddleware(expected string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token := r.Header.Get("X-Admin-Secret")
			if token == "" {
				token = r.Header.Get("X-Internal-Token")
			}
			if expected == "" || subtle.ConstantTimeCompare([]byte(token), []byte(expected)) != 1 {
				model.WriteError(w, http.StatusUnauthorized, model.ErrUnauthorized, "missing or invalid X-Admin-Secret header")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// adminWritePermissionMiddleware ensures that callers with role 'read-only' cannot perform write operations.
func adminWritePermissionMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			role := r.Header.Get("X-Admin-Role")
			if role == "read-only" {
				model.WriteError(w, http.StatusForbidden, model.ErrUnauthorized, "read-only role cannot perform write or custom query operations")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// publicRequestsPerMinutePerIP is a generous per-IP DoS backstop for public
// extension and browser console sync routes. It is kept NAT-friendly because
// students may share dormitory/campus Wi-Fi; stricter per-failure pairing caps
// and per-user sync caps are enforced inside the handlers.
const publicRequestsPerMinutePerIP = 30

// maxSyncBodyBytes caps incoming JSON payload size on public pairing and sync
// endpoints to protect the 256 MB Fly microVM from oversized bodies.
const maxSyncBodyBytes int64 = 2 << 20 // 2 MiB

// corsMiddleware handles preflight OPTIONS requests and sets CORS headers
// so the browser extension (chrome-extension://*) can communicate with the server.
func corsMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Internal-Token, X-User-Token")
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// resolvedClientIP returns the canonicalized client IP from chi's configured
// ClientIP middleware. When TRUSTED_IP_HEADER is enabled but absent on a direct
// request, GetClientIP returns ""; fall back to RemoteAddr rather than trusting
// spoofable forwarding headers or collapsing all headerless requests onto "".
func resolvedClientIP(r *http.Request) string {
	ip := middleware.GetClientIP(r.Context())
	if ip == "" {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err == nil && host != "" {
			ip = host
		} else {
			ip = r.RemoteAddr
		}
	}
	return httprate.CanonicalizeIP(ip)
}

func writeRateLimited(w http.ResponseWriter, retryAfter time.Duration, msg string) {
	secs := int(math.Ceil(retryAfter.Seconds()))
	if secs < 1 {
		secs = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	model.WriteError(w, http.StatusTooManyRequests, model.ErrRateLimited, msg)
}

// publicIPRateLimitMiddleware rate-limits public extension/script endpoints by
// canonicalized client IP and responds with the standard APIError JSON envelope.
func publicIPRateLimitMiddleware() func(http.Handler) http.Handler {
	return httprate.LimitBy(publicRequestsPerMinutePerIP, time.Minute,
		func(r *http.Request) (string, error) {
			return resolvedClientIP(r), nil
		},
		httprate.WithLimitHandler(func(w http.ResponseWriter, r *http.Request) {
			writeRateLimited(w, time.Minute, "too many requests, slow down")
		}),
	)
}


