package bot

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/PaulSonOfLars/gotgbot/v2"

	"kpi-schedule-bot/server/internal/model"
)

// lessonLine and dayInfo are plain, bot-local mirrors of the (unexported)
// api.lessonView/dayView shape. Handlers copy the fields they need out of
// api.Service.BuildDay's result into these before rendering, rather than
// this package trying to name those unexported types directly.
type lessonLine struct {
	Time          string
	EndTime       string
	Name          string
	Tag           string
	TeacherRaw    string
	LocationRaw   string
	LecturerName  string
	LocationTitle string
	URL           string
}

type dayInfo struct {
	Date             string // YYYY-MM-DD
	DayName          string
	IsDayOff         bool
	EnrichmentStatus string
	Stale            bool
	CallerName       string
	Lessons          []lessonLine
	Now              time.Time
}

// weekDayLine and weekInfo mirror api.weekDayView/weekBlockView the same way,
// flattened to the single week block the /week screen shows at a time.
type weekDayLine struct {
	DayName string
	Lessons []lessonLine
}

type weekInfo struct {
	WeekNumber       int
	EnrichmentStatus string
	Stale            bool
	CallerName       string
	Days             []weekDayLine
}

var isoDayNamesUA = map[int]string{
	1: "Понеділок", 2: "Вівторок", 3: "Середа", 4: "Четвер", 5: "П'ятниця", 6: "Субота", 7: "Неділя",
}

// isoWeekday returns the ISO weekday number (Monday=1 … Sunday=7), matching
// how days are numbered in stored lessons and in api's day-name maps.
func isoWeekday(t time.Time) int {
	if wd := int(t.Weekday()); wd != 0 {
		return wd
	}
	return 7
}

var tagShortLabels = map[string]string{
	"lec":  "лек.",
	"prac": "прак.",
	"lab":  "лаб.",
}

func tagShort(tag string) string {
	return tagShortLabels[tag]
}

var tagAbbrLabels = map[string]string{
	"lec":  "Лек.",
	"prac": "Практ.",
	"lab":  "Лаб.",
}

func tagAbbr(tag string) string {
	if v, ok := tagAbbrLabels[tag]; ok {
		return v
	}
	return "Заняття"
}

func weekOffsetLabel(offset int) string {
	switch offset {
	case -1:
		return "Минулий"
	case 0:
		return "Поточний"
	case 1:
		return "Наступний"
	default:
		return ""
	}
}

func weekOrdinal(week int) string {
	switch week {
	case 1:
		return "Перший"
	case 2:
		return "Другий"
	default:
		return ""
	}
}

// hhmm truncates a stored "HH:MM:SS" time to "HH:MM" for display.
func hhmm(t string) string {
	if len(t) >= 5 {
		return t[:5]
	}
	return t
}

// shortDate reformats a stored "YYYY-MM-DD" date to "DD.MM" for display —
// the year adds nothing a student needs to see on a day/week screen.
func shortDate(date string) string {
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return date
	}
	return t.Format("02.01")
}

// formatLessonMode renders "[Лек.|Практ., Онлайн|Офлайн]" after a lesson name.
// If url is provided, the text is wrapped in an HTML link.
func formatLessonMode(tag, location, url string) string {
	kind := model.LocationKind(location)
	text := fmt.Sprintf("[%s, %s]", tagAbbr(tag), kind)
	if url != "" {
		return fmt.Sprintf(`<a href="%s">%s</a>`, html.EscapeString(url), html.EscapeString(text))
	}
	return html.EscapeString(text)
}

func lessonHash(subjectNorm, tag string) string {
	h := sha256.Sum256([]byte(subjectNorm + "|" + tag))
	return hex.EncodeToString(h[:6])
}

func kyivLocation() *time.Location {
	loc, err := time.LoadLocation("Europe/Kyiv")
	if err != nil {
		return time.FixedZone("EEST", 3*3600)
	}
	return loc
}

func parseClock(s string) (h, m, sec int, ok bool) {
	s = strings.TrimSpace(s)
	parts := strings.Split(s, ":")
	if len(parts) < 2 {
		return 0, 0, 0, false
	}
	h, errH := strconv.Atoi(parts[0])
	m, errM := strconv.Atoi(parts[1])
	if errH != nil || errM != nil {
		return 0, 0, 0, false
	}
	if len(parts) >= 3 {
		sec, _ = strconv.Atoi(parts[2])
	}
	return h, m, sec, true
}

func parseLessonTimes(l lessonLine, targetDate time.Time, loc *time.Location) (start, end time.Time, ok bool) {
	sh, sm, ss, okStart := parseClock(l.Time)
	if !okStart {
		return time.Time{}, time.Time{}, false
	}
	start = time.Date(targetDate.Year(), targetDate.Month(), targetDate.Day(), sh, sm, ss, 0, loc)

	if eh, em, es, okEnd := parseClock(l.EndTime); okEnd {
		end = time.Date(targetDate.Year(), targetDate.Month(), targetDate.Day(), eh, em, es, 0, loc)
	} else {
		end = start.Add(95 * time.Minute)
	}
	if end.Before(start) {
		end = start.Add(95 * time.Minute)
	}
	return start, end, true
}

func formatDuration(d time.Duration) string {
	if d <= 0 {
		return "00:00:00"
	}
	totalSec := int(math.Ceil(d.Seconds()))
	h := totalSec / 3600
	m := (totalSec % 3600) / 60
	s := totalSec % 60
	return fmt.Sprintf("%02d:%02d:%02d", h, m, s)
}

// formatCountdown determines if there is an ongoing lesson or break today and
// formats a blockquote showing the remaining time. Returns empty string if
// lessons are over, if today is a day off, or if the day being viewed is not today.
func formatCountdown(d dayInfo) string {
	if d.IsDayOff || len(d.Lessons) == 0 {
		return ""
	}

	loc := kyivLocation()
	now := d.Now
	if now.IsZero() {
		now = time.Now()
	}
	nowKyiv := now.In(loc)

	todayStr := nowKyiv.Format("2006-01-02")
	if d.Date != todayStr {
		return ""
	}

	type interval struct {
		start time.Time
		end   time.Time
	}

	intervals := make([]interval, 0, len(d.Lessons))
	for _, l := range d.Lessons {
		start, end, ok := parseLessonTimes(l, nowKyiv, loc)
		if ok {
			intervals = append(intervals, interval{start: start, end: end})
		}
	}
	if len(intervals) == 0 {
		return ""
	}

	// 1. Check if a lesson is in progress right now (start <= now < end).
	var activeEnd time.Time
	for _, it := range intervals {
		if !nowKyiv.Before(it.start) && nowKyiv.Before(it.end) {
			if activeEnd.IsZero() || it.end.After(activeEnd) {
				activeEnd = it.end
			}
		}
	}
	if !activeEnd.IsZero() {
		remaining := activeEnd.Sub(nowKyiv)
		return fmt.Sprintf("<blockquote>До кінця пари лишилося: <b>%s</b></blockquote>", formatDuration(remaining))
	}

	// 2. Check if there is an upcoming lesson today (start > now).
	var nextStart time.Time
	for _, it := range intervals {
		if it.start.After(nowKyiv) {
			if nextStart.IsZero() || it.start.Before(nextStart) {
				nextStart = it.start
			}
		}
	}
	if !nextStart.IsZero() {
		remaining := nextStart.Sub(nowKyiv)
		return fmt.Sprintf("<blockquote>До кінця перерви лишилося: <b>%s</b></blockquote>", formatDuration(remaining))
	}

	// 3. All lessons for today have finished.
	return ""
}

