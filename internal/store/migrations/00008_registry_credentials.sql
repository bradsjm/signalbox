-- Signalbox M2: registry credentials let the gateway pull images from private registries.

-- +goose Up
CREATE TABLE registry_credentials (
    id         TEXT PRIMARY KEY,
    registry   TEXT NOT NULL UNIQUE,
    username   TEXT NOT NULL,
    secret_id  TEXT NOT NULL REFERENCES secrets(id) ON DELETE RESTRICT,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

-- +goose Down
DROP TABLE registry_credentials;
