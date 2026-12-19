# Telegram Bot Architecture & User Experience

> **Runtime note.** The bot is **not a separate service**. It runs inside the single Go backend (`apps/server/internal/bot/`, using `gotgbot/v2`) and shares its process, database, cache, and scheduler. It calls `internal/api.Service` and `internal/storage.DB` directly, in-process — not over HTTP with `X-Internal-Token`, even though the `/api/v1/auth/pair/generate` and `/api/v1/schedule/*` endpoints exist and are internal-token-protected for other internal/admin callers. Updates arrive via webhook (`POST /api/v1/telegram/webhook`), authenticated by `secret_token` via the `X-Telegram-Bot-Api-Secret-Token` header and exempt from IP rate limiting; in-process per-user and per-chat rate limiting runs inside the bot (`MaxRoutines: 64`, 2 req/s burst 15 per user with silent drop after 1 warning per 15s, passive group chat messages exempt, `/ping` 1/60s per chat, `/link` 6/5m per user, `/issues` 5/hour per user — see `docs/architecture/error-handling-resilience.md` §5). Both local development (via ngrok/tunnel) and production use webhooks — no long polling is used. See [`docs/project-repository.md` §4.1](../project-repository.md) for the rationale.
>
> **Implementation status.** `/start`, `/install`, `/link`, `/today`, `/tomorrow`, `/week`, `/me_today`, `/me_tomorrow`, `/me_week`, `/urls`, `/group`, `/group_today`, `/group_tomorrow`, `/group_week`, `/group_url_sync`, `/ping`, and `/settings` are implemented. `/help`, morning reminders, and the stale-schedule background check are **not implemented yet** — see §6.

## 1. Bot Purpose & Features

The Telegram Bot provides students with quick, frictionless access to their verified daily and weekly schedules. It combines:
- **Interactive Inline Buttons**: Seamless switching between Days, Weeks, and Disciplines.
- **Group Chat Integration**: Adding the bot to academic group chats with dedicated group schedules and caller attribution.
- **Smart Enrichments**: Direct links to campus buildings/rooms (`https://kpi.ua/k-5`) and lecturer profiles.
- **Automated Lesson Alerts**: Configurable reminders 10 minutes before and at the start of classes for students and groups.
- **Stale Schedule Alerts**: Notification if the browser extension hasn't pushed an update in a while — there is no server-side session to expire any more, see [`docs/architecture/data-storage.md`](../architecture/data-storage.md) §4.

---

## 2. Command Reference

Commands are scoped via Telegram's `setMyCommands` API (`BotCommandScopeAllPrivateChats` and `BotCommandScopeAllGroupChats`). If a scoped command is invoked in the wrong chat type, a clear Ukrainian error notice is returned, `/issues` included (see [issues.md](issues.md)).

