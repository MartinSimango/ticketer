-- +goose Up

-- How much work a ticket is, for choosing who or what does it.
ALTER TABLE tickets ADD COLUMN effort TEXT NOT NULL DEFAULT 'none' CHECK (effort IN ('none', 'low', 'medium', 'high'));

-- +goose Down
ALTER TABLE tickets DROP COLUMN effort;
