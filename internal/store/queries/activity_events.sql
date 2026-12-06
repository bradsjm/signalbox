-- Activity event writes for the admin API. Reads arrive with the activity query endpoint.

-- name: InsertActivityEvent :exec
INSERT INTO activity_events (id, ts, actor, type, subject_type, subject_id, summary, details)
VALUES (?, ?, ?, ?, ?, ?, ?, '{}');
