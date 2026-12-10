-- Tool settings scoped to all profiles: enabled flag, alias, and description override (M1, M2).

-- name: UpsertToolSettings :exec
INSERT INTO tool_settings (server_id, tool_name, enabled, alias, description, description_mode)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (server_id, tool_name) DO UPDATE SET
    enabled = excluded.enabled,
    alias = excluded.alias,
    description = excluded.description,
    description_mode = excluded.description_mode;

-- name: ListToolSettings :many
SELECT server_id, tool_name, enabled, alias, description, description_mode
FROM tool_settings WHERE server_id = ? ORDER BY tool_name;

-- name: ListAllToolSettings :many
SELECT server_id, tool_name, enabled, alias, description, description_mode
FROM tool_settings ORDER BY server_id, tool_name;

-- name: ListToolPresets :many
SELECT id, server_id, tool_name, name, description, arguments, created_at, updated_at
FROM tool_presets WHERE server_id = ? ORDER BY name;

-- name: ListAllToolPresets :many
SELECT id, server_id, tool_name, name, description, arguments, created_at, updated_at
FROM tool_presets ORDER BY server_id, name;

-- name: GetToolPreset :one
SELECT id, server_id, tool_name, name, description, arguments, created_at, updated_at
FROM tool_presets WHERE id = ? AND server_id = ?;

-- name: InsertToolPreset :exec
INSERT INTO tool_presets (id, server_id, tool_name, name, description, arguments, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: UpdateToolPreset :execrows
UPDATE tool_presets
SET tool_name = ?, name = ?, description = ?, arguments = ?, updated_at = ?
WHERE id = ? AND server_id = ?;

-- name: DeleteToolPreset :execrows
DELETE FROM tool_presets WHERE id = ? AND server_id = ?;
