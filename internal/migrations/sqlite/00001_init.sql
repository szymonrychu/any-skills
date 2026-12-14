-- +goose Up
CREATE TABLE specs (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    tenant_id  TEXT NOT NULL,
    name       TEXT NOT NULL,
    title      TEXT NOT NULL,
    status     TEXT NOT NULL DEFAULT 'draft'
        CHECK (status IN ('draft', 'review', 'approved', 'in_progress', 'done', 'archived')),
    labels     TEXT NOT NULL DEFAULT '[]',
    created_by TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    UNIQUE (tenant_id, name),
    UNIQUE (tenant_id, id)
);

CREATE TABLE plan_docs (
    tenant_id  TEXT NOT NULL,
    spec_id    INTEGER NOT NULL,
    version    INTEGER NOT NULL,
    body       TEXT NOT NULL DEFAULT '',
    note       TEXT NOT NULL DEFAULT '',
    created_by TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    PRIMARY KEY (tenant_id, spec_id, version),
    FOREIGN KEY (tenant_id, spec_id) REFERENCES specs (tenant_id, id)
);

CREATE TABLE retro_docs (
    tenant_id  TEXT NOT NULL,
    spec_id    INTEGER NOT NULL,
    version    INTEGER NOT NULL,
    body       TEXT NOT NULL DEFAULT '',
    note       TEXT NOT NULL DEFAULT '',
    created_by TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    PRIMARY KEY (tenant_id, spec_id, version),
    FOREIGN KEY (tenant_id, spec_id) REFERENCES specs (tenant_id, id)
);

CREATE TABLE research_docs (
    tenant_id  TEXT NOT NULL,
    spec_id    INTEGER NOT NULL,
    version    INTEGER NOT NULL,
    body       TEXT NOT NULL DEFAULT '',
    note       TEXT NOT NULL DEFAULT '',
    created_by TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    topic      TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (tenant_id, spec_id, version),
    FOREIGN KEY (tenant_id, spec_id) REFERENCES specs (tenant_id, id)
);

CREATE TABLE impl_plan_docs (
    tenant_id  TEXT NOT NULL,
    spec_id    INTEGER NOT NULL,
    version    INTEGER NOT NULL,
    body       TEXT NOT NULL DEFAULT '',
    note       TEXT NOT NULL DEFAULT '',
    created_by TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    goal         TEXT NOT NULL,
    architecture TEXT NOT NULL DEFAULT '',
    tech_stack   TEXT NOT NULL DEFAULT '',
    constraints  TEXT NOT NULL DEFAULT '[]',
    review_focus TEXT NOT NULL DEFAULT '[]',
    PRIMARY KEY (tenant_id, spec_id, version),
    FOREIGN KEY (tenant_id, spec_id) REFERENCES specs (tenant_id, id)
);

CREATE TABLE approvals (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    tenant_id  TEXT NOT NULL,
    spec_id    INTEGER NOT NULL,
    verdict    TEXT NOT NULL CHECK (verdict IN ('approve', 'reject')),
    note       TEXT NOT NULL DEFAULT '',
    by_subject TEXT NOT NULL,
    at         TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    versions   TEXT NOT NULL DEFAULT '{}',
    FOREIGN KEY (tenant_id, spec_id) REFERENCES specs (tenant_id, id)
);
CREATE INDEX approvals_spec ON approvals (tenant_id, spec_id);

CREATE TABLE tasks (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    tenant_id  TEXT NOT NULL,
    spec_id    INTEGER NOT NULL,
    title      TEXT NOT NULL,
    body       TEXT NOT NULL DEFAULT '',
    kind       TEXT NOT NULL DEFAULT 'task' CHECK (kind IN ('task', 'blocker')),
    status     TEXT NOT NULL DEFAULT 'todo'
        CHECK (status IN ('todo', 'in_progress', 'review', 'done', 'dropped')),
    assignee   TEXT NOT NULL DEFAULT '',
    created_by TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, spec_id) REFERENCES specs (tenant_id, id)
);
CREATE INDEX tasks_spec ON tasks (tenant_id, spec_id);

CREATE TABLE edges (
    tenant_id  TEXT NOT NULL,
    from_type  TEXT NOT NULL CHECK (from_type IN ('spec', 'task')),
    from_id    INTEGER NOT NULL,
    relation   TEXT NOT NULL CHECK (relation IN ('part_of', 'depends_on')),
    to_type    TEXT NOT NULL CHECK (to_type IN ('spec', 'task')),
    to_id      INTEGER NOT NULL,
    created_by TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    PRIMARY KEY (tenant_id, from_type, from_id, relation, to_type, to_id)
);
CREATE INDEX edges_to ON edges (tenant_id, to_type, to_id);

CREATE TABLE events (
    seq         INTEGER PRIMARY KEY AUTOINCREMENT,
    tenant_id   TEXT NOT NULL,
    spec_id     INTEGER NOT NULL,
    entity_type TEXT NOT NULL,
    entity_id   INTEGER NOT NULL,
    kind        TEXT NOT NULL,
    actor       TEXT NOT NULL,
    at          TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    detail      TEXT NOT NULL DEFAULT '{}'
);
CREATE INDEX events_tenant_seq ON events (tenant_id, seq);
CREATE INDEX events_spec_seq ON events (tenant_id, spec_id, seq);

CREATE TABLE rag_cursor (
    tenant_id  TEXT PRIMARY KEY,
    seq        INTEGER NOT NULL DEFAULT 0,
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