// formatDay renders a day's schedule as an HTML-parse-mode Telegram message,
// matching the layout in docs/bot/telegram-bot-design.md §3.1. All dynamic
// text is HTML-escaped since subject/teacher/room names come from external
// sources (my.kpi.ua / Campus API) and may contain "&", "<", etc.
func formatDay(d dayInfo) string {
	var b strings.Builder

	if d.CallerName != "" {
		fmt.Fprintf(&b, "👤 Розклад: <b>%s</b>\n\n", html.EscapeString(d.CallerName))
	}

	fmt.Fprintf(&b, "📅 Розклад на <b>%s</b> (%s)\n", html.EscapeString(shortDate(d.Date)), html.EscapeString(d.DayName))

	switch {
	case d.Stale:
		b.WriteString("⚠️ Розклад міг застаріти — синхронізуй розширення ще раз.\n")
	case d.EnrichmentStatus == "degraded":
		b.WriteString("⚠️ Деякі деталі тимчасово недоступні.\n")
	}

	if d.IsDayOff || len(d.Lessons) == 0 {
		b.WriteString("\n🎉 Пар немає — вихідний!\n")
		return b.String()
	}

	for _, l := range d.Lessons {
		b.WriteString("\n")

		location := l.LocationTitle
		if location == "" {
			location = l.LocationRaw
		}
		fmt.Fprintf(&b, "<code>%s</code> %s <i>%s</i>\n", hhmm(l.Time), html.EscapeString(l.Name), formatLessonMode(l.Tag, location, l.URL))

		teacher := l.LecturerName
		if teacher == "" {
			teacher = l.TeacherRaw
		}
		if teacher != "" {
			fmt.Fprintf(&b, "<b>Викладач:</b> %s\n", html.EscapeString(teacher))
		}
	}

	if countdown := formatCountdown(d); countdown != "" {
		b.WriteString("\n")
		b.WriteString(countdown)
		b.WriteString("\n")
	}

	return b.String()
}

// formatWeek renders one academic week as a compact HTML message: a line per
// lesson (time, subject, short tag) grouped under day headers, since a full
// per-lesson block for six days would not fit a Telegram message. Days that
// fall on today/tomorrow are marked, but only when the displayed week is the
// current one (offset 0) — otherwise no day in it is "today".
func formatWeek(w weekInfo, offset int, group *string) string {
	var b strings.Builder

	if w.CallerName != "" {
		fmt.Fprintf(&b, "👤 Розклад: <b>%s</b>\n\n", html.EscapeString(w.CallerName))
	}

	fmt.Fprintf(&b, "🗓 <b>%s</b> тиждень — %s\n", weekOrdinal(w.WeekNumber), weekOffsetLabel(offset))
	if group != nil && *group != "" {
		fmt.Fprintf(&b, "<b>Група:</b> %s\n", html.EscapeString(*group))
	}

	switch {
	case w.Stale:
		b.WriteString("⚠️ Розклад міг застаріти — синхронізуй розширення ще раз.\n")
	case w.EnrichmentStatus == "degraded":
		b.WriteString("⚠️ Деякі деталі тимчасово недоступні.\n")
	}

	if len(w.Days) == 0 {
		b.WriteString("\n🎉 Занять цього тижня немає.\n")
		return b.String()
	}

	var todayName, tomorrowName string
	if offset == 0 {
		today := isoWeekday(time.Now())
		todayName = isoDayNamesUA[today]
		tomorrowName = isoDayNamesUA[today%7+1]
	}

	for _, d := range w.Days {
		b.WriteString("\n<blockquote><b>")
		b.WriteString(html.EscapeString(d.DayName))
		b.WriteString("</b>")
		switch d.DayName {
		case todayName:
			b.WriteString(" - <i>Сьогодні</i>")
		case tomorrowName:
			b.WriteString(" - <i>Завтра</i>")
		}
		b.WriteString("</blockquote>\n")

		for _, l := range d.Lessons {
			location := l.LocationTitle
			if location == "" {
				location = l.LocationRaw
			}
			fmt.Fprintf(&b, "<code>%s</code> %s <i>%s</i>\n", hhmm(l.Time), html.EscapeString(l.Name), formatLessonMode(l.Tag, location, l.URL))
		}
	}

	return b.String()
}

func formatLessonsMenu(lessons []model.UniqueLesson, notice string) string {
	var b strings.Builder
	b.WriteString("🔗 <b>Посилання на заняття</b>\n\n")

	if notice != "" {
		b.WriteString(notice)
		b.WriteString("\n\n")
	}

	if len(lessons) == 0 {
		b.WriteString("📭 У твоєму розкладі не знайдено занять для додавання посилань.\n")
		return b.String()
	}

	for _, l := range lessons {
		locKind := l.LocationKind
		if locKind == "" {
			locKind = "Онлайн"
		}
		mode := formatLessonMode(l.Tag, locKind, l.URL)
		fmt.Fprintf(&b, "• %s <i>%s</i>\n", html.EscapeString(l.Subject), mode)
	}

	b.WriteString("\nОбери заняття зі списку нижче, щоб додати або змінити посилання:")
	return b.String()
}

func formatLessonButtonText(prefix, title, tag, locationKind string) string {
	abbr := tagAbbr(tag)
	isOffline := locationKind == "Офлайн" || locationKind == "Оффлайн"

	var badge string
	if abbr != "" && isOffline {
		badge = fmt.Sprintf(" (%s, Офлайн)", abbr)
	} else if abbr != "" {
		badge = fmt.Sprintf(" (%s)", abbr)
	} else if isOffline {
		badge = " (Офлайн)"
	}

	return fmt.Sprintf("%s%s%s", prefix, title, badge)
}

