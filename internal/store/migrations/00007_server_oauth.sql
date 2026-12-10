-- Signalbox: each remote server with OAuth keeps its client registration and token, encrypted with the master key.

-- +goose Up
CREATE TABLE server_oauth (
    server_id TEXT PRIMARY KEY REFERENCES servers(id) ON DELETE CASCADE,
    ciphertext BLOB NOT NULL,
    nonce BLOB NOT NULL,
    updated_at INTEGER NOT NULL
);

-- +goose Down
DROP TABLE server_oauth;
