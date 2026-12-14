-- +goose Up
CREATE TABLE cards (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id  TEXT NOT NULL,
    spec_id    BIGINT NOT NULL,
    kind       TEXT NOT NULL,
    topic      TEXT NOT NULL DEFAULT '',
    parent_id  BIGINT NOT NULL DEFAULT 0,
    position   BIGINT NOT NULL DEFAULT 0,
    title      TEXT NOT NULL,
    body       TEXT NOT NULL DEFAULT '',
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, spec_id) REFERENCES specs (tenant_id, id)
);
CREATE INDEX cards_tree ON cards (tenant_id, spec_id, kind, topic, parent_id, position);
