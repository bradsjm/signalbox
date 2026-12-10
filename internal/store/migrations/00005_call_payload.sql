-- Signalbox M2: call records keep the captured arguments and result as JSON text when payload capture is on.

-- +goose Up
ALTER TABLE call_records ADD COLUMN payload TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE call_records DROP COLUMN payload;
