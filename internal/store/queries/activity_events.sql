-- Activity event writes for the admin API. Reads arrive with the activity query endpoint.

-- name: InsertActivityEvent :exec
INSERT INTO activity_events (id, ts, actor, type, subject_type, subject_id, summary, details)
VALUES (?, ?, ?, ?, ?, ?, ?, '{}');

-- name: ListActivityEvents :many
-- Filters match when their argument is empty; type_prefix matches the start of type;
-- actor is one actor or a comma-separated list of actors; a negative after_ts disables
-- the keyset cursor.
SELECT * FROM activity_events
WHERE (CAST(sqlc.arg(type_prefix) AS TEXT) = '' OR substr(type, 1, length(CAST(sqlc.arg(type_prefix) AS TEXT))) = CAST(sqlc.arg(type_prefix) AS TEXT))
  AND (CAST(sqlc.arg(actor) AS TEXT) = ''
       OR instr(',' || CAST(sqlc.arg(actor) AS TEXT) || ',', ',' || actor || ',') > 0)
  AND (CAST(sqlc.arg(subject_id) AS TEXT) = '' OR subject_id = sqlc.arg(subject_id))
  AND ts >= CAST(sqlc.arg(from_ms) AS INTEGER)
  AND ts <= CAST(sqlc.arg(to_ms) AS INTEGER)
  AND (CAST(sqlc.arg(after_ts) AS INTEGER) < 0
       OR ts < sqlc.arg(after_ts)
       OR (ts = sqlc.arg(after_ts) AND id < CAST(sqlc.arg(after_id) AS TEXT)))
ORDER BY ts DESC, id DESC
LIMIT CAST(sqlc.arg(row_limit) AS INTEGER);
