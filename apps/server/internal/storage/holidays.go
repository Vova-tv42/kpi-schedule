package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"kpi-schedule-bot/server/internal/model"
)

func scanHolidayPeriod(row interface{ Scan(...any) error }) (model.HolidayPeriod, error) {
	var p model.HolidayPeriod
	var idStr string
	if err := row.Scan(&idStr, &p.StartDate, &p.EndDate, &p.CreatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return model.HolidayPeriod{}, ErrNotFound
		}
		return model.HolidayPeriod{}, fmt.Errorf("scanning holiday period: %w", err)
	}
	parsedID, err := uuid.Parse(idStr)
	if err != nil {
		return model.HolidayPeriod{}, fmt.Errorf("parsing holiday period uuid: %w", err)
	}
	p.ID = parsedID
	return p, nil
}

// GetGroupHolidayPeriods returns all holiday periods configured for a bot group,
// ordered chronologically by start_date then end_date.
func (db *DB) GetGroupHolidayPeriods(ctx context.Context, groupID uuid.UUID) ([]model.HolidayPeriod, error) {
	rows, err := db.SQL.QueryContext(ctx, `
		SELECT id, start_date, end_date, created_at
		FROM bot_group_holiday_periods
		WHERE group_id = ?
		ORDER BY start_date ASC, end_date ASC
	`, groupID.String())
	if err != nil {
		return nil, fmt.Errorf("querying group holiday periods: %w", err)
	}
	defer rows.Close()

	var out []model.HolidayPeriod
	for rows.Next() {
		p, err := scanHolidayPeriod(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// AddGroupHolidayPeriods inserts one or more holiday periods for a group,
// ignoring exact duplicate (start_date, end_date) ranges. Returns the count of
// newly inserted rows.
func (db *DB) AddGroupHolidayPeriods(ctx context.Context, groupID uuid.UUID, periods []model.HolidayPeriod) (int, error) {
	if len(periods) == 0 {
		return 0, nil
	}
	tx, err := db.SQL.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("beginning add group holiday periods tx: %w", err)
	}
	defer tx.Rollback()

	now := time.Now().UTC()
	added := 0
	for _, p := range periods {
		id := p.ID
		if id == uuid.Nil {
			id = uuid.New()
		}
		res, err := tx.ExecContext(ctx, `
			INSERT INTO bot_group_holiday_periods (id, group_id, start_date, end_date, created_at)
			VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (group_id, start_date, end_date) DO NOTHING
		`, id.String(), groupID.String(), p.StartDate, p.EndDate, now)
		if err != nil {
			return 0, fmt.Errorf("inserting group holiday period: %w", err)
		}
		n, _ := res.RowsAffected()
		if n > 0 {
			added++
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("committing add group holiday periods tx: %w", err)
	}
	return added, nil
}

// DeleteGroupHolidayPeriod removes a single holiday period belonging to groupID.
func (db *DB) DeleteGroupHolidayPeriod(ctx context.Context, groupID, periodID uuid.UUID) error {
	_, err := db.SQL.ExecContext(ctx, `
		DELETE FROM bot_group_holiday_periods
		WHERE group_id = ? AND id = ?
	`, groupID.String(), periodID.String())
	if err != nil {
		return fmt.Errorf("deleting group holiday period: %w", err)
	}
	return nil
}

// ClearGroupHolidayPeriods removes all holiday periods configured for a group.
func (db *DB) ClearGroupHolidayPeriods(ctx context.Context, groupID uuid.UUID) error {
	_, err := db.SQL.ExecContext(ctx, `
		DELETE FROM bot_group_holiday_periods
		WHERE group_id = ?
	`, groupID.String())
	if err != nil {
		return fmt.Errorf("clearing group holiday periods: %w", err)
	}
	return nil
}

// FindActiveGroupHolidayPeriod returns the earliest holiday period covering
// dateStr (YYYY-MM-DD, inclusive) for groupID, or (nil, nil) if none matches.
func (db *DB) FindActiveGroupHolidayPeriod(ctx context.Context, groupID uuid.UUID, dateStr string) (*model.HolidayPeriod, error) {
	row := db.SQL.QueryRowContext(ctx, `
		SELECT id, start_date, end_date, created_at
		FROM bot_group_holiday_periods
		WHERE group_id = ? AND ? BETWEEN start_date AND end_date
		ORDER BY start_date ASC, end_date ASC
		LIMIT 1
	`, groupID.String(), dateStr)
	p, err := scanHolidayPeriod(row)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &p, nil
}

// GetUserHolidayPeriods returns all holiday periods configured for a user,
// ordered chronologically by start_date then end_date.
func (db *DB) GetUserHolidayPeriods(ctx context.Context, userID uuid.UUID) ([]model.HolidayPeriod, error) {
	rows, err := db.SQL.QueryContext(ctx, `
		SELECT id, start_date, end_date, created_at
		FROM user_holiday_periods
		WHERE user_id = ?
		ORDER BY start_date ASC, end_date ASC
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("querying user holiday periods: %w", err)
	}
	defer rows.Close()

	var out []model.HolidayPeriod
	for rows.Next() {
		p, err := scanHolidayPeriod(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// AddUserHolidayPeriods inserts one or more holiday periods for a user,
// ignoring exact duplicate (start_date, end_date) ranges. Returns the count of
// newly inserted rows.
func (db *DB) AddUserHolidayPeriods(ctx context.Context, userID uuid.UUID, periods []model.HolidayPeriod) (int, error) {
	if len(periods) == 0 {
		return 0, nil
	}
	tx, err := db.SQL.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("beginning add user holiday periods tx: %w", err)
	}
	defer tx.Rollback()

	now := time.Now().UTC()
	added := 0
	for _, p := range periods {
		id := p.ID
		if id == uuid.Nil {
			id = uuid.New()
		}
		res, err := tx.ExecContext(ctx, `
			INSERT INTO user_holiday_periods (id, user_id, start_date, end_date, created_at)
			VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (user_id, start_date, end_date) DO NOTHING
		`, id.String(), userID, p.StartDate, p.EndDate, now)
		if err != nil {
			return 0, fmt.Errorf("inserting user holiday period: %w", err)
		}
		n, _ := res.RowsAffected()
		if n > 0 {
			added++
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("committing add user holiday periods tx: %w", err)
	}
	return added, nil
}

// DeleteUserHolidayPeriod removes a single holiday period belonging to userID.
func (db *DB) DeleteUserHolidayPeriod(ctx context.Context, userID, periodID uuid.UUID) error {
	_, err := db.SQL.ExecContext(ctx, `
		DELETE FROM user_holiday_periods
		WHERE user_id = ? AND id = ?
	`, userID, periodID.String())
	if err != nil {
		return fmt.Errorf("deleting user holiday period: %w", err)
	}
	return nil
}

// ClearUserHolidayPeriods removes all holiday periods configured for a user.
func (db *DB) ClearUserHolidayPeriods(ctx context.Context, userID uuid.UUID) error {
	_, err := db.SQL.ExecContext(ctx, `
		DELETE FROM user_holiday_periods
		WHERE user_id = ?
	`, userID)
	if err != nil {
		return fmt.Errorf("clearing user holiday periods: %w", err)
	}
	return nil
}

// FindActiveUserHolidayPeriod returns the earliest holiday period covering
// dateStr (YYYY-MM-DD, inclusive) for userID, or (nil, nil) if none matches.
func (db *DB) FindActiveUserHolidayPeriod(ctx context.Context, userID uuid.UUID, dateStr string) (*model.HolidayPeriod, error) {
	row := db.SQL.QueryRowContext(ctx, `
		SELECT id, start_date, end_date, created_at
		FROM user_holiday_periods
		WHERE user_id = ? AND ? BETWEEN start_date AND end_date
		ORDER BY start_date ASC, end_date ASC
		LIMIT 1
	`, userID, dateStr)
	p, err := scanHolidayPeriod(row)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &p, nil
}
