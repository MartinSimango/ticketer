-- name: InsertEvent :exec
INSERT INTO events (type, project, entity_id, version, origin, depth, created_at, data) VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListEvents :many
SELECT * FROM events
WHERE id > sqlc.arg(after)
  AND (sqlc.narg(type) IS NULL OR type = sqlc.narg(type))
  AND (sqlc.narg(project) IS NULL OR project = sqlc.narg(project))
  AND (sqlc.narg(entity_id) IS NULL OR entity_id = sqlc.narg(entity_id) COLLATE NOCASE)
ORDER BY id
LIMIT sqlc.arg(max);

-- name: LastEventID :one
SELECT CAST(COALESCE(MAX(id), 0) AS INTEGER) AS id FROM events;

-- name: AddEventConsumer :exec
-- A new consumer starts from now; a known one keeps its place.
INSERT INTO event_consumers (name, last_event_id)
VALUES (?, (SELECT COALESCE(MAX(id), 0) FROM events))
ON CONFLICT (name) DO NOTHING;

-- name: NextEvent :one
SELECT e.* FROM events e
JOIN event_consumers c ON c.name = sqlc.arg(consumer)
WHERE e.id > c.last_event_id
ORDER BY e.id
LIMIT 1;

-- name: NextRetry :one
SELECT sqlc.embed(e), f.attempts, CAST(f.next_attempt_at AS TEXT) AS next_attempt_at
FROM event_failures f
JOIN events e ON e.id = f.event_id
WHERE f.consumer = ? AND f.next_attempt_at IS NOT NULL
ORDER BY f.next_attempt_at, f.event_id
LIMIT 1;

-- name: AdvanceEventConsumer :exec
UPDATE event_consumers SET last_event_id = MAX(last_event_id, CAST(sqlc.arg(event_id) AS INTEGER)) WHERE name = sqlc.arg(name);

-- name: SetEventFailure :exec
INSERT INTO event_failures (event_id, consumer, attempts, next_attempt_at, last_error) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (event_id, consumer) DO UPDATE
SET attempts = excluded.attempts, next_attempt_at = excluded.next_attempt_at, last_error = excluded.last_error;

-- name: DeleteEventFailure :exec
DELETE FROM event_failures WHERE event_id = ? AND consumer = ?;

-- name: FirstUnfinishedEvent :one
-- The first event a consumer may still need.
SELECT CAST(COALESCE(
    (SELECT MIN(f.event_id) FROM event_failures f WHERE f.consumer = c.name AND f.next_attempt_at IS NOT NULL),
    c.last_event_id + 1) AS INTEGER) AS id
FROM event_consumers c
WHERE c.name = ?;

-- name: DeleteOldEvents :execrows
-- Deletes from the oldest up to the first recent event, so what is left has no
-- gaps even if the clock was changed.
DELETE FROM events
WHERE events.id < sqlc.arg(before)
  AND events.id < COALESCE((SELECT MIN(r.id) FROM events r WHERE r.created_at >= sqlc.arg(since)), sqlc.arg(before));

-- name: DeleteEventConsumer :exec
-- With its failures.
DELETE FROM event_consumers WHERE name = ?;
