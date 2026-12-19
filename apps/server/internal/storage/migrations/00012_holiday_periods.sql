-- +goose Up
CREATE TABLE bot_group_holiday_periods (
    id         TEXT PRIMARY KEY,
    group_id   TEXT NOT NULL REFERENCES bot_groups(id) ON DELETE CASCADE,
    start_date TEXT NOT NULL,
    end_date   TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL,
    CHECK (start_date <= end_date),
    UNIQUE (group_id, start_date, end_date)
);

CREATE INDEX idx_bot_group_holiday_periods_group
    ON bot_group_holiday_periods (group_id, start_date, end_date);

CREATE TABLE user_holiday_periods (
    id         TEXT PRIMARY KEY,
    user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    start_date TEXT NOT NULL,
    end_date   TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL,
    CHECK (start_date <= end_date),
    UNIQUE (user_id, start_date, end_date)
);

CREATE INDEX idx_user_holiday_periods_user
    ON user_holiday_periods (user_id, start_date, end_date);

-- +goose Down
DROP TABLE IF EXISTS user_holiday_periods;
DROP TABLE IF EXISTS bot_group_holiday_periods;
