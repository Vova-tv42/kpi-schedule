# Error Handling, Resilience & Monitoring

> **Correction (post-implementation, architecture decision).** The server no longer fetches
> or parses `my.kpi.ua` itself — the browser extension does that client-side and pushes the
> parsed schedule instead; see [`docs/architecture/data-storage.md`](data-storage.md). There
> is therefore no server-side session-expiry or DOM-parsing failure mode any more: those risks
> now live inside the extension, running in the student's own browser. §2's flowchart and §3
> below describe what the server actually still has to handle: a stale-push warning and a
> Campus API outage. `model/errors.go` was cleaned up to match — `ERR_PERSONAL_SESSION_EXPIRED`,
> `ERR_SCRAPER_DOM_CHANGED`, and `ERR_INVALID_SESSION_COOKIES` are gone.

## 1. Resilience Philosophy

The server's own failure surface is now small: it stores whatever the extension pushes, and
enriches it against `api.campus.kpi.ua`. It must stay up and keep serving the last-known-good
schedule even if the Campus API is unreachable or the extension hasn't synced recently —
neither should ever crash the server or produce an unhandled 500.

---

## 2. Failure Modes & Strategies

```mermaid
flowchart TD
    Req[Schedule Read Request] --> HasData{Any Lessons Stored?}
    HasData -->|No| Err401[Return 401 ERR_AUTH_REQUIRED — sync the extension first]
    HasData -->|Yes| StaleCheck{refreshed_at older than 14 days?}
    StaleCheck -->|Yes| ReturnStale[Return Stored Schedule, stale: true]
    StaleCheck -->|No| ReturnFresh[Return Stored Schedule, stale: false]

    Push[Extension Pushes Parsed Lessons] --> FetchGroup{Campus API Reachable?}
    FetchGroup -->|Yes| Merge[engine.Merge: enrich + replace lesson set]
    FetchGroup -->|No / Timeout| Degraded[Store Raw Personal Lessons, enrichment_status: degraded]
```

---

## 3. Specific Error Scenarios

### 3.1 Extension Hasn't Synced Recently
- **Symptom**: `user_schedule_state.refreshed_at` is older than 14 days (one full
  week-1/week-2 cycle plus margin).
- **Handling**: this is not an error. The stored schedule is still returned, flagged
  `stale: true`. There is no session to expire and nothing for the server to retry — the
  student (or a future reminder from the Telegram bot) just needs to open the extension
  again. See [`docs/architecture/data-storage.md`](data-storage.md) §4.

### 3.2 No Schedule Ever Pushed
- **Symptom**: a schedule read is requested for a `telegram_id` with no row in
  `user_schedule_state`.
- **Handling**: return `HTTP 401 Unauthorized` with error code `ERR_AUTH_REQUIRED`, telling
  the caller to sync the extension first.

### 3.3 Campus API Outage (`api.campus.kpi.ua`)
- **Symptom**: `api.campus.kpi.ua` times out or returns `502 / 503` while merging a freshly
  pushed lesson list.
- **Handling**:
  1. Circuit breaker pattern with 3-second timeout.
  2. Store the pushed personal lessons unenriched (the student still sees their subjects and
     timeslots, though without rich classroom links or lecturer names).
  3. Flag the stored state `enrichment_status: "degraded"`.

---

## 4. Structured Error Response Format

All API errors return consistent JSON:

```json
{
  "success": false,
  "error_code": "ERR_AUTH_REQUIRED",
  "message": "No schedule data stored yet; sync the browser extension first.",
  "timestamp": "2026-09-01T10:15:00Z"
}
```

Standard Error Codes:
- `ERR_AUTH_REQUIRED`: User not linked, or linked but no schedule has ever been pushed.
- `ERR_CAMPUS_API_UNAVAILABLE`: Public group API unreachable.
- `ERR_GROUP_NOT_FOUND`: Specified group ID does not exist in catalog.
- `ERR_USER_NOT_FOUND`: No user exists for the given `telegram_id`.
- `ERR_ISSUE_NOT_FOUND`: No issue exists for the given id (admin issue endpoints).
- `ERR_INVALID_REQUEST`: Malformed request (bad date format, missing required field, etc).
- `ERR_INTERNAL`: Unexpected server-side failure.
- `ERR_UNAUTHORIZED`: Missing or invalid `X-Internal-Token`.
- `ERR_RATE_LIMITED`: Too many requests (per-IP, per-user, or pairing brute-force limit exceeded) — see §5.

---

