package bot

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	"github.com/google/uuid"

	"kpi-schedule-bot/server/internal/api"
	"kpi-schedule-bot/server/internal/campus"
	"kpi-schedule-bot/server/internal/model"
	"kpi-schedule-bot/server/internal/ratelimit"
	"kpi-schedule-bot/server/internal/storage"
)

type stubTGClient struct {
	calls []recordedCall
}

func (c *stubTGClient) RequestWithContext(_ context.Context, _ string, method string, params map[string]any, _ *gotgbot.RequestOpts) (json.RawMessage, error) {
	c.calls = append(c.calls, recordedCall{method: method, params: params})
	if method == "sendMessage" || method == "editMessageText" {
		return json.RawMessage(`{"message_id":1,"date":1,"chat":{"id":1,"type":"private"}}`), nil
	}
	if method == "getChatAdministrators" {
		return json.RawMessage(`[{"status":"administrator","user":{"id":10,"is_bot":false,"first_name":"Admin"}}]`), nil
	}
	return json.RawMessage("true"), nil
}

func (c *stubTGClient) GetAPIURL(*gotgbot.RequestOpts) string { return "" }

func (c *stubTGClient) FileURL(string, string, *gotgbot.RequestOpts) string { return "" }

func newTestBotWithDB(t *testing.T) (*Bot, *gotgbot.Bot, *stubTGClient, *storage.DB) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "bot_ratelimit.db")
	if err := storage.Migrate(dbPath); err != nil {
		t.Fatalf("migrating db: %v", err)
	}
	db, err := storage.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("opening db: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	client := &stubTGClient{}
	tg, err := gotgbot.NewBot("123456789:AAFakeTokenForRateLimitTests", &gotgbot.BotOpts{
		BotClient:         client,
		DisableTokenCheck: true,
	})
	if err != nil {
		t.Fatalf("creating stub gotgbot: %v", err)
	}

	svc := api.NewService(db, campus.NewClient(db))
	b := &Bot{
		gbot:                  tg,
		svc:                   svc,
		db:                    db,
		userLimiter:           ratelimit.NewTokenBucket(2.0, 15),
		throttleNoticeLimiter: ratelimit.NewWindowLimiter(1, 15*time.Second),
		pingLimiter:           ratelimit.NewWindowLimiter(1, 60*time.Second),
		linkLimiter:           ratelimit.NewWindowLimiter(6, 5*time.Minute),
	}
	return b, tg, client, db
}

