// Package bot implements the Telegram-facing UI. It runs in-process
// alongside the HTTP API server rather than as a separate service (see
// docs/project-repository.md §4.1) and calls internal/api and
// internal/storage directly instead of looping back through HTTP.
package bot

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers/filters/callbackquery"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers/filters/message"

	"kpi-schedule-bot/server/internal/api"
	"kpi-schedule-bot/server/internal/ratelimit"
	"kpi-schedule-bot/server/internal/storage"
	"kpi-schedule-bot/server/internal/telemetry"
)

const (
	botThrottleText      = "⏳ Занадто багато запитів. Зачекайте кілька секунд і спробуйте ще раз."
	botThrottleToastText = "⏳ Занадто багато запитів. Зачекайте кілька секунд."
	botLinkRateLimitText = "⏳ Занадто багато запитів на код прив'язки. Зачекайте кілька хвилин і спробуйте ще раз."
	botLinkToastText     = "⏳ Занадто багато запитів на код прив'язки. Зачекайте кілька хвилин."
)

// Bot wraps the Telegram bot's lifecycle: construction, update dispatch, and
// start/stop. See docs/bot/telegram-bot-design.md for the intended UX.
type Bot struct {
	gbot                  *gotgbot.Bot
	updater               *ext.Updater
	dispatcher            *ext.Dispatcher
	svc                   *api.Service
	db                    *storage.DB
	extensionInstallURL   string
	publicServerURL       string
	telemetry             *telemetry.Client
	userLimiter           *ratelimit.TokenBucket
	throttleNoticeLimiter *ratelimit.WindowLimiter
	pingLimiter           *ratelimit.WindowLimiter
	linkLimiter           *ratelimit.WindowLimiter
}

// SetTelemetry registers a telemetry client for anonymous action logging.
func (b *Bot) SetTelemetry(t *telemetry.Client) {
	b.telemetry = t
}

func (b *Bot) allowLinkCode(telegramID int64) bool {
	if b.linkLimiter == nil {
		return true
	}
	ok, _ := b.linkLimiter.Allow(strconv.FormatInt(telegramID, 10))
	return ok
}

func (b *Bot) wrap(actionType, actionName string, fn handlers.Response) handlers.Response {
	return func(bot *gotgbot.Bot, ctx *ext.Context) error {
		hasActor := ctx != nil && ctx.EffectiveUser != nil && !ctx.EffectiveUser.IsBot && shouldCountActor(actionType, ctx)
		if hasActor && b.userLimiter != nil {
			userKey := strconv.FormatInt(ctx.EffectiveUser.Id, 10)
			if !b.userLimiter.Allow(userKey) {
				slog.Warn("telegram user rate limited", "user_id", ctx.EffectiveUser.Id, "action", actionName)
				if b.throttleNoticeLimiter != nil {
					if notify, _ := b.throttleNoticeLimiter.Allow(userKey); notify {
						if ctx.Update != nil && ctx.CallbackQuery != nil {
							_, _ = bot.AnswerCallbackQuery(ctx.CallbackQuery.Id, &gotgbot.AnswerCallbackQueryOpts{
								Text:      botThrottleToastText,
								ShowAlert: false,
							})
						} else if ctx.EffectiveChat != nil {
							_, _ = bot.SendMessage(ctx.EffectiveChat.Id, botThrottleText, nil)
						}
					}
				}
				return nil
			}
		}

		start := time.Now()
		err := fn(bot, ctx)
		duration := time.Since(start).Milliseconds()
		status := 200
		if err != nil {
			status = 500
		}
		if b.telemetry != nil {
			var actorHash string
			if hasActor {
				actorHash = b.telemetry.HashActor(ctx.EffectiveUser.Id)
			}
			b.telemetry.ReportActionWithActor(actionType, actionName, status, duration, nil, actorHash)
		}
		return err
	}
}

