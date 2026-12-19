package storage

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/pressly/goose/v3"

	"kpi-schedule-bot/server/internal/model"
)

func TestHolidayPeriodsMigrationRoundTrip(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "holidays_mig.db")
	if err := Migrate(dbPath); err != nil {
		t.Fatalf("migrating db: %v", err)
	}

	goose.SetBaseFS(migrationsFS)
	if err := goose.SetDialect("sqlite3"); err != nil {
		t.Fatalf("setting dialect: %v", err)
	}
	sqlDB, err := goose.OpenDBWithDriver("sqlite3", dsn(dbPath))
	if err != nil {
		t.Fatalf("opening db for goose: %v", err)
	}
	defer sqlDB.Close()

	if err := goose.DownTo(sqlDB, "migrations", 11); err != nil {
		t.Fatalf("rolling back to 00011: %v", err)
	}
	if err := goose.Up(sqlDB, "migrations"); err != nil {
		t.Fatalf("re-applying 00012: %v", err)
	}
}

func TestGroupHolidayPeriodsCRUDAndFiltering(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "holidays_group.db")
	if err := Migrate(dbPath); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	db, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	chat1 := int64(-100111)
	chat2 := int64(-100222)
	g1, err := db.CreateBotGroup(ctx, 1, 100, "ІП-21", "ФІОТ", &chat1, "Group 1")
	if err != nil {
		t.Fatalf("create g1: %v", err)
	}
	g2, err := db.CreateBotGroup(ctx, 2, 200, "ІП-22", "ФІОТ", &chat2, "Group 2")
	if err != nil {
		t.Fatalf("create g2: %v", err)
	}

	added, err := db.AddGroupHolidayPeriods(ctx, g1.ID, []model.HolidayPeriod{
		{StartDate: "2027-07-01", EndDate: "2027-08-31"},
		{StartDate: "2026-12-20", EndDate: "2027-01-31"},
		{StartDate: "2026-12-20", EndDate: "2027-01-31"}, // duplicate ignored
	})
	if err != nil {
		t.Fatalf("add group holidays: %v", err)
	}
	if added != 2 {
		t.Fatalf("expected 2 added periods, got %d", added)
	}

	list, err := db.GetGroupHolidayPeriods(ctx, g1.ID)
	if err != nil {
		t.Fatalf("get group holidays: %v", err)
	}
	if len(list) != 2 || list[0].StartDate != "2026-12-20" || list[1].StartDate != "2027-07-01" {
		t.Fatalf("unexpected sorted group holidays: %+v", list)
	}

	// Inclusive boundary checks
	for _, tc := range []struct {
		date   string
		active bool
	}{
		{"2026-12-19", false},
		{"2026-12-20", true},
		{"2027-01-05", true},
		{"2027-01-31", true},
		{"2027-02-01", false},
	} {
		p, err := db.FindActiveGroupHolidayPeriod(ctx, g1.ID, tc.date)
		if err != nil {
			t.Fatalf("find active %s: %v", tc.date, err)
		}
		if (p != nil) != tc.active {
			t.Errorf("date %s: expected active=%v, got %+v", tc.date, tc.active, p)
		}
	}

	// Notification filter: g1 paused on 2026-12-25, g2 active
	groups, err := db.GetActiveBotGroupsWithNotificationsOnDate(ctx, "2026-12-25")
	if err != nil {
		t.Fatalf("query groups on date: %v", err)
	}
	if len(groups) != 1 || groups[0].ID != g2.ID {
		t.Fatalf("expected only g2 on 2026-12-25, got %+v", groups)
	}

	// Outside holiday: both active
	groups, err = db.GetActiveBotGroupsWithNotificationsOnDate(ctx, "2027-02-01")
	if err != nil {
		t.Fatalf("query groups outside holiday: %v", err)
	}
	if len(groups) != 2 {
		t.Fatalf("expected 2 groups on 2027-02-01, got %d", len(groups))
	}

	// Delete single
	if err := db.DeleteGroupHolidayPeriod(ctx, g1.ID, list[0].ID); err != nil {
		t.Fatalf("delete period: %v", err)
	}
	list, _ = db.GetGroupHolidayPeriods(ctx, g1.ID)
	if len(list) != 1 || list[0].StartDate != "2027-07-01" {
		t.Fatalf("expected only summer period left, got %+v", list)
	}

	// Clear all
	if err := db.ClearGroupHolidayPeriods(ctx, g1.ID); err != nil {
		t.Fatalf("clear periods: %v", err)
	}
	list, _ = db.GetGroupHolidayPeriods(ctx, g1.ID)
	if len(list) != 0 {
		t.Fatalf("expected 0 periods after clear, got %d", len(list))
	}

	// DeleteBotGroup cascades
	_, _ = db.AddGroupHolidayPeriods(ctx, g2.ID, []model.HolidayPeriod{{StartDate: "2026-12-20", EndDate: "2027-01-10"}})
	if err := db.DeleteBotGroup(ctx, g2.ID); err != nil {
		t.Fatalf("delete group g2: %v", err)
	}
	var count int
	if err := db.SQL.QueryRowContext(ctx, `SELECT COUNT(*) FROM bot_group_holiday_periods WHERE group_id = ?`, g2.ID.String()).Scan(&count); err != nil {
		t.Fatalf("count remaining: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected 0 remaining holiday periods after group delete, got %d", count)
	}
}

