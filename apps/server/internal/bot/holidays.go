package bot

import (
	"context"
	"fmt"
	"html"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	"github.com/google/uuid"

	"kpi-schedule-bot/server/internal/model"
)

const (
	holidayPeriodsPerPage = 5
	maxHolidayPeriods     = 20
)

// nowKyiv returns the current wall-clock time in Europe/Kyiv.
func nowKyiv() time.Time {
	return time.Now().In(kyivLocation())
}

// calendarWeekBounds returns Monday 00:00:00 UTC and Sunday 00:00:00 UTC for
// the calendar week containing date (using date's own calendar Y/M/D).
func calendarWeekBounds(date time.Time) (mondayUTC, sundayUTC time.Time) {
	dayUTC := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.UTC)
	wd := isoWeekday(dayUTC) // Mon=1 .. Sun=7
	mondayUTC = dayUTC.AddDate(0, 0, -(wd - 1))
	sundayUTC = mondayUTC.AddDate(0, 0, 6)
	return mondayUTC, sundayUTC
}

type parsedDateToken struct {
	year    int
	month   int
	day     int
	hasYear bool
}

var (
	holidayDateTokenRe = regexp.MustCompile(`(\d{4}-\d{1,2}-\d{1,2}|\d{1,2}[./]\d{1,2}(?:[./]\d{4})?)`)
	holidaySepOnlyRe   = regexp.MustCompile(`^[\s\-–—\.]*$`)
)

func parseDateToken(tok string) (parsedDateToken, error) {
	if strings.Contains(tok, "-") {
		parts := strings.Split(tok, "-")
		if len(parts) != 3 {
			return parsedDateToken{}, fmt.Errorf("некоректна дата «%s»", tok)
		}
		y, err1 := strconv.Atoi(parts[0])
		m, err2 := strconv.Atoi(parts[1])
		d, err3 := strconv.Atoi(parts[2])
		if err1 != nil || err2 != nil || err3 != nil || !isValidCalendarDate(y, m, d) {
			return parsedDateToken{}, fmt.Errorf("неіснуюча дата «%s»", tok)
		}
		return parsedDateToken{year: y, month: m, day: d, hasYear: true}, nil
	}

	sep := "."
	if strings.Contains(tok, "/") {
		sep = "/"
	}
	parts := strings.Split(tok, sep)
	if len(parts) != 2 && len(parts) != 3 {
		return parsedDateToken{}, fmt.Errorf("некоректна дата «%s»", tok)
	}
	d, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		return parsedDateToken{}, fmt.Errorf("некоректна дата «%s»", tok)
	}
	if len(parts) == 3 {
		y, err3 := strconv.Atoi(parts[2])
		if err3 != nil || !isValidCalendarDate(y, m, d) {
			return parsedDateToken{}, fmt.Errorf("неіснуюча дата «%s»", tok)
		}
		return parsedDateToken{year: y, month: m, day: d, hasYear: true}, nil
	}
	if m < 1 || m > 12 || d < 1 || d > 31 {
		return parsedDateToken{}, fmt.Errorf("неіснуюча дата «%s»", tok)
	}
	return parsedDateToken{month: m, day: d, hasYear: false}, nil
}

func isValidCalendarDate(y, m, d int) bool {
	if y < 2000 || y > 2100 || m < 1 || m > 12 || d < 1 || d > 31 {
		return false
	}
	t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
	return t.Year() == y && int(t.Month()) == m && t.Day() == d
}

