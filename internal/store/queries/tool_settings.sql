-- Tool enable flags scoped to all profiles (M1).

-- name: SetToolEnabled :exec
INSERT INTO tool_settings (server_id, tool_name, enabled)
VALUES (?, ?, ?)
ON CONFLICT (server_id, tool_name) DO UPDATE SET enabled = excluded.enabled;

-- name: ListToolSettings :many
SELECT server_id, tool_name, enabled FROM tool_settings WHERE server_id = ? ORDER BY tool_name;

-- name: ListAllToolSettings :many
SELECT server_id, tool_name, enabled FROM tool_settings ORDER BY server_id, tool_name;

-- name: DeleteToolSettingsForServer :exec
DELETE FROM tool_settings WHERE server_id = ?;
