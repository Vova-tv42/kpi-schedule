package bot

import (
	"context"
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
	"kpi-schedule-bot/server/internal/storage"
)

func newHolidayTestBot(t *testing.T) (*Bot, *storage.DB, *recordingBotClient) {
	t.Helper()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "test_holidays_bot.db")
	if err := storage.Migrate(dbPath); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	tg, client := newRecordingTGBot(t)
	svc := api.NewService(db, campus.NewClient(db))
	b := &Bot{gbot: tg, svc: svc, db: db}
	return b, db, client
}

func TestParseHolidayPeriods(t *testing.T) {
	now := time.Date(2026, 12, 19, 14, 0, 0, 0, kyivLocation())

	cases := []struct {
		name      string
		input     string
		want      []model.HolidayPeriod
		wantError bool
	}{
		{
			name:  "full date range",
			input: "20.12.2026 - 31.01.2027",
			want:  []model.HolidayPeriod{{StartDate: "2026-12-20", EndDate: "2027-01-31"}},
		},
		{
			name:  "short cross-year range",
			input: "20.12 - 31.01",
			want:  []model.HolidayPeriod{{StartDate: "2026-12-20", EndDate: "2027-01-31"}},
		},
		{
			name:  "short range already active",
			input: "15.12 - 31.01",
			want:  []model.HolidayPeriod{{StartDate: "2026-12-15", EndDate: "2027-01-31"}},
		},
		{
			name:  "past short range shifts to next year",
			input: "01.07 - 31.08",
			want:  []model.HolidayPeriod{{StartDate: "2027-07-01", EndDate: "2027-08-31"}},
		},
		{
			name:  "single full date",
			input: "01.01.2027",
			want:  []model.HolidayPeriod{{StartDate: "2027-01-01", EndDate: "2027-01-01"}},
		},
		{
			name:  "single short date in past shifts to next year",
			input: "10.05",
			want:  []model.HolidayPeriod{{StartDate: "2027-05-10", EndDate: "2027-05-10"}},
		},
		{
			name:  "ISO range with en-dash",
			input: "2026-12-20 – 2027-01-31",
			want:  []model.HolidayPeriod{{StartDate: "2026-12-20", EndDate: "2027-01-31"}},
		},
		{
			name:  "slash and dot-dot separators multi-line with dedupe",
			input: "20/12/2026 .. 31/01/2027\n20.12.2026 - 31.01.2027\n01.07.2027 - 31.08.2027",
			want: []model.HolidayPeriod{
				{StartDate: "2026-12-20", EndDate: "2027-01-31"},
				{StartDate: "2027-07-01", EndDate: "2027-08-31"},
			},
		},
		{
			name:      "invalid calendar date",
			input:     "31.02.2026 - 05.03.2026",
			wantError: true,
		},
		{
			name:      "reversed full range",
			input:     "10.01.2027 - 01.01.2027",
			wantError: true,
		},
		{
			name:      "junk text",
			input:     "канікули з 20.12 по 31.01",
			wantError: true,
		},
		{
			name:      "empty input",
			input:     "   \n  ",
			wantError: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseHolidayPeriods(tc.input, now)
			if tc.wantError {
				if err == nil {
					t.Fatalf("expected error for %q, got %+v", tc.input, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for %q: %v", tc.input, err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("got %d periods (%+v), want %d (%+v)", len(got), got, len(tc.want), tc.want)
			}
			for i := range tc.want {
				if got[i].StartDate != tc.want[i].StartDate || got[i].EndDate != tc.want[i].EndDate {
					t.Errorf("period[%d] = %s..%s, want %s..%s", i, got[i].StartDate, got[i].EndDate, tc.want[i].StartDate, tc.want[i].EndDate)
				}
			}
		})
	}
}

func TestGroupHolidayRenderSkipsCampusAPI(t *testing.T) {
	ctx := context.Background()
	b, db, _ := newHolidayTestBot(t)

	chatID := int64(-100555)
	group, err := db.CreateBotGroup(ctx, 1, 4402, "ІП-21", "ФІОТ", &chatID, "ІП-21")
	if err != nil {
		t.Fatalf("create group: %v", err)
	}

	now := nowKyiv()
	start := now.AddDate(0, 0, -2).Format("2006-01-02")
	end := now.AddDate(0, 0, 10).Format("2006-01-02")
	if _, err := db.AddGroupHolidayPeriods(ctx, group.ID, []model.HolidayPeriod{
		{StartDate: start, EndDate: end},
	}); err != nil {
		t.Fatalf("add holiday: %v", err)
	}

	// Campus cache is intentionally empty — if renderGroupDay/renderGroupWeek
	// touched api.campus.kpi.ua, they would fail offline.
	dayText, dayKb, hasKb, err := b.renderGroupDay(ctx, group, now)
	if err != nil {
		t.Fatalf("renderGroupDay during holiday failed (unexpected API call?): %v", err)
	}
	if !hasKb || len(dayKb.InlineKeyboard) != 1 {
		t.Fatalf("expected day navigation keyboard, got %+v", dayKb)
	}
	if !strings.Contains(dayText, "Зараз канікули — занять немає!") || !strings.Contains(dayText, "ІП-21") {
		t.Fatalf("unexpected holiday day text:\n%s", dayText)
	}

	weekText, weekKb, hasKb, err := b.renderGroupWeek(ctx, group, 0)
	if err != nil {
		t.Fatalf("renderGroupWeek during holiday failed (unexpected API call?): %v", err)
	}
	if !hasKb || len(weekKb.InlineKeyboard) != 2 {
		t.Fatalf("expected week navigation keyboard, got %+v", weekKb)
	}
	if !strings.Contains(weekText, "Зараз канікули — занять немає!") || !strings.Contains(weekText, "ІП-21") {
		t.Fatalf("unexpected holiday week text:\n%s", weekText)
	}
}

func TestPersonalHolidayAndEmptyWeekDetection(t *testing.T) {
	ctx := context.Background()
	b, db, _ := newHolidayTestBot(t)

	user, err := db.UpsertUser(ctx, 888999, nil, nil)
	if err != nil {
		t.Fatalf("upsert user: %v", err)
	}

	now := nowKyiv()
	monUTC, _ := calendarWeekBounds(now)
	// Place lessons ONLY two weeks ago so the current calendar week is empty,
	// while BuildWeek's [-21d, +21d] scan window would otherwise see old classes!
	oldDate := monUTC.AddDate(0, 0, -14)
	if err := db.ReplaceLessons(ctx, user.ID, []model.Lesson{
		{
			ID:          uuid.New(),
			UserID:      user.ID,
			Date:        oldDate,
			Week:        1,
			Day:         1,
			StartTime:   "08:30:00",
			EndTime:     "10:05:00",
			Subject:     "Стара пара",
			SubjectNorm: "стара пара",
			Tag:         "lec",
			IsRecurring: true,
		},
	}, model.EnrichmentFull, nil); err != nil {
		t.Fatalf("replace lessons: %v", err)
	}

	// Seed current academic time cache so BuildDay can resolve week parity when
	// checking a non-holiday week.
	_ = db.CacheSet(ctx, "time:current", campus.CurrentAcademicTime{CurrentWeek: 1})

	// 1. No explicit holiday period, empty current week -> holiday message on /today and /week (DM & group).
	dayText, _, _, err := b.renderDay(ctx, user.TelegramID, now, "")
	if err != nil {
		t.Fatalf("renderDay empty week: %v", err)
	}
	if !strings.Contains(dayText, "Зараз канікули — занять немає!") {
		t.Fatalf("expected holiday message for empty week day, got:\n%s", dayText)
	}

	weekText, _, _, err := b.renderWeek(ctx, user.TelegramID, 0, "Іван (@ivan)")
	if err != nil {
		t.Fatalf("renderWeek empty week: %v", err)
	}
	if !strings.Contains(weekText, "Зараз канікули — занять немає!") || !strings.Contains(weekText, "Іван (@ivan)") {
		t.Fatalf("expected holiday message with caller attribution for empty week, got:\n%s", weekText)
	}

	// 2. Free day inside a NON-empty study week -> still regular "day off" message.
	tuesdayUTC := monUTC.AddDate(0, 0, 1)
	if err := db.ReplaceLessons(ctx, user.ID, []model.Lesson{
		{
			ID:          uuid.New(),
			UserID:      user.ID,
			Date:        monUTC,
			Week:        1,
			Day:         1,
			StartTime:   "10:25:00",
			EndTime:     "12:00:00",
			Subject:     "Математика",
			SubjectNorm: "математика",
			Tag:         "lec",
			IsRecurring: true,
		},
	}, model.EnrichmentFull, nil); err != nil {
		t.Fatalf("replace lessons with monday class: %v", err)
	}
	_ = db.CacheSet(ctx, "time:current", campus.CurrentAcademicTime{CurrentWeek: 1})

	tueText, _, _, err := b.renderDay(ctx, user.TelegramID, tuesdayUTC, "")
	if err != nil {
		t.Fatalf("renderDay free day in study week: %v", err)
	}
	if !strings.Contains(tueText, "Пар немає — вихідний!") {
		t.Fatalf("expected regular day-off message inside non-empty study week, got:\n%s", tueText)
	}

	// 3. Explicit personal holiday period overrides even a day with lessons.
	monStr := monUTC.Format("2006-01-02")
	if _, err := db.AddUserHolidayPeriods(ctx, user.ID, []model.HolidayPeriod{
		{StartDate: monStr, EndDate: monStr},
	}); err != nil {
		t.Fatalf("add user holiday: %v", err)
	}
	monHolidayText, _, _, err := b.renderDay(ctx, user.TelegramID, monUTC, "")
	if err != nil {
		t.Fatalf("renderDay explicit user holiday: %v", err)
	}
	if !strings.Contains(monHolidayText, "Зараз канікули — занять немає!") || !strings.Contains(monHolidayText, "Період:") {
		t.Fatalf("expected explicit holiday message on monday, got:\n%s", monHolidayText)
	}
}

func TestHolidayMenusAndCallbackDataLengths(t *testing.T) {
	now := nowKyiv()
	g := model.BotGroup{
		ID:                   uuid.New(),
		CreatorTelegramID:    1,
		AcademicGroupID:      4402,
		AcademicGroupName:    "ІП-21",
		NotificationsEnabled: true,
	}
	cfgText := formatGroupConfig(g, "", true)
	if !strings.Contains(cfgText, "Канікули / пауза:") || !strings.Contains(cfgText, "не задано") {
		t.Errorf("expected group config to display holiday status, got:\n%s", cfgText)
	}
	cfgKb := groupConfigKeyboard(g, true)
	foundHolidayBtn := false
	for _, row := range cfgKb.InlineKeyboard {
		for _, btn := range row {
			if len(btn.CallbackData) > 64 {
				t.Errorf("group config callback data exceeds 64 bytes (%d): %q", len(btn.CallbackData), btn.CallbackData)
			}
			if btn.CallbackData == "grp:holidays:"+g.ID.String() {
				foundHolidayBtn = true
			}
		}
	}
	if !foundHolidayBtn {
		t.Errorf("expected group holidays button in groupConfigKeyboard")
	}

	// Verify /settings stays understated when no user holiday periods are set.
	u := model.User{NotificationsEnabled: true}
	emptySettings := formatUserSettings(u)
	if strings.Contains(strings.ToLower(emptySettings), "канікул") || strings.Contains(strings.ToLower(emptySettings), "пауза") {
		t.Errorf("expected /settings body not to emphasize holidays when empty, got:\n%s", emptySettings)
	}

	periods := make([]model.HolidayPeriod, 6)
	for i := range periods {
		d := now.AddDate(0, 0, i*10).Format("2006-01-02")
		periods[i] = model.HolidayPeriod{ID: uuid.New(), StartDate: d, EndDate: d}
	}
	withHolSettings := formatUserSettings(u, periods...)
	if !strings.Contains(withHolSettings, "Пауза розкладу:") {
		t.Errorf("expected subtle pause line when user holidays are set, got:\n%s", withHolSettings)
	}

	for _, kb := range []gotgbot.InlineKeyboardMarkup{
		groupHolidaysKeyboard(g.ID.String(), periods, 0),
		groupHolidaysKeyboard(g.ID.String(), periods, 1),
		userHolidaysKeyboard(periods, 0),
		userHolidaysKeyboard(periods, 1),
	} {
		for _, row := range kb.InlineKeyboard {
			for _, btn := range row {
				if len(btn.CallbackData) > 64 {
					t.Errorf("holiday keyboard callback data exceeds 64 bytes (%d): %q", len(btn.CallbackData), btn.CallbackData)
				}
			}
		}
	}
}

func TestHolidayCallbackAndInputFlow(t *testing.T) {
	ctx := context.Background()
	b, db, client := newHolidayTestBot(t)

	group, err := db.CreateBotGroup(ctx, 4242, 4402, "ІП-21", "ФІОТ", nil, "")
	if err != nil {
		t.Fatalf("create group: %v", err)
	}
	gidStr := group.ID.String()

	dmMsg := func(msgID int64, text string) *gotgbot.Message {
		return &gotgbot.Message{
			MessageId: msgID,
			Text:      text,
			Chat:      gotgbot.Chat{Id: 4242, Type: "private"},
			From:      &gotgbot.User{Id: 4242, FirstName: "Admin"},
		}
	}
	dmCB := func(data string) *gotgbot.CallbackQuery {
		return &gotgbot.CallbackQuery{
			Id:      "cb-1",
			From:    gotgbot.User{Id: 4242, FirstName: "Admin"},
			Data:    data,
			Message: dmMsg(100, ""),
		}
	}

	// 1. Group holiday add -> text message -> period saved & user message deleted
	if err := b.onGroup(b.gbot, ext.NewContext(b.gbot, &gotgbot.Update{CallbackQuery: dmCB("grp:hol_add:" + gidStr)}, nil)); err != nil {
		t.Fatalf("grp:hol_add: %v", err)
	}
	if err := b.onTextMessage(b.gbot, ext.NewContext(b.gbot, &gotgbot.Update{Message: dmMsg(101, "20.12.2026 - 31.01.2027")}, nil)); err != nil {
		t.Fatalf("onTextMessage group holiday: %v", err)
	}
	periods, err := db.GetGroupHolidayPeriods(ctx, group.ID)
	if err != nil || len(periods) != 1 {
		t.Fatalf("expected 1 saved group holiday period, got %+v (err=%v)", periods, err)
	}
	deletedUserMsg := false
	for _, c := range client.calls {
		if c.method == "deleteMessage" && c.params["message_id"] == int64(101) {
			deletedUserMsg = true
		}
	}
	if !deletedUserMsg {
		t.Errorf("expected user input message 101 to be deleted, calls=%+v", client.calls)
	}

	// 2. Delete via grp:hrm:
	shortID := holidayPeriodShortID(periods[0].ID)
	if err := b.onGroup(b.gbot, ext.NewContext(b.gbot, &gotgbot.Update{CallbackQuery: dmCB("grp:hrm:" + gidStr + ":0:" + shortID)}, nil)); err != nil {
		t.Fatalf("grp:hrm: %v", err)
	}
	if periods, _ = db.GetGroupHolidayPeriods(ctx, group.ID); len(periods) != 0 {
		t.Fatalf("expected group holiday removed, got %+v", periods)
	}

	// 3. User holiday add via settings:hol_add -> text message -> saved & deleted
	if err := b.onSettings(b.gbot, ext.NewContext(b.gbot, &gotgbot.Update{CallbackQuery: dmCB("settings:hol_add")}, nil)); err != nil {
		t.Fatalf("settings:hol_add: %v", err)
	}
	if err := b.onTextMessage(b.gbot, ext.NewContext(b.gbot, &gotgbot.Update{Message: dmMsg(102, "01.07.2027 - 15.07.2027")}, nil)); err != nil {
		t.Fatalf("onTextMessage user holiday: %v", err)
	}
	user, _ := db.GetUserByTelegramID(ctx, 4242)
	uPeriods, _ := db.GetUserHolidayPeriods(ctx, user.ID)
	if len(uPeriods) != 1 {
		t.Fatalf("expected 1 user holiday period, got %+v", uPeriods)
	}

	// 4. Active DM prompt must NOT intercept messages in a group chat
	if err := b.onSettings(b.gbot, ext.NewContext(b.gbot, &gotgbot.Update{CallbackQuery: dmCB("settings:hol_add")}, nil)); err != nil {
		t.Fatalf("settings:hol_add again: %v", err)
	}
	grpChatMsg := &gotgbot.Message{
		MessageId: 200,
		Text:      "01.08.2027 - 10.08.2027",
		Chat:      gotgbot.Chat{Id: -100777, Type: "supergroup"},
		From:      &gotgbot.User{Id: 4242, FirstName: "Admin"},
	}
	if err := b.onTextMessage(b.gbot, ext.NewContext(b.gbot, &gotgbot.Update{Message: grpChatMsg}, nil)); err != nil {
		t.Fatalf("onTextMessage in group chat: %v", err)
	}
	if uPeriods, _ = db.GetUserHolidayPeriods(ctx, user.ID); len(uPeriods) != 1 {
		t.Fatalf("group chat message must not be consumed by DM holiday prompt, got %+v", uPeriods)
	}
}