// parseHolidayPeriods parses one or more holiday date ranges (or single dates)
// separated by newlines or semicolons. Supported formats:
//   - DD.MM.YYYY - DD.MM.YYYY (also D.M.YYYY or / instead of .)
//   - DD.MM - DD.MM (smart year inference, including Dec -> Jan cross-year)
//   - YYYY-MM-DD - YYYY-MM-DD
//   - Single dates: DD.MM.YYYY, DD.MM, YYYY-MM-DD
//   - Range separators: -, –, —, .., or whitespace
func parseHolidayPeriods(raw string, now time.Time) ([]model.HolidayPeriod, error) {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = strings.ReplaceAll(raw, ";", "\n")
	todayStr := now.Format("2006-01-02")

	var out []model.HolidayPeriod
	seen := make(map[string]bool)

	lines := strings.Split(raw, "\n")
	for _, line := range lines {
		entry := strings.TrimSpace(line)
		if entry == "" {
			continue
		}

		idxs := holidayDateTokenRe.FindAllStringIndex(entry, -1)
		if len(idxs) != 1 && len(idxs) != 2 {
			return nil, fmt.Errorf("не вдалося розпізнати період «%s». Використовуй формат <code>20.12.2026 - 31.01.2027</code> або <code>20.12 - 31.01</code>.", html.EscapeString(entry))
		}

		// Ensure there is no unexpected text outside the matched date tokens and separator.
		if strings.TrimSpace(entry[:idxs[0][0]]) != "" || strings.TrimSpace(entry[idxs[len(idxs)-1][1]:]) != "" {
			return nil, fmt.Errorf("не вдалося розпізнати період «%s». Використовуй формат <code>20.12.2026 - 31.01.2027</code> або <code>20.12 - 31.01</code>.", html.EscapeString(entry))
		}
		if len(idxs) == 2 {
			between := entry[idxs[0][1]:idxs[1][0]]
			if !holidaySepOnlyRe.MatchString(between) || between == "" {
				return nil, fmt.Errorf("не вдалося розпізнати роздільник у «%s». Використовуй <code>-</code> або <code>–</code>.", html.EscapeString(entry))
			}
			// Reject stray single dots that are not ".."
			trimmedBetween := strings.TrimSpace(between)
			if strings.Contains(trimmedBetween, ".") && trimmedBetween != ".." {
				return nil, fmt.Errorf("не вдалося розпізнати період «%s». Використовуй формат <code>20.12.2026 - 31.01.2027</code>.", html.EscapeString(entry))
			}
		}

		startTok, err := parseDateToken(entry[idxs[0][0]:idxs[0][1]])
		if err != nil {
			return nil, err
		}
		endTok := startTok
		if len(idxs) == 2 {
			endTok, err = parseDateToken(entry[idxs[1][0]:idxs[1][1]])
			if err != nil {
				return nil, err
			}
		}

		bothInferred := !startTok.hasYear && !endTok.hasYear
		startYear := startTok.year
		if !startTok.hasYear {
			if endTok.hasYear {
				startYear = endTok.year
				if startTok.month > endTok.month || (startTok.month == endTok.month && startTok.day > endTok.day) {
					startYear = endTok.year - 1
				}
			} else {
				startYear = now.Year()
			}
		}

		endYear := endTok.year
		if !endTok.hasYear {
			endYear = startYear
			if endTok.month < startTok.month || (endTok.month == startTok.month && endTok.day < startTok.day) {
				endYear = startYear + 1
			}
		}

		if !isValidCalendarDate(startYear, startTok.month, startTok.day) {
			return nil, fmt.Errorf("неіснуюча дата початку в «%s»", html.EscapeString(entry))
		}
		if !isValidCalendarDate(endYear, endTok.month, endTok.day) {
			return nil, fmt.Errorf("неіснуюча дата завершення в «%s»", html.EscapeString(entry))
		}

		startStr := fmt.Sprintf("%04d-%02d-%02d", startYear, startTok.month, startTok.day)
		endStr := fmt.Sprintf("%04d-%02d-%02d", endYear, endTok.month, endTok.day)

		// If both years were omitted and the entire range has already ended,
		// shift it to the next year so entering "01.07 - 31.08" in December
		// targets next summer instead of the past.
		if bothInferred && endStr < todayStr {
			if isValidCalendarDate(startYear+1, startTok.month, startTok.day) && isValidCalendarDate(endYear+1, endTok.month, endTok.day) {
				startStr = fmt.Sprintf("%04d-%02d-%02d", startYear+1, startTok.month, startTok.day)
				endStr = fmt.Sprintf("%04d-%02d-%02d", endYear+1, endTok.month, endTok.day)
			}
		}

		if startStr > endStr {
			return nil, fmt.Errorf("дата початку не може бути пізніше дати завершення: «%s»", html.EscapeString(entry))
		}

		key := startStr + "|" + endStr
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, model.HolidayPeriod{
			StartDate: startStr,
			EndDate:   endStr,
		})
	}

	if len(out) == 0 {
		return nil, fmt.Errorf("не вказано жодного періоду. Надішли дату або діапазон, наприклад: <code>20.12 - 31.01</code>")
	}

	return out, nil
}

