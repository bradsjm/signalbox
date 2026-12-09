-- Settings queries for the signalbox store.
-- Only the keys this slice uses are read or written by Go code.

-- name: GetSetting :one
SELECT value FROM settings WHERE key = ?;

-- name: UpsertSetting :exec
INSERT INTO settings (key, value) VALUES (?, ?)
ON CONFLICT (key) DO UPDATE SET value = excluded.value;

-- name: ListSettings :many
SELECT key, value FROM settings ORDER BY key;
