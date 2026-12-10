-- Signalbox M2: clients keep the last seen source IP and MCP protocol version, so the client page shows them after a restart.

-- +goose Up
ALTER TABLE clients ADD COLUMN source_ip TEXT NOT NULL DEFAULT '';
ALTER TABLE clients ADD COLUMN protocol_version TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE clients DROP COLUMN protocol_version;
ALTER TABLE clients DROP COLUMN source_ip;