func urlsKeyboard(lessons []model.UniqueLesson) gotgbot.InlineKeyboardMarkup {
	var rows [][]gotgbot.InlineKeyboardButton
	for _, l := range lessons {
		prefix := "➕ "
		if l.URL != "" {
			prefix = "🔗 "
		}
		title := l.Subject
		runes := []rune(title)
		if len(runes) > 30 {
			title = string(runes[:27]) + "..."
		}
		btnText := formatLessonButtonText(prefix, title, l.Tag, l.LocationKind)
		rows = append(rows, []gotgbot.InlineKeyboardButton{
			{Text: btnText, CallbackData: urlsCallbackPrefix + "edit:" + lessonHash(l.SubjectNorm, l.Tag)},
		})
	}
	rows = append(rows, []gotgbot.InlineKeyboardButton{
		{Text: "📅 До розкладу", CallbackData: urlsCallbackPrefix + "today"},
	})
	return gotgbot.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func formatURLPrompt(subjectName, tag, locationKind, currentURL, errorMsg string) string {
	var b strings.Builder
	if locationKind == "" {
		locationKind = "Онлайн"
	}
	mode := formatLessonMode(tag, locationKind, currentURL)
	fmt.Fprintf(&b, "🔗 <b>%s</b> <i>%s</i>\n\n", html.EscapeString(subjectName), mode)

	if errorMsg != "" {
		fmt.Fprintf(&b, "❌ <b>%s</b>\n\n", html.EscapeString(errorMsg))
	}

	if currentURL != "" {
		fmt.Fprintf(&b, "Поточне посилання: <a href=\"%s\">%s</a>\n\n", html.EscapeString(currentURL), html.EscapeString(currentURL))
	} else {
		b.WriteString("Поточне посилання: <i>не встановлено</i>\n\n")
	}

	b.WriteString("Надішли посилання на це заняття (Zoom, Google Meet тощо):")
	return b.String()
}

func urlPromptKeyboard(hasURL bool, hash string) gotgbot.InlineKeyboardMarkup {
	var rows [][]gotgbot.InlineKeyboardButton
	if hasURL {
		rows = append(rows, []gotgbot.InlineKeyboardButton{
			{Text: "🗑 Видалити посилання", CallbackData: urlsCallbackPrefix + "del:" + hash},
		})
	}
	rows = append(rows, []gotgbot.InlineKeyboardButton{
		{Text: "◀️ Назад", CallbackData: urlsCallbackPrefix + "back"},
	})
	return gotgbot.InlineKeyboardMarkup{InlineKeyboard: rows}
}

// dayKeyboard builds the ◀️/📅/▶️ day-navigation row. CallbackData encodes
// the action, the *currently displayed* date and whose schedule is on screen
// (nav:<action>:<date>:<ownerID>); the callback handler derives the target
// date from it and enforces the owner's schedule lock — no message state
// needs to be persisted server-side, per docs/bot/telegram-bot-design.md §5.
func dayKeyboard(date time.Time, ownerID int64) gotgbot.InlineKeyboardMarkup {
	return gotgbot.InlineKeyboardMarkup{
		InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
			{
				{Text: "◀️", CallbackData: navCallbackData("prev", date, ownerID)},
				{Text: "📅 Сьогодні", CallbackData: navCallbackData("today", date, ownerID)},
				{Text: "▶️", CallbackData: navCallbackData("next", date, ownerID)},
			},
		},
	}
}

// weekKeyboard builds the week screen's three fixed week slots (previous /
// current / next, all relative to the real current week, not to what is
// displayed) plus a jump to today's schedule. Telegram has no disabled-button
// state, so the slot already being displayed is rendered as a marked, inert
// button instead of being removed — the row keeps its shape as you navigate.
// ownerID is the user whose schedule is on screen, carried in CallbackData so
// the handler can enforce their schedule lock.
func weekKeyboard(offset int, ownerID int64) gotgbot.InlineKeyboardMarkup {
	return gotgbot.InlineKeyboardMarkup{
		InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
			{
				weekNavButton(-1, offset, "◀️ Минулий", ownerID),
				weekNavButton(0, offset, "Поточний", ownerID),
				weekNavButton(1, offset, "Наступний ▶️", ownerID),
			},
			{
				{Text: "📅 Розклад на сьогодні", CallbackData: weekTodayCallbackData(ownerID)},
			},
		},
	}
}

func weekNavButton(target, displayed int, label string, ownerID int64) gotgbot.InlineKeyboardButton {
	if target == displayed {
		return gotgbot.InlineKeyboardButton{
			Text:         "✅ " + weekOffsetLabel(target),
			CallbackData: weekNoopCallbackData(),
		}
	}
	return gotgbot.InlineKeyboardButton{Text: label, CallbackData: weekCallbackData(target, ownerID)}
}

// startKeyboard and linkKeyboard are the two onboarding screens. Both live in
// a single message that is edited in place: the start screen's one button
// swaps the message over to the pairing code, whose own buttons go back or
// forward into the schedule. The schedule screens deliberately have no route
// back here — onboarding is a one-way path.
// startKeyboard keeps the link button in every state — re-pairing stays
// available — and adds a direct route into the schedule once one has actually
// been synced and is still current.
func startKeyboard(state linkState) gotgbot.InlineKeyboardMarkup {
	rows := [][]gotgbot.InlineKeyboardButton{
		{
			{Text: "📥 Як підключити розклад", CallbackData: menuCallbackData("install")},
			{Text: "🔗 Прив'язати акаунт", CallbackData: menuCallbackData("link")},
		},
	}
	if state == linkStateFresh {
		rows = append(rows, []gotgbot.InlineKeyboardButton{
			{Text: "📅 Розклад на сьогодні", CallbackData: menuCallbackData("today")},
		})
	}
	return gotgbot.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func installKeyboard() gotgbot.InlineKeyboardMarkup {
	return gotgbot.InlineKeyboardMarkup{
		InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
			{
				{Text: "🧩 Розширення", CallbackData: menuCallbackData("install_ext")},
				{Text: "💻 Скрипт (консоль)", CallbackData: menuCallbackData("install_script")},
			},
			{
				{Text: "◀️ Назад", CallbackData: menuCallbackData("back")},
			},
		},
	}
}

func extensionKeyboard(downloadURL string) gotgbot.InlineKeyboardMarkup {
	var rows [][]gotgbot.InlineKeyboardButton
	if downloadURL != "" {
		rows = append(rows, []gotgbot.InlineKeyboardButton{
			{Text: "📥 Встановити розширення", Url: downloadURL},
		})
	}
	rows = append(rows, []gotgbot.InlineKeyboardButton{
		{Text: "🔑 Отримати код прив'язки", CallbackData: menuCallbackData("link")},
	})
	rows = append(rows, []gotgbot.InlineKeyboardButton{
		{Text: "◀️ Назад", CallbackData: menuCallbackData("install")},
	})
	return gotgbot.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func consoleScriptKeyboard() gotgbot.InlineKeyboardMarkup {
	return gotgbot.InlineKeyboardMarkup{
		InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
			{
				{Text: "🔄 Оновити скрипт", CallbackData: menuCallbackData("install_script")},
			},
			{
				{Text: "◀️ Назад", CallbackData: menuCallbackData("install")},
				{Text: "🗓 Показати розклад", CallbackData: menuCallbackData("week")},
			},
		},
	}
}

func linkKeyboard() gotgbot.InlineKeyboardMarkup {
	return gotgbot.InlineKeyboardMarkup{
		InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
			{
				{Text: "📥 Як підключити розклад", CallbackData: menuCallbackData("install")},
			},
			{
				{Text: "◀️ Назад", CallbackData: menuCallbackData("back")},
				{Text: "🗓 Показати розклад", CallbackData: menuCallbackData("week")},
			},
		},
	}
}

const startScreenBase = "👋 <b>Вітаю! Я покажу твій персональний розклад КПІ.</b>\n\n" +
	"Я враховую твої вибіркові дисципліни та підгрупи завдяки швидкій синхронізації через браузерне розширення або консоль браузера.\n\n" +
	"<b>Щоб підключити розклад:</b>\n" +
	"Натисни «Як підключити розклад» нижче та обери зручний спосіб!"

// formatStartScreen appends a short status note for users who have already
// synced. The onboarding text itself never changes — the note is additive, so
// re-pairing instructions stay visible even for a linked user.
func formatStartScreen(state linkState) string {
	switch state {
	case linkStateFresh:
		return startScreenBase + "\n\n✅ <b>Твій розклад уже синхронізовано!</b> Можеш одразу відкрити його кнопкою нижче."
	case linkStateStale:
		return startScreenBase + "\n\n⚠️ <b>Розклад застарів</b> — онови його через розширення або скрипт."
	default:
		return startScreenBase
	}
}

