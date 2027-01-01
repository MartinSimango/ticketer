-- name: CreateQuestion :one
INSERT INTO questions (ticket_id, asked_by, question, choices, suggestion, answer, asked_at, answered_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?) RETURNING *;

-- name: CountOpenQuestions :one
SELECT COUNT(*) FROM questions WHERE ticket_id = ? AND answer = '';

-- name: AnswerQuestion :execrows
UPDATE questions SET answer = ?, answered_at = ? WHERE id = ? AND ticket_id = ? AND answer = '';

-- name: ListQuestions :many
SELECT sqlc.embed(q), t.title FROM questions q
JOIN tickets t ON t.id = q.ticket_id
WHERE (sqlc.narg(project_id) IS NULL OR t.project_id = sqlc.narg(project_id))
  AND (sqlc.narg(ticket_id) IS NULL OR t.id = sqlc.narg(ticket_id))
  AND (q.answer = '' OR sqlc.narg(answered_too) IS NOT NULL)
ORDER BY q.id;

-- name: CreateSpec :one
INSERT INTO specs (ticket_id, proposed_by, text, status, proposed_at) VALUES (?, ?, ?, 'proposed', ?) RETURNING *;

-- name: GetProposedSpec :one
SELECT * FROM specs WHERE ticket_id = ? AND status = 'proposed';

-- name: SetSpecStatus :exec
UPDATE specs SET status = ? WHERE id = ?;

-- name: ListProposedSpecs :many
SELECT sqlc.embed(s), t.title FROM specs s
JOIN tickets t ON t.id = s.ticket_id
WHERE s.status = 'proposed'
  AND (sqlc.narg(project_id) IS NULL OR t.project_id = sqlc.narg(project_id))
  AND (sqlc.narg(ticket_id) IS NULL OR t.id = sqlc.narg(ticket_id))
ORDER BY s.id;
