-- +goose Up
-- custom_docs holds the versions of every custom document kind of a spec;
-- versions count per spec and kind.
CREATE TABLE custom_docs (
    tenant_id  TEXT NOT NULL,
    spec_id    BIGINT NOT NULL,
    kind       TEXT NOT NULL,
    version    BIGINT NOT NULL,
    body       TEXT NOT NULL DEFAULT '',
    note       TEXT NOT NULL DEFAULT '',
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, spec_id, kind, version),
    FOREIGN KEY (tenant_id, spec_id) REFERENCES specs (tenant_id, id)
);
