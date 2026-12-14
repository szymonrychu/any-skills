-- +goose Up
-- Comments and decisions hang off a spec (task_id 0) or one of its tasks.
CREATE TABLE comments (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    tenant_id  TEXT NOT NULL,
    spec_id    INTEGER NOT NULL,
    task_id    INTEGER NOT NULL DEFAULT 0,
    body       TEXT NOT NULL,
    created_by TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    FOREIGN KEY (tenant_id, spec_id) REFERENCES specs (tenant_id, id)
);
CREATE INDEX comments_target ON comments (tenant_id, spec_id, task_id, id);

CREATE TABLE decisions (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    tenant_id   TEXT NOT NULL,
    spec_id     INTEGER NOT NULL,
    task_id     INTEGER NOT NULL DEFAULT 0,
    question    TEXT NOT NULL,
    options     TEXT NOT NULL DEFAULT '[]',
    recommended INTEGER NOT NULL DEFAULT -1,
    chosen      INTEGER NOT NULL DEFAULT -1,
    note        TEXT NOT NULL DEFAULT '',
    decided_by  TEXT NOT NULL DEFAULT '',
    decided_at  TEXT,
    created_by  TEXT NOT NULL,
    created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    FOREIGN KEY (tenant_id, spec_id) REFERENCES specs (tenant_id, id)
);
CREATE INDEX decisions_spec ON decisions (tenant_id, spec_id, id);