func formatShortPeriodDate(ymd string) string {
	t, err := time.Parse("2006-01-02", ymd)
	if err != nil {
		return ymd
	}
	return t.Format("02.01.2006")
}

func formatPeriodRange(p model.HolidayPeriod) string {
	if p.StartDate == p.EndDate {
		return formatShortPeriodDate(p.StartDate)
	}
	return fmt.Sprintf("%s – %s", formatShortPeriodDate(p.StartDate), formatShortPeriodDate(p.EndDate))
}

func formatHolidaySummaryInline(periods []model.HolidayPeriod, todayStr string) string {
	if len(periods) == 0 {
		return "<i>не задано</i>"
	}
	active := findActivePeriod(periods, todayStr)
	if len(periods) == 1 {
		s := "🏖 " + html.EscapeString(formatPeriodRange(periods[0]))
		if active != nil {
			s += " <i>(зараз)</i>"
		}
		return s
	}
	if active != nil {
		return fmt.Sprintf("🏖 %s <i>(зараз; всього: %d)</i>", html.EscapeString(formatPeriodRange(*active)), len(periods))
	}
	return fmt.Sprintf("🏖 Задано періодів: %d", len(periods))
}

func findActivePeriod(periods []model.HolidayPeriod, dateStr string) *model.HolidayPeriod {
	for i := range periods {
		if periods[i].ContainsDate(dateStr) {
			p := periods[i]
			return &p
		}
	}
	return nil
}

// isWeekHoliday reports whether the week at `offset` (relative to `now`) is
// completely paused: either offset == 0 and today falls inside a period, or all
// six study days (Mon–Sat) of that calendar week fall inside configured periods.
func isWeekHoliday(periods []model.HolidayPeriod, now time.Time, offset int) (*model.HolidayPeriod, bool) {
	if len(periods) == 0 {
		return nil, false
	}
	if offset == 0 {
		if active := findActivePeriod(periods, now.Format("2006-01-02")); active != nil {
			return active, true
		}
	}
	monUTC, _ := calendarWeekBounds(now.AddDate(0, 0, 7*offset))
	var firstMatch *model.HolidayPeriod
	for i := 0; i < 6; i++ {
		dateStr := monUTC.AddDate(0, 0, i).Format("2006-01-02")
		p := findActivePeriod(periods, dateStr)
		if p == nil {
			return nil, false
		}
		if firstMatch == nil {
			firstMatch = p
		}
	}
	return firstMatch, true
}

var uaDayNameToISO = map[string]int{
	"Понеділок": 1,
	"Вівторок":  2,
	"Середа":    3,
	"Четвер":    4,
	"П'ятниця":  5,
	"Субота":    6,
	"Неділя":    7,
}

// filterHolidayWeekDays removes days whose calendar date inside the week
// starting at monUTC falls within any configured holiday period. It returns the
// remaining days and the first matching holiday period (if any day was dropped).
func filterHolidayWeekDays(days []weekDayLine, periods []model.HolidayPeriod, monUTC time.Time) ([]weekDayLine, *model.HolidayPeriod) {
	if len(periods) == 0 || len(days) == 0 {
		return days, nil
	}
	var filtered []weekDayLine
	var matched *model.HolidayPeriod
	for _, d := range days {
		iso, ok := uaDayNameToISO[d.DayName]
		if !ok {
			filtered = append(filtered, d)
			continue
		}
		dateStr := monUTC.AddDate(0, 0, iso-1).Format("2006-01-02")
		if p := findActivePeriod(periods, dateStr); p != nil {
			if matched == nil {
				matched = p
			}
			continue
		}
		filtered = append(filtered, d)
	}
	return filtered, matched
}

func formatHolidayDay(date time.Time, groupName, callerName string, period *model.HolidayPeriod, stale bool) string {
	var b strings.Builder
	if callerName != "" {
		fmt.Fprintf(&b, "👤 Розклад: <b>%s</b>\n\n", html.EscapeString(callerName))
	}
	if groupName != "" {
		fmt.Fprintf(&b, "👥 <b>Розклад групи %s</b>\n", html.EscapeString(groupName))
	}
	iso := isoWeekday(date)
	fmt.Fprintf(&b, "📅 Розклад на <b>%s</b> (%s)\n", html.EscapeString(date.Format("02.01")), html.EscapeString(isoDayNamesUA[iso]))
	if stale {
		b.WriteString("⚠️ Розклад міг застаріти — синхронізуй розширення ще раз.\n")
	}
	b.WriteString("\n🏖 <b>Зараз канікули — занять немає!</b>\n")
	if period != nil {
		fmt.Fprintf(&b, "<i>Період: %s</i>\n", html.EscapeString(formatPeriodRange(*period)))
	}
	return b.String()
}