| Command | Scope | Menu Description | Status | Action Description |
| :--- | :--- | :--- | :--- | :--- |
| `/start` | DM / Groups | `Знайомство та головне меню` | ✅ Implemented | In DMs: onboarding screen or deep-link router (`bind_<chatID>`, `cfg_<groupID>`). In groups: introduces the bot and explains available commands. |
| `/install` | DM only | `Інструкція та підключення розкладу` | ✅ Implemented | Shows synchronization options (browser extension vs browser console script) and step-by-step guides. |
| `/link` | DM only | `Отримати код прив'язки браузерного розширення` | ✅ Implemented | Generates a 6-digit one-time code for Browser Extension pairing. |
| `/urls` | DM only | `Посилання на онлайн-заняття` | ✅ Implemented | Interactive menu to manage custom lesson conference URLs (Zoom, Meet, etc.) with prompt-and-delete chat flow (see §3.4). |
| `/today` | DM & Groups | DM: `Показати розклад на сьогодні`<br>Group: `Показати розклад групи на сьогодні` | ✅ Implemented | In DMs: shows today's personal classes. In groups: shows today's overall group schedule. |
| `/tomorrow` | DM & Groups | DM: `Показати розклад на завтра`<br>Group: `Показати розклад групи на завтра` | ✅ Implemented | In DMs: shows tomorrow's personal classes. In groups: shows tomorrow's overall group schedule. |
| `/week` | DM & Groups | DM: `Показати розклад на тиждень`<br>Group: `Показати розклад групи на тиждень` | ✅ Implemented | In DMs: shows personal week schedule. In groups: shows overall group schedule for a week. |
| `/me_today` (`/me-today`) | DM & Groups | `Показати персональний розклад на сьогодні` | ✅ Implemented | Shows today's personal classes. In groups, prepends `👤 Розклад: <Користувач>` attributing who last triggered or navigated the schedule (see §3.5). |
| `/me_tomorrow` (`/me-tomorrow`) | DM & Groups | `Показати персональний розклад на завтра` | ✅ Implemented | Shows tomorrow's personal classes. In groups, carries caller attribution (see §3.5). |
| `/me_week` (`/me-week`) | DM & Groups | `Показати персональний розклад на тиждень` | ✅ Implemented | Shows one academic week compactly. In groups, also carries caller attribution (see §3.5). |
| `/group` | Chat Admins & DM | `Керування академічною групою` | ✅ Implemented | In DMs: interactive group management menu (create, view, edit academic group, unbind, delete, toggle notifications, manage admins, configure `/ping`). In groups: registered exclusively under `BotCommandScopeAllChatAdministrators` (invisible to regular members), providing secure callback buttons to configure in DM. |
| `/group_today` (`/group-today`) | Groups only | `Показати розклад групи на сьогодні` | ✅ Implemented (Alias) | Legacy alias for `/today` in groups. Shows today's overall group schedule fetched directly from the secondary Campus API (`api.campus.kpi.ua`). |
| `/group_tomorrow` (`/group-tomorrow`) | Groups only | `Показати розклад групи на завтра` | ✅ Implemented (Alias) | Legacy alias for `/tomorrow` in groups. Shows tomorrow's overall group schedule fetched directly from the secondary Campus API (`api.campus.kpi.ua`). |
| `/group_week` (`/group-week`) | Groups only | `Показати розклад групи на тиждень` | ✅ Implemented (Alias) | Legacy alias for `/week` in groups. Shows overall group schedule for a week. |
| `/group_url_sync` (`/group-url-sync`) | Groups only | `Синхронізувати посилання з розкладу групи` | ✅ Implemented | Synchronizes the caller's personal schedule lesson URLs with the URLs configured for the academic group bound to the chat (see §3.5). Prompts with a confirmation screen (Proceed/Cancel) that auto-deletes on action; replaces only identical lessons configured in the group settings. |
| `/ping` | Groups only | Group: `Покликати учасників групи`<br>Admin: `Покликати учасників (/ping set для налаштування)` | ✅ Implemented | In groups: tags configured non-bot members (`@user1 @user2 ...`) in batches. Admins can execute `/ping set @u1 @u2 ...` to quickly override the ping roster with an auto-deleted confirmation prompt (see §3.5). |
| `/settings` | DM only | `Особисті налаштування` | ✅ Implemented | Personal settings with in-place toggles: lesson reminders (10m before and at start, on by default), the personal schedule lock (off by default; see §3.5), and an optional low-emphasis pause-period setting (`Пауза на канікули`) to suppress DM alerts on specified dates. |
| `/issues` | DM only | `Повідомити про помилку або запропонувати ідею` | ✅ Implemented | Files bug reports and feature requests through a guided type → title → description wizard, and lists the caller's own issues with their triage status. See [issues.md](issues.md). |
| `/help` | Both | `Довідка та інструкції` | Not yet built | FAQ, troubleshooting, and links to web extension. |


---

## 3. Message Layout Examples

### 3.1 Daily Schedule View (`/today`)

```text
📅 Розклад на 02.09 (Вівторок)

08:30 Процеси розробки вбудованого ПЗ [Лек., Офлайн]
Викладач: Гуменний Д. О.

10:25 Технології DevOps [Практ., Онлайн]    ← clickable link if URL added
Викладач: Колумбет В. П.

▎До кінця пари лишилося: 01:28:26

[ ◀️ ]  [ 📅 Сьогодні ]  [ ▶️ ]
```

(`02.09`, `Викладач:`, and the time are HTML `<b>`/`<code>`; the countdown footer (`▎…`) is a native Telegram `<blockquote>` with bold time `<b>hh:mm:ss</b>` — plain-text here for readability.)

The middle button jumps back to the current day from wherever navigation has wandered
to. There is no separate "refresh" button: every render re-reads storage, so the data is
always fresh — tapping 📅 Сьогодні while already on today is the refresh. The date is
day/month only (no year) and the week/group summary row is gone entirely — a student
already knows their own group, and the parity shows up on the `/week` screen. The
room/online-meeting detail is formatted as `[Лек.|Практ., Онлайн|Офлайн]`: when a URL
is available for this online lesson, the text is wrapped with an HTML link `<a href="...">...</a>`
so students can tap it directly to join.

