-- +goose Up

-- Tools of the tool servers the agents use. Global: no tenant, a tool is the
-- same for every tenant. A tool that disappears gets gone_at and stays, so the
-- skills that name it can still be shown.
CREATE TABLE tools (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    server      TEXT NOT NULL,
    name        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    gone_at     TEXT,
    created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE UNIQUE INDEX tools_live_name ON tools (server, name) WHERE gone_at IS NULL;

-- The tools a skill's draft and its published version name.
CREATE TABLE draft_tool_refs (
    tenant_id  TEXT NOT NULL,
    skill_id   INTEGER NOT NULL,
    tool_id    INTEGER NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    PRIMARY KEY (tenant_id, skill_id, tool_id),
    FOREIGN KEY (tenant_id, skill_id) REFERENCES skills (tenant_id, id),
    FOREIGN KEY (tool_id) REFERENCES tools (id)
);

CREATE TABLE published_tool_refs (
    tenant_id  TEXT NOT NULL,
    skill_id   INTEGER NOT NULL,
    tool_id    INTEGER NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    PRIMARY KEY (tenant_id, skill_id, tool_id),
    FOREIGN KEY (tenant_id, skill_id) REFERENCES skills (tenant_id, id),
    FOREIGN KEY (tool_id) REFERENCES tools (id)
);

CREATE INDEX draft_tool_refs_tool ON draft_tool_refs (tool_id);
CREATE INDEX published_tool_refs_tool ON published_tool_refs (tool_id);