func TestBotWrapUserRateLimitAndSilentDrop(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	b, tg, client, _ := newTestBotWithDB(t)
	b.userLimiter.WithNow(func() time.Time { return now })
	b.throttleNoticeLimiter.WithNow(func() time.Time { return now })

	called := 0
	wrapped := b.wrap("telegram_command", "/today", func(_ *gotgbot.Bot, _ *ext.Context) error {
		called++
		return nil
	})

	userACtx := &ext.Context{
		EffectiveUser: &gotgbot.User{Id: 101},
		EffectiveChat: &gotgbot.Chat{Id: 101, Type: "private"},
	}
	userBCtx := &ext.Context{
		EffectiveUser: &gotgbot.User{Id: 202},
		EffectiveChat: &gotgbot.Chat{Id: 202, Type: "private"},
	}

	// Burst of 15 passes untouched.
	for i := 0; i < 15; i++ {
		if err := wrapped(tg, userACtx); err != nil {
			t.Fatalf("burst call %d returned err: %v", i+1, err)
		}
	}
	if called != 15 {
		t.Fatalf("expected 15 handler executions, got %d", called)
	}

	// Next 5 rapid calls are dropped, with only ONE warning message sent.
	for i := 0; i < 5; i++ {
		if err := wrapped(tg, userACtx); err != nil {
			t.Fatalf("throttled call %d returned err: %v", i+1, err)
		}
	}
	if called != 15 {
		t.Fatalf("expected throttled calls not to invoke handler, got called=%d", called)
	}
	if len(client.calls) != 1 || client.calls[0].method != "sendMessage" {
		t.Fatalf("expected exactly 1 warning sendMessage, got %+v", client.calls)
	}
	text, _ := client.calls[0].params["text"].(string)
	if !strings.Contains(text, "Занадто багато запитів") {
		t.Errorf("expected Ukrainian throttle text, got %q", text)
	}

	// User B is unaffected.
	if err := wrapped(tg, userBCtx); err != nil {
		t.Fatalf("user B call failed: %v", err)
	}
	if called != 16 {
		t.Fatalf("expected user B to execute handler, got called=%d", called)
	}

	// Callback queries get AnswerCallbackQuery toast when throttled (once per 15s).
	now = now.Add(16 * time.Second) // refill capped + notice cooldown expired
	// Drain bucket again.
	for i := 0; i < 15; i++ {
		_ = wrapped(tg, userACtx)
	}
	client.calls = nil
	cbCtx := &ext.Context{
		Update: &gotgbot.Update{
			CallbackQuery: &gotgbot.CallbackQuery{Id: "cb-1"},
		},
		EffectiveUser: &gotgbot.User{Id: 101},
		EffectiveChat: &gotgbot.Chat{Id: 101, Type: "private"},
	}
	wrappedCB := b.wrap("telegram_callback", "nav", func(_ *gotgbot.Bot, _ *ext.Context) error {
		called++
		return nil
	})
	_ = wrappedCB(tg, cbCtx)
	if len(client.calls) != 1 || client.calls[0].method != "answerCallbackQuery" {
		t.Fatalf("expected 1 answerCallbackQuery toast, got %+v", client.calls)
	}

	// Passive non-command group messages MUST NEVER be throttled or warned.
	passiveCalls := 0
	wrappedMsg := b.wrap("telegram_message", "text", func(_ *gotgbot.Bot, _ *ext.Context) error {
		passiveCalls++
		return nil
	})
	client.calls = nil
	groupMsgCtx := &ext.Context{
		EffectiveUser:    &gotgbot.User{Id: 101}, // still empty bucket
		EffectiveChat:    &gotgbot.Chat{Id: -1001, Type: "supergroup"},
		EffectiveMessage: &gotgbot.Message{Text: "хто зробив лабу?"},
	}
	for i := 0; i < 10; i++ {
		_ = wrappedMsg(tg, groupMsgCtx)
	}
	if passiveCalls != 10 {
		t.Fatalf("expected passive group messages never to be throttled, got %d/10", passiveCalls)
	}
	if len(client.calls) != 0 {
		t.Fatalf("expected zero bot messages for passive group chat, got %+v", client.calls)
	}
}