func shouldCountActor(actionType string, ctx *ext.Context) bool {
	if actionType == "telegram_command" || actionType == "telegram_callback" {
		return true
	}
	if ctx.EffectiveChat != nil && ctx.EffectiveChat.Type == "private" {
		return true
	}
	// Group dash-command aliases (e.g. /group-today, /me-today) enter through onTextMessage.
	if ctx.EffectiveMessage != nil && strings.HasPrefix(ctx.EffectiveMessage.Text, "/") {
		return true
	}
	return false
}

// SetExtensionInstallURL overrides the external URL for installing the extension.
func (b *Bot) SetExtensionInstallURL(url string) {
	b.extensionInstallURL = url
}

// ExtensionInstallURL returns the external URL for installing the extension.
func (b *Bot) ExtensionInstallURL() string {
	return b.extensionInstallURL
}

// SetExtensionDownloadURL is an alias for SetExtensionInstallURL for backward compatibility.
func (b *Bot) SetExtensionDownloadURL(url string) {
	b.SetExtensionInstallURL(url)
}

// ExtensionDownloadURL is an alias for ExtensionInstallURL for backward compatibility.
func (b *Bot) ExtensionDownloadURL() string {
	return b.ExtensionInstallURL()
}

// SetPublicServerURL sets the base URL for public API endpoints used in scripts.
func (b *Bot) SetPublicServerURL(url string) {
	b.publicServerURL = strings.TrimRight(url, "/")
}

// PublicServerURL returns the public base URL, defaulting to https://kpi-schedule.fly.dev.
func (b *Bot) PublicServerURL() string {
	if b.publicServerURL != "" {
		return b.publicServerURL
	}
	return "https://kpi-schedule.fly.dev"
}

// GBot returns the underlying gotgbot.Bot client.
func (b *Bot) GBot() *gotgbot.Bot {
	return b.gbot
}

