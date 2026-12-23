-- Signalbox: clients keep pinned upstream tool names as a canonical JSON array.
-- Existing clients start with no pinned tools.

-- +goose Up
ALTER TABLE clients ADD COLUMN pinned_tools TEXT NOT NULL DEFAULT '[]';

-- +goose Down
ALTER TABLE clients DROP COLUMN pinned_tools;