func TestBotPingPerChatCooldown(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	b, tg, client, db := newTestBotWithDB(t)
	b.pingLimiter.WithNow(func() time.Time { return now })

	ctx := context.Background()
	chatID1 := int64(-10010)
	chatID2 := int64(-10020)
	g1, err := db.CreateBotGroup(ctx, 1, 4402, "ІП-21", "ФІОТ", &chatID1, "Group 1")
	if err != nil {
		t.Fatalf("create group 1: %v", err)
	}
	g2, err := db.CreateBotGroup(ctx, 1, 4403, "ІП-22", "ФІОТ", &chatID2, "Group 2")
	if err != nil {
		t.Fatalf("create group 2: %v", err)
	}
	if err := db.SetGroupPingUsers(ctx, g1.ID, []string{"alice"}); err != nil {
		t.Fatalf("set ping users g1: %v", err)
	}
	if err := db.SetGroupPingUsers(ctx, g2.ID, []string{"bob"}); err != nil {
		t.Fatalf("set ping users g2: %v", err)
	}

	pingCtx1 := &ext.Context{
		EffectiveUser:    &gotgbot.User{Id: 10, FirstName: "Admin"},
		EffectiveChat:    &gotgbot.Chat{Id: -10010, Type: "supergroup"},
		EffectiveMessage: &gotgbot.Message{MessageId: 1, Text: "/ping"},
	}
	pingCtx2 := &ext.Context{
		EffectiveUser:    &gotgbot.User{Id: 10, FirstName: "Admin"},
		EffectiveChat:    &gotgbot.Chat{Id: -10020, Type: "supergroup"},
		EffectiveMessage: &gotgbot.Message{MessageId: 2, Text: "/ping"},
	}

	// First /ping in chat 1 succeeds and mentions @alice.
	if err := b.cmdPing(tg, pingCtx1); err != nil {
		t.Fatalf("first ping failed: %v", err)
	}
	if len(client.calls) != 1 || !strings.Contains(client.calls[0].params["text"].(string), "@alice") {
		t.Fatalf("expected @alice ping, got %+v", client.calls)
	}

	// Second /ping in chat 1 within 60s gets cooldown warning.
	now = now.Add(20 * time.Second)
	client.calls = nil
	if err := b.cmdPing(tg, pingCtx1); err != nil {
		t.Fatalf("second ping returned err: %v", err)
	}
	if len(client.calls) != 1 {
		t.Fatalf("expected 1 cooldown reply, got %+v", client.calls)
	}
	msgText := client.calls[0].params["text"].(string)
	if !strings.Contains(msgText, "раз на хвилину") || !strings.Contains(msgText, "40 сек") {
		t.Errorf("expected Ukrainian 40s cooldown message, got %q", msgText)
	}

	// Chat 2 is independent and still works.
	client.calls = nil
	if err := b.cmdPing(tg, pingCtx2); err != nil {
		t.Fatalf("chat 2 ping failed: %v", err)
	}
	if len(client.calls) != 1 || !strings.Contains(client.calls[0].params["text"].(string), "@bob") {
		t.Fatalf("expected @bob ping in chat 2, got %+v", client.calls)
	}

	// /ping set is NOT blocked by cooldown.
	client.calls = nil
	pingSetCtx := &ext.Context{
		EffectiveUser:    &gotgbot.User{Id: 10, FirstName: "Admin"},
		EffectiveChat:    &gotgbot.Chat{Id: -10010, Type: "supergroup"},
		EffectiveMessage: &gotgbot.Message{MessageId: 3, Text: "/ping set @alice @carol"},
	}
	if err := b.cmdPing(tg, pingSetCtx); err != nil {
		t.Fatalf("/ping set failed: %v", err)
	}
	foundConfirm := false
	for _, c := range client.calls {
		if c.method == "sendMessage" && !strings.Contains(c.params["text"].(string), "раз на хвилину") {
			foundConfirm = true
		}
	}
	if !foundConfirm {
		t.Fatalf("expected /ping set confirmation despite ping cooldown, got %+v", client.calls)
	}
}

func TestBotLinkCodeRateLimit(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	b, tg, client, _ := newTestBotWithDB(t)
	b.linkLimiter.WithNow(func() time.Time { return now })

	ctx := &ext.Context{
		EffectiveUser: &gotgbot.User{Id: 505},
		EffectiveChat: &gotgbot.Chat{Id: 505, Type: "private"},
	}

	for i := 0; i < 6; i++ {
		client.calls = nil
		if err := b.cmdLink(tg, ctx); err != nil {
			t.Fatalf("cmdLink %d failed: %v", i+1, err)
		}
		if len(client.calls) != 1 || strings.Contains(client.calls[0].params["text"].(string), "Занадто багато запитів") {
			t.Fatalf("cmdLink %d unexpectedly limited: %+v", i+1, client.calls)
		}
	}

	// 7th attempt is denied with Ukrainian message.
	client.calls = nil
	if err := b.cmdLink(tg, ctx); err != nil {
		t.Fatalf("cmdLink 7 returned err: %v", err)
	}
	if len(client.calls) != 1 || !strings.Contains(client.calls[0].params["text"].(string), "Занадто багато запитів на код прив'язки") {
		t.Fatalf("expected link rate limit text on 7th call, got %+v", client.calls)
	}
}

