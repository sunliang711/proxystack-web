-- +goose Up
ALTER TABLE user_daily_usage ADD COLUMN extra_bytes INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE user_daily_usage DROP COLUMN extra_bytes;
