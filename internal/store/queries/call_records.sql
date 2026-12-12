-- Call record and retention queries for the telemetry package.

-- name: InsertCallRecord :exec
INSERT INTO call_records (
    id, started_at, duration_ms, client_id, agent_name, agent_version,
    era, server_id, kind, name, outcome, error, payload
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: DeleteCallRecordsBefore :execrows
DELETE FROM call_records WHERE started_at < ?;

-- name: DeleteActivityEventsBefore :execrows
DELETE FROM activity_events WHERE ts < ?;

-- name: ListCallRecords :many
-- Filters match when their argument is empty; the outcome argument error matches
-- every outcome that counts as an error (telemetry.IsErrorOutcome); from_ms and to_ms bound started_at;
-- a negative after_started disables the keyset cursor. The payload text stays
-- out of the list; has_payload reports whether the row has one.
SELECT id, started_at, duration_ms, client_id, agent_name, agent_version, era,
       server_id, kind, name, outcome, error, payload <> '' AS has_payload
FROM call_records
WHERE (CAST(sqlc.arg(client_id) AS TEXT) = '' OR client_id = sqlc.arg(client_id))
  AND (CAST(sqlc.arg(server_id) AS TEXT) = '' OR server_id = sqlc.arg(server_id))
  AND (CAST(sqlc.arg(outcome) AS TEXT) = '' OR outcome = sqlc.arg(outcome)
       OR (CAST(sqlc.arg(outcome) AS TEXT) = 'error' AND outcome NOT IN ('ok', 'cancelled', 'input_required')))
  AND (CAST(sqlc.arg(kind) AS TEXT) = '' OR kind = sqlc.arg(kind))
  AND (CAST(sqlc.arg(name) AS TEXT) = '' OR name = sqlc.arg(name))
  AND started_at >= CAST(sqlc.arg(from_ms) AS INTEGER)
  AND started_at <= CAST(sqlc.arg(to_ms) AS INTEGER)
  AND (CAST(sqlc.arg(after_started) AS INTEGER) < 0
       OR started_at < sqlc.arg(after_started)
       OR (started_at = sqlc.arg(after_started) AND id < CAST(sqlc.arg(after_id) AS TEXT)))
ORDER BY started_at DESC, id DESC
LIMIT CAST(sqlc.arg(row_limit) AS INTEGER);

-- name: GetCallRecord :one
SELECT * FROM call_records WHERE id = ?;

-- name: ListCallTotals :many
-- The built-in tools count calls by server, client, name, and outcome. Keep
-- repeated calls in SQLite instead of returning one full row per duration.
SELECT client_id, server_id, name, outcome, count(*) AS calls FROM call_records
WHERE started_at >= CAST(sqlc.arg(from_ms) AS INTEGER)
  AND started_at <= CAST(sqlc.arg(to_ms) AS INTEGER)
GROUP BY client_id, server_id, name, outcome;

-- name: ListCallSummaryRows :many
-- Returns the grouping fields, duration, and outcome of every call in the window
-- for aggregation; filters match when their argument is empty.
SELECT client_id, server_id, kind, name, duration_ms, outcome FROM call_records
WHERE started_at >= CAST(sqlc.arg(from_ms) AS INTEGER)
  AND started_at <= CAST(sqlc.arg(to_ms) AS INTEGER)
  AND (CAST(sqlc.arg(client_id) AS TEXT) = '' OR client_id = sqlc.arg(client_id))
  AND (CAST(sqlc.arg(server_id) AS TEXT) = '' OR server_id = sqlc.arg(server_id))
  AND (CAST(sqlc.arg(kind) AS TEXT) = '' OR kind = sqlc.arg(kind))
  AND (CAST(sqlc.arg(name) AS TEXT) = '' OR name = sqlc.arg(name));

-- name: ListCallStatRows :many
-- Returns the start, duration, and outcome of every call in the window for bucketing.
SELECT started_at, duration_ms, outcome FROM call_records
WHERE started_at >= CAST(sqlc.arg(from_ms) AS INTEGER)
  AND started_at < CAST(sqlc.arg(to_ms) AS INTEGER)
  AND (CAST(sqlc.arg(client_id) AS TEXT) = '' OR client_id = sqlc.arg(client_id))
  AND (CAST(sqlc.arg(server_id) AS TEXT) = '' OR server_id = sqlc.arg(server_id))
ORDER BY started_at;
