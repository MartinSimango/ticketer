-- +goose Up

-- An agent works on a ticket, or only refines it: it asks and proposes a spec.
ALTER TABLE agent_runs ADD COLUMN purpose TEXT NOT NULL DEFAULT 'work';
ALTER TABLE agent_runs ADD COLUMN graphify INTEGER NOT NULL DEFAULT 0;
-- 1 for a start, and one more each time that it goes on after the user's answers.
ALTER TABLE agent_runs ADD COLUMN round INTEGER NOT NULL DEFAULT 1;

-- +goose Down
ALTER TABLE agent_runs DROP COLUMN round;
ALTER TABLE agent_runs DROP COLUMN graphify;
ALTER TABLE agent_runs DROP COLUMN purpose;
