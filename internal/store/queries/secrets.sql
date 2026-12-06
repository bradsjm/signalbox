-- Secret queries for the signalbox vault.
-- Ciphertext and nonces are opaque blobs; encryption happens in Go.

-- name: InsertSecret :exec
INSERT INTO secrets (id, name, ciphertext, nonce, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?);

-- name: UpdateSecretValue :execrows
UPDATE secrets SET ciphertext = ?, nonce = ?, updated_at = ? WHERE id = ?;

-- name: RenameSecret :execrows
UPDATE secrets SET name = ?, updated_at = ? WHERE id = ?;

-- name: DeleteSecret :execrows
DELETE FROM secrets WHERE id = ?;

-- name: ListSecrets :many
SELECT id, name, created_at, updated_at FROM secrets ORDER BY name;

-- name: GetSecretByID :one
SELECT id, name, ciphertext, nonce, created_at, updated_at FROM secrets WHERE id = ?;