#### Lesson & Break Real-Time Countdown
When viewing today's schedule (`/today`, `/group_today`, or navigating to today via inline buttons), a dynamic blockquote line is appended at the bottom:
- **During a lesson in progress**: `<blockquote>До кінця пари лишилося: <b>hh:mm:ss</b></blockquote>` (remaining time until the end of the lesson; defaults to 95 minutes duration if end time is unspecified).
- **During a break or before the first lesson** (when lessons remain today): `<blockquote>До кінця перерви лишилося: <b>hh:mm:ss</b></blockquote>` (remaining time until the start of the next upcoming lesson).
- **After all lessons for the day have finished, on days off, or when viewing other dates**: no blockquote is displayed.

### 3.2 Weekly Schedule View (`/week`)

One academic week at a time, deliberately compact (one line per lesson — a full per-lesson
block for six days would not fit a Telegram message):

```text
🗓 Перший тиждень — Поточний
Група: ІП-21

▎Понеділок
10:25 Практичний курс іноземної мови. Частина 1 [Лек., Онлайн]
12:20 Компоненти програмної інженерії. Частина 4 [Лек., Онлайн]

▎Середа - Сьогодні
08:30 Процеси розробки вбудованого ПЗ [Практ., Офлайн]
16:10 Основи розробки трансляторів [Практ., Онлайн]

[ ◀️ Минулий ]  [ ✅ Поточний ]  [ Наступний ▶️ ]
[ 📅 Розклад на сьогодні ]
```

("Перший"/"Другий", "Група:", and the lesson time are HTML `<b>`/`<code>`; the day header
(`▎…`) is a native Telegram `<blockquote>` — plain-text approximations here for
readability.)

Each lesson displays its `[Лек.|Практ., Онлайн|Офлайн]` tag, wrapping it in an HTML link
whenever a custom URL is stored.

The three week buttons are **fixed slots** relative to the real current week (offsets −1,
0, +1), not steps relative to what is on screen — so navigation never drifts further than
one week out from today. Telegram has no disabled-button state, so the slot currently being
displayed renders as a marked, inert button (`✅ …`, callback `week:noop`) instead of being
removed, keeping the row's shape stable. Days are marked *- Сьогодні*/*- Завтра* only in the
current week (offset 0), where those labels can actually apply; the parenthetical
Чисельник/Знаменник label is dropped from the header — bolding just the ordinal word carries
the same information with far less noise.

### 3.3 Onboarding screens (`/start` → `/link`)

Onboarding screens inside a single message, edited in place:

```text
👋 Вітаю! Я покажу твій персональний розклад КПІ. …
Щоб підключити розклад:
Натисни «Як підключити розклад» нижче та обери зручний спосіб!
[ 📥 Як підключити розклад ]  [ 🔗 Прив'язати акаунт ]
[ 📅 Розклад на сьогодні ]                                               ← only if fresh

        ↓ Tapping [ 📥 Як підключити розклад ] (or /install)

⚙️ Як підключити розклад My KPI?
1️⃣ 🧩 Браузерне розширення (Chrome / Edge / Brave / Opera)
2️⃣ 💻 Скрипт для консолі (швидко, без встановлення додатків)
[ 🧩 Розширення ]  [ 💻 Скрипт (консоль) ]
[ ◀️ Назад ]

        ├─→ Tapping [ 🧩 Розширення ]:
        │   🧩 Встановлення розширення …
        │   1️⃣ Завантаж архів (.zip)
        │   2️⃣ Відкрий chrome://extensions
        │   3️⃣ Увімкни «Режим розробника»
        │   4️⃣ Натисни «Завантажити розпаковане»
        │   [ 📥 Встановити розширення ] (external install URL)
        │   [ 🔑 Отримати код прив'язки ]
        │   [ ◀️ Назад ]
        │
        └─→ Tapping [ 💻 Скрипт (консоль) ]:
            💻 Синхронізація через консоль браузера
            ⚠️ Важливо: запустити саме на сайті my.kpi.ua!
            1️⃣ Увійди на my.kpi.ua
            2️⃣ Натисни F12 -> Console
            3️⃣ Скопіюй скрипт і натисни Enter:
            <pre><code class="language-javascript">(async c=>{...})('742918');</code></pre>
            [ 🔄 Оновити скрипт ]
            [ ◀️ Назад ]  [ 🗓 Показати розклад ]
```