func formatHolidayWeek(groupName, callerName string, period *model.HolidayPeriod, stale bool) string {
	var b strings.Builder
	if callerName != "" {
		fmt.Fprintf(&b, "👤 Розклад: <b>%s</b>\n\n", html.EscapeString(callerName))
	}
	if groupName != "" {
		fmt.Fprintf(&b, "👥 <b>Розклад групи %s</b>\n", html.EscapeString(groupName))
	}
	if stale {
		b.WriteString("⚠️ Розклад міг застаріти — синхронізуй розширення ще раз.\n")
	}
	if b.Len() > 0 {
		b.WriteString("\n")
	}
	b.WriteString("🏖 <b>Зараз канікули — занять немає!</b>\n")
	if period != nil {
		fmt.Fprintf(&b, "<i>Період: %s</i>\n", html.EscapeString(formatPeriodRange(*period)))
	}
	return b.String()
}

func holidayPeriodShortID(id uuid.UUID) string {
	return id.String()[:8]
}

func findHolidayPeriodByShortID(periods []model.HolidayPeriod, shortID string) *model.HolidayPeriod {
	for i := range periods {
		if holidayPeriodShortID(periods[i].ID) == shortID {
			p := periods[i]
			return &p
		}
	}
	return nil
}

func formatGroupHolidaysMenu(groupName string, periods []model.HolidayPeriod, todayStr, notice string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "🏖 <b>Канікули / пауза розкладу</b>\nГрупа: <b>%s</b>\n\n", html.EscapeString(groupName))

	if notice != "" {
		b.WriteString(notice)
		b.WriteString("\n\n")
	}

	if len(periods) == 0 {
		b.WriteString("<i>Періоди паузи не задано — бот працює у звичайному режимі.</i>\n\n" +
			"Коли поточна дата входить у вказаний період, бот не перевіряє розклад групи, не надсилає сповіщення та показує повідомлення про канікули на /today, /tomorrow, /week.")
		return b.String()
	}

	b.WriteString("Активні та заплановані періоди:\n<blockquote>")
	for _, p := range periods {
		line := formatPeriodRange(p)
		if p.ContainsDate(todayStr) {
			line += " (зараз)"
		}
		b.WriteString(html.EscapeString(line))
		b.WriteString("\n")
	}
	b.WriteString("</blockquote>\n")
	b.WriteString("Під час цих дат бот не перевіряє розклад і не надсилає сповіщення в чат.\n\n")
	b.WriteString("Натисни на період нижче, щоб видалити його:")
	return b.String()
}