func formatInstallScreen() string {
	return "⚙️ <b>Як підключити розклад My KPI?</b>\n\n" +
		"Обери зручний спосіб синхронізації:\n\n" +
		"1️⃣ <b>🧩 Браузерне розширення</b>\n" +
		"Встановлюється один раз у браузер на комп'ютері (Chrome, Edge, Brave, Opera). Зручно для регулярного оновлення розкладу.\n\n" +
		"2️⃣ <b>💻 Скрипт для консолі</b>\n" +
		"Швидка синхронізація без встановлення додатків. Працює у будь-якому браузері — ти просто вставляєш готовий скрипт у консоль на сайті my.kpi.ua.\n\n" +
		"Обери варіант нижче, щоб переглянути інструкцію 👇"
}

func formatExtensionInstructions() string {
	return "🧩 <b>Встановлення розширення (Chrome / Edge / Brave / Opera)</b>\n\n" +
		"Розширення працює на десктопних браузерах (Windows, macOS, Linux):\n\n" +
		"1️⃣ <b>Отримай розширення:</b> натисни кнопку <b>«Встановити розширення»</b> нижче та завантаж архів чи перейди на сторінку розширення.\n\n" +
		"2️⃣ <b>Відкрий керування розширеннями:</b> перейди в браузері за адресою:\n" +
		"<code>chrome://extensions</code>\n" +
		"<i>(для Edge: <code>edge://extensions</code>)</i>\n\n" +
		"3️⃣ <b>Увімкни режим розробника:</b> увімкни перемикач <b>«Режим розробника»</b> (<i>Developer mode</i>) у правому верхньому кутку.\n\n" +
		"4️⃣ <b>Завантаж розширення:</b> натисни кнопку <b>«Завантажити розпаковане»</b> (<i>Load unpacked</i>) ліворуч угорі та обери розпаковану папку.\n\n" +
		"Після цього повертайся сюди й тисни <b>«Отримати код прив'язки»</b>!"
}

func buildConsoleScript(serverURL, pairCode string) string {
	serverURL = strings.TrimRight(serverURL, "/")
	return fmt.Sprintf("(async c=>{try{const h=await(await fetch('/room/student/calendar')).text(),id=h.match(/studevents\\?id=(\\d+)/i)?.[1];if(!id)return alert('⚠️ Спочатку увійдіть у кабінет на my.kpi.ua!');const d=Date.now(),s=o=>new Date(d+o*864e5).toISOString().slice(0,10),events=await(await fetch('/calendar/studevents?id='+id+'&start='+s(-14)+'&end='+s(120))).json(),res=await(await fetch('%s/api/v1/schedule/raw-sync',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({pair_code:c,events})})).json();alert(res.success?'✅ Збережено '+res.lesson_count+' занять!':'❌ Помилка: '+(res.message||'Не вдалося зберегти'))}catch(e){alert('❌ Помилка синхронізації: '+(e.message||e))}})('%s');", serverURL, pairCode)
}

func formatConsoleScriptScreen(script string, expiresIn int) string {
	escapedScript := html.EscapeString(script)
	return fmt.Sprintf(
		"💻 <b>Синхронізація через консоль браузера</b>\n\n"+
			"⚠️ <b>Важливо:</b> скрипт потрібно запустити саме на сайті <b><a href=\"https://my.kpi.ua\">my.kpi.ua</a></b>!\n\n"+
			"<b>Інструкція:</b>\n"+
			"1️⃣ Відкрий сайт <b><a href=\"https://my.kpi.ua\">my.kpi.ua</a></b> та увійди у свій кабінет.\n"+
			"2️⃣ Натисни клавішу <b>F12</b> (або правою кнопкою миші ➡️ «Дослідити код» / Inspect) та перейди на вкладку <b>Console</b> (Консоль).\n"+
			"3️⃣ Натисни на блок нижче, щоб скопіювати скрипт, встав його в консоль і натисни <b>Enter</b>:\n\n"+
			"<pre><code class=\"language-javascript\">%s</code></pre>\n\n"+
			"⏱ Код прив'язки у скрипті дійсний <b>%d хв</b>.\n"+
			"Після виконання скрипта розклад автоматично з'явиться в боті!",
		escapedScript, expiresIn/60,
	)
}

func formatLinkText(code string, expiresIn int) string {
	return fmt.Sprintf(
		"🔑 Код прив'язки: <code>%s-%s</code>\n\nДійсний %d хвилин. Відкрий браузерне розширення KPI Schedule, увійди на my.kpi.ua і введи цей код, щоб синхронізувати розклад.",
		code[:3], code[3:], expiresIn/60,
	)
}

// formatGroupDay renders a group's schedule for a single date.
func formatGroupDay(d dayInfo, groupName string) string {
	var b strings.Builder

	fmt.Fprintf(&b, "👥 <b>Розклад групи %s</b>\n", html.EscapeString(groupName))
	fmt.Fprintf(&b, "📅 Розклад на <b>%s</b> (%s)\n", html.EscapeString(shortDate(d.Date)), html.EscapeString(d.DayName))

	if d.IsDayOff || len(d.Lessons) == 0 {
		b.WriteString("\n🎉 Пар немає — вихідний!\n")
		return b.String()
	}

	for _, l := range d.Lessons {
		b.WriteString("\n")

		location := l.LocationTitle
		if location == "" {
			location = l.LocationRaw
		}
		fmt.Fprintf(&b, "<code>%s</code> %s <i>%s</i>\n", hhmm(l.Time), html.EscapeString(l.Name), formatLessonMode(l.Tag, location, l.URL))

		teacher := l.LecturerName
		if teacher == "" {
			teacher = l.TeacherRaw
		}
		if teacher != "" {
			fmt.Fprintf(&b, "<b>Викладач:</b> %s\n", html.EscapeString(teacher))
		}
	}

	if countdown := formatCountdown(d); countdown != "" {
		b.WriteString("\n")
		b.WriteString(countdown)
		b.WriteString("\n")
	}

	return b.String()
}

func groupDayKeyboard(date time.Time, groupID int) gotgbot.InlineKeyboardMarkup {
	return gotgbot.InlineKeyboardMarkup{
		InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
			{
				{Text: "◀️", CallbackData: fmt.Sprintf("%sprev:%s:%d", groupNavCallbackPrefix, date.Format("2006-01-02"), groupID)},
				{Text: "📅 Сьогодні", CallbackData: fmt.Sprintf("%stoday:%s:%d", groupNavCallbackPrefix, date.Format("2006-01-02"), groupID)},
				{Text: "▶️", CallbackData: fmt.Sprintf("%snext:%s:%d", groupNavCallbackPrefix, date.Format("2006-01-02"), groupID)},
			},
		},
	}
}

// formatGroupWeek renders a group's schedule for an academic week.
func formatGroupWeek(w weekInfo, offset int, groupName string) string {
	var b strings.Builder

	fmt.Fprintf(&b, "👥 <b>Розклад групи %s</b>\n", html.EscapeString(groupName))
	fmt.Fprintf(&b, "🗓 <b>%s</b> тиждень — %s\n", weekOrdinal(w.WeekNumber), weekOffsetLabel(offset))

	if len(w.Days) == 0 {
		b.WriteString("\n🎉 Занять цього тижня немає.\n")
		return b.String()
	}

	var todayName, tomorrowName string
	if offset == 0 {
		today := isoWeekday(time.Now())
		todayName = isoDayNamesUA[today]
		tomorrowName = isoDayNamesUA[today%7+1]
	}

	for _, d := range w.Days {
		b.WriteString("\n<blockquote><b>")
		b.WriteString(html.EscapeString(d.DayName))
		b.WriteString("</b>")
		switch d.DayName {
		case todayName:
			b.WriteString(" - <i>Сьогодні</i>")
		case tomorrowName:
			b.WriteString(" - <i>Завтра</i>")
		}
		b.WriteString("</blockquote>\n")

		for _, l := range d.Lessons {
			location := l.LocationTitle
			if location == "" {
				location = l.LocationRaw
			}
			fmt.Fprintf(&b, "<code>%s</code> %s <i>%s</i>\n", hhmm(l.Time), html.EscapeString(l.Name), formatLessonMode(l.Tag, location, l.URL))
		}
	}

	return b.String()
}

