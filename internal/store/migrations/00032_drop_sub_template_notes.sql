-- +goose Up
ALTER TABLE sub_templates DROP COLUMN notes;

-- +goose Down
ALTER TABLE sub_templates ADD COLUMN notes TEXT NOT NULL DEFAULT '';
