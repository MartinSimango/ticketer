-- +goose Up

-- What happened, written in the same transaction as the change itself. Ids
-- only go up and are never reused, so they double as cursors.
CREATE TABLE events (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    type       TEXT NOT NULL,
    project    TEXT, -- key; not a foreign key, since events outlive projects
    entity_id  TEXT NOT NULL,
    version    INTEGER NOT NULL,
    origin     TEXT NOT NULL,
    depth      INTEGER NOT NULL,
    created_at TEXT NOT NULL,
    data       TEXT NOT NULL -- JSON
);

-- How far each consumer has got. Events after last_event_id are still to be
-- delivered. Those up to it are delivered, unless event_failures says
-- otherwise.
CREATE TABLE event_consumers (
    name          TEXT PRIMARY KEY,
    last_event_id INTEGER NOT NULL
);

-- Events that a consumer failed to handle: to be retried at next_attempt_at,
-- or given up on if that is NULL.
CREATE TABLE event_failures (
    event_id        INTEGER NOT NULL REFERENCES events (id) ON DELETE CASCADE,
    consumer        TEXT NOT NULL REFERENCES event_consumers (name) ON DELETE CASCADE,
    attempts        INTEGER NOT NULL,
    next_attempt_at TEXT,
    last_error      TEXT NOT NULL,
    PRIMARY KEY (event_id, consumer)
);

-- +goose Down
DROP TABLE event_failures;
DROP TABLE event_consumers;
DROP TABLE events;
