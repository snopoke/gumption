-- First PostgreSQL migration: a no-op that proves the migration path.
-- Applying it makes goose create its version table, goose_db_version.
-- Later migrations add the metadata tables (docs/design.md -> PostgreSQL).
-- Forward-only: Down migrations are never run, so none is written.

-- +goose Up
SELECT 1;
