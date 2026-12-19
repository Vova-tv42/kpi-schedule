# Backend REST API Overview

> **Correction (post-implementation, architecture decision).** The server no longer accepts
> `my.kpi.ua` cookies — see [`docs/architecture/data-storage.md`](../architecture/data-storage.md).
> `POST /api/v1/auth/session` and `POST /api/v1/schedule/refresh` are **removed**, along with
> the debug-only `POST /api/v1/debug/mykpi/dump` (the whole `internal/mykpi` scraper package
> it exercised is gone). The route table below reflects what actually exists today. The
> browser extension's future schedule-sync endpoint (something like `POST
> /api/v1/schedule/sync`) is **not implemented yet** — see
> [`docs/architecture/data-storage.md`](../architecture/data-storage.md) §4.

## 1. Design Principles

The Golang backend API serves as the core coordinator between the Telegram Bot, Browser Extension, and external KPI schedule services.

- **Base URL Prefix**: `/api/v1`
- **Format**: JSON (`Content-Type: application/json; charset=utf-8`)
- **Authentication**:
  - All `/api/v1/*` routes (except `/healthz`) require a shared secret in the `X-Internal-Token` header, checked against `INTERNAL_API_TOKEN`.
  - The server never authenticates to `my.kpi.ua` itself and holds no student credentials — that happens entirely client-side in the (not-yet-built) browser extension, in the student's own browser session.
- **HTTP Status Codes**:
  - `200 OK`: Request succeeded.
  - `400 Bad Request`: Invalid parameters.
  - `401 Unauthorized`: Missing/invalid `X-Internal-Token`, or no schedule data stored yet for the user (`ERR_AUTH_REQUIRED`).
  - `404 Not Found`: Group or user not found.
  - `413 Payload Too Large`: Request body on public pairing/sync routes exceeds 2 MiB (`ERR_INVALID_REQUEST`).
  - `429 Too Many Requests`: Tiered rate limit exceeded (`ERR_RATE_LIMITED`, includes `Retry-After`) — 30 req/min per IP backstop on public routes, 5 failed `pair_code` attempts / 5 min per IP, or 10 syncs / 5 min per user. See [`docs/architecture/error-handling-resilience.md`](../architecture/error-handling-resilience.md) §5.
  - `500 Internal Server Error`: Unrecoverable merging failure (accompanied by a structured error code).

> **Note on the bot.** The Telegram bot (`/start`, `/link`, `/today`, `/week` implemented so far — see [`docs/bot/telegram-bot-design.md`](../bot/telegram-bot-design.md)) runs **inside this same Go process** (see [`docs/project-repository.md` §4.1](../project-repository.md)) and calls the `api.Service`/`storage.DB` layer directly, in-process, rather than issuing HTTP requests to these routes — the `/schedule/*` and `/auth/pair/generate` endpoints exist as a separately internal-token-protected surface for other internal/admin callers, not as the bot's own client path.

---

## 2. API Route Summary

| Method | Endpoint | Description | Auth Required |
| :--- | :--- | :--- | :--- |
| **POST**| `/api/v1/auth/pair/verify` | Verify 6-digit code and exchange for client auth token | None (Pair Code) |
| **POST**| `/api/v1/schedule/sync` | Ingest parsed personal schedule from browser extension | Bearer token / `X-Internal-Token` |
| **POST**| `/api/v1/auth/pair/generate` | Generate 6-digit one-time pairing code | `X-Internal-Token` |
| **GET** | `/api/v1/auth/status/{telegramId}` | Check if user is `LINKED` (has a pushed schedule) or `NOT_LINKED` | `X-Internal-Token` |
| **DELETE**| `/api/v1/auth/unlink/{telegramId}` | Delete the user and all stored lessons | `X-Internal-Token` |
| **GET** | `/api/v1/schedule/today` | Read stored combined schedule for today | `X-Internal-Token` |
| **GET** | `/api/v1/schedule/tomorrow` | Read stored combined schedule for tomorrow | `X-Internal-Token` |
| **GET** | `/api/v1/schedule/week` | Read stored combined 2-week schedule | `X-Internal-Token` |
| **GET** | `/api/v1/schedule/date` | Read stored combined schedule for a specific date | `X-Internal-Token` |
| **GET** | `/api/v1/groups` | Search & list all academic groups | `X-Internal-Token` |
| **GET** | `/api/v1/time/current` | Query current academic week & day | `X-Internal-Token` |
| **POST**| `/api/v1/telegram/webhook` | Receive Telegram Bot API update payload | `X-Telegram-Bot-Api-Secret-Token` |

All `/schedule/*` reads are passive lookups of whatever was last stored — there is no
inline fetch and no `force_refresh` parameter any more (see
[`docs/api/schedule-endpoints.md`](schedule-endpoints.md)).

The Telegram bot's webhook route (`POST /api/v1/telegram/webhook`), internal-token routes (`X-Internal-Token`), `/api/v1/admin/*`, and `/api/v1/cron/lesson-alerts` are exempt from public HTTP IP rate limiting (see [`docs/architecture/error-handling-resilience.md`](../architecture/error-handling-resilience.md) §5). The bot enforces in-process per-user and per-chat rate limits instead.
Long polling is not used — both local dev (via ngrok) and production use webhooks.