func groupWeekKeyboard(offset int, groupID int) gotgbot.InlineKeyboardMarkup {
	return gotgbot.InlineKeyboardMarkup{
		InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
			{
				groupWeekNavButton(-1, offset, groupID, "◀️ Минулий"),
				groupWeekNavButton(0, offset, groupID, "Поточний"),
				groupWeekNavButton(1, offset, groupID, "Наступний ▶️"),
			},
			{
				{Text: "📅 Розклад на сьогодні", CallbackData: fmt.Sprintf("%stoday:%d", groupWeekCallbackPrefix, groupID)},
			},
		},
	}
}

func groupWeekNavButton(target, displayed, groupID int, label string) gotgbot.InlineKeyboardButton {
	if target == displayed {
		return gotgbot.InlineKeyboardButton{
			Text:         "✅ " + weekOffsetLabel(target),
			CallbackData: fmt.Sprintf("%snoop", groupWeekCallbackPrefix),
		}
	}
	return gotgbot.InlineKeyboardButton{
		Text:         label,
		CallbackData: fmt.Sprintf("%sgoto:%d:%d", groupWeekCallbackPrefix, target, groupID),
	}
}

func formatGroupListMenu(groups []model.BotGroup, notice string) string {
	var b strings.Builder
	b.WriteString("👥 <b>Керування групами</b>\n\n")

	if notice != "" {
		b.WriteString(notice)
		b.WriteString("\n\n")
	}

	if len(groups) == 0 {
		b.WriteString("У тебе ще немає налаштованих груп для використання у чатах.\n" +
			"Натисни кнопку <b>«➕ Нова група»</b> нижче, щоб додати академічну групу.")
		return b.String()
	}

	b.WriteString("Обери групу для перегляду та налаштування, або додай нову:")
	return b.String()
}

func groupListKeyboard(groups []model.BotGroup) gotgbot.InlineKeyboardMarkup {
	var rows [][]gotgbot.InlineKeyboardButton
	for _, g := range groups {
		title := g.AcademicGroupName
		if g.Faculty != "" {
			title += fmt.Sprintf(" (%s)", g.Faculty)
		}
		if g.TelegramChatTitle != "" {
			title += fmt.Sprintf(" — 💬 %s", g.TelegramChatTitle)
		}
		rows = append(rows, []gotgbot.InlineKeyboardButton{
			{Text: "👥 " + title, CallbackData: groupCallbackPrefix + "view:" + g.ID.String()},
		})
	}
	rows = append(rows, []gotgbot.InlineKeyboardButton{
		{Text: "➕ Нова група", CallbackData: groupCallbackPrefix + "new"},
	})
	return gotgbot.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func formatGroupConfig(g model.BotGroup, notice string, isCreator bool, holidays ...model.HolidayPeriod) string {
	var b strings.Builder
	fmt.Fprintf(&b, "⚙️ <b>Налаштування групи: %s</b>\n\n", html.EscapeString(g.AcademicGroupName))

	if notice != "" {
		b.WriteString(notice)
		b.WriteString("\n\n")
	}

	status := "👤 Адміністратор"
	if isCreator {
		status = "👑 Творець"
	}
	fmt.Fprintf(&b, "• <b>Твій статус:</b> %s\n", status)

	faculty := g.Faculty
	if faculty == "" {
		faculty = "не вказано"
	}
	fmt.Fprintf(&b, "• <b>Академічна група:</b> %s (%s)\n", html.EscapeString(g.AcademicGroupName), html.EscapeString(faculty))
	fmt.Fprintf(&b, "• <b>ID в Campus:</b> <code>%d</code>\n", g.AcademicGroupID)

	if g.TelegramChatID != nil {
		chatName := g.TelegramChatTitle
		if chatName == "" {
			chatName = fmt.Sprintf("ID: %d", *g.TelegramChatID)
		}
		fmt.Fprintf(&b, "• <b>Прив'язаний чат:</b> 💬 %s\n", html.EscapeString(chatName))
	} else {
		b.WriteString("• <b>Прив'язаний чат:</b> <i>Не прив'язано</i>\n")
	}

	if g.NotificationsEnabled {
		b.WriteString("• <b>Сповіщення про пари:</b> 🔔 Увімкнено\n")
	} else {
		b.WriteString("• <b>Сповіщення про пари:</b> 🔕 Вимкнено\n")
	}

	fmt.Fprintf(&b, "• <b>Канікули / пауза:</b> %s\n", formatHolidaySummaryInline(holidays, nowKyiv().Format("2006-01-02")))

	return b.String()
}

func groupConfigKeyboard(g model.BotGroup, isCreator bool) gotgbot.InlineKeyboardMarkup {
	var rows [][]gotgbot.InlineKeyboardButton
	idStr := g.ID.String()

	rows = append(rows, []gotgbot.InlineKeyboardButton{
		{Text: "🔗 Посилання на заняття", CallbackData: groupCallbackPrefix + "urls:" + idStr},
	})
	rows = append(rows, []gotgbot.InlineKeyboardButton{
		{Text: "📣 Налаштування /ping", CallbackData: groupCallbackPrefix + "ping:" + idStr},
	})
	toggleNotifyText := "🔔 Сповіщення: Увімкнено"
	if !g.NotificationsEnabled {
		toggleNotifyText = "🔕 Сповіщення: Вимкнено"
	}
	rows = append(rows, []gotgbot.InlineKeyboardButton{
		{Text: toggleNotifyText, CallbackData: groupCallbackPrefix + "toggle_notify:" + idStr},
	})
	rows = append(rows, []gotgbot.InlineKeyboardButton{
		{Text: "🏖 Канікули / пауза", CallbackData: groupCallbackPrefix + "holidays:" + idStr},
	})
	if isCreator {
		rows = append(rows, []gotgbot.InlineKeyboardButton{
			{Text: "👥 Адміністратори", CallbackData: groupCallbackPrefix + "admins:" + idStr},
		})
	}
	rows = append(rows, []gotgbot.InlineKeyboardButton{
		{Text: "✏️ Змінити академічну групу", CallbackData: groupCallbackPrefix + "edit_acad:" + idStr},
	})
	if g.TelegramChatID != nil {
		rows = append(rows, []gotgbot.InlineKeyboardButton{
			{Text: "❌ Відв'язати від чату", CallbackData: groupCallbackPrefix + "unbind:" + idStr},
		})
	} else {
		rows = append(rows, []gotgbot.InlineKeyboardButton{
			{Text: "🔗 Як прив'язати чат", CallbackData: groupCallbackPrefix + "bind_help:" + idStr},
		})
	}
	if isCreator {
		rows = append(rows, []gotgbot.InlineKeyboardButton{
			{Text: "🗑 Видалити групу", CallbackData: groupCallbackPrefix + "del_ask:" + idStr},
		})
	} else {
		rows = append(rows, []gotgbot.InlineKeyboardButton{
			{Text: "🚪 Вийти з керування", CallbackData: groupCallbackPrefix + "del_ask:" + idStr},
		})
	}
	rows = append(rows, []gotgbot.InlineKeyboardButton{
		{Text: "◀️ Назад до списку", CallbackData: groupCallbackPrefix + "list"},
	})
	return gotgbot.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func formatGroupDeleteConfirm(g model.BotGroup, isCreator, hasOtherAdmins bool) string {
	if !isCreator {
		return fmt.Sprintf("⚠️ <b>Вихід з керування групою</b>\n\nТи впевнений, що хочеш видалити групу <b>%s</b> зі свого списку?\nТи більше не матимеш доступу до її налаштувань.", html.EscapeString(g.AcademicGroupName))
	}
	if hasOtherAdmins {
		return fmt.Sprintf("⚠️ <b>Видалення групи зі свого списку</b>\n\nТи є творцем групи <b>%s</b>. Оскільки в групі є інші адміністратори, статус творця та всі права буде передано одному з них.\n\nПідтвердити передачу прав та вихід?", html.EscapeString(g.AcademicGroupName))
	}
	return fmt.Sprintf("⚠️ <b>Повне видалення групи</b>\n\nТи впевнений, що хочеш видалити групу <b>%s</b>?\nОскільки інших адміністраторів немає, конфігурація буде повністю видалена з бази даних, а розклад групи стане недоступним у чаті.", html.EscapeString(g.AcademicGroupName))
}

func groupDeleteConfirmKeyboard(groupID string) gotgbot.InlineKeyboardMarkup {
	return gotgbot.InlineKeyboardMarkup{
		InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
			{
				{Text: "🗑 Так, підтверджую", CallbackData: groupCallbackPrefix + "del_confirm:" + groupID},
				{Text: "◀️ Скасувати", CallbackData: groupCallbackPrefix + "view:" + groupID},
			},
		},
	}
}

func formatGroupAdmins(g model.BotGroup, admins []model.GroupAdmin, notice string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "👥 <b>Адміністратори групи %s</b>\n\n", html.EscapeString(g.AcademicGroupName))
	if notice != "" {
		b.WriteString(notice)
		b.WriteString("\n\n")
	}
	b.WriteString("👑 <b>Творець:</b> Ти\n\n")
	if len(admins) == 0 {
		b.WriteString("Ти ще не додав інших адміністраторів до цієї групи.\n" +
			"Натисни «➕ Додати адміністратора» нижче, щоб обрати адміністратора з прив'язаного чату.")
		return b.String()
	}
	b.WriteString("<b>Додані адміністратори:</b>\n")
	for _, a := range admins {
		name := a.FirstName
		if name == "" {
			name = fmt.Sprintf("ID:%d", a.TelegramID)
		}
		if a.Username != "" {
			name += " (@" + a.Username + ")"
		}
		statusLabel := "⏳ Очікує додавання"
		if a.Status == model.GroupAdminAccepted {
			statusLabel = "✅ Додано"
		}
		fmt.Fprintf(&b, "• %s — <i>%s</i>\n", html.EscapeString(name), statusLabel)
	}
	b.WriteString("\nЩоб вилучити адміністратора, натисни на кнопку з його іменем:")
	return b.String()
}

