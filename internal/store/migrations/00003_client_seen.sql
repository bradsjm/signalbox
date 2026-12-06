-- Signalbox M1 slice 7a: clients keep their last seen agent label and era, so presence and labels survive a restart.

-- +goose Up
ALTER TABLE clients ADD COLUMN agent_name TEXT NOT NULL DEFAULT '';
ALTER TABLE clients ADD COLUMN agent_version TEXT NOT NULL DEFAULT '';
ALTER TABLE clients ADD COLUMN era TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE clients DROP COLUMN era;
ALTER TABLE clients DROP COLUMN agent_version;
ALTER TABLE clients DROP COLUMN agent_name;