func groupHolidaysKeyboard(groupID string, periods []model.HolidayPeriod, page int) gotgbot.InlineKeyboardMarkup {
	var rows [][]gotgbot.InlineKeyboardButton

	totalPages := (len(periods) + holidayPeriodsPerPage - 1) / holidayPeriodsPerPage
	if totalPages == 0 {
		totalPages = 1
	}
	if page >= totalPages {
		page = totalPages - 1
	}
	if page < 0 {
		page = 0
	}

	start := page * holidayPeriodsPerPage
	end := start + holidayPeriodsPerPage
	if end > len(periods) {
		end = len(periods)
	}

	for _, p := range periods[start:end] {
		rows = append(rows, []gotgbot.InlineKeyboardButton{
			{
				Text:         "❌ " + formatPeriodRange(p),
				CallbackData: fmt.Sprintf("%shrm:%s:%d:%s", groupCallbackPrefix, groupID, page, holidayPeriodShortID(p.ID)),
			},
		})
	}

	if totalPages > 1 {
		var prevBtn, nextBtn gotgbot.InlineKeyboardButton
		if page == 0 {
			prevBtn = gotgbot.InlineKeyboardButton{Text: "⏹️", CallbackData: groupCallbackPrefix + "hol_noop"}
		} else {
			prevBtn = gotgbot.InlineKeyboardButton{Text: "◀️", CallbackData: fmt.Sprintf("%shol_page:%s:%d", groupCallbackPrefix, groupID, page-1)}
		}
		if page == totalPages-1 {
			nextBtn = gotgbot.InlineKeyboardButton{Text: "⏹️", CallbackData: groupCallbackPrefix + "hol_noop"}
		} else {
			nextBtn = gotgbot.InlineKeyboardButton{Text: "▶️", CallbackData: fmt.Sprintf("%shol_page:%s:%d", groupCallbackPrefix, groupID, page+1)}
		}
		rows = append(rows, []gotgbot.InlineKeyboardButton{prevBtn, nextBtn})
	}

	rows = append(rows, []gotgbot.InlineKeyboardButton{
		{Text: "➕ Додати період", CallbackData: groupCallbackPrefix + "hol_add:" + groupID},
	})
	if len(periods) > 0 {
		rows = append(rows, []gotgbot.InlineKeyboardButton{
			{Text: "🗑 Очистити всі", CallbackData: groupCallbackPrefix + "hol_clear:" + groupID},
		})
	}
	rows = append(rows, []gotgbot.InlineKeyboardButton{
		{Text: "◀️ Назад до налаштувань", CallbackData: groupCallbackPrefix + "view:" + groupID},
	})
	return gotgbot.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func formatGroupHolidayAddPrompt(groupName, errMsg string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "➕ <b>Додавання періоду паузи</b>\nГрупа: <b>%s</b>\n\n", html.EscapeString(groupName))
	if errMsg != "" {
		fmt.Fprintf(&b, "❌ %s\n\n", errMsg)
	}
	b.WriteString("Надішли період або кілька періодів (кожен з нового рядка):\n" +
		"• <code>20.12.2026 - 31.01.2027</code>\n" +
		"• <code>20.12 - 31.01</code>\n" +
		"• <code>01.01.2027</code> (один день)\n\n" +
		"<i>Дати враховуються включно (за київським часом).</i>")
	return b.String()
}

func groupHolidayAddKeyboard(groupID string) gotgbot.InlineKeyboardMarkup {
	return gotgbot.InlineKeyboardMarkup{
		InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
			{{Text: "◀️ Скасувати", CallbackData: groupCallbackPrefix + "holidays:" + groupID}},
		},
	}
}

func formatUserHolidaysMenu(periods []model.HolidayPeriod, todayStr, notice string) string {
	var b strings.Builder
	b.WriteString("<b>Пауза на канікули</b>\n\n")
	if notice != "" {
		b.WriteString(notice)
		b.WriteString("\n\n")
	}
	b.WriteString("<i>Необов'язково: особистий розклад з my.kpi.ua вже не містить занять на канікулах. Ця опція потрібна лише щоб повністю вимкнути сповіщення в особисті на вибрані дати.</i>\n\n")

	if len(periods) == 0 {
		b.WriteString("<i>Періоди не задано.</i>")
		return b.String()
	}

	b.WriteString("<blockquote>")
	for _, p := range periods {
		line := formatPeriodRange(p)
		if p.ContainsDate(todayStr) {
			line += " (зараз)"
		}
		b.WriteString(html.EscapeString(line))
		b.WriteString("\n")
	}
	b.WriteString("</blockquote>\n")
	b.WriteString("Натисни на період нижче, щоб видалити його:")
	return b.String()
}

