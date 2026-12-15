-- +goose Up

CREATE TABLE categories (
    id        INTEGER PRIMARY KEY AUTOINCREMENT,
    tenant_id TEXT NOT NULL,
    name      TEXT NOT NULL,
    rev       INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    UNIQUE (tenant_id, name),
    UNIQUE (tenant_id, id)
);

CREATE TABLE skills (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    tenant_id        TEXT NOT NULL,
    category_id      INTEGER,
    name             TEXT NOT NULL,
    description      TEXT NOT NULL DEFAULT '',
    trigger_line     TEXT NOT NULL DEFAULT '',
    header           TEXT NOT NULL DEFAULT '',
    manual_only INTEGER NOT NULL DEFAULT 0 CHECK (manual_only IN (0, 1)),
    rev              INTEGER NOT NULL DEFAULT 1,
    draft_rev        INTEGER NOT NULL DEFAULT 1,
    changed INTEGER NOT NULL DEFAULT 1 CHECK (changed IN (0, 1)),
    published_version INTEGER,
    created_by       TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    deleted_at       TEXT,
    source_repo      TEXT,
    source_path      TEXT,
    source_version   TEXT,
    source_sha       TEXT,
    source_digest    TEXT,
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, category_id) REFERENCES categories (tenant_id, id),
    CHECK (deleted_at IS NOT NULL OR category_id IS NOT NULL),
    CHECK ((source_repo IS NULL) = (source_path IS NULL) AND (source_repo IS NULL) = (source_digest IS NULL))
);

-- Names and sources are free again once a skill is soft-deleted.
CREATE UNIQUE INDEX skills_live_name ON skills (tenant_id, name) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX skills_live_source ON skills (tenant_id, source_repo, source_path)
    WHERE deleted_at IS NULL AND source_repo IS NOT NULL;

-- The parent foreign key is deferrable only so that a backup, which restores
-- rows in id order, can insert a child before its parent inside one transaction.
CREATE TABLE cards (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    tenant_id  TEXT NOT NULL,
    skill_id   INTEGER NOT NULL,
    parent_id  INTEGER,
    position   INTEGER NOT NULL,
    title      TEXT NOT NULL,
    body       TEXT NOT NULL DEFAULT '',
    heading    TEXT,
    lead       TEXT,
    tail       TEXT,
    no_heading INTEGER NOT NULL DEFAULT 0 CHECK (no_heading IN (0, 1)),
    rev        INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, skill_id, id),
    FOREIGN KEY (tenant_id, skill_id) REFERENCES skills (tenant_id, id),
    FOREIGN KEY (tenant_id, skill_id, parent_id) REFERENCES cards (tenant_id, skill_id, id) DEFERRABLE INITIALLY IMMEDIATE
);

CREATE TABLE blobs (
    tenant_id TEXT NOT NULL,
    sha256    TEXT NOT NULL,
    size      INTEGER NOT NULL,
    content   BLOB NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    PRIMARY KEY (tenant_id, sha256)
);

CREATE TABLE draft_files (
    tenant_id  TEXT NOT NULL,
    skill_id   INTEGER NOT NULL,
    path       TEXT NOT NULL,
    sha256     TEXT NOT NULL,
    executable INTEGER NOT NULL DEFAULT 0 CHECK (executable IN (0, 1)),
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    PRIMARY KEY (tenant_id, skill_id, path),
    FOREIGN KEY (tenant_id, skill_id) REFERENCES skills (tenant_id, id),
    FOREIGN KEY (tenant_id, sha256) REFERENCES blobs (tenant_id, sha256)
);

