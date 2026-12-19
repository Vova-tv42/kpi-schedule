# Admin Web Dashboard Architecture & Security Model

This document specifies the architecture, hosting, security mechanisms, and telemetry pipeline for the **KPI Schedule Admin Web Dashboard** located in `apps/admin`.

---

## 1. High-Level Architecture & Deployment Model

```
                                      ┌──────────────────────────────────────┐
                                      │         Google Identity Provider     │
                                      │            (OAuth 2.0 PKCE)          │
                                      └──────────────────┬───────────────────┘
                                                         │
                                                         ▼
┌────────────────────────┐              ┌────────────────────────────────────┐
│      Admin Browser     │ ◄──────────► │       SvelteKit Admin Portal       │
│  (Console UI with TW)  │  Auth Cookie │        (Deployed on Vercel)        │
└────────────────────────┘              └───────┬────────────┬─────────────┬─┘
                                                │            │             │
                       Query Machine State      │            │             │ Manage Admins,
                       (Bypasses Fly Proxy,     │            │             │ Whitelist, Sessions,
                        Never wakes microVM)    ▼            │             ▼ Retention & Actions
                                       ┌────────────────┐    │      ┌──────────────┐
                                       │  Fly Machines  │    │      │    NeonDB    │
                                       │      API       │    │      │ (Serverless  │
                                       │(api.machines.  │    │      │  PostgreSQL) │
                                       │     dev)       │    │      └──────▲───────┘
                                       └────────────────┘    │             │
                                                             │             │
                                   Admin Proxy Requests      │             │
                                   (Authenticated by Secret, │             │
                                    Triggers cold boot)      ▼             │
                                               ┌──────────────────────┐    │ Async Telemetry
                                               │    Go Main Server    ├────┘ (Non-blocking POST,
                                               │ (kpi-schedule.fly.dev│      Anonymous metadata)
                                               │  Scale-to-Zero 15m)  │
                                               └──────────────────────┘
```

The Admin Web Dashboard is hosted independently on **Vercel** (`apps/admin`), decoupled from the main Go server (`apps/server`) on Fly.io. This guarantees:
1. The admin interface is always online and accessible, even while the main server is completely powered down.
2. The main server does not spend CPU cycles rendering web pages or hosting dashboard assets.
3. Secondary features (action logs, session management, admin accounts) live in an external database (**NeonDB** in production or **Docker PostgreSQL** in local development), preventing bloat on the main server's disk volume.

### 1.1 Dual Database Adapter Support
The admin database client (`src/lib/server/db.ts`) dynamically detects the database target based on the `DATABASE_URL`:
- **Local Development**: When `DATABASE_URL` references `localhost`, `127.0.0.1`, or a local port (e.g. port 5435), it uses the standard TCP `postgres` driver connected to the local Docker container (`kpi-admin-postgres`). Run `bun run db:up` to start the local container.
- **Production on Vercel**: When `DATABASE_URL` references `neon.tech`, it uses `@neondatabase/serverless` over HTTP/WebSocket connection pooling, optimized for serverless edge/lambda execution without persistent TCP connection limits.

---

## 2. Authentication & Authorization Security Model

### 2.1 Google OAuth 2.0 PKCE Only
- No passwords, magic links, or username-based logins exist. Only Google OAuth 2.0 with Proof Key for Code Exchange (PKCE) is allowed.
- Powered by `arctic` for runtime-agnostic security.

### 2.2 Strict Whitelist Enforcement (Zero Storage on Rejection)
When a Google account authenticates:
1. The email is normalized and checked against `SUPERADMIN_EMAIL` (configured in secret variables).
2. If not the superadmin, the email is checked against the `admin_users` table in NeonDB.
3. **Strict Rejection Policy**: If the email is neither the superadmin nor an approved secondary admin:
   - Access is immediately blocked (`403 Forbidden`).
   - **Zero data is stored**: No session is created, no cookie is set, and no record is added to the database.
   - The user is redirected to `/login?error=forbidden`.

### 2.3 Role-Based Access Control (RBAC)
The system defines three privilege tiers:

