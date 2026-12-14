-- +goose Up
-- A decision can be replaced by a newer decision of its spec (replaced_by, 0
-- for none) or withdrawn without an answer; both leave it no longer open.
ALTER TABLE decisions ADD COLUMN replaced_by INTEGER NOT NULL DEFAULT 0;
ALTER TABLE decisions ADD COLUMN withdrawn INTEGER NOT NULL DEFAULT 0;
