-- Upstream OAuth state queries. Ciphertext and nonces are opaque blobs; encryption happens in Go.

-- name: UpsertServerOAuth :exec
INSERT INTO server_oauth (server_id, ciphertext, nonce, updated_at)
VALUES (?, ?, ?, ?)
ON CONFLICT (server_id) DO UPDATE SET
    ciphertext = excluded.ciphertext,
    nonce = excluded.nonce,
    updated_at = excluded.updated_at;

-- name: GetServerOAuth :one
SELECT server_id, ciphertext, nonce, updated_at FROM server_oauth WHERE server_id = ?;

-- name: DeleteServerOAuth :exec
DELETE FROM server_oauth WHERE server_id = ?;

-- name: ListServerOAuthTimes :many
SELECT server_id, updated_at FROM server_oauth;
