-- Admin user and session queries for first-run setup and admin login.

-- name: CountAdminUsers :one
SELECT COUNT(*) FROM admin_users;

-- name: InsertAdminUser :exec
INSERT INTO admin_users (id, password_hash, created_at, updated_at)
VALUES (?, ?, ?, ?);

-- name: GetAdminUser :one
SELECT id, password_hash, created_at, updated_at FROM admin_users ORDER BY created_at LIMIT 1;

-- name: InsertAdminSession :exec
INSERT INTO admin_sessions (id, admin_user_id, created_at, expires_at, revoked_at)
VALUES (?, ?, ?, ?, NULL);

-- name: GetValidAdminSession :one
SELECT id, admin_user_id, created_at, expires_at, revoked_at
FROM admin_sessions WHERE id = ? AND revoked_at IS NULL AND expires_at > ?;

-- name: RevokeAdminSession :exec
UPDATE admin_sessions SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL;

-- name: UpdateAdminPassword :exec
UPDATE admin_users SET password_hash = ?, updated_at = ? WHERE id = ?;

-- name: RevokeOtherAdminSessions :exec
UPDATE admin_sessions SET revoked_at = ? WHERE admin_user_id = ? AND id <> ? AND revoked_at IS NULL;
