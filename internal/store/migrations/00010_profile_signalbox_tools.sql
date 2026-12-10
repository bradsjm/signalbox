-- Signalbox M2: each profile has a Signalbox tools level that selects the built-in gateway tools of its clients (TDS 5.11).

-- +goose Up
ALTER TABLE profiles ADD COLUMN signalbox_tools TEXT NOT NULL DEFAULT 'off'
    CHECK (signalbox_tools IN ('off', 'read', 'operate', 'manage'));

-- +goose Down
ALTER TABLE profiles DROP COLUMN signalbox_tools;
