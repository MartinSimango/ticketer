-- name: CreateAutomationRun :one
INSERT INTO automation_runs (automation, rule, action, event_id, event_type, entity_id, status, attempts, created_at, last_attempt_at, duration_ms, error)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING *;

-- name: ListEventRuns :many
-- What an automation has done about an event, in the order of its rules then.
SELECT * FROM automation_runs WHERE automation = ? AND event_id = ? ORDER BY id;

-- name: SetAutomationRunResult :exec
UPDATE automation_runs
SET action = ?, status = ?, attempts = ?, last_attempt_at = ?, duration_ms = ?, result = ?, error = ?
WHERE id = ?;

-- name: CancelAutomationRuns :exec
UPDATE automation_runs SET status = 'cancelled', error = sqlc.arg(reason)
WHERE automation = sqlc.arg(automation) AND status IN ('running', 'retrying');

-- name: ListAutomationRuns :many
SELECT * FROM automation_runs
WHERE (sqlc.narg(automation) IS NULL OR automation = sqlc.narg(automation))
  AND (sqlc.narg(rule) IS NULL OR rule = sqlc.narg(rule))
  AND (sqlc.narg(status) IS NULL OR status = sqlc.narg(status))
  AND (sqlc.narg(before) IS NULL OR id < sqlc.narg(before))
ORDER BY id DESC
LIMIT sqlc.arg(max);

-- name: DeleteExtraAutomationRuns :exec
-- Keeps an automation's last finished runs, and all of events that it may get
-- again: without them, it would do its work twice.
DELETE FROM automation_runs
WHERE automation_runs.automation = sqlc.arg(automation) AND automation_runs.status NOT IN ('running', 'retrying')
  AND automation_runs.id <= (
    SELECT r.id FROM automation_runs r
    WHERE r.automation = sqlc.arg(automation) AND r.status NOT IN ('running', 'retrying')
    ORDER BY r.id DESC LIMIT 1 OFFSET sqlc.arg(keep))
  AND NOT EXISTS (
    SELECT 1 FROM event_consumers c
    LEFT JOIN event_failures f ON f.consumer = c.name AND f.event_id = automation_runs.event_id AND f.next_attempt_at IS NOT NULL
    WHERE c.name = 'automation:' || automation_runs.automation AND (c.last_event_id < automation_runs.event_id OR f.event_id IS NOT NULL));

-- name: DeleteOldAutomationRuns :execrows
-- Leaves out the same events as DeleteExtraAutomationRuns.
DELETE FROM automation_runs
WHERE automation_runs.created_at < sqlc.arg(before)
  AND NOT EXISTS (
    SELECT 1 FROM event_consumers c
    LEFT JOIN event_failures f ON f.consumer = c.name AND f.event_id = automation_runs.event_id AND f.next_attempt_at IS NOT NULL
    WHERE c.name = 'automation:' || automation_runs.automation AND (c.last_event_id < automation_runs.event_id OR f.event_id IS NOT NULL));