| Capability | `superadmin` | `read-write` | `read-only` |
| :--- | :---: | :---: | :---: |
| View Recent Actions Telemetry | ✅ | ✅ | ✅ |
| View SQLite Database Tables & Rows | ✅ | ✅ | ✅ |
| Edit Database Table Rows | ✅ | ✅ | ❌ |
| View Issue Queue & Discussion Threads | ✅ | ✅ | ✅ |
| Change Issue Status (with an optional note) | ✅ | ✅ | ❌ |
| Reply in an Issue Thread | ✅ | ✅ | ❌ |
| Close / Reopen an Issue Thread | ✅ | ✅ | ❌ |
| Delete an Issue | ✅ | ✅ | ❌ |
| Run Custom SQL Queries | ✅ | ✅ | ❌ |
| Add / Update / Delete Admins | ✅ | ❌ | ❌ |
| Adjust Retention Settings | ✅ | ✅ | ❌ |
| Trigger Manual Cleanup | ✅ | ✅ | ❌ |

- **Protection of Issue Writes**: For `read-only` users, the status control, the thread composer, the close/reopen button and the delete action are all hidden or replaced by a lock affordance, the proxy route returns `403 Forbidden` before calling the main server, and the main server rejects the call again via `adminWritePermissionMiddleware`. Reading the queue and the full thread stays open to every role — triage is a team activity, and a read-only admin still needs the context.
- **Protection of Custom Queries**: For `read-only` users, the Custom Query console is completely disabled in the UI and blocked at the API layer with `403 Forbidden`.
- **Immediate Session Revocation**: When an admin's role is updated or their account is deleted by the superadmin, all their active sessions in `admin_sessions` are immediately purged.

---

## 3. Fly.io Scale-to-Zero Integration & Wake Prevention

### 3.1 Non-Waking Status Checks via Fly Machines API
- Standard HTTP calls to `kpi-schedule.fly.dev` route through Fly Proxy, which immediately triggers a microVM cold boot.
- To monitor server health without waking it, the dashboard queries Fly.io's control plane:
  `GET https://api.machines.dev/v1/apps/{app_name}/machines` with `Authorization: Bearer <FLY_API_TOKEN>`.
- The Machines API queries Fly's control plane directly and **never sends traffic through Fly Proxy or to the VM**, allowing real-time status checks (`awake`, `sleeping`, `transitioning`, `down`, `unconfigured`) with **zero wake-ups**.
- **Lifecycle & Initial Loading State**: The client status store (`server-status-store.svelte.ts`) initializes with status `'loading'`, displaying a neutral loading indicator (`Checking`) in the header rather than flashing false `Offline` alerts while awaiting external signals. When Fly responds, the status pill updates dynamically to `Awake`, `Standby`, `Starting`, or `Unconfigured` with a static `6px` semantic dot and lowercase Fly region tag. If Fly Machines API fails to respond within the 5-second timeout window or reports a down/failed state, it transitions cleanly to `Offline`.

### 3.2 Server Sleep Interlock UX
- If the server is in standby (`sleeping`), the Database Tables and Custom Query pages do **not** auto-fetch on mount.
- Instead, a tactile **Scale-to-Zero Guard Banner** warns the admin:
  > *"The main server is currently in Scale-to-Zero standby on Fly.io to save compute billing. Proceeding will trigger a cold-boot (~500ms) and keep the machine awake for 15 minutes of idle time."*
- The admin must explicitly click `[Wake Server & Load Tables]` to proceed, or click `[Stay in Standby]` to return to the telemetry actions page (which reads purely from NeonDB).

---

## 4. Anonymous Action Telemetry & Retention Lifecycle

### 4.1 Non-Blocking Event Reporting
- Whenever the Go main server processes a Telegram command, callback, browser extension schedule sync, scheduled lesson alert, or mutating admin operation (table row updates, custom queries executed via the dashboard), it is already awake.
- An asynchronous telemetry client enqueues an anonymous event payload into a bounded in-memory channel drained by a dedicated background worker, which dispatches to `POST /api/ingest/action` on the admin dashboard with header `X-Ingest-Key`.
- **Supported Event Types**:
  - `telegram_command`: Bot command invocations (e.g. `/today`, `/week`, `/settings`).
  - `telegram_callback`: Inline button interactions.
  - `extension_sync`: Schedule pushes from the browser extension.
  - `cron_alert`: Periodic lesson reminder dispatches.
  - `admin_action`: Dashboard-initiated SQLite mutations (`update_row:<table_name>`) and console executions (`custom_query`).