func userHolidaysKeyboard(periods []model.HolidayPeriod, page int) gotgbot.InlineKeyboardMarkup {
	var rows [][]gotgbot.InlineKeyboardButton

	totalPages := (len(periods) + holidayPeriodsPerPage - 1) / holidayPeriodsPerPage
	if totalPages == 0 {
		totalPages = 1
	}
	if page >= totalPages {
		page = totalPages - 1
	}
	if page < 0 {
		page = 0
	}

	start := page * holidayPeriodsPerPage
	end := start + holidayPeriodsPerPage
	if end > len(periods) {
		end = len(periods)
	}

	for _, p := range periods[start:end] {
		rows = append(rows, []gotgbot.InlineKeyboardButton{
			{
				Text:         "❌ " + formatPeriodRange(p),
				CallbackData: fmt.Sprintf("settings:hrm:%d:%s", page, holidayPeriodShortID(p.ID)),
			},
		})
	}

	if totalPages > 1 {
		var prevBtn, nextBtn gotgbot.InlineKeyboardButton
		if page == 0 {
			prevBtn = gotgbot.InlineKeyboardButton{Text: "⏹️", CallbackData: "settings:hol_noop"}
		} else {
			prevBtn = gotgbot.InlineKeyboardButton{Text: "◀️", CallbackData: fmt.Sprintf("settings:hol_page:%d", page-1)}
		}
		if page == totalPages-1 {
			nextBtn = gotgbot.InlineKeyboardButton{Text: "⏹️", CallbackData: "settings:hol_noop"}
		} else {
			nextBtn = gotgbot.InlineKeyboardButton{Text: "▶️", CallbackData: fmt.Sprintf("settings:hol_page:%d", page+1)}
		}
		rows = append(rows, []gotgbot.InlineKeyboardButton{prevBtn, nextBtn})
	}

	rows = append(rows, []gotgbot.InlineKeyboardButton{
		{Text: "➕ Додати період", CallbackData: "settings:hol_add"},
	})
	if len(periods) > 0 {
		rows = append(rows, []gotgbot.InlineKeyboardButton{
			{Text: "🗑 Очистити всі", CallbackData: "settings:hol_clear"},
		})
	}
	rows = append(rows, []gotgbot.InlineKeyboardButton{
		{Text: "◀️ Назад", CallbackData: "settings:back"},
	})
	return gotgbot.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func formatUserHolidayAddPrompt(errMsg string) string {
	var b strings.Builder
	b.WriteString("<b>Додати період паузи</b>\n\n")
	if errMsg != "" {
		fmt.Fprintf(&b, "❌ %s\n\n", errMsg)
	}
	b.WriteString("Надішли період або кілька періодів (кожен з нового рядка):\n" +
		"• <code>20.12.2026 - 31.01.2027</code>\n" +
		"• <code>20.12 - 31.01</code>\n" +
		"• <code>01.01.2027</code> (один день)")
	return b.String()
}

func userHolidayAddKeyboard() gotgbot.InlineKeyboardMarkup {
	return gotgbot.InlineKeyboardMarkup{
		InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
			{{Text: "◀️ Скасувати", CallbackData: "settings:holidays"}},
		},
	}
}

func (b *Bot) handleGroupHolidayInput(bot *gotgbot.Bot, ctx *ext.Context, prompt *model.GroupPrompt, rawInput string) error {
	reqCtx := context.Background()
	group, err := b.db.GetBotGroupByID(reqCtx, *prompt.GroupID)
	if err != nil {
		_ = b.db.ClearGroupPrompt(reqCtx, ctx.EffectiveUser.Id)
		return nil
	}
	groupIDStr := group.ID.String()

	now := nowKyiv()
	parsed, pErr := parseHolidayPeriods(rawInput, now)
	if pErr != nil {
		text := formatGroupHolidayAddPrompt(group.AcademicGroupName, pErr.Error())
		kb := groupHolidayAddKeyboard(groupIDStr)
		_, _, _ = bot.EditMessageText(&gotgbot.EditMessageTextOpts{
			ChatId:             ctx.EffectiveChat.Id,
			MessageId:          prompt.PromptMessageID,
			Text:               text,
			ParseMode:          "HTML",
			ReplyMarkup:        kb,
			LinkPreviewOptions: &gotgbot.LinkPreviewOptions{IsDisabled: true},
		})
		return nil
	}

	existing, err := b.db.GetGroupHolidayPeriods(reqCtx, group.ID)
	if err != nil {
		slog.Error("getting group holiday periods", "error", err, "group_id", group.ID)
		return nil
	}
	if len(existing)+len(parsed) > maxHolidayPeriods {
		errMsg := fmt.Sprintf("Можна додати не більше %d періодів (зараз задано: %d).", maxHolidayPeriods, len(existing))
		text := formatGroupHolidayAddPrompt(group.AcademicGroupName, errMsg)
		kb := groupHolidayAddKeyboard(groupIDStr)
		_, _, _ = bot.EditMessageText(&gotgbot.EditMessageTextOpts{
			ChatId:             ctx.EffectiveChat.Id,
			MessageId:          prompt.PromptMessageID,
			Text:               text,
			ParseMode:          "HTML",
			ReplyMarkup:        kb,
			LinkPreviewOptions: &gotgbot.LinkPreviewOptions{IsDisabled: true},
		})
		return nil
	}

	added, err := b.db.AddGroupHolidayPeriods(reqCtx, group.ID, parsed)
	if err != nil {
		slog.Error("adding group holiday periods", "error", err, "group_id", group.ID)
		return nil
	}
	_ = b.db.ClearGroupPrompt(reqCtx, ctx.EffectiveUser.Id)

	var notice string
	if added > 0 {
		notice = fmt.Sprintf("✅ Додано періодів: %d.", added)
	} else {
		notice = "ℹ️ Вказані періоди вже є у списку."
	}

	periods, _ := b.db.GetGroupHolidayPeriods(reqCtx, group.ID)
	text := formatGroupHolidaysMenu(group.AcademicGroupName, periods, now.Format("2006-01-02"), notice)
	kb := groupHolidaysKeyboard(groupIDStr, periods, 0)
	_, _, _ = bot.EditMessageText(&gotgbot.EditMessageTextOpts{
		ChatId:             ctx.EffectiveChat.Id,
		MessageId:          prompt.PromptMessageID,
		Text:               text,
		ParseMode:          "HTML",
		ReplyMarkup:        kb,
		LinkPreviewOptions: &gotgbot.LinkPreviewOptions{IsDisabled: true},
	})
	return nil
}

