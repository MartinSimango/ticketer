-- +goose Up

-- Where the code of a project is.
CREATE TABLE sources (
    id         INTEGER PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    slug       TEXT NOT NULL,
    name       TEXT NOT NULL,
    path       TEXT NOT NULL,
    git_url    TEXT NOT NULL DEFAULT '',
    UNIQUE (project_id, slug)
);

-- The service sees to it that it is a source of the ticket's project: SQLite
-- can't add a foreign key of two columns to a table that exists.
ALTER TABLE tickets ADD COLUMN source_id INTEGER REFERENCES sources (id);

-- +goose Down
ALTER TABLE tickets DROP COLUMN source_id;
DROP TABLE sources;