- **Anonymity Guarantee**: All user-identifying attributes (Telegram IDs, user IDs, chat IDs, names, phone numbers, tokens) are strictly scrubbed from `metadata` before persistence.
- **Pseudonymous Unique-User Counting**: To count how many distinct users interact with or receive alerts from the bot without collecting extra personal data or waking the Fly VM, the Go server tags events with `actor_hash` — the first 16 lowercase hex chars of `HMAC-SHA256(ADMIN_INGEST_KEY, "tg_user:" + telegram_user_id)` — for:
  - bot interactions (`telegram_command`, `telegram_callback`, private messages, and group slash-command aliases),
  - successful personal lesson alert deliveries (`cron_alert` / `lesson_alert_delivery`, deduplicated per cron run; never emitted for group chat alerts), and
  - extension/console schedule syncs (`extension_sync` / `console_sync` `schedule_sync`).
  Raw Telegram IDs never leave the main server, and existing users do not need to re-configure anything. The ingest endpoint validates the 16-hex-char format and stores it in a dedicated nullable `recent_actions.actor_hash` column (and strips `actor_hash` from `metadata` if ever present). `GET /api/actions` **never returns `actor_hash` per row** — it only computes aggregate `unique_users` and `unique_users_24h` counts via `COUNT(DISTINCT actor_hash)`. Because `actor_hash` lives on `recent_actions`, it is automatically pruned along with the configured `retention_hours` window.
- **Live Bot & Connected Group Stats (`GET /api/stats`)**: Proxies to the main server's `GET /api/v1/admin/stats` (only when the Fly VM is awake or when the admin explicitly clicks to wake it, preserving Scale-to-Zero). Displays total `registered_users` (`users` table), `synced_users` (`user_schedule_state` with `lesson_count > 0`), exact `connected_tg_groups` (`bot_groups` where `telegram_chat_id IS NOT NULL`), and connected academic groups aggregated by `(academic_group_name, faculty)` with `chat_count`. Telegram chat IDs, chat titles, and creator IDs are excluded from the payload.
- **Resilience**: Telemetry dispatches via a bounded channel (100 capacity) with non-blocking drop and a 2s HTTP timeout. If the queue is full or the dashboard is unreachable, metrics are dropped without leaking goroutines or delaying server requests.

### 4.2 Retention Window & Free Tier Cleanup
- Telemetry events are stored in NeonDB's `recent_actions` table.
- The retention window is configurable in the Settings tab (default: 72 hours).
- **Cleanup Triggers**:
  1. **Opportunistic Pruning**: During normal telemetry ingestion, a small percentage of requests automatically execute a quick `DELETE` of expired rows.
  2. **External Free Cron**: `POST /api/cron/cleanup` can be scheduled via `cron-jobs.com` or `cron-job.org` using `Authorization: Bearer <CRON_SECRET>` on an hourly, 6-hour, or daily basis.
  3. **Manual Trigger**: Administrators with `read-write` or `superadmin` role can trigger cleanup on demand from the Settings tab (`read-only` is blocked with `403 Forbidden`).

---

## 5. UI Architecture & Design System

The Admin Dashboard uses a restrained dual-theme graphite system — **Graphite Paper** (Light) and **Graphite Instrument** (Dark) — with neutral layered surfaces, hairline borders, and a single signal cobalt accent.

