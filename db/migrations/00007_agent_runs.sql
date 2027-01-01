-- +goose Up

-- Each time that Ticketer started an agent on a ticket, or tried to. A row is
-- there before anything is run, so a start that a crash cut off is known, and
-- never repeated.
CREATE TABLE agent_runs (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    ticket_id  TEXT NOT NULL REFERENCES tickets (id) ON DELETE CASCADE,
    started_by TEXT NOT NULL,            -- an origin, such as plugin:start-agent
    event_id   TEXT NOT NULL DEFAULT '', -- what it is a reaction to, if anything; that can come twice
    status     TEXT NOT NULL CHECK (status IN ('starting', 'started', 'failed')),
    model      TEXT NOT NULL,
    effort     TEXT NOT NULL,
    folder     TEXT NOT NULL DEFAULT '',
    session    TEXT NOT NULL DEFAULT '', -- the agent's own id for it
    error      TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);
CREATE INDEX agent_runs_by_ticket ON agent_runs (ticket_id, id);
CREATE INDEX agent_runs_by_status ON agent_runs (status, id);

-- +goose Down
DROP TABLE agent_runs;
