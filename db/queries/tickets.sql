-- name: ListTickets :many
SELECT sqlc.embed(t), c.slug AS status, CAST(COALESCE(s.slug, '') AS TEXT) AS source,
  CAST(EXISTS (SELECT 1 FROM specs a WHERE a.ticket_id = t.id AND a.status = 'approved') AS BOOLEAN) AS refined
FROM tickets t
JOIN columns c ON c.id = t.column_id
LEFT JOIN sources s ON s.id = t.source_id
WHERE (sqlc.narg(project_id) IS NULL OR t.project_id = sqlc.narg(project_id))
  AND (sqlc.narg(status) IS NULL OR c.slug = sqlc.narg(status))
  AND (sqlc.narg(label) IS NULL OR EXISTS (
    SELECT 1 FROM ticket_labels l WHERE l.ticket_id = t.id AND l.label = sqlc.narg(label)))
  AND (sqlc.narg(q) IS NULL
    OR instr(lower(t.id), lower(sqlc.narg(q))) > 0
    OR instr(lower(t.title), lower(sqlc.narg(q))) > 0
    OR instr(lower(t.description), lower(sqlc.narg(q))) > 0
    OR EXISTS (SELECT 1 FROM ticket_labels l WHERE l.ticket_id = t.id AND instr(lower(l.label), lower(sqlc.narg(q))) > 0))
ORDER BY c.slug, t.position, t.created_at, t.id;

-- name: GetTicket :one
SELECT sqlc.embed(t), c.slug AS status, CAST(COALESCE(s.slug, '') AS TEXT) AS source,
  CAST(EXISTS (SELECT 1 FROM specs a WHERE a.ticket_id = t.id AND a.status = 'approved') AS BOOLEAN) AS refined
FROM tickets t
JOIN columns c ON c.id = t.column_id
LEFT JOIN sources s ON s.id = t.source_id
WHERE t.id = ?;

-- name: CreateTicket :exec
INSERT INTO tickets (id, project_id, number, column_id, title, description, type, priority, effort, source_id, assignee, position, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: UpdateTicket :exec
UPDATE tickets
SET title = ?, description = ?, type = ?, priority = ?, effort = ?, source_id = ?, assignee = ?, updated_at = ?
WHERE id = ?;

-- name: PlaceTicket :exec
UPDATE tickets SET column_id = ?, position = ? WHERE id = ?;

-- name: TouchTicket :exec
UPDATE tickets SET updated_at = ? WHERE id = ?;

-- name: DeleteTicket :execrows
DELETE FROM tickets WHERE id = ?;

-- name: DeleteProjectTickets :exec
DELETE FROM tickets WHERE project_id = ?;

-- name: NextPosition :one
SELECT CAST(COALESCE(MAX(position), -1) + 1 AS INTEGER) AS position FROM tickets WHERE column_id = ?;

-- name: ListColumnOrder :many
SELECT id, position FROM tickets WHERE column_id = ? ORDER BY position, created_at, id;

-- name: ListTicketLabels :many
SELECT label FROM ticket_labels WHERE ticket_id = ? ORDER BY position;

-- name: ListAllTicketLabels :many
SELECT l.ticket_id, l.label
FROM ticket_labels l
JOIN tickets t ON t.id = l.ticket_id
WHERE (sqlc.narg(project_id) IS NULL OR t.project_id = sqlc.narg(project_id))
ORDER BY l.ticket_id, l.position;

-- name: AddTicketLabel :exec
INSERT INTO ticket_labels (ticket_id, label, position) VALUES (?, ?, ?);

-- name: DeleteTicketLabels :exec
DELETE FROM ticket_labels WHERE ticket_id = ?;

-- name: CountLabels :many
SELECT CAST(l.label AS TEXT) AS label, COUNT(*) AS count
FROM ticket_labels l
JOIN tickets t ON t.id = l.ticket_id
WHERE (sqlc.narg(project_id) IS NULL OR t.project_id = sqlc.narg(project_id))
GROUP BY l.label COLLATE BINARY
ORDER BY count DESC, l.label COLLATE NOCASE, l.label COLLATE BINARY;
