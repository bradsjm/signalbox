-- Signalbox: clients carry an exposure mode: auto, direct, or deferred.
-- Existing clients stay direct; new rows default to auto.

-- +goose Up
ALTER TABLE clients ADD COLUMN exposure TEXT NOT NULL DEFAULT 'auto' CHECK (exposure IN ('auto', 'direct', 'deferred'));
UPDATE clients SET exposure = 'direct';

-- +goose Down
ALTER TABLE clients DROP COLUMN exposure;
