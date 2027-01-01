-- +goose Up

-- Which coding agent a run used. All but Claude run as processes that Ticketer
-- started itself: pid and process_start say whether one is still at work. pid is
-- 0 if there is no such process, or it is known to have ended.
ALTER TABLE agent_runs ADD COLUMN agent TEXT NOT NULL DEFAULT 'claude';
ALTER TABLE agent_runs ADD COLUMN pid INTEGER NOT NULL DEFAULT 0;
ALTER TABLE agent_runs ADD COLUMN process_start TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE agent_runs DROP COLUMN process_start;
ALTER TABLE agent_runs DROP COLUMN pid;
ALTER TABLE agent_runs DROP COLUMN agent;