`◀️ Назад` returns to the previous onboarding step or start screen; `🗓 Показати розклад` moves forward into the `/week`
view. The schedule screens (§3.1, §3.2) deliberately have **no route back** to onboarding —
it is a one-way path.

The start screen is **state-aware** (`Service.ScheduleFreshness`, no network calls), but only
additively — the onboarding text, install button, and the link button are present in every state, so
re-pairing and re-installation guidance are always accessible:

| State | Extra note | Extra button |
| :--- | :--- | :--- |
| No schedule pushed yet | — | — |
| Pushed, but stale | ⚠️ synced, but may be outdated — sync again | — |
| Pushed and fresh | ✅ already synced | `📅 Розклад на сьогодні` |

`◀️ Назад` re-evaluates this state rather than restoring a snapshot, so a student who pairs
the extension in another tab and then goes back sees the updated screen.

### 3.4 Lesson URLs Interactive Menu (`/urls`)

Allows students to associate video conference links (Zoom, Google Meet, Teams, etc.) with their
lessons (including offline classes in case they are cancelled or moved online).

#### Key Principles:
1. **Deduplication & Refresh Resilience**:
   - Identical lessons are grouped across the entire semester by `(subject_norm, tag)`.
   - Lectures (`tag: "lec"`) and practices (`tag: "prac"`) are distinct items with separate URLs.
   - URLs are stored in a dedicated table (`user_lesson_urls`), so they survive full schedule
     re-syncs and replacements from the browser extension.
2. **All Lessons Configurable (Online & Offline)**:
   - Both online and in-person/offline classes are included in the editable lessons menu. Because offline
     classes may unexpectedly be cancelled or moved online (e.g. air alerts, remote study days), students
     and group admins can configure fallback conference URLs for any lesson.
3. **Zero Chat Pollution (Auto-Deletion)**:
   - When a student taps a lesson button, the interactive menu message edits in-place to prompt for the URL.
   - Any message the user sends during this active prompt is **immediately deleted** via `deleteMessage`
     (in both success and error cases), keeping the chat completely clean.
4. **Validation & Inline Error Handling**:
   - URLs are trimmed and validated (`http`/`https`, host domain, URI parsing).
   - If invalid, the prompt message updates in place with an error notice and asks for a valid URL,
     offering a `[ ◀️ Назад ]` button to cancel.
   - If valid, the URL is saved, the active prompt is cleared, and the message edits back to the
     lesson selection list with a confirmation banner.
   - An existing URL can also be removed via `[ 🗑 Видалити посилання ]`.

```text
🔗 Посилання на заняття

• Технології DevOps [Лек., Онлайн] (https://zoom.us/...)
• Технології DevOps [Практ., Онлайн]
• Основи розробки трансляторів [Практ., Офлайн]

Обери заняття зі списку нижче, щоб додати або змінити посилання:

[ 🔗 Технології DevOps (Лек.) ]
[ ➕ Технології DevOps (Практ.) ]
[ ➕ Основи розробки трансляторів (Практ., Офлайн) ]
[ 📅 До розкладу ]

        ↓ (tapped a lesson, message edited in-place)

🔗 Технології DevOps [Лек., Онлайн]
Поточне посилання: https://zoom.us/...

Надішли посилання на це заняття (Zoom, Google Meet тощо):

[ 🗑 Видалити посилання ]
[ ◀️ Назад ]
```

> [!NOTE]
> **Link Previews Suppressed**: All bot messages and in-place screen updates set `LinkPreviewOptions.IsDisabled: true` so that embedded Zoom/Meet links or website URLs do not render vertical webpage preview cards into the chat.

### 3.5 Group Support, Administration & Caller Attribution

The bot supports Telegram group and supergroup chats with strict privacy, zero chat pollution, and contextual command menus:

#### 1. Command Scopes & Isolation
- **Command Scoping**: Telegram command lists are registered via `setMyCommands` using:
  - `BotCommandScopeAllPrivateChats`: personal schedule (`/today`, `/tomorrow`, `/week`), `/urls`, `/group`, `/settings`, `/install`, `/link`, `/start`.
  - `BotCommandScopeAllGroupChats`: group schedule (`/today`, `/tomorrow`, `/week`), personal schedule in group (`/me_today`, `/me_tomorrow`, `/me_week`), `/group_url_sync`.
  - `BotCommandScopeAllChatAdministrators`: exposes `/group` exclusively to group and supergroup chat administrators alongside the regular group schedule commands. Regular members never see `/group` in command suggestions.