func groupAdminsKeyboard(groupID string, admins []model.GroupAdmin, hasBoundChat bool) gotgbot.InlineKeyboardMarkup {
	var rows [][]gotgbot.InlineKeyboardButton
	for _, a := range admins {
		label := a.FirstName
		if label == "" {
			label = fmt.Sprintf("ID:%d", a.TelegramID)
		}
		if a.Username != "" {
			label += " (@" + a.Username + ")"
		}
		runes := []rune(label)
		if len(runes) > 25 {
			label = string(runes[:22]) + "..."
		}
		rows = append(rows, []gotgbot.InlineKeyboardButton{
			{Text: "❌ " + label, CallbackData: fmt.Sprintf("%sadmin_rm:%s:%d", groupCallbackPrefix, groupID, a.TelegramID)},
		})
	}
	if hasBoundChat {
		rows = append(rows, []gotgbot.InlineKeyboardButton{
			{Text: "➕ Додати адміністратора", CallbackData: groupCallbackPrefix + "admin_add:" + groupID},
		})
	}
	rows = append(rows, []gotgbot.InlineKeyboardButton{
		{Text: "◀️ Назад", CallbackData: groupCallbackPrefix + "view:" + groupID},
	})
	return gotgbot.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func formatGroupAddAdminPrompt(groupName string, hasCandidates bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "➕ <b>Додавання адміністратора до %s</b>\n\n", html.EscapeString(groupName))
	if !hasCandidates {
		b.WriteString("У прив'язаному чаті не знайдено інших адміністраторів, яких можна додати.")
	} else {
		b.WriteString("Обери адміністратора зі списку учасників чату, щоб надати йому доступ:")
	}
	return b.String()
}

func groupAddAdminKeyboard(groupID string, candidates []gotgbot.User) gotgbot.InlineKeyboardMarkup {
	var rows [][]gotgbot.InlineKeyboardButton
	for _, u := range candidates {
		label := formatUserName(&u)
		runes := []rune(label)
		if len(runes) > 30 {
			label = string(runes[:27]) + "..."
		}
		rows = append(rows, []gotgbot.InlineKeyboardButton{
			{Text: "➕ " + label, CallbackData: fmt.Sprintf("%sadmin_invite:%s:%d", groupCallbackPrefix, groupID, u.Id)},
		})
	}
	rows = append(rows, []gotgbot.InlineKeyboardButton{
		{Text: "◀️ Скасувати", CallbackData: groupCallbackPrefix + "admins:" + groupID},
	})
	return gotgbot.InlineKeyboardMarkup{InlineKeyboard: rows}
}


func formatGroupCreationPrompt(errorMsg string) string {
	var b strings.Builder
	b.WriteString("➕ <b>Створення нової групи</b>\n\n")

	if errorMsg != "" {
		fmt.Fprintf(&b, "❌ <b>%s</b>\n\n", html.EscapeString(errorMsg))
	}

	b.WriteString("Надішли назву академічної групи КПІ (наприклад, <code>ІП-21</code>):")
	return b.String()
}

func formatGroupEditAcadPrompt(currentName, errorMsg string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "✏️ <b>Зміна академічної групи для %s</b>\n\n", html.EscapeString(currentName))

	if errorMsg != "" {
		fmt.Fprintf(&b, "❌ <b>%s</b>\n\n", html.EscapeString(errorMsg))
	}

	b.WriteString("Надішли нову назву академічної групи КПІ (наприклад, <code>ІП-22</code>):")
	return b.String()
}

func groupPromptBackKeyboard(callback string) gotgbot.InlineKeyboardMarkup {
	return gotgbot.InlineKeyboardMarkup{
		InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
			{{Text: "◀️ Назад", CallbackData: callback}},
		},
	}
}

func formatGroupBindPicker(chatTitle string, groups []model.BotGroup) string {
	var b strings.Builder
	fmt.Fprintf(&b, "🔗 <b>Прив'язка чату «%s»</b>\n\n", html.EscapeString(chatTitle))

	if len(groups) == 0 {
		b.WriteString("У тебе ще немає створених груп. Натисни «➕ Нова група», щоб ввести академічну групу КПІ та прив'язати цей чат.")
	} else {
		b.WriteString("Обери збережену групу зі списку нижче або створи нову:")
	}
	return b.String()
}

