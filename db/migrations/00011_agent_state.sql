-- +goose Up

-- What an agent does after its start, and when it was seen to have ended. That a
-- run waits for the user's answers isn't here: it follows from the open questions.
ALTER TABLE agent_runs ADD COLUMN state TEXT NOT NULL DEFAULT 'unknown';
ALTER TABLE agent_runs ADD COLUMN ended_at TEXT NOT NULL DEFAULT '';
-- Of older runs, it is only known whether they started, and which processes may
-- still be at work.
UPDATE agent_runs SET state = CASE
    WHEN status <> 'started' THEN status
    WHEN pid <> 0 THEN 'working'
    ELSE 'unknown' END;
CREATE INDEX agent_runs_by_state ON agent_runs (state, id);

-- +goose Down
DROP INDEX agent_runs_by_state;
ALTER TABLE agent_runs DROP COLUMN ended_at;
ALTER TABLE agent_runs DROP COLUMN state;