func (b *Bot) handleUserHolidayInput(bot *gotgbot.Bot, ctx *ext.Context, prompt *model.GroupPrompt, rawInput string) error {
	reqCtx := context.Background()
	user, err := b.upsertUser(reqCtx, ctx.EffectiveUser.Id)
	if err != nil {
		_ = b.db.ClearGroupPrompt(reqCtx, ctx.EffectiveUser.Id)
		return nil
	}

	now := nowKyiv()
	parsed, pErr := parseHolidayPeriods(rawInput, now)
	if pErr != nil {
		text := formatUserHolidayAddPrompt(pErr.Error())
		kb := userHolidayAddKeyboard()
		_, _, _ = bot.EditMessageText(&gotgbot.EditMessageTextOpts{
			ChatId:             ctx.EffectiveChat.Id,
			MessageId:          prompt.PromptMessageID,
			Text:               text,
			ParseMode:          "HTML",
			ReplyMarkup:        kb,
			LinkPreviewOptions: &gotgbot.LinkPreviewOptions{IsDisabled: true},
		})
		return nil
	}

	existing, err := b.db.GetUserHolidayPeriods(reqCtx, user.ID)
	if err != nil {
		slog.Error("getting user holiday periods", "error", err, "user_id", user.ID)
		return nil
	}
	if len(existing)+len(parsed) > maxHolidayPeriods {
		errMsg := fmt.Sprintf("Можна додати не більше %d періодів (зараз задано: %d).", maxHolidayPeriods, len(existing))
		text := formatUserHolidayAddPrompt(errMsg)
		kb := userHolidayAddKeyboard()
		_, _, _ = bot.EditMessageText(&gotgbot.EditMessageTextOpts{
			ChatId:             ctx.EffectiveChat.Id,
			MessageId:          prompt.PromptMessageID,
			Text:               text,
			ParseMode:          "HTML",
			ReplyMarkup:        kb,
			LinkPreviewOptions: &gotgbot.LinkPreviewOptions{IsDisabled: true},
		})
		return nil
	}

	added, err := b.db.AddUserHolidayPeriods(reqCtx, user.ID, parsed)
	if err != nil {
		slog.Error("adding user holiday periods", "error", err, "user_id", user.ID)
		return nil
	}
	_ = b.db.ClearGroupPrompt(reqCtx, ctx.EffectiveUser.Id)

	var notice string
	if added > 0 {
		notice = fmt.Sprintf("✅ Додано періодів: %d.", added)
	} else {
		notice = "ℹ️ Вказані періоди вже є у списку."
	}

	periods, _ := b.db.GetUserHolidayPeriods(reqCtx, user.ID)
	text := formatUserHolidaysMenu(periods, now.Format("2006-01-02"), notice)
	kb := userHolidaysKeyboard(periods, 0)
	_, _, _ = bot.EditMessageText(&gotgbot.EditMessageTextOpts{
		ChatId:             ctx.EffectiveChat.Id,
		MessageId:          prompt.PromptMessageID,
		Text:               text,
		ParseMode:          "HTML",
		ReplyMarkup:        kb,
		LinkPreviewOptions: &gotgbot.LinkPreviewOptions{IsDisabled: true},
	})
	return nil
}