func groupBindPickerKeyboard(chatID int64, groups []model.BotGroup) gotgbot.InlineKeyboardMarkup {
	var rows [][]gotgbot.InlineKeyboardButton
	for _, g := range groups {
		rows = append(rows, []gotgbot.InlineKeyboardButton{
			{Text: "👥 " + g.AcademicGroupName, CallbackData: fmt.Sprintf("%sbind_to:%s:%d", groupCallbackPrefix, g.ID.String(), chatID)},
		})
	}
	rows = append(rows, []gotgbot.InlineKeyboardButton{
		{Text: "➕ Нова група", CallbackData: fmt.Sprintf("%sbind_new:%d", groupCallbackPrefix, chatID)},
	})
	return gotgbot.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func formatUserName(u *gotgbot.User) string {
	if u == nil {
		return "користувача"
	}
	name := strings.TrimSpace(u.FirstName + " " + u.LastName)
	if name == "" {
		if u.Username != "" {
			return "@" + u.Username
		}
		return fmt.Sprintf("ID:%d", u.Id)
	}
	if u.Username != "" {
		return fmt.Sprintf("%s (@%s)", name, u.Username)
	}
	return name
}

func formatGroupLessonsMenu(groupName string, lessons []model.UniqueLesson, notice string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "🔗 <b>Посилання на заняття групи %s</b>\n\n", html.EscapeString(groupName))

	if notice != "" {
		b.WriteString(notice)
		b.WriteString("\n\n")
	}

	if len(lessons) == 0 {
		b.WriteString("📭 У розкладі групи не знайдено занять для додавання посилань.\n")
		return b.String()
	}

	for _, l := range lessons {
		locKind := l.LocationKind
		if locKind == "" {
			locKind = "Онлайн"
		}
		mode := formatLessonMode(l.Tag, locKind, l.URL)
		fmt.Fprintf(&b, "• %s <i>%s</i>\n", html.EscapeString(l.Subject), mode)
	}

	b.WriteString("\nОбери заняття зі списку нижче, щоб додати або змінити посилання:")
	return b.String()
}

func groupURLsKeyboard(groupID string, lessons []model.UniqueLesson) gotgbot.InlineKeyboardMarkup {
	var rows [][]gotgbot.InlineKeyboardButton
	for _, l := range lessons {
		prefix := "➕ "
		if l.URL != "" {
			prefix = "🔗 "
		}
		title := l.Subject
		runes := []rune(title)
		if len(runes) > 30 {
			title = string(runes[:27]) + "..."
		}
		btnText := formatLessonButtonText(prefix, title, l.Tag, l.LocationKind)
		rows = append(rows, []gotgbot.InlineKeyboardButton{
			{Text: btnText, CallbackData: fmt.Sprintf("%surledit:%s:%s", groupCallbackPrefix, groupID, lessonHash(l.SubjectNorm, l.Tag))},
		})
	}
	rows = append(rows, []gotgbot.InlineKeyboardButton{
		{Text: "◀️ Назад до налаштувань", CallbackData: groupCallbackPrefix + "view:" + groupID},
	})
	return gotgbot.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func groupURLPromptKeyboard(groupID string, hasExistingURL bool, hash string) gotgbot.InlineKeyboardMarkup {
	var rows [][]gotgbot.InlineKeyboardButton
	if hasExistingURL {
		rows = append(rows, []gotgbot.InlineKeyboardButton{
			{Text: "🗑 Видалити посилання", CallbackData: fmt.Sprintf("%surldel:%s:%s", groupCallbackPrefix, groupID, hash)},
		})
	}
	rows = append(rows, []gotgbot.InlineKeyboardButton{
		{Text: "◀️ Назад до занять", CallbackData: groupCallbackPrefix + "urls:" + groupID},
	})
	return gotgbot.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func formatUserSettings(user model.User, holidays ...model.HolidayPeriod) string {
	var b strings.Builder
	b.WriteString("⚙️ <b>Особисті налаштування</b>\n\n")
	if user.NotificationsEnabled {
		b.WriteString("• <b>Сповіщення про пари:</b> 🔔 Увімкнено\n<i>Бот надсилатиме сповіщення за 10 хвилин до початку та на початку кожної пари.</i>")
	} else {
		b.WriteString("• <b>Сповіщення про пари:</b> 🔕 Вимкнено\n<i>Сповіщення про пари вимкнено. Ти не отримуватимеш нагадувань.</i>")
	}
	b.WriteString("\n\n")
	if user.ScheduleLocked {
		b.WriteString("• <b>Захист персонального розкладу:</b> 🔒 Увімкнено\n<i>Кнопки під повідомленнями з твоїм розкладом (/me_today, /me_tomorrow, /me_week) у групах працюють лише для тебе — інші учасники не зможуть замінити його своїм.</i>")
	} else {
		b.WriteString("• <b>Захист персонального розкладу:</b> 🔓 Вимкнено\n<i>Будь-хто в групі може натиснути кнопки під повідомленням з твоїм розкладом (/me_today, /me_tomorrow, /me_week) — тоді повідомлення покаже розклад того, хто натиснув.</i>")
	}
	if len(holidays) > 0 {
		todayStr := nowKyiv().Format("2006-01-02")
		if active := findActivePeriod(holidays, todayStr); active != nil {
			fmt.Fprintf(&b, "\n\n<i>Пауза розкладу: %s (зараз)</i>", html.EscapeString(formatPeriodRange(*active)))
		} else if len(holidays) == 1 {
			fmt.Fprintf(&b, "\n\n<i>Пауза розкладу: %s</i>", html.EscapeString(formatPeriodRange(holidays[0])))
		} else {
			fmt.Fprintf(&b, "\n\n<i>Пауза розкладу: задано періодів — %d</i>", len(holidays))
		}
	}
	return b.String()
}

func userSettingsKeyboard(user model.User, holidays ...model.HolidayPeriod) gotgbot.InlineKeyboardMarkup {
	notifyText := "🔔 Сповіщення: Увімкнено"
	if !user.NotificationsEnabled {
		notifyText = "🔕 Сповіщення: Вимкнено"
	}
	lockText := "🔓 Захист розкладу: Вимкнено"
	if user.ScheduleLocked {
		lockText = "🔒 Захист розкладу: Увімкнено"
	}
	pauseText := "Пауза на канікули"
	if len(holidays) > 0 {
		pauseText = fmt.Sprintf("Пауза на канікули (%d)", len(holidays))
	}
	return gotgbot.InlineKeyboardMarkup{
		InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
			{{Text: notifyText, CallbackData: "settings:toggle_notify"}},
			{{Text: lockText, CallbackData: "settings:toggle_lock"}},
			{{Text: pauseText, CallbackData: "settings:holidays"}},
			{{Text: "◀️ Назад", CallbackData: menuCallbackData("back")}},
		},
	}
}

func formatGroupSyncConfirm(callerName, groupName string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "🔄 <b>Синхронізація посилань з групою %s</b>\n\n", html.EscapeString(groupName))
	fmt.Fprintf(&b, "👤 <b>%s</b>, ця дія перезапише встановлені у твоєму персональному розкладі посилання посиланнями з налаштувань групи <b>%s</b> (якщо такі налаштовані).\n\n", html.EscapeString(callerName), html.EscapeString(groupName))
	b.WriteString("Будуть замінені лише посилання для спільних занять, які налаштовані в конфігурації цієї групи. Посилання для інших занять залишаться без змін.\n\n")
	b.WriteString("Продовжити?")
	return b.String()
}

