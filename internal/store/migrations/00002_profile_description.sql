-- Signalbox M1 slice 5a: profiles get a free-text description for the admin API.

-- +goose Up
ALTER TABLE profiles ADD COLUMN description TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE profiles DROP COLUMN description;
