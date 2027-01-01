-- +goose Up

-- What agents asked about tickets. Questions and answers stay with the ticket:
-- they say why something was decided.
CREATE TABLE questions (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    ticket_id   TEXT NOT NULL REFERENCES tickets (id) ON DELETE CASCADE,
    asked_by    TEXT NOT NULL,            -- an origin, such as mcp
    question    TEXT NOT NULL,
    choices     TEXT NOT NULL,            -- a JSON list of texts
    suggestion  TEXT NOT NULL,            -- what the agent would pick, or empty
    answer      TEXT NOT NULL DEFAULT '', -- empty until it is answered
    asked_at    TEXT NOT NULL,
    answered_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX questions_by_ticket ON questions (ticket_id, id);
CREATE INDEX questions_open ON questions (id) WHERE answer = '';

-- What agents proposed to add to the description of tickets.
CREATE TABLE specs (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    ticket_id   TEXT NOT NULL REFERENCES tickets (id) ON DELETE CASCADE,
    proposed_by TEXT NOT NULL,
    text        TEXT NOT NULL,
    status      TEXT NOT NULL CHECK (status IN ('proposed', 'approved', 'rejected', 'replaced')),
    proposed_at TEXT NOT NULL
);
CREATE UNIQUE INDEX specs_proposed ON specs (ticket_id) WHERE status = 'proposed';
CREATE INDEX specs_by_ticket ON specs (ticket_id, id);

-- To start an agent again in the same way.
ALTER TABLE agent_runs ADD COLUMN permission_mode TEXT NOT NULL DEFAULT '';
ALTER TABLE agent_runs ADD COLUMN worktree INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE agent_runs DROP COLUMN worktree;
ALTER TABLE agent_runs DROP COLUMN permission_mode;
DROP TABLE specs;
DROP TABLE questions;
