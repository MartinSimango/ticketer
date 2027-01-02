-- name: CreateAgentRun :one
INSERT INTO agent_runs (ticket_id, started_by, event_id, status, state, model, effort, permission_mode, worktree, purpose, graphify, round, agent, created_at)
VALUES (?, ?, ?, 'starting', 'starting', ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING *;

-- name: FindStartedAgentRun :one
SELECT * FROM agent_runs WHERE ticket_id = ? AND status = 'started' ORDER BY id DESC LIMIT 1;

-- name: FindAgentRun :one
SELECT * FROM agent_runs WHERE ticket_id = ? AND started_by = ? AND event_id = ? ORDER BY id LIMIT 1;

-- name: FinishAgentRun :execrows
UPDATE agent_runs SET status = ?, state = ?, ended_at = ?, folder = ?, session = ?, error = ? WHERE id = ?;

-- name: ListUnfinishedAgentRuns :many
SELECT * FROM agent_runs WHERE status = 'starting' ORDER BY id;

-- name: ListStartedAgentRuns :many
SELECT * FROM agent_runs WHERE status = 'started' ORDER BY id DESC LIMIT 500;

-- name: GetAgentRun :one
SELECT * FROM agent_runs WHERE id = ?;

-- name: ListFollowedAgentRuns :many
SELECT * FROM agent_runs WHERE state IN ('working', 'waiting') ORDER BY id;

-- name: SetAgentState :execrows
UPDATE agent_runs SET state = ?, ended_at = ?, error = ? WHERE id = ? AND state IN ('working', 'waiting');

-- name: ListLastAgentRuns :many
SELECT sqlc.embed(r), CAST(
  EXISTS (SELECT 1 FROM questions q WHERE q.ticket_id = r.ticket_id AND q.answer = '' AND q.asked_at >= r.created_at)
  OR EXISTS (SELECT 1 FROM specs s WHERE s.ticket_id = r.ticket_id AND s.status = 'proposed' AND s.proposed_at >= r.created_at) AS BOOLEAN) AS asks
FROM agent_runs r
JOIN tickets t ON t.id = r.ticket_id
WHERE (r.id = (SELECT MAX(l.id) FROM agent_runs l WHERE l.ticket_id = r.ticket_id)
    OR r.state IN ('working', 'waiting')
    OR r.ended_at > (SELECT l.created_at FROM agent_runs l WHERE l.ticket_id = r.ticket_id ORDER BY l.id DESC LIMIT 1))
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
