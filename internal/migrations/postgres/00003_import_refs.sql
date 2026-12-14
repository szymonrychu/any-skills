-- +goose Up
-- external_ref names an imported spec or task in its source system; a create
-- with a ref already in the tenant returns the existing row (idempotent import).
ALTER TABLE specs ADD COLUMN external_ref TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN external_ref TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN labels TEXT NOT NULL DEFAULT '[]';
CREATE UNIQUE INDEX specs_external_ref ON specs (tenant_id, external_ref) WHERE external_ref <> '';
CREATE UNIQUE INDEX tasks_external_ref ON tasks (tenant_id, external_ref) WHERE external_ref <> '';
