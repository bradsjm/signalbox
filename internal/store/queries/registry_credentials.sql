-- Registry credentials: the username and the secret that holds the password for one registry host.

-- name: ListRegistryCredentials :many
SELECT id, registry, username, secret_id, created_at, updated_at FROM registry_credentials ORDER BY registry;

-- name: GetRegistryCredential :one
SELECT id, registry, username, secret_id, created_at, updated_at FROM registry_credentials WHERE id = ?;

-- name: GetRegistryCredentialByRegistry :one
SELECT id, registry, username, secret_id, created_at, updated_at FROM registry_credentials WHERE registry = ?;

-- name: InsertRegistryCredential :exec
INSERT INTO registry_credentials (id, registry, username, secret_id, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?);

-- name: UpdateRegistryCredential :execrows
UPDATE registry_credentials SET registry = ?, username = ?, secret_id = ?, updated_at = ? WHERE id = ?;

-- name: DeleteRegistryCredential :execrows
DELETE FROM registry_credentials WHERE id = ?;

-- name: CountRegistryCredentialsBySecret :one
SELECT COUNT(*) FROM registry_credentials WHERE secret_id = ?;
