-- Call record and retention queries for the telemetry package.

-- name: InsertCallRecord :exec
INSERT INTO call_records (
    id, started_at, duration_ms, client_id, agent_name, agent_version,
    era, server_id, kind, name, outcome, error
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: DeleteCallRecordsBefore :execrows
DELETE FROM call_records WHERE started_at < ?;

-- name: DeleteActivityEventsBefore :execrows
DELETE FROM activity_events WHERE ts < ?;