- **Enforced Isolation**: Commands designed for DMs only (`/link`, `/urls`) return `⚠️ Ця команда доступна лише в особистих повідомленнях з ботом.` if invoked in a group. Conversely, group-only commands return `⚠️ Ця команда доступна лише у групових чатах.` if invoked in DMs.
- **Hyphen & Underscore Aliases**: Group and personal schedule commands are registered in Telegram with underscores (`/today`, `/me_today`, `/group_today`, etc.), while message parsing also transparently supports hyphenated aliases (`/group-today`, `/group-tomorrow`, `/group-week`, `/me-today`, `/me-tomorrow`, `/me-week`).

#### 2. Group Administration, Multi-Admin Management & Security
To prevent chat flooding, unauthorized modifications, and permission leaks:
- **Admin Verification in Group**: When `/group` is sent in a group chat, the bot verifies the caller's administrator status (`administrator` or `creator` via `isChatAdmin`). Non-admins receive an immediate alert.
- **Interactive In-Chat Buttons (Callback Protection)**:
  - Rather than posting public URL links, `/group` generates interactive callback buttons (`grp:open_bind:`, `grp:open_cfg:`, `grp:open_accept:`).
  - If a non-admin clicks an in-chat button, the bot re-verifies `isChatAdmin` on the callback query and triggers an alert (`ShowAlert: true`), preventing non-admins from opening the configuration flow.
  - When an authorized administrator taps the button, Telegram opens the DM onboarding deep link (`t.me/<bot>?start=...`).
- **Multi-Admin Management**:
  - **Inviting Co-Admins**: From the DM group settings screen, the creator can tap `[ 👥 Керування адмінами ]` and `[ ➕ Додати адміністратора ]`. The bot queries `getChatAdministrators` for the bound Telegram chat, filtering out bots, the creator, and existing co-admins. The creator can invite eligible administrators with a single tap.
  - **Acceptance Flow**: When an invited administrator executes `/group` in the group chat, the bot detects their `invited` status and offers `[ ➕ Додати до моїх груп ]`. Tapping this adds the group to their personal groups list with `accepted` status and opens the configuration menu in DM.
  - **Strict Access Control**: Uninvited users (including uninvited chat administrators) do not see the group in their DM list and cannot edit its configuration. Deep links (`start=bind_`, `start=cfg_`, `start=accept_`) and all callback queries verify ownership relation against the database.
  - **Removal of Co-Admins**: The creator can remove any added administrator at any time from the `[ 👥 Керування адмінами ]` screen.
  - **Deletion & Ownership Transfer**:
    - If a co-admin chooses `[ 🚪 Вийти з керування ]`, they are simply removed from the group's admin list.
    - If the creator chooses `[ 🗑 Видалити групу ]`, the bot checks if other accepted administrators exist. If so, ownership and creator status are automatically transferred to one of the accepted co-admins; if no other co-admins remain, the group configuration is completely purged from the database.
  - **Disconnect & Reconnect**: Any owner (creator or accepted co-admin) can unbind or rebind the group from/to the chat. Strict 1-to-1 mapping is maintained (a group cannot be bound to two chats, nor can a chat be bound to two groups).


#### 3. Caller Attribution on `/me_today`, `/me_tomorrow`, and `/me_week` in Groups
- When `/me_today`, `/me_tomorrow`, or `/me_week` is invoked in a group chat, it fetches the personalized schedule of the invoking user and prefixes the message with:
  `👤 Розклад: <b>Ім'я Користувача (@username)</b>`