// New builds a Bot and registers its command/callback handlers. It does not
// start receiving updates yet — call RegisterWebhook for that. New validates
// the token with a GetMe call unless DisableTokenCheck is set in optional botOpts.
func New(token string, svc *api.Service, db *storage.DB, botOpts ...*gotgbot.BotOpts) (*Bot, error) {
	var opts *gotgbot.BotOpts
	if len(botOpts) > 0 {
		opts = botOpts[0]
	}
	gbot, err := gotgbot.NewBot(token, opts)
	if err != nil {
		return nil, fmt.Errorf("creating telegram bot: %w", err)
	}

	b := &Bot{
		gbot:                  gbot,
		svc:                   svc,
		db:                    db,
		userLimiter:           ratelimit.NewTokenBucket(2.0, 15),
		throttleNoticeLimiter: ratelimit.NewWindowLimiter(1, 15*time.Second),
		pingLimiter:           ratelimit.NewWindowLimiter(1, 60*time.Second),
		linkLimiter:           ratelimit.NewWindowLimiter(6, 5*time.Minute),
	}

	dispatcher := ext.NewDispatcher(&ext.DispatcherOpts{
		MaxRoutines: 64,
		Error: func(_ *gotgbot.Bot, _ *ext.Context, err error) ext.DispatcherAction {
			slog.Error("telegram handler error", "error", err)
			return ext.DispatcherActionNoop
		},
	})
	dispatcher.AddHandler(handlers.NewCommand("start", b.wrap("telegram_command", "/start", b.cmdStart)))
	dispatcher.AddHandler(handlers.NewCommand("install", b.wrap("telegram_command", "/install", b.cmdInstall)))
	dispatcher.AddHandler(handlers.NewCommand("link", b.wrap("telegram_command", "/link", b.cmdLink)))
	dispatcher.AddHandler(handlers.NewCommand("today", b.wrap("telegram_command", "/today", b.cmdToday)))
	dispatcher.AddHandler(handlers.NewCommand("tomorrow", b.wrap("telegram_command", "/tomorrow", b.cmdTomorrow)))
	dispatcher.AddHandler(handlers.NewCommand("week", b.wrap("telegram_command", "/week", b.cmdWeek)))
	dispatcher.AddHandler(handlers.NewCommand("me_today", b.wrap("telegram_command", "/me_today", b.cmdMeToday)))
	dispatcher.AddHandler(handlers.NewCommand("me_tomorrow", b.wrap("telegram_command", "/me_tomorrow", b.cmdMeTomorrow)))
	dispatcher.AddHandler(handlers.NewCommand("me_week", b.wrap("telegram_command", "/me_week", b.cmdMeWeek)))
	dispatcher.AddHandler(handlers.NewCommand("urls", b.wrap("telegram_command", "/urls", b.cmdURLs)))
	dispatcher.AddHandler(handlers.NewCommand("group", b.wrap("telegram_command", "/group", b.cmdGroup)))
	dispatcher.AddHandler(handlers.NewCommand("group_today", b.wrap("telegram_command", "/group_today", b.cmdGroupToday)))
	dispatcher.AddHandler(handlers.NewCommand("group_tomorrow", b.wrap("telegram_command", "/group_tomorrow", b.cmdGroupTomorrow)))
	dispatcher.AddHandler(handlers.NewCommand("group_week", b.wrap("telegram_command", "/group_week", b.cmdGroupWeek)))
	dispatcher.AddHandler(handlers.NewCommand("group_url_sync", b.wrap("telegram_command", "/group_url_sync", b.cmdGroupURLSync)))
	dispatcher.AddHandler(handlers.NewCommand("ping", b.wrap("telegram_command", "/ping", b.cmdPing)))
	dispatcher.AddHandler(handlers.NewCommand("settings", b.wrap("telegram_command", "/settings", b.cmdSettings)))
	dispatcher.AddHandler(handlers.NewCommand("issues", b.wrap("telegram_command", "/issues", b.cmdIssues)))
	dispatcher.AddHandler(handlers.NewCallback(callbackquery.Prefix(navCallbackPrefix), b.wrap("telegram_callback", "nav", b.onNav)))
	dispatcher.AddHandler(handlers.NewCallback(callbackquery.Prefix(weekCallbackPrefix), b.wrap("telegram_callback", "week", b.onWeek)))
	dispatcher.AddHandler(handlers.NewCallback(callbackquery.Prefix(menuCallbackPrefix), b.wrap("telegram_callback", "menu", b.onMenu)))
	dispatcher.AddHandler(handlers.NewCallback(callbackquery.Prefix(urlsCallbackPrefix), b.wrap("telegram_callback", "urls", b.onURLs)))
	dispatcher.AddHandler(handlers.NewCallback(callbackquery.Prefix(groupCallbackPrefix), b.wrap("telegram_callback", "group", b.onGroup)))
	dispatcher.AddHandler(handlers.NewCallback(callbackquery.Prefix(groupNavCallbackPrefix), b.wrap("telegram_callback", "group_nav", b.onGroupNav)))
	dispatcher.AddHandler(handlers.NewCallback(callbackquery.Prefix(groupWeekCallbackPrefix), b.wrap("telegram_callback", "group_week", b.onGroupWeek)))
	dispatcher.AddHandler(handlers.NewCallback(callbackquery.Prefix(groupSyncCallbackPrefix), b.wrap("telegram_callback", "group_sync", b.onGroupSync)))
	dispatcher.AddHandler(handlers.NewCallback(callbackquery.Prefix(groupPingCallbackPrefix), b.wrap("telegram_callback", "group_ping", b.onGroupPing)))
	dispatcher.AddHandler(handlers.NewCallback(callbackquery.Prefix("settings:"), b.wrap("telegram_callback", "settings", b.onSettings)))
	dispatcher.AddHandler(handlers.NewCallback(callbackquery.Prefix(issuesCallbackPrefix), b.wrap("telegram_callback", "issues", b.onIssues)))
	dispatcher.AddHandler(handlers.NewMessage(message.All, b.wrap("telegram_message", "text", b.onTextMessage)))

	b.dispatcher = dispatcher
	b.updater = ext.NewUpdater(dispatcher, nil)

	return b, nil
}

