-- Capability cache rows for the upstream manager.

-- name: UpsertServerCapabilities :exec
INSERT INTO server_capabilities (server_id, tools, prompts, resources, templates, hash, era, protocol_version, server_info, instructions, fetched_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (server_id) DO UPDATE SET
    tools = excluded.tools,
    prompts = excluded.prompts,
    resources = excluded.resources,
    templates = excluded.templates,
    hash = excluded.hash,
    era = excluded.era,
    protocol_version = excluded.protocol_version,
    server_info = excluded.server_info,
    instructions = excluded.instructions,
    fetched_at = excluded.fetched_at;

-- name: GetServerCapabilities :one
SELECT server_id, tools, prompts, resources, templates, hash, era, protocol_version, server_info, fetched_at, instructions
FROM server_capabilities WHERE server_id = ?;

-- name: ListServerCapabilities :many
SELECT server_id, tools, prompts, resources, templates, hash, era, protocol_version, server_info, fetched_at, instructions
FROM server_capabilities;