func TestUserHolidayPeriodsCRUDAndFiltering(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "holidays_user.db")
	if err := Migrate(dbPath); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	db, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	u1, err := db.UpsertUser(ctx, 111, nil, nil)
	if err != nil {
		t.Fatalf("upsert u1: %v", err)
	}
	u2, err := db.UpsertUser(ctx, 222, nil, nil)
	if err != nil {
		t.Fatalf("upsert u2: %v", err)
	}

	added, err := db.AddUserHolidayPeriods(ctx, u1.ID, []model.HolidayPeriod{
		{StartDate: "2026-12-20", EndDate: "2027-01-15"},
		{StartDate: "2026-12-20", EndDate: "2027-01-15"},
	})
	if err != nil {
		t.Fatalf("add user holidays: %v", err)
	}
	if added != 1 {
		t.Fatalf("expected 1 added user period, got %d", added)
	}

	// Active on 2026-12-20, inactive on 2027-01-16
	if p, err := db.FindActiveUserHolidayPeriod(ctx, u1.ID, "2026-12-20"); err != nil || p == nil {
		t.Fatalf("expected active user period on 2026-12-20, got %+v, err=%v", p, err)
	}
	if p, err := db.FindActiveUserHolidayPeriod(ctx, u1.ID, "2027-01-16"); err != nil || p != nil {
		t.Fatalf("expected nil user period on 2027-01-16, got %+v, err=%v", p, err)
	}

	// Notification filter
	users, err := db.GetUsersWithNotificationsOnDate(ctx, "2026-12-25")
	if err != nil {
		t.Fatalf("query users on holiday: %v", err)
	}
	if len(users) != 1 || users[0].ID != u2.ID {
		t.Fatalf("expected only u2 on 2026-12-25, got %+v", users)
	}
	users, err = db.GetUsersWithNotificationsOnDate(ctx, "2027-01-16")
	if err != nil {
		t.Fatalf("query users after holiday: %v", err)
	}
	if len(users) != 2 {
		t.Fatalf("expected 2 users on 2027-01-16, got %d", len(users))
	}

	// Delete single and clear
	list, _ := db.GetUserHolidayPeriods(ctx, u1.ID)
	if err := db.DeleteUserHolidayPeriod(ctx, u1.ID, list[0].ID); err != nil {
		t.Fatalf("delete user period: %v", err)
	}
	if list, _ := db.GetUserHolidayPeriods(ctx, u1.ID); len(list) != 0 {
		t.Fatalf("expected empty user periods, got %+v", list)
	}

	// Cascade on DeleteUser
	_, _ = db.AddUserHolidayPeriods(ctx, u2.ID, []model.HolidayPeriod{{StartDate: "2026-12-20", EndDate: "2027-01-10"}})
	if err := db.ClearUserHolidayPeriods(ctx, u2.ID); err != nil {
		t.Fatalf("clear user periods: %v", err)
	}
	_, _ = db.AddUserHolidayPeriods(ctx, u2.ID, []model.HolidayPeriod{{StartDate: "2026-12-20", EndDate: "2027-01-10"}})
	if err := db.DeleteUser(ctx, u2.ID); err != nil {
		t.Fatalf("delete user u2: %v", err)
	}
	var count int
	if err := db.SQL.QueryRowContext(ctx, `SELECT COUNT(*) FROM user_holiday_periods WHERE user_id = ?`, u2.ID).Scan(&count); err != nil {
		t.Fatalf("count remaining user holidays: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected 0 remaining user holiday periods after delete, got %d", count)
	}
}
