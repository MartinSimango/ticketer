-- name: NextProjectNumber :one
UPDATE counters SET next = next + 1 WHERE name = 'project' RETURNING CAST(next - 1 AS INTEGER) AS number;

-- name: ListProjects :many
SELECT * FROM projects ORDER BY created_at, id;

-- name: GetProject :one
-- By key (in any case) or id. Keys have no dash and ids do, so at most one matches.
SELECT * FROM projects WHERE key = upper(sqlc.arg(ref)) OR id = sqlc.arg(ref);

-- name: CreateProject :one
INSERT INTO projects (id, key, name, created_at) VALUES (?, ?, ?, ?) RETURNING *;

-- name: RenameProject :one
UPDATE projects SET name = ? WHERE id = ? RETURNING *;

-- name: DeleteProject :execrows
DELETE FROM projects WHERE id = ?;

-- name: NextTicketNumber :one
UPDATE projects SET next_ticket_number = next_ticket_number + 1 WHERE id = ? RETURNING CAST(next_ticket_number - 1 AS INTEGER) AS number;

-- name: SetNextTicketNumber :exec
UPDATE projects SET next_ticket_number = ? WHERE id = ?;

-- name: SetNextProjectNumber :exec
-- Never goes back, so numbers already handed out stay used.
UPDATE counters SET next = sqlc.arg(next) WHERE name = 'project' AND next < sqlc.arg(next);
