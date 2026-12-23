-- Client rows for the policy token cache and the admin API.

-- name: ListClients :many
SELECT id, name, description, profile_id, token_hash, token_prefix, last_seen_at, revoked_at, created_at, updated_at, agent_name, agent_version, era, source_ip, protocol_version, exposure, pinned_tools
FROM clients ORDER BY name;

-- name: ListSeenClients :many
SELECT id, name, description, profile_id, token_hash, token_prefix, last_seen_at, revoked_at, created_at, updated_at, agent_name, agent_version, era, source_ip, protocol_version, exposure, pinned_tools
FROM clients WHERE last_seen_at IS NOT NULL ORDER BY id;

-- name: GetClientByID :one
SELECT id, name, description, profile_id, token_hash, token_prefix, last_seen_at, revoked_at, created_at, updated_at, agent_name, agent_version, era, source_ip, protocol_version, exposure, pinned_tools
FROM clients WHERE id = ?;

-- name: GetClientByTokenHash :one
SELECT id, name, description, profile_id, token_hash, token_prefix, last_seen_at, revoked_at, created_at, updated_at, agent_name, agent_version, era, source_ip, protocol_version, exposure, pinned_tools
FROM clients WHERE token_hash = ?;

-- name: CountClientsByName :one
SELECT COUNT(*) FROM clients WHERE name = ?;

-- name: CreateClient :exec
INSERT INTO clients (id, name, description, profile_id, token_hash, token_prefix, last_seen_at, revoked_at, created_at, updated_at, exposure, pinned_tools)
VALUES (?, ?, ?, ?, ?, ?, NULL, NULL, ?, ?, ?, ?);

-- name: UpdateClient :execrows
UPDATE clients SET name = ?, description = ?, profile_id = ?, exposure = ?, pinned_tools = ?, updated_at = ? WHERE id = ?;

-- name: UpdateClientToken :execrows
UPDATE clients SET token_hash = ?, token_prefix = ?, updated_at = ? WHERE id = ?;

-- name: UpdateClientSeen :exec
UPDATE clients SET last_seen_at = ?, agent_name = ?, agent_version = ?, era = ?, source_ip = ?, protocol_version = ? WHERE id = ?;

-- name: DeleteClient :execrows
DELETE FROM clients WHERE id = ? AND id != 'anonymous';
