-- name: ListSources :many
SELECT * FROM sources WHERE project_id = ? ORDER BY name COLLATE NOCASE, id;

-- name: GetSource :one
SELECT * FROM sources WHERE project_id = ? AND slug = ?;

-- name: CreateSource :one
INSERT INTO sources (project_id, slug, name, path, git_url) VALUES (?, ?, ?, ?, ?) RETURNING *;

-- name: UpdateSource :exec
UPDATE sources SET name = ?, path = ?, git_url = ? WHERE id = ?;

-- name: DeleteSource :execrows
DELETE FROM sources WHERE id = ?;

-- name: ListSourceTickets :many
SELECT id FROM tickets WHERE source_id = ? ORDER BY number;

-- name: ClearTicketSource :exec
UPDATE tickets SET source_id = NULL, updated_at = ? WHERE id = ?;
