-- Admin user queries for first-run setup detection.

-- name: CountAdminUsers :one
SELECT COUNT(*) FROM admin_users;
