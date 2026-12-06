-- Server CRUD for the upstream manager and the admin API.

-- name: CreateServer :exec
INSERT INTO servers (id, slug, display_name, description, icon, kind, enabled, spec, revision, call_timeout_ms, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, ?);

-- name: GetServerByID :one
SELECT id, slug, display_name, description, icon, kind, enabled, spec, revision, call_timeout_ms, created_at, updated_at
FROM servers WHERE id = ?;

-- name: GetServerBySlug :one
SELECT id, slug, display_name, description, icon, kind, enabled, spec, revision, call_timeout_ms, created_at, updated_at
FROM servers WHERE slug = ?;

-- name: ListServers :many
SELECT id, slug, display_name, description, icon, kind, enabled, spec, revision, call_timeout_ms, created_at, updated_at
FROM servers ORDER BY slug;

-- name: UpdateServerSpec :execrows
UPDATE servers SET display_name = ?, description = ?, icon = ?, kind = ?, enabled = ?, spec = ?, revision = revision + 1, call_timeout_ms = ?, updated_at = ?
WHERE id = ?;

-- name: UpdateServerFields :execrows
UPDATE servers SET display_name = ?, description = ?, icon = ?, enabled = ?, call_timeout_ms = ?, updated_at = ?
WHERE id = ?;

-- name: SetServerEnabled :execrows
UPDATE servers SET enabled = ?, updated_at = ? WHERE id = ?;

-- name: DeleteServer :execrows
DELETE FROM servers WHERE id = ?;
