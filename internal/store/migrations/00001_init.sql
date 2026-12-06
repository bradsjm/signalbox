-- Signalbox M1 slice 1 schema.
-- Timestamps are INTEGER Unix milliseconds. IDs are TEXT ULIDs.

-- +goose Up

CREATE TABLE servers (
    id TEXT PRIMARY KEY,
    slug TEXT NOT NULL UNIQUE,
    display_name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    icon TEXT NOT NULL DEFAULT '',
    kind TEXT NOT NULL,
    enabled INTEGER NOT NULL DEFAULT 1,
    spec TEXT NOT NULL DEFAULT '{}',
    revision INTEGER NOT NULL DEFAULT 1,
    call_timeout_ms INTEGER NOT NULL DEFAULT 120000,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE TABLE server_capabilities (
    server_id TEXT PRIMARY KEY REFERENCES servers (id) ON DELETE CASCADE,
    tools TEXT NOT NULL DEFAULT '[]',
    prompts TEXT NOT NULL DEFAULT '[]',
    resources TEXT NOT NULL DEFAULT '[]',
    templates TEXT NOT NULL DEFAULT '[]',
    hash TEXT NOT NULL DEFAULT '',
    era TEXT NOT NULL DEFAULT '',
    protocol_version TEXT NOT NULL DEFAULT '',
    server_info TEXT NOT NULL DEFAULT '{}',
    fetched_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE tool_settings (
    server_id TEXT NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    tool_name TEXT NOT NULL,
    enabled INTEGER NOT NULL DEFAULT 1,
    PRIMARY KEY (server_id, tool_name)
);

CREATE TABLE profiles (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    built_in INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE TABLE profile_rules (
    id TEXT PRIMARY KEY,
    profile_id TEXT NOT NULL REFERENCES profiles (id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('all', 'server', 'tool')),
    server_id TEXT REFERENCES servers (id) ON DELETE CASCADE,
    tool_name TEXT
);

CREATE TABLE clients (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    profile_id TEXT NOT NULL REFERENCES profiles (id) ON DELETE RESTRICT,
    token_hash BLOB,
    token_prefix TEXT NOT NULL DEFAULT '',
    last_seen_at INTEGER,
    revoked_at INTEGER,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE TABLE secrets (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    ciphertext BLOB NOT NULL,
    nonce BLOB NOT NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE TABLE settings (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

CREATE TABLE admin_users (
    id TEXT PRIMARY KEY,
    password_hash BLOB NOT NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE TABLE admin_sessions (
    id TEXT PRIMARY KEY,
    admin_user_id TEXT NOT NULL REFERENCES admin_users (id) ON DELETE CASCADE,
    created_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL,
    revoked_at INTEGER
);

CREATE TABLE activity_events (
    id TEXT PRIMARY KEY,
    ts INTEGER NOT NULL,
    actor TEXT NOT NULL,
    type TEXT NOT NULL,
    subject_type TEXT NOT NULL DEFAULT '',
    subject_id TEXT NOT NULL DEFAULT '',
    summary TEXT NOT NULL DEFAULT '',
    details TEXT NOT NULL DEFAULT '{}'
);
CREATE INDEX activity_events_ts_idx ON activity_events (ts);

CREATE TABLE call_records (
    id TEXT PRIMARY KEY,
    started_at INTEGER NOT NULL,
    duration_ms INTEGER NOT NULL DEFAULT 0,
    client_id TEXT NOT NULL DEFAULT '',
    agent_name TEXT NOT NULL DEFAULT '',
    agent_version TEXT NOT NULL DEFAULT '',
    era TEXT NOT NULL DEFAULT '',
    server_id TEXT NOT NULL DEFAULT '',
    kind TEXT NOT NULL DEFAULT '',
    name TEXT NOT NULL DEFAULT '',
    outcome TEXT NOT NULL DEFAULT '',
    error TEXT NOT NULL DEFAULT ''
);
CREATE INDEX call_records_started_at_idx ON call_records (started_at);
CREATE INDEX call_records_client_started_idx ON call_records (client_id, started_at);
CREATE INDEX call_records_server_started_idx ON call_records (server_id, started_at);

-- Seed rows: built-in Default profile with an all-servers rule,
-- and the built-in Anonymous client on that profile.
INSERT INTO profiles (id, name, built_in, created_at, updated_at)
VALUES ('default', 'Default', 1, 0, 0);

INSERT INTO profile_rules (id, profile_id, kind, server_id, tool_name)
VALUES ('default-all', 'default', 'all', NULL, NULL);

INSERT INTO clients (id, name, description, profile_id, token_hash, token_prefix, last_seen_at, revoked_at, created_at, updated_at)
VALUES ('anonymous', 'Anonymous', '', 'default', NULL, '', NULL, NULL, 0, 0);

-- +goose Down
DROP TABLE call_records;
DROP TABLE activity_events;
DROP TABLE admin_sessions;
DROP TABLE admin_users;
DROP TABLE secrets;
DROP TABLE settings;
DROP TABLE clients;
DROP TABLE profile_rules;
DROP TABLE profiles;
DROP TABLE tool_settings;
DROP TABLE server_capabilities;
DROP TABLE servers;