### 5.1 Theme Engine & Mode Switching
- **Mode Management (`mode-watcher`)**: Built with `mode-watcher` (official Svelte 5 theme manager from `@svecosystem`). Injected at the root in `src/routes/+layout.svelte` via `<ModeWatcher defaultMode="dark" track={true} />`.
- **Zero-FOUC Guarantee**: Applies theme class directly to the document head before render and declares `<meta name="color-scheme" content="light dark" />` in `src/app.html` to prevent flashes of un-themed content. Persists admin preference in `localStorage` under `mode-watcher-mode`.
- **Tailwind CSS v4 Compatibility**: Configured in `src/routes/layout.css` using `@custom-variant dark (&:where(.dark, .dark *));`, synchronizing Tailwind v4 with `mode-watcher`'s HTML class toggling.
- **Interactive Switcher (`ThemeToggle.svelte`)**: A compact icon toggle button (`32×32`) mounted in both `TelemetryHeader` and `/login`. Uses CSS-driven visibility toggling (`:global(.dark)`) so the active icon matches the document theme class on first paint without hydration flicker.

### 5.2 Layout & Navigation Hierarchy
- **Left Sidebar Rail (`Navbar.svelte`)**: Fixed `w-64` (`256px`) navigation rail (`bg-[var(--color-sidebar)]`, border `border-[var(--color-border)]`) with flat `BrandMark`, consolidated 5-item navigation, and an account footer (email, role label, and `Sign out` link):
  - **Observe**: `Overview` (`/`), `Activity` (`/actions`), `Issues` (`/issues`, quiet `RO` label for read-only admins).
  - **System**: `Database` (`/database` — tabbed workspace covering `Tables` and `SQL console` at `/database/query`, plus table inspector `/database/[table]` with an inline table switcher), `Settings` (`/settings` — retention, manual cleanup, and superadmin `Admin access` section at `#access`).
  - **Legacy Route Consolidation**: `/admins` redirects superadmins to `/settings#access` and non-superadmins to `/` (route guards in `hooks.server.ts` remain enforced on `/admins` and `/api/admins`).
  - **Mobile Support**: Off-canvas sliding drawer with backdrop overlay for viewports `< 1024px`.
- **Top Header (`TelemetryHeader.svelte`)**: Sticky `h-14` bar (`bg-[var(--color-canvas)]/90 backdrop-blur-sm`, border `border-[var(--color-border)]`):
  - Mobile menu trigger and current section breadcrumb on the left.
  - Non-waking Fly.io VM status pill (`Awake`, `Standby`, `Starting`, `Checking`, `Unconfigured`, `Offline`) with static semantic dot, optional region tag, and manual recheck button.
  - Compact `ThemeToggle.svelte`.
- **Main Operations Viewport**: Fluid scroll container capped at `max-w-[1440px]` with `px-4 py-6 sm:px-8 sm:py-8` padding and standard thin scrollbars (`scrollbar-width: thin`, `scrollbar-color`, with legacy WebKit fallback inside `@supports not (scrollbar-color: auto)`).

### 5.3 Design Tokens & Aesthetic Modes

| Token Category | Dark Mode ("Graphite Instrument") | Light Mode ("Graphite Paper") |
| :--- | :--- | :--- |
| **Sidebar Surface** | `#0d0d0f` | `#f4f4f6` |
| **Canvas Background** | `#121215` | `#fafafa` |
| **Card / Surface** | `#18181c` | `#ffffff` |
| **Raised Surface** | `#222227` | `#f2f2f5` |
| **Hairline Border** | `rgba(237, 237, 240, 0.08)` | `rgba(20, 20, 23, 0.09)` |
| **Primary Typography** | `#ededf0` | `#141417` |
| **Secondary / Muted Text** | `#a1a1aa` / `#7e7e88` | `#52525b` / `#71717a` |
| **Accent (Signal Cobalt)** | `#5b9cf6` | `#1d5bd6` |
| **Primary Button** | `#ededf0` fill / `#121215` text | `#141417` fill / `#fafafa` text |
| **Semantic Status** | Positive `#4cc38a`, Warning `#e5a93c`, Negative `#e55353` | Positive `#15803d`, Warning `#b45309`, Negative `#dc2626` |

#### Typography Stack
- Interface Font: `Geist` (`400`, `500`, `600`) in sentence case with `tabular-nums` for figures.
- Monospace Font: `JetBrains Mono` (`400`, `500`) for SQL, JSON payloads, table names, timestamps, and numeric metadata.

