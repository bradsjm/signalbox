-- Signalbox: the capability cache keeps the upstream server instructions, so the gateway can pass them to clients.

-- +goose Up
ALTER TABLE server_capabilities ADD COLUMN instructions TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE server_capabilities DROP COLUMN instructions;