func TestBotIssuesHourlyRateLimit(t *testing.T) {
	b, tg, client, db := newTestBotWithDB(t)
	ctx := context.Background()
	const authorID int64 = 777

	// Seed 1 old issue (>1 hour ago) — must NOT count toward hourly limit.
	oldIssue, err := db.CreateIssue(ctx, model.Issue{
		AuthorTelegramID: authorID,
		Type:             model.IssueTypeBug,
		Title:            "Old issue",
		Body:             "old body",
	})
	if err != nil {
		t.Fatalf("creating old issue: %v", err)
	}
	twoHoursAgo := time.Now().UTC().Add(-2 * time.Hour)
	if _, err := db.SQL.ExecContext(ctx, `UPDATE issues SET created_at = ? WHERE id = ?`, twoHoursAgo, oldIssue.ID.String()); err != nil {
		t.Fatalf("backdating old issue: %v", err)
	}

	// Seed 4 recent issues -> 5th is still allowed.
	for i := 0; i < 4; i++ {
		if _, err := db.CreateIssue(ctx, model.Issue{
			AuthorTelegramID: authorID,
			Type:             model.IssueTypeFeature,
			Title:            "Recent issue",
			Body:             "recent body",
		}); err != nil {
			t.Fatalf("creating recent issue %d: %v", i+1, err)
		}
	}

	// Draft creation for 5th recent issue succeeds (calls editMessageText, not alert).
	cq := &gotgbot.CallbackQuery{
		Id:   "cq-5",
		From: gotgbot.User{Id: authorID},
		Message: gotgbot.Message{
			MessageId: 10,
			Chat:      gotgbot.Chat{Id: authorID, Type: "private"},
		},
	}
	if err := b.startIssueDraft(tg, cq, string(model.IssueTypeBug)); err != nil {
		t.Fatalf("startIssueDraft for 5th issue failed: %v", err)
	}
	for _, c := range client.calls {
		if c.method == "answerCallbackQuery" && strings.Contains(strVal(c.params["text"]), "5 звернень") {
			t.Fatalf("5th issue should be allowed when only 4 are recent, got %+v", client.calls)
		}
	}

	// Seed 5th recent issue.
	if _, err := db.CreateIssue(ctx, model.Issue{
		AuthorTelegramID: authorID,
		Type:             model.IssueTypeOther,
		Title:            "Fifth recent issue",
		Body:             "body 5",
	}); err != nil {
		t.Fatalf("creating 5th recent issue: %v", err)
	}

	// 6th draft attempt is rejected immediately with ShowAlert toast.
	client.calls = nil
	cq6 := &gotgbot.CallbackQuery{
		Id:   "cq-6",
		From: gotgbot.User{Id: authorID},
		Message: gotgbot.Message{
			MessageId: 10,
			Chat:      gotgbot.Chat{Id: authorID, Type: "private"},
		},
	}
	if err := b.startIssueDraft(tg, cq6, string(model.IssueTypeBug)); err != nil {
		t.Fatalf("startIssueDraft for 6th issue returned err: %v", err)
	}
	if len(client.calls) != 1 || client.calls[0].method != "answerCallbackQuery" {
		t.Fatalf("expected 1 answerCallbackQuery rejection, got %+v", client.calls)
	}
	if !strings.Contains(strVal(client.calls[0].params["text"]), "5 звернень") {
		t.Errorf("expected hourly limit message, got %+v", client.calls[0].params)
	}
	if client.calls[0].params["show_alert"] != "true" && client.calls[0].params["show_alert"] != true {
		t.Errorf("expected show_alert=true, got %#v", client.calls[0].params["show_alert"])
	}

	// Final guard in handleIssueBodyInput also rejects creating a 6th issue.
	client.calls = nil
	draft := &model.IssueDraft{
		TelegramID:      authorID,
		ChatID:          authorID,
		PromptMessageID: 10,
		Step:            model.IssueStepBody,
		IssueType:       model.IssueTypeBug,
		Title:           "Sixth title",
	}
	_ = db.SetIssueDraft(ctx, *draft)
	extCtx := &ext.Context{
		EffectiveUser: &gotgbot.User{Id: authorID},
		EffectiveChat: &gotgbot.Chat{Id: authorID, Type: "private"},
	}
	if err := b.handleIssueBodyInput(tg, extCtx, draft, "Sixth description"); err != nil {
		t.Fatalf("handleIssueBodyInput returned err: %v", err)
	}
	count, err := db.CountIssuesByAuthorSince(ctx, authorID, time.Now().UTC().Add(-time.Hour))
	if err != nil {
		t.Fatalf("counting recent issues: %v", err)
	}
	if count != 5 {
		t.Fatalf("expected recent issue count to remain 5, got %d", count)
	}
	_ = uuid.Nil
}

func strVal(v any) string {
	s, _ := v.(string)
	return s
}
