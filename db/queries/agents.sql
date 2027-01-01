-- name: CreateAgentRun :one
INSERT INTO agent_runs (ticket_id, started_by, event_id, status, model, effort, permission_mode, worktree, purpose, graphify, round, agent, created_at)
VALUES (?, ?, ?, 'starting', ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING *;

-- name: FindStartedAgentRun :one
SELECT * FROM agent_runs WHERE ticket_id = ? AND status = 'started' ORDER BY id DESC LIMIT 1;

-- name: FindAgentRun :one
SELECT * FROM agent_runs WHERE ticket_id = ? AND started_by = ? AND event_id = ? ORDER BY id LIMIT 1;

-- name: FinishAgentRun :execrows
UPDATE agent_runs SET status = ?, folder = ?, session = ?, error = ? WHERE id = ?;

-- name: ListUnfinishedAgentRuns :many
SELECT * FROM agent_runs WHERE status = 'starting' ORDER BY id;

-- name: ListStartedAgentRuns :many
SELECT * FROM agent_runs WHERE status = 'started' ORDER BY id DESC LIMIT 500;

-- name: ListLastAgentRuns :many
SELECT r.* FROM agent_runs r
JOIN tickets t ON t.id = r.ticket_id
WHERE r.id = (SELECT MAX(l.id) FROM agent_runs l WHERE l.ticket_id = r.ticket_id)
  AND (sqlc.narg(project_id) IS NULL OR t.project_id = sqlc.narg(project_id))
  AND (sqlc.narg(ticket_id) IS NULL OR t.id = sqlc.narg(ticket_id))
ORDER BY r.id DESC;

-- name: RecordAgentProcess :exec
UPDATE agent_runs SET pid = ?, process_start = ?, folder = ?, session = ? WHERE id = ?;

-- name: ListAgentProcesses :many
SELECT * FROM agent_runs WHERE pid <> 0 ORDER BY id;

-- name: ForgetAgentProcess :exec
UPDATE agent_runs SET pid = 0 WHERE id = ?;

-- name: CountAgentRuns :one
SELECT COUNT(*) FROM agent_runs WHERE agent = ?;