// PrivateCommands returns the bot commands scoped to all private chats.
func PrivateCommands() []gotgbot.BotCommand {
	return []gotgbot.BotCommand{
		{Command: "today", Description: "Показати розклад на сьогодні"},
		{Command: "tomorrow", Description: "Показати розклад на завтра"},
		{Command: "week", Description: "Показати розклад на тиждень"},
		{Command: "urls", Description: "Посилання на онлайн-заняття"},
		{Command: "group", Description: "Керування академічними групами"},
		{Command: "settings", Description: "Особисті налаштування"},
		{Command: "issues", Description: "Повідомити про помилку або запропонувати ідею"},
		{Command: "install", Description: "Інструкція та підключення розкладу"},
		{Command: "link", Description: "Отримати код прив'язки браузерного розширення"},
		{Command: "start", Description: "Знайомство та головне меню"},
	}
}

// GroupCommands returns the bot commands scoped to all group chats.
func GroupCommands() []gotgbot.BotCommand {
	return []gotgbot.BotCommand{
		{Command: "today", Description: "Показати розклад групи на сьогодні"},
		{Command: "tomorrow", Description: "Показати розклад групи на завтра"},
		{Command: "week", Description: "Показати розклад групи на тиждень"},
		{Command: "me_today", Description: "Показати персональний розклад на сьогодні"},
		{Command: "me_tomorrow", Description: "Показати персональний розклад на завтра"},
		{Command: "me_week", Description: "Показати персональний розклад на тиждень"},
		{Command: "group_url_sync", Description: "Синхронізувати посилання з розкладу групи"},
		{Command: "ping", Description: "Покликати учасників групи"},
	}
}

// AdminCommands returns the bot commands scoped to chat administrators.
func AdminCommands() []gotgbot.BotCommand {
	return []gotgbot.BotCommand{
		{Command: "today", Description: "Показати розклад групи на сьогодні"},
		{Command: "tomorrow", Description: "Показати розклад групи на завтра"},
		{Command: "week", Description: "Показати розклад групи на тиждень"},
		{Command: "me_today", Description: "Показати персональний розклад на сьогодні"},
		{Command: "me_tomorrow", Description: "Показати персональний розклад на завтра"},
		{Command: "me_week", Description: "Показати персональний розклад на тиждень"},
		{Command: "group_url_sync", Description: "Синхронізувати посилання з розкладу групи"},
		{Command: "group", Description: "Керування академічною групою"},
		{Command: "ping", Description: "Покликати учасників (/ping set для налаштування)"},
	}
}

// SetupCommands registers command menus separately for private and group chats.
func (b *Bot) SetupCommands() error {
	if _, err := b.gbot.SetMyCommands(PrivateCommands(), &gotgbot.SetMyCommandsOpts{
		Scope: gotgbot.BotCommandScopeAllPrivateChats{},
	}); err != nil {
		slog.Warn("setting private chat commands", "error", err)
	}

	if _, err := b.gbot.SetMyCommands(GroupCommands(), &gotgbot.SetMyCommandsOpts{
		Scope: gotgbot.BotCommandScopeAllGroupChats{},
	}); err != nil {
		slog.Warn("setting group chat commands", "error", err)
	}

	if _, err := b.gbot.SetMyCommands(AdminCommands(), &gotgbot.SetMyCommandsOpts{
		Scope: gotgbot.BotCommandScopeAllChatAdministrators{},
	}); err != nil {
		slog.Warn("setting chat administrators commands", "error", err)
	}

	return nil
}


// WebhookPath is the URL path where the HTTP server receives Telegram updates.
const WebhookPath = "/api/v1/telegram/webhook"