- When any member clicks a navigation button (`◀️`, `📅 Сьогодні`, `▶️`, or week slots), the schedule is refetched for that specific clicking member, and the caller title updates dynamically in place.
- If an unlinked member taps a navigation button, the group message is preserved and a personal popup alert is returned: `🔒 Твій акаунт ще не прив'язано...`.
- **Personal schedule lock** (`users.schedule_locked`, toggled in DM via `/settings` → `[ 🔓/🔒 Захист розкладу ]`, **off by default**): when on, only the user whose schedule a `/me_*` message currently shows can press its buttons, so one message always shows one person's schedule. Anyone else gets a popup (`🔒 Власник цього розкладу заборонив іншим керувати ним...`) and the message is left untouched.
  - The owner is carried statelessly in the button's `callback_data` as a trailing Telegram ID — `nav:<action>:<date>:<ownerID>`, `week:goto:<offset>:<ownerID>`, `week:today:<ownerID>` (`week:noop` needs none) — and the owner's current setting is looked up on each press, so toggling the lock applies to messages already in the chat. The owner is whoever's schedule was last rendered into the message; with the lock off, a press by another member makes that member the new owner, as before.
  - Messages sent before owner tagging carry no owner segment and stay unrestricted. An owner who no longer exists in `users` is treated as unlocked.
  - The lock affects personal schedules only — group schedules (`/today`, `/tomorrow`, `/week` in groups; `gnav:`/`gweek:`) remain navigable by every member.
- In private chats (DMs), caller attribution is omitted completely, preserving personal UX intact.

#### 4. Group Schedules (`/today`, `/tomorrow` & `/week` in Groups)
- In group chats, `/today`, `/tomorrow`, and `/week` fetch and display the official group schedule directly from `api.campus.kpi.ua` for the academic group bound to that Telegram chat.
- Inline navigation buttons (`gnav:` and `gweek:`) navigate dates and weeks for the entire group.
- Legacy aliases `/group_today`, `/group_tomorrow`, and `/group_week` remain fully functional.

#### 5. Group Lesson URLs
- Configured exclusively from the DM group settings (`/group` in DM → Select group → `[ 🔗 Посилання на заняття ]`).
- No separate top-level command is created.
- The bot retrieves the group's timetable from Campus API, lists distinct disciplines, and allows adding, editing, or deleting conference URLs (Zoom, Meet, Teams, etc.).
- Active URL prompts are persisted in `user_group_prompts` with auto-deletion of student text messages.
- Once configured, group schedule messages (`/today`, `/tomorrow`, `/week`, `/group_today`, `/group_tomorrow`, and `/group_week`) render clickable `[Онлайн]` links pointing to the configured meetings.

#### 6. Group URL Synchronization (`/group_url_sync`)
- Available and visible exclusively in Telegram group chats (`BotCommandScopeAllGroupChats` and `BotCommandScopeAllChatAdministrators`). Aliased to `/group-url-sync`.
- **Group Connection Check**: If the chat is not connected to any academic group in the bot database, returns `⚙️ Для цього чату ще не налаштовано академічну групу...`.
- **Account & Schedule Verification**: Checks whether the caller is linked to the bot and has pushed schedule data. If not, prompts the student to link or sync before synchronizing URLs.
- **Confirmation Screen**: Displays an interactive menu warning that proceeding will override matching lesson URLs in their personal schedule with the group's configured URLs. Features `[ ✅ Продовжити ]` and `[ ❌ Скасувати ]` buttons.
- **Caller Isolation**: Buttons are bound to the invoking user (`gsync:confirm:<callerID>`). If another group member taps a button, a personal popup alert is displayed without altering the prompt.
- **Zero Chat Pollution**: Tapping either button immediately deletes the confirmation menu message from the group chat (`deleteMessage`).
- **Selective Synchronization**:
  - Replaces only **identical lessons**: the lesson `(subject_norm, tag)` must appear in both the student's personal schedule and the group's schedule.
  - Replaces only lessons that have a configured URL in the group settings (`bot_group_lesson_urls`). Lessons without a group URL are left untouched.
  - Updates only URLs that are new or different from the student's personal configuration. If all URLs are already identical, reports that no new URLs were found.
  - Personal elective courses or courses outside the group schedule are never altered.
  - Upon selecting `Proceed`, sends a confirmation message to the group: `✅ <Користувач>, посилання на онлайн-заняття успішно синхронізовано з налаштуваннями групи <Група>! (Оновлено занять: <N>)` (or `ℹ️ ... Нових посилань для твоїх занять у групі не знайдено.` when 0 were changed).