CREATE TABLE skill_versions (
    tenant_id       TEXT NOT NULL,
    skill_id        INTEGER NOT NULL,
    version         INTEGER NOT NULL,
    name            TEXT NOT NULL,
    category        TEXT NOT NULL,
    description     TEXT NOT NULL,
    trigger_line    TEXT NOT NULL DEFAULT '',
    header          TEXT NOT NULL DEFAULT '',
    body            TEXT NOT NULL DEFAULT '',
    manual_only INTEGER NOT NULL DEFAULT 0 CHECK (manual_only IN (0, 1)),
    note            TEXT NOT NULL DEFAULT '',
    override INTEGER NOT NULL DEFAULT 0 CHECK (override IN (0, 1)),
    source_repo     TEXT,
    source_path     TEXT,
    source_version  TEXT,
    source_sha      TEXT,
    source_digest   TEXT,
    source_modified INTEGER NOT NULL DEFAULT 0 CHECK (source_modified IN (0, 1)),
    actor           TEXT NOT NULL,
    actor_name      TEXT NOT NULL DEFAULT '',
    agent           TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    PRIMARY KEY (tenant_id, skill_id, version),
    FOREIGN KEY (tenant_id, skill_id) REFERENCES skills (tenant_id, id)
);

CREATE TABLE version_files (
    tenant_id  TEXT NOT NULL,
    skill_id   INTEGER NOT NULL,
    version    INTEGER NOT NULL,
    path       TEXT NOT NULL,
    sha256     TEXT NOT NULL,
    executable INTEGER NOT NULL DEFAULT 0 CHECK (executable IN (0, 1)),
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    PRIMARY KEY (tenant_id, skill_id, version, path),
    FOREIGN KEY (tenant_id, skill_id, version) REFERENCES skill_versions (tenant_id, skill_id, version),
    FOREIGN KEY (tenant_id, sha256) REFERENCES blobs (tenant_id, sha256)
);

-- Draft mentions go with their card.
CREATE TABLE draft_mentions (
    tenant_id TEXT NOT NULL,
    skill_id  INTEGER NOT NULL,
    card_id   INTEGER NOT NULL,
    target_id INTEGER NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    PRIMARY KEY (tenant_id, card_id, target_id),
    FOREIGN KEY (tenant_id, skill_id, card_id) REFERENCES cards (tenant_id, skill_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, target_id) REFERENCES skills (tenant_id, id)
);

-- Mentions of the current published version only.
CREATE TABLE published_mentions (
    tenant_id TEXT NOT NULL,
    skill_id  INTEGER NOT NULL,
    target_id INTEGER NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    PRIMARY KEY (tenant_id, skill_id, target_id),
    FOREIGN KEY (tenant_id, skill_id) REFERENCES skills (tenant_id, id),
    FOREIGN KEY (tenant_id, target_id) REFERENCES skills (tenant_id, id)
);

CREATE TABLE events (
    seq        INTEGER PRIMARY KEY AUTOINCREMENT,
    tenant_id  TEXT NOT NULL,
    skill_id   INTEGER,
    action     TEXT NOT NULL,
    actor      TEXT NOT NULL,
    actor_name TEXT NOT NULL DEFAULT '',
    agent      TEXT NOT NULL DEFAULT '',
    data       TEXT NOT NULL DEFAULT '{}',
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    FOREIGN KEY (tenant_id, skill_id) REFERENCES skills (tenant_id, id)
);

CREATE INDEX events_tenant_seq ON events (tenant_id, seq);
CREATE INDEX events_skill_seq ON events (tenant_id, skill_id, seq);
CREATE INDEX skills_category ON skills (tenant_id, category_id);
CREATE INDEX draft_mentions_skill ON draft_mentions (tenant_id, skill_id);
CREATE INDEX cards_parent ON cards (tenant_id, skill_id, parent_id);
CREATE INDEX draft_files_blob ON draft_files (tenant_id, sha256);
CREATE INDEX version_files_blob ON version_files (tenant_id, sha256);
CREATE INDEX draft_mentions_target ON draft_mentions (tenant_id, target_id);
CREATE INDEX published_mentions_target ON published_mentions (tenant_id, target_id);
