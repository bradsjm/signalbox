-- Signalbox M2: tool alias, description override, and parameter presets (TDS 5.5.3).

-- +goose Up
ALTER TABLE tool_settings ADD COLUMN alias TEXT NOT NULL DEFAULT '';
ALTER TABLE tool_settings ADD COLUMN description TEXT NOT NULL DEFAULT '';
ALTER TABLE tool_settings ADD COLUMN description_mode TEXT NOT NULL DEFAULT 'none'
    CHECK (description_mode IN ('none', 'append', 'replace'));

CREATE TABLE tool_presets (
    id TEXT PRIMARY KEY,
    server_id TEXT NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    tool_name TEXT NOT NULL,
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    arguments TEXT NOT NULL DEFAULT '{}',
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    UNIQUE (server_id, name)
);

-- +goose Down
DROP TABLE tool_presets;
ALTER TABLE tool_settings DROP COLUMN description_mode;
ALTER TABLE tool_settings DROP COLUMN description;
ALTER TABLE tool_settings DROP COLUMN alias;