// AddWebhook prepares the updater to receive updates on WebhookPath with the
// given secretToken authentication.
func (b *Bot) AddWebhook(secretToken string) error {
	if err := b.updater.AddWebhook(b.gbot, WebhookPath, &ext.AddWebhookOpts{
		SecretToken: secretToken,
	}); err != nil {
		return fmt.Errorf("adding webhook to updater: %w", err)
	}
	return nil
}

// RegisterWebhook prepares the updater to receive updates on WebhookPath and
// registers the public webhookURL with Telegram's Bot API. To prevent cold-start
// latency and avoid dropping pending updates when waking up on Fly.io, it checks
// whether the webhook is already registered before issuing Telegram API calls.
func (b *Bot) RegisterWebhook(webhookURL, secretToken string) error {
	cleanURL := strings.TrimRight(webhookURL, "/")
	if !strings.HasSuffix(cleanURL, WebhookPath) {
		cleanURL += WebhookPath
	}

	if err := b.AddWebhook(secretToken); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 0. Ensure commands are updated when commands configuration version changes
	const currentCommandsVersion = "v7_group_ping"
	if b.db != nil {
		var cachedVer string
		if ok, _ := b.db.CacheGet(ctx, "telegram_commands_version", 365*24*time.Hour, &cachedVer); !ok || cachedVer != currentCommandsVersion {
			if err := b.SetupCommands(); err == nil {
				_ = b.db.CacheSet(ctx, "telegram_commands_version", currentCommandsVersion)
			}
		}
	} else {
		_ = b.SetupCommands()
	}

	// 1. Check local persistent disk cache (fastest: < 1ms on wake)
	if b.db != nil {
		var cachedURL string
		if ok, _ := b.db.CacheGet(ctx, "telegram_webhook_registration", 30*24*time.Hour, &cachedURL); ok && cachedURL == cleanURL {
			slog.Info("telegram webhook already registered (cached)", "url", cleanURL)
			return nil
		}
	}


	// 2. Check Telegram API if cache was missing or stale
	info, err := b.gbot.GetWebhookInfo(&gotgbot.GetWebhookInfoOpts{
		RequestOpts: &gotgbot.RequestOpts{Timeout: 3 * time.Second},
	})
	if err == nil && info != nil && info.Url == cleanURL {
		slog.Info("telegram webhook verified with telegram", "url", cleanURL)
		if b.db != nil {
			_ = b.db.CacheSet(ctx, "telegram_webhook_registration", cleanURL)
		}
		return nil
	}

	// 3. Setup commands and register webhook if URL changed or unset
	_ = b.SetupCommands()

	_, err = b.gbot.SetWebhook(cleanURL, &gotgbot.SetWebhookOpts{
		SecretToken:        secretToken,
		AllowedUpdates:     []string{"message", "callback_query"},
		DropPendingUpdates: false,
		RequestOpts:        &gotgbot.RequestOpts{Timeout: 5 * time.Second},
	})
	if err != nil {
		return fmt.Errorf("setting telegram webhook: %w", err)
	}

	if b.db != nil {
		_ = b.db.CacheSet(ctx, "telegram_webhook_registration", cleanURL)
	}

	return nil
}

// WebhookHandler returns an http.HandlerFunc that routes incoming Telegram webhook
// updates to the dispatcher, verifying the secret token.
func (b *Bot) WebhookHandler() http.HandlerFunc {
	return b.updater.GetHandlerFunc("/")
}

// Stop shuts the bot down: closes update channels and stops the dispatcher.
// Deliberately does not use updater.Idle(), which installs its own OS-signal
// handler — main.go already owns graceful shutdown, so Stop is just wired into
// that existing signal-wait/shutdown sequence instead of running a second one.
func (b *Bot) Stop() {
	if err := b.updater.Stop(); err != nil {
		slog.Error("stopping telegram bot", "error", err)
	}
}
