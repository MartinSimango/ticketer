-- +goose Up

-- What an agent used, as far as it told. counted is 0 as long as it told nothing.
ALTER TABLE agent_runs ADD COLUMN input INTEGER NOT NULL DEFAULT 0;
ALTER TABLE agent_runs ADD COLUMN cached INTEGER NOT NULL DEFAULT 0;
ALTER TABLE agent_runs ADD COLUMN output INTEGER NOT NULL DEFAULT 0;
ALTER TABLE agent_runs ADD COLUMN counted INTEGER NOT NULL DEFAULT 0;

-- The same by the minute. ticket_id and run_id refer to nothing on purpose: what
-- was used stays used when the ticket is deleted.
CREATE TABLE token_usage (
    run_id     INTEGER NOT NULL,
    at         TEXT NOT NULL, -- the start of the minute
    project_id TEXT NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    ticket_id  TEXT NOT NULL,
    agent      TEXT NOT NULL,
    input      INTEGER NOT NULL,
    cached     INTEGER NOT NULL,
    output     INTEGER NOT NULL,
    PRIMARY KEY (run_id, at)
);
CREATE INDEX token_usage_by_project ON token_usage (project_id, at);

-- +goose Down
DROP TABLE token_usage;
ALTER TABLE agent_runs DROP COLUMN counted;
ALTER TABLE agent_runs DROP COLUMN output;
ALTER TABLE agent_runs DROP COLUMN cached;
ALTER TABLE agent_runs DROP COLUMN input;
