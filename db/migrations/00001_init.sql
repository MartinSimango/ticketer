-- +goose Up

-- Numbers handed out once and never reused.
CREATE TABLE counters (
    name TEXT PRIMARY KEY,
    next INTEGER NOT NULL
);
INSERT INTO counters (name, next) VALUES ('project', 1);

-- Timestamps are UTC ISO 8601 text with milliseconds, which sorts by time.
CREATE TABLE projects (
    id                 TEXT PRIMARY KEY,
    key                TEXT NOT NULL UNIQUE,
    name               TEXT NOT NULL,
    next_ticket_number INTEGER NOT NULL DEFAULT 1,
    created_at         TEXT NOT NULL
);

CREATE TABLE columns (
    id         INTEGER PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    slug       TEXT NOT NULL,
    name       TEXT NOT NULL,
    position   INTEGER NOT NULL,
    on_board   BOOLEAN NOT NULL DEFAULT TRUE,
    UNIQUE (project_id, slug),
    -- The target of tickets' foreign key.
    UNIQUE (project_id, id)
);

CREATE TABLE tickets (
    id          TEXT PRIMARY KEY,
    project_id  TEXT NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    number      INTEGER NOT NULL,
    column_id   INTEGER NOT NULL,
    title       TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    type        TEXT NOT NULL CHECK (type IN ('story', 'task', 'bug', 'epic')),
    priority    TEXT NOT NULL CHECK (priority IN ('low', 'medium', 'high', 'urgent')),
    assignee    TEXT NOT NULL DEFAULT '',
    position    INTEGER NOT NULL,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL,
    UNIQUE (project_id, number),
    -- A ticket's column always belongs to the ticket's project.
    FOREIGN KEY (project_id, column_id) REFERENCES columns (project_id, id)
);
CREATE INDEX tickets_by_column ON tickets (project_id, column_id, position);

CREATE TABLE ticket_labels (
    ticket_id TEXT NOT NULL REFERENCES tickets (id) ON DELETE CASCADE,
    label     TEXT NOT NULL COLLATE NOCASE,
    position  INTEGER NOT NULL,
    PRIMARY KEY (ticket_id, label)
);
CREATE INDEX ticket_labels_by_label ON ticket_labels (label);

-- +goose Down
DROP TABLE ticket_labels;
DROP TABLE tickets;
DROP TABLE columns;
DROP TABLE projects;
DROP TABLE counters;