#### 7. Group Member Mention Command (`/ping`) & Roster Configuration
- **Purpose**: Mention configured members of the academic group in a single message (e.g. `@user1 @user2 @user3 ...`). Available in group chats only.
- **Invocation by Anyone**: Any member in the bound group chat can trigger `/ping` (with an optional custom text message appended, e.g. `/ping Прокидайтесь!`). The bot tags all configured non-bot users in batches of 40 to avoid message size and mention rate limit truncation. Regular `/ping` calls are limited to **1 per 60 seconds per chat** (`/ping set` is unaffected).
- **Admin Quick-Set Command (`/ping set`)**:
  - Chat administrators can invoke `/ping set @user1 @user2 ...` in the group chat.
  - Automatically filters out bot usernames (usernames ending with `bot`, case-insensitive).
  - To prevent chat pollution, the bot immediately deletes the admin's `/ping set ...` command message via `deleteMessage`.
  - Sends an interactive confirmation prompt (`formatGroupPingSetConfirm`) showing the list of users in a blockquote with `[ ✅ Продовжити ]` and `[ ❌ Скасувати ]` buttons.
  - Caller and admin status are verified on callback query; non-admins and other members cannot confirm the change.
  - Upon selecting either button, the confirmation message is deleted immediately. If confirmed, the group's ping roster is replaced in `bot_group_ping_users`, and a brief confirmation is posted to the chat.
- **Interactive DM Configuration (`/group` in DM)**:
  - From the group settings menu (`formatGroupConfig`), authorized group administrators can tap `[ 📣 Налаштування /ping ]`.
  - **Connected Users Roster**:
    - Displays all configured usernames in a Telegram `<blockquote>` block.
    - Each user is represented as an inline button: `[ ❌ @username ]`. Tapping the button removes the user from the ping roster and updates the screen in place.
    - **Pagination**: 5 users per page. If total pages > 1, displays a pagination row with `◀️` and `▶️`. The row uses `⏹️` as a disabled indicator when on the first or last page.
  - **Adding Users**:
    - Tapping `[ ➕ Додати користувачів ]` prompts the admin to enter usernames separated by whitespace or newlines.
    - User message is deleted immediately (`deleteMessage`).
    - Skips bot usernames and invalid characters, reporting what was added and what was omitted in an informative notice.
    - Persisted in `bot_group_ping_users` and cleared upon group deletion.

#### 8. Holiday / Schedule-Pause Periods (Groups & Optional Personal Setting)
- **Purpose**: At the end of a semester, `api.campus.kpi.ua` continues serving outdated recurring timetables. Group administrators (`creator` and `accepted` co-admins) can configure one or more inclusive `Europe/Kyiv` date ranges in DM via `/group` → `[ 🏖 Канікули / пауза ]` during which no schedule checks, notifications, or Campus API calls happen for the group.
- **Supported Input Formats** (multiple periods allowed, separated by newlines or semicolons, max 20 per group/user):
  - `DD.MM.YYYY - DD.MM.YYYY` (also `D.M.YYYY` or `/` instead of `.`)
  - `DD.MM - DD.MM` (smart year inference: cross-year `20.12 - 31.01` spans Dec→Jan; ranges where both years are omitted and `end < today` shift to next year)
  - `YYYY-MM-DD - YYYY-MM-DD`
  - Single dates (`DD.MM.YYYY`, `DD.MM`, `YYYY-MM-DD`)
  - Range separators: `-`, `–`, `—`, `..`, or whitespace
