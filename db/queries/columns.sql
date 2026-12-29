-- name: ListColumns :many
SELECT * FROM columns WHERE project_id = ? ORDER BY position, id;

-- name: GetColumn :one
SELECT * FROM columns WHERE project_id = ? AND slug = ?;

-- name: CreateColumn :one
INSERT INTO columns (project_id, slug, name, position, on_board) VALUES (?, ?, ?, ?, ?) RETURNING *;

-- name: UpdateColumn :one
UPDATE columns SET name = ?, on_board = ? WHERE id = ? RETURNING *;

-- name: SetColumnPosition :exec
UPDATE columns SET position = ? WHERE id = ?;

-- name: DeleteColumn :execrows
DELETE FROM columns WHERE id = ?;
