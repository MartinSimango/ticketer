-- +goose Up

-- What automation rules did about events: at once the history, and how a rule
-- knows that it is done with an event that comes again.
CREATE TABLE automation_runs (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    automation      TEXT NOT NULL,    -- the file's name; files aren't in the database
    rule            TEXT NOT NULL,
    action          TEXT NOT NULL,
    event_id        INTEGER NOT NULL, -- not a foreign key, since this can outlive events
    event_type      TEXT NOT NULL,
    entity_id       TEXT NOT NULL,
    status          TEXT NOT NULL CHECK (status IN ('running', 'retrying', 'succeeded', 'failed', 'cancelled')),
    attempts        INTEGER NOT NULL DEFAULT 0,
    created_at      TEXT NOT NULL,
    -- About the last attempt that ended.
    last_attempt_at TEXT,
    duration_ms     INTEGER,
    result          TEXT NOT NULL DEFAULT '', -- only the start of it
    error           TEXT NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX automation_runs_by_event ON automation_runs (automation, event_id, rule);
CREATE INDEX automation_runs_by_age ON automation_runs (created_at);

-- +goose Down
DROP TABLE automation_runs;