func groupSyncKeyboard(callerID int64) gotgbot.InlineKeyboardMarkup {
	return gotgbot.InlineKeyboardMarkup{
		InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
			{
				{Text: "✅ Продовжити", CallbackData: fmt.Sprintf("%sconfirm:%d", groupSyncCallbackPrefix, callerID)},
				{Text: "❌ Скасувати", CallbackData: fmt.Sprintf("%scancel:%d", groupSyncCallbackPrefix, callerID)},
			},
		},
	}
}

func formatGroupSyncSuccess(callerName, groupName string, updatedCount int) string {
	if updatedCount == 0 {
		return fmt.Sprintf("ℹ️ <b>%s</b>, посилання синхронізовано з налаштуваннями групи <b>%s</b>. Нових посилань для твоїх занять у групі не знайдено.", html.EscapeString(callerName), html.EscapeString(groupName))
	}
	return fmt.Sprintf("✅ <b>%s</b>, посилання на онлайн-заняття успішно синхронізовано з налаштуваннями групи <b>%s</b>! (Оновлено занять: %d)", html.EscapeString(callerName), html.EscapeString(groupName), updatedCount)
}

const pingUsersPerPage = 5

func parseUsernames(raw string) (valid []string, bots []string, invalid []string) {
	fields := strings.Fields(raw)
	seen := make(map[string]bool)

	for _, f := range fields {
		token := strings.Trim(f, " \t\n\r,;@")
		if token == "" {
			continue
		}
		lower := strings.ToLower(token)
		if seen[lower] {
			continue
		}
		seen[lower] = true

		if strings.HasSuffix(lower, "bot") {
			bots = append(bots, token)
			continue
		}
		if len(token) < 3 || len(token) > 32 || !isValidUsernameChars(token) {
			invalid = append(invalid, token)
			continue
		}
		valid = append(valid, token)
	}
	return valid, bots, invalid
}

func pingUserHash(u string) string {
	h := sha256.Sum256([]byte(strings.ToLower(u)))
	return hex.EncodeToString(h[:4])
}

func isValidUsernameChars(s string) bool {
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '_' {
			return false
		}
	}
	return true
}

func formatGroupPingMenu(groupName string, users []string, notice string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "📣 <b>Налаштування команди /ping</b>\nГрупа: <b>%s</b>\n\n", html.EscapeString(groupName))

	if notice != "" {
		b.WriteString(notice)
		b.WriteString("\n\n")
	}

	if len(users) == 0 {
		b.WriteString("<i>Список користувачів для /ping порожній.</i>\n\n" +
			"Додай користувачів кнопкою нижче або командою <code>/ping set @user1 @user2</code> у груповому чаті.")
		return b.String()
	}

	b.WriteString("Підключені користувачі:\n<blockquote>")
	var tags []string
	for _, u := range users {
		tags = append(tags, "@"+html.EscapeString(u))
	}
	b.WriteString(strings.Join(tags, " "))
	b.WriteString("</blockquote>\n\n")
	b.WriteString("Обери користувача зі списку нижче, щоб видалити його:")

	return b.String()
}

func groupPingKeyboard(groupID string, users []string, page int) gotgbot.InlineKeyboardMarkup {
	var rows [][]gotgbot.InlineKeyboardButton

	totalPages := (len(users) + pingUsersPerPage - 1) / pingUsersPerPage
	if totalPages == 0 {
		totalPages = 1
	}
	if page >= totalPages {
		page = totalPages - 1
	}
	if page < 0 {
		page = 0
	}

	start := page * pingUsersPerPage
	end := start + pingUsersPerPage
	if end > len(users) {
		end = len(users)
	}

	for _, u := range users[start:end] {
		rows = append(rows, []gotgbot.InlineKeyboardButton{
			{Text: "❌ @" + u, CallbackData: fmt.Sprintf("%sprm:%s:%d:%s", groupCallbackPrefix, groupID, page, pingUserHash(u))},
		})
	}

	if totalPages > 1 {
		var prevBtn, nextBtn gotgbot.InlineKeyboardButton
		if page == 0 {
			prevBtn = gotgbot.InlineKeyboardButton{Text: "⏹️", CallbackData: groupCallbackPrefix + "ping_noop"}
		} else {
			prevBtn = gotgbot.InlineKeyboardButton{Text: "◀️", CallbackData: fmt.Sprintf("%sping_page:%s:%d", groupCallbackPrefix, groupID, page-1)}
		}
		if page == totalPages-1 {
			nextBtn = gotgbot.InlineKeyboardButton{Text: "⏹️", CallbackData: groupCallbackPrefix + "ping_noop"}
		} else {
			nextBtn = gotgbot.InlineKeyboardButton{Text: "▶️", CallbackData: fmt.Sprintf("%sping_page:%s:%d", groupCallbackPrefix, groupID, page+1)}
		}
		rows = append(rows, []gotgbot.InlineKeyboardButton{prevBtn, nextBtn})
	}

	rows = append(rows, []gotgbot.InlineKeyboardButton{
		{Text: "➕ Додати користувачів", CallbackData: groupCallbackPrefix + "ping_add:" + groupID},
	})
	rows = append(rows, []gotgbot.InlineKeyboardButton{
		{Text: "◀️ Назад до налаштувань", CallbackData: groupCallbackPrefix + "view:" + groupID},
	})

	return gotgbot.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func formatGroupPingAddPrompt(groupName string, notice string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "➕ <b>Додавання користувачів для /ping</b>\nГрупа: <b>%s</b>\n\n", html.EscapeString(groupName))

	if notice != "" {
		b.WriteString(notice)
		b.WriteString("\n\n")
	}

	b.WriteString("Надішли список юзернеймів через пробіл або з нового рядка (наприклад: <code>@user1 @user2 @user3</code>):")
	return b.String()
}

func groupPingAddKeyboard(groupID string) gotgbot.InlineKeyboardMarkup {
	return gotgbot.InlineKeyboardMarkup{
		InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
			{{Text: "◀️ Скасувати", CallbackData: groupCallbackPrefix + "ping:" + groupID}},
		},
	}
}

func formatGroupPingSetConfirm(callerName, groupName string, users []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "⚙️ <b>Оновлення списку /ping</b>\n\n")
	fmt.Fprintf(&b, "👤 <b>%s</b>, ця дія замінить поточний список користувачів для команди /ping у групі <b>%s</b> на новий (користувачів: %d):\n\n", html.EscapeString(callerName), html.EscapeString(groupName), len(users))

	var tags []string
	for _, u := range users {
		tags = append(tags, "@"+html.EscapeString(u))
	}
	fmt.Fprintf(&b, "<blockquote>%s</blockquote>\n\n", strings.Join(tags, " "))
	b.WriteString("Продовжити?")
	return b.String()
}

func groupPingSetKeyboard(pendingID string) gotgbot.InlineKeyboardMarkup {
	return gotgbot.InlineKeyboardMarkup{
		InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
			{
				{Text: "✅ Продовжити", CallbackData: fmt.Sprintf("%sconfirm:%s", groupPingCallbackPrefix, pendingID)},
				{Text: "❌ Скасувати", CallbackData: fmt.Sprintf("%scancel:%s", groupPingCallbackPrefix, pendingID)},
			},
		},
	}
}

func formatGroupPingSetSuccess(callerName, groupName string, count int) string {
	return fmt.Sprintf("✅ <b>%s</b>, список користувачів для /ping у групі <b>%s</b> успішно оновлено! (Всього користувачів: %d)", html.EscapeString(callerName), html.EscapeString(groupName), count)
}



