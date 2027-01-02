-- name: SetAgentTokens :exec
UPDATE agent_runs SET input = ?, cached = ?, output = ?, counted = 1 WHERE id = ?;

-- name: AddTokenUsage :exec
INSERT INTO token_usage (run_id, at, project_id, ticket_id, agent, input, cached, output)
SELECT r.id, sqlc.arg(at), t.project_id, r.ticket_id, r.agent, sqlc.arg(input), sqlc.arg(cached), sqlc.arg(output)
FROM agent_runs r JOIN tickets t ON t.id = r.ticket_id WHERE r.id = sqlc.arg(run_id)
ON CONFLICT (run_id, at) DO UPDATE SET input = input + excluded.input, cached = cached + excluded.cached, output = output + excluded.output;

-- name: LastEndOfSession :one
-- When earlier runs of the same session had ended, or ''.
SELECT CAST(COALESCE(MAX(ended_at), '') AS TEXT) FROM agent_runs WHERE agent = ? AND session = ? AND id < ?;

-- name: ListTicketTokens :many
-- The tokens of all agents of each ticket. uncounted are those that told nothing, and aren't about to.
SELECT r.ticket_id, CAST(SUM(r.input) AS INTEGER) AS input, CAST(SUM(r.cached) AS INTEGER) AS cached, CAST(SUM(r.output) AS INTEGER) AS output,
  CAST(SUM(r.counted = 0 AND r.status = 'started' AND r.state NOT IN ('working', 'waiting')) AS INTEGER) AS uncounted
FROM agent_runs r JOIN tickets t ON t.id = r.ticket_id
WHERE (sqlc.narg(project_id) IS NULL OR t.project_id = sqlc.narg(project_id))
  AND (sqlc.narg(ticket_id) IS NULL OR t.id = sqlc.narg(ticket_id))
  AND (sqlc.narg(purpose) IS NULL OR r.purpose = sqlc.narg(purpose))
GROUP BY r.ticket_id;

-- name: SumTokenUsage :one
SELECT CAST(COALESCE(SUM(input), 0) AS INTEGER) AS input, CAST(COALESCE(SUM(cached), 0) AS INTEGER) AS cached, CAST(COALESCE(SUM(output), 0) AS INTEGER) AS output
FROM token_usage WHERE project_id = ? AND at >= ?;

-- name: ListTokenUsage :many
SELECT ticket_id, agent, CAST(SUM(input) AS INTEGER) AS input, CAST(SUM(cached) AS INTEGER) AS cached, CAST(SUM(output) AS INTEGER) AS output
FROM token_usage WHERE project_id = ? AND at >= ?
GROUP BY ticket_id, agent ORDER BY SUM(input) + SUM(output) DESC, ticket_id, agent;

-- name: ListUncountedRuns :many
SELECT DISTINCT r.ticket_id, r.agent FROM agent_runs r JOIN tickets t ON t.id = r.ticket_id
WHERE t.project_id = ? AND r.created_at >= ? AND r.counted = 0 AND r.status = 'started' AND r.state NOT IN ('working', 'waiting')
ORDER BY r.ticket_id, r.agent;

-- name: DeleteOldTokenUsage :exec
DELETE FROM token_usage WHERE at < ?;