### 5.4 Reusable Primitives
- `BrandMark.svelte`: Flat `20×20` 2×2 timetable grid SVG mark with one accent cell.
- `Badge.svelte`: Sentence-case semantic badges supporting `lime` (mapped to the cobalt accent), `amber`, `emerald`, `crimson`, `slate`, `cyan`, and `violet`, with an optional `6px` status dot.
- `ThemeToggle.svelte`: Compact icon button toggling Light/Dark color schemes via `mode-watcher`.
- `Modal.svelte`: Built on the native `<dialog>` element opened via `showModal()` with `closedby="any"` light-dismiss (plus pointer-bounds fallback), native Escape handling, `overscroll-behavior: contain`, and consistent level-1 modal heading.
- `ServerInterlockModal.svelte`: Built on `Modal.svelte` to guard against unintentional cold boots of the Fly.io microVM (`Keep sleeping` focused by default).
- `ActivityChart.svelte`: SVG hourly event volume bar chart derived from `/api/actions?limit=200` with muted horizontal gridlines, peak/hover accent highlight, error top-cap indicator, keyboard-accessible bar tooltips, and a ranked category share strip.
- `DatabaseHeader.svelte`: Shared `Database` page header with `Tables` and `SQL console` navigation tabs.

### 5.5 Issue Queue

The Issue Queue is the triage surface for bug reports and feature requests filed from the bot's `/issues` command ([`docs/bot/issues.md`](../bot/issues.md)). Unlike telemetry, issues live in the **main server's SQLite database**, not in the dashboard's own Postgres — the dashboard is a client here, proxying through `fetchMainServer` exactly as the database browser does.

| Route | Purpose |
| :--- | :--- |
| `/issues` | Queue table: `#N`, title, type, reporter, status badge, thread indicator, filing date. Status tabs (with per-status counts), a type filter, free-text search over title and body, and 25-per-page paging. |
| `/issues/[id]` | Issue detail: metadata strip, full body, the status control with its optional note, the discussion thread with its composer and close/reopen control, and the delete action. |
| `/api/issues` | `GET` proxy → `/api/v1/admin/issues`. |
| `/api/issues/[id]` | `GET` proxy → the issue and its thread; `PATCH` → the status endpoint; `POST` → a new admin comment; `DELETE` → remove the issue. |
| `/api/issues/[id]/thread` | `PATCH` proxy → close or reopen the discussion. |

Neither page has a `+page.server.ts`: `hooks.server.ts` already blocks unauthenticated requests globally, and the pages read `page.data.user` from the root layout, matching `/database/[table]`.

Most actions here are visible to the reporter, and the UI says so:
- **Saving a status** DMs them the change. The Save button is disabled until the selection actually differs, and re-sending an unchanged status is a no-op server-side, so an accidental double-save never produces a second DM.
- **The optional note** beside the status control is a one-way explanation ("rejected because…") delivered with that DM and kept on the reporter's issue screen. It does not open a discussion. The field is disabled until the status actually changes, mirroring the server, which refuses a note without a change rather than dropping it silently. It resets on every load, because it belongs to the change being composed rather than to the issue.
- **Sending a reply** opens the discussion thread in the bot — threads are admin-initiated, so the reporter cannot start one. The header states this while `thread_state` is `none`. The composer enforces the same 3000-character limit as the bot and the API.
- **Close Discussion** stops the reporter replying while leaving the transcript readable to them, and can be reopened; both directions DM them. While closed, the composer is replaced by a lock notice — the server returns `409` on a reply into a closed thread, so reopening is always a deliberate act.
- **Delete** is behind a `Modal` confirmation that names the issue and its message count, and states plainly that the reporter is *not* notified. On success the page navigates back to the queue, since nothing is left at that URL.

The queue's thread column distinguishes the three states: a muted `MessageSquareOff` for a closed discussion, a cyan `MessageSquare` for an open one, and an em dash when none was ever started.

Status vocabulary, badge palette and label fallbacks live in [`src/lib/issues.ts`](../../apps/admin/src/lib/issues.ts), the one place to update when a status is added on the server; an unrecognised value renders as its raw wire value rather than an empty cell. `duplicate` uses the `violet` Badge variant added for it; `rejected` shares `crimson` with `cancelled`, since both are terminal refusals and the label already tells them apart.
