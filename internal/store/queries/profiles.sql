-- Profiles and profile rules for the policy package.

-- name: ListProfiles :many
SELECT id, name, built_in, created_at, updated_at, description, signalbox_tools FROM profiles ORDER BY name;

-- name: GetProfileByID :one
SELECT id, name, built_in, created_at, updated_at, description, signalbox_tools FROM profiles WHERE id = ?;

-- name: CountProfilesByName :one
SELECT COUNT(*) FROM profiles WHERE name = ?;

-- name: CreateProfile :exec
INSERT INTO profiles (id, name, description, signalbox_tools, built_in, created_at, updated_at)
VALUES (?, ?, ?, ?, 0, ?, ?);

-- name: UpdateProfile :execrows
UPDATE profiles SET name = ?, description = ?, signalbox_tools = ?, updated_at = ? WHERE id = ?;

-- name: DeleteProfile :execrows
DELETE FROM profiles WHERE id = ? AND built_in = 0;

-- name: ListProfileRules :many
SELECT id, profile_id, kind, server_id, tool_name FROM profile_rules WHERE profile_id = ?;

-- name: CreateProfileRule :exec
INSERT INTO profile_rules (id, profile_id, kind, server_id, tool_name)
VALUES (?, ?, ?, ?, ?);

-- name: DeleteProfileRules :exec
DELETE FROM profile_rules WHERE profile_id = ?;
