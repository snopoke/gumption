-- First ClickHouse migration: a no-op that proves the migration path.
-- Applying it makes goose create its version table, goose_db_version.
-- Later migrations add the event tables (docs/design.md -> ClickHouse tables).
-- Forward-only: Down migrations are never run, so none is written.

-- +goose Up
SELECT 1;
