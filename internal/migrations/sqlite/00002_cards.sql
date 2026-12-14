-- +goose Up
CREATE TABLE cards (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    tenant_id  TEXT NOT NULL,
    spec_id    INTEGER NOT NULL,
    kind       TEXT NOT NULL,
    topic      TEXT NOT NULL DEFAULT '',
    parent_id  INTEGER NOT NULL DEFAULT 0,
    position   INTEGER NOT NULL DEFAULT 0,
    title      TEXT NOT NULL,
    body       TEXT NOT NULL DEFAULT '',
    created_by TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    FOREIGN KEY (tenant_id, spec_id) REFERENCES specs (tenant_id, id)
);
CREATE INDEX cards_tree ON cards (tenant_id, spec_id, kind, topic, parent_id, position);