- **Management UX**: Modeled after the `/ping` roster — paginated list (5 periods/page) with 1-tap removal (`❌ <range>`), `[ ➕ Додати період ]` (auto-deletes the user's DM message via `deleteMessage` and edits the prompt in place), and `[ 🗑 Очистити всі ]`. Callback data uses 8-char UUID prefixes to stay under Telegram's 64-byte limit.
- **DM Prompt Isolation**: Active DM prompts (`user_group_prompts`, `user_url_prompts`) are ignored in group chats so an open DM input prompt never intercepts or deletes group messages.
- **Low-Emphasis Personal Pause (`/settings`)**: Personal schedules from `my.kpi.ua` already exclude days without classes, so personal pause periods (`user_holiday_periods`) sit subtly at the bottom of `/settings` directly above `◀️ Назад` as `[ Пауза на канікули ]` (no extra body text unless at least one period is configured).
- **Schedule Command Behavior**:
  - **Group commands** (`/today`, `/tomorrow`, `/week`, `/group_today`, `/group_tomorrow`, `/group_week`, and inline navigation): When a target date (day view) or week (`offset == 0` with today paused, or all Mon–Sat days paused) matches a configured group period, the bot short-circuits **before** calling `api.campus.kpi.ua` and displays `🏖 Зараз канікули — занять немає!` with the active period range and standard navigation buttons. Partial holiday weeks filter out paused days.
  - **Personal commands** (`/today`, `/tomorrow`, `/week` in DM; `/me_today`, `/me_tomorrow`, `/me_week` in groups): Show the same holiday message when an explicit personal pause period matches **or** automatically when the user's synced `user_lessons` has zero classes across the entire target calendar week (Mon–Sun). Free days inside an otherwise active study week continue showing `🎉 Пар немає — вихідний!`.

---

## 4. Onboarding User Journey

```mermaid
journey
    title Student Onboarding Journey
    section Initial Start
      Student sends /start: 5: Student
      Bot explains personal vs group schedule: 5: Bot
    section Pairing with Extension
      Student taps the link button (or sends /link): 5: Student
      Bot replaces the message with a 6-digit code: 5: Bot
      Student opens browser extension and enters code: 5: Student
      Extension fetches+parses schedule client-side, pushes to server: 5: Student
      Server merges & stores the pushed schedule, notifies bot: 5: Server
      Bot confirms successful pairing: 5: Bot
    section Daily Usage
      Bot delivers morning summary at 08:00: 5: Bot
      Student checks /today or clicks inline buttons: 5: Student
```

---

## 5. Inline Navigation & Message Mutation

Every button in the bot — onboarding, day navigation, week navigation — **edits the existing message in place** rather than sending a new one, so the chat is never flooded. Only typed commands (`/start`, `/link`, `/today`, `/tomorrow`, `/week`, `/me_today`, `/me_tomorrow`, `/me_week`, `/group_today`, `/group_tomorrow`, `/group_week`) post a new message, since there is nothing on screen to edit yet. This uses:

| Purpose | Bot API method |
| :--- | :--- |
| Replace the schedule text and buttons | `editMessageText` |
| Replace only the keyboard | `editMessageReplyMarkup` |
| Remove a message | `deleteMessage` |
| Stop the button's loading spinner | `answerCallbackQuery` |

Each screen namespaces its buttons with its own `callback_data` prefix — `menu:` (onboarding), `nav:` (day), `week:` (week) — so one dispatcher handler is registered per screen instead of one that demultiplexes every button in the bot. Personal `nav:`/`week:` buttons also end with the Telegram ID of the user whose schedule is on screen, used to enforce the personal schedule lock (§3.5).

**Storage implication**: a callback update already carries `callback_query.message.message_id` and the chat ID, so ordinary navigation requires **no persisted message state**. A `message_id` only needs to be stored when the server must edit a message *later and unprompted* — for example, amending the morning briefing if a class is cancelled.

---

## 6. Automated Background Worker & Lesson Alerts

The server runs an automated alerts engine (`apps/server/internal/alerts/`) coupled with external scheduled webhooks (`POST /api/v1/cron/lesson-alerts`, see [`docs/architecture/notifications-and-cron.md`](../architecture/notifications-and-cron.md)):
- **Lesson Notification Dispatcher**: Evaluates pending lessons 10 minutes before (`before_10m`) and at the start (`at_start`) for personal users and bound academic group chats.
- **Idempotency Outbox**: Dispatched notifications are logged in `sent_lesson_alerts` table, ensuring zero duplicate messages even across multiple cron ticks or retries.
- **Self-Cleaning Alerts**: Each cron tick deletes the previous lesson alerts it replaces — a new alert removes the recipient's older ones, a "Почалась пара" alert is removed on the next tick even if nothing new is sent, and a pre-lesson alert whose follow-up never came is removed once its lesson has started. See [Notifications & Scheduled Cron §5](../architecture/notifications-and-cron.md).
- **Settings & Opt-out**:
  - Personal students can toggle notifications in private chat via `/settings` (enabled by default).
  - Academic group admins can toggle group-wide notifications in `/group` settings (enabled by default).
- **Scale-to-Zero Integration**: Pings to `/api/v1/cron/lesson-alerts` wake the stopped Fly.io machine, process pending alerts, and allow it to return to sleep after 15m idle. In local development (`IDLE_TIMEOUT=0`), an in-process 1-minute ticker runs automatically.

Future planned workers:
- **Morning Briefing Worker**: Optional daily summary before the first class of the day.
- **Stale Schedule Check Worker**: Periodically checks `user_schedule_state.refreshed_at` and alerts users gracefully to re-sync the extension if it's gone stale (see [`docs/architecture/data-storage.md`](../architecture/data-storage.md) §4).