## 5. Rate Limiting

Rate limiting is tiered by threat model and identity across both the HTTP API and the in-process Telegram bot. All limiters stay in-memory (single Fly.io Machine with a 15m scale-to-zero idle timeout — short windows expire naturally while sleeping), except the `/issues` hourly cap which queries SQLite directly so it survives sleep/restarts.

### 5.1 Real Client IP Resolution (`TRUSTED_IP_HEADER`)

- On **Fly.io**, `fly.toml` sets `TRUSTED_IP_HEADER = "Fly-Client-IP"`. The router mounts chi's `middleware.ClientIPFromHeader("Fly-Client-IP")` because Fly Proxy unconditionally overwrites that header on every inbound request.
- In **local development** (when `TRUSTED_IP_HEADER` is unset/empty), the router uses `middleware.ClientIPFromRemoteAddr` (the raw TCP peer) so untrusted clients cannot spoof `X-Forwarded-For` / `Fly-Client-IP`.
- If `TRUSTED_IP_HEADER` is configured but absent on a direct request, `resolvedClientIP` falls back to `r.RemoteAddr` (canonicalized via `httprate.CanonicalizeIP`) rather than collapsing headerless requests onto `""`.

### 5.2 HTTP API Limits

All `HTTP 429` responses include a `Retry-After` header (seconds) and the standard `APIError` JSON envelope (`error_code: "ERR_RATE_LIMITED"`).

| Surface | Limit | Key | Notes |
| :--- | :--- | :--- | :--- |
| Public sync & pairing routes (`POST /api/v1/auth/pair/verify`, `/schedule/sync`, `/schedule/raw-sync`) | **30 req / min** | Real client IP | NAT/dorm-friendly DoS backstop (`httprate`). Oversized bodies > **2 MiB** return `HTTP 413`. |
| Pairing code brute-force guard (shared across `/auth/pair/verify`, `/schedule/sync`, `/schedule/raw-sync` when `pair_code` is present) | **5 failed attempts / 5 min** | Real client IP | Only **invalid/expired** codes are recorded; valid pairings do not penalize students sharing dorm/campus Wi-Fi. |
| Schedule sync (`POST /api/v1/schedule/sync`, `/schedule/raw-sync`) | **10 syncs / 5 min** | `telegram_id` | Protects single-writer SQLite and Campus API without throttling peers on shared NAT. Calls authenticated via `X-Internal-Token` are exempt. |
| Internal routes (`X-Internal-Token`), `/api/v1/admin/*`, `/api/v1/cron/lesson-alerts`, `/healthz` | **Exempt** | — | Protected by high-entropy shared secrets or probes; avoids self-inflicted outages from proxied callers. |
| `POST /api/v1/telegram/webhook` | **Exempt** from HTTP IP limiter | — | Telegram sends all updates from shared edge IPs (`149.154.160.0/20`, `91.108.4.0/22`). Authenticated via `X-Telegram-Bot-Api-Secret-Token`; user throttling runs inside the bot (§5.3). |

### 5.3 Telegram Bot Per-User & Per-Chat Limits

The Telegram bot runs in-process (`apps/server/internal/bot/`) with `MaxRoutines: 64` (bounded concurrency instead of unbounded `-1`) and uses `apps/server/internal/ratelimit` for identity-based throttling:

| Guard | Limit | Key | Behavior when exceeded |
| :--- | :--- | :--- | :--- |
| General anti-spam (`b.wrap`) | **2 req/s, burst 15** | `user.id` | Only applies when `shouldCountActor` is `true` — passive non-command chatter in group chats is **never** throttled. Sends at most **1 Ukrainian notice per 15s** per user (callback toast or DM/chat reply) and silently drops further spam without logging to admin telemetry. |
| `/ping` mentions | **1 / 60s** | `chat.id` | Regular `/ping` only (`/ping set` is unaffected). Replies with a Ukrainian countdown in seconds. |
| Pairing code generation (`/link`, inline link/console script buttons) | **6 / 5 min** | `user.id` | Prevents DB write spam while letting legitimate users switch between extension and console script instructions. |
| `/issues` creation | **5 / hour** | `user.id` | Enforced via SQLite `CountIssuesByAuthorSince` (survives Fly scale-to-zero) both when starting a draft (`startIssueDraft`) and as a final check before insert (`handleIssueBodyInput`). |

See [`docs/bot/telegram-bot-design.md`](../bot/telegram-bot-design.md) and [`docs/bot/issues.md`](../bot/issues.md).

