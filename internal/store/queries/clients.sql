-- Minimal client rows for the policy token cache.

-- name: ListClients :many
SELECT id, name, description, profile_id, token_hash, token_prefix, last_seen_at, revoked_at, created_at, updated_at
FROM clients ORDER BY name;

-- name: GetClientByTokenHash :one
SELECT id, name, description, profile_id, token_hash, token_prefix, last_seen_at, revoked_at, created_at, updated_at
FROM clients WHERE token_hash = ?;

-- name: CreateClient :exec
INSERT INTO clients (id, name, description, profile_id, token_hash, token_prefix, last_seen_at, revoked_at, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, NULL, NULL, ?, ?);
