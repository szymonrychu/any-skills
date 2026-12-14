-- +goose Up
-- Comments and decisions hang off a spec (task_id 0) or one of its tasks.
CREATE TABLE comments (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id  TEXT NOT NULL,
    spec_id    BIGINT NOT NULL,
    task_id    BIGINT NOT NULL DEFAULT 0,
    body       TEXT NOT NULL,
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, spec_id) REFERENCES specs (tenant_id, id)
);
CREATE INDEX comments_target ON comments (tenant_id, spec_id, task_id, id);

CREATE TABLE decisions (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id   TEXT NOT NULL,
    spec_id     BIGINT NOT NULL,
    task_id     BIGINT NOT NULL DEFAULT 0,
    question    TEXT NOT NULL,
    options     TEXT NOT NULL DEFAULT '[]',
    recommended INTEGER NOT NULL DEFAULT -1,
    chosen      INTEGER NOT NULL DEFAULT -1,
    note        TEXT NOT NULL DEFAULT '',
    decided_by  TEXT NOT NULL DEFAULT '',
    decided_at  TIMESTAMPTZ,
    created_by  TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, spec_id) REFERENCES specs (tenant_id, id)
);
CREATE INDEX decisions_spec ON decisions (tenant_id, spec_id, id);
