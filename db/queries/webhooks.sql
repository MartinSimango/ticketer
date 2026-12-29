-- name: ListWebhooks :many
SELECT * FROM webhooks ORDER BY id;

-- name: GetWebhook :one
SELECT * FROM webhooks WHERE id = ?;

-- name: CreateWebhook :one
INSERT INTO webhooks (url, event_types, project, to_column, headers, secret, enabled, retry_limit, after_event, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING *;

-- name: UpdateWebhook :exec
UPDATE webhooks
SET url = ?, event_types = ?, project = ?, to_column = ?, headers = ?, secret = ?, enabled = ?, retry_limit = ?, after_event = ?, updated_at = ?
WHERE id = ?;

-- name: DeleteWebhook :execrows
DELETE FROM webhooks WHERE id = ?;

-- name: QueueDelivery :exec
-- Does nothing if the event is already in the log for this webhook.
INSERT INTO webhook_deliveries (webhook_id, event_id, event_type, reason, body, status, created_at, next_attempt_at)
VALUES (sqlc.arg(webhook_id), sqlc.arg(event_id), sqlc.arg(event_type), 'event', sqlc.arg(body), 'pending', sqlc.arg(now), sqlc.arg(now))
ON CONFLICT DO NOTHING;

-- name: RepeatDelivery :one
-- Queues a new delivery of what another one sent.
INSERT INTO webhook_deliveries (webhook_id, event_id, event_type, reason, body, status, created_at, next_attempt_at)
SELECT d.webhook_id, d.event_id, d.event_type, 'redelivery', d.body, 'pending', sqlc.arg(now), sqlc.arg(now)
FROM webhook_deliveries d WHERE d.id = sqlc.arg(id) AND d.webhook_id = sqlc.arg(webhook_id)
RETURNING *;

-- name: CreateTestDelivery :one
-- Never in the queue: whoever creates it sends it.
INSERT INTO webhook_deliveries (webhook_id, event_id, event_type, reason, body, status, created_at)
VALUES (?, ?, ?, 'test', ?, 'pending', ?) RETURNING *;

-- name: ListQueuedWebhooks :many
-- The enabled webhooks that have something to send, and since or from when.
SELECT d.webhook_id, CAST(MIN(d.next_attempt_at) AS TEXT) AS due
FROM webhook_deliveries d
JOIN webhooks w ON w.id = d.webhook_id
WHERE d.next_attempt_at IS NOT NULL AND w.enabled
GROUP BY d.webhook_id;

-- name: NextDelivery :one
SELECT sqlc.embed(d), sqlc.embed(w)
FROM webhook_deliveries d
JOIN webhooks w ON w.id = d.webhook_id
WHERE d.webhook_id = sqlc.arg(webhook_id) AND w.enabled
  AND d.next_attempt_at IS NOT NULL AND d.next_attempt_at <= CAST(sqlc.arg(now) AS TEXT)
ORDER BY d.id
LIMIT 1;

-- name: SetDeliveryResult :exec
UPDATE webhook_deliveries
SET status = ?, attempts = ?, next_attempt_at = ?, last_attempt_at = ?, duration_ms = ?, status_code = ?, error = ?, response_body = ?
WHERE id = ?;

-- name: ListDeliveries :many
SELECT * FROM webhook_deliveries
WHERE webhook_id = sqlc.arg(webhook_id)
  AND (sqlc.narg(before) IS NULL OR id < sqlc.narg(before))
  AND (sqlc.narg(status) IS NULL OR status = sqlc.narg(status))
ORDER BY id DESC
LIMIT sqlc.arg(max);

-- name: FailInterruptedTests :exec
UPDATE webhook_deliveries SET status = 'failed', error = 'interrupted' WHERE status = 'pending' AND next_attempt_at IS NULL;

-- name: DeleteExtraDeliveries :exec
-- Keeps a webhook's last deliveries, and all that are still to be sent.
DELETE FROM webhook_deliveries
WHERE webhook_deliveries.webhook_id = sqlc.arg(webhook_id) AND webhook_deliveries.status <> 'pending'
  AND webhook_deliveries.id <= (
    SELECT d.id FROM webhook_deliveries d
    WHERE d.webhook_id = sqlc.arg(webhook_id) AND d.status <> 'pending'
    ORDER BY d.id DESC LIMIT 1 OFFSET sqlc.arg(keep));

-- name: DeleteOldDeliveries :execrows
DELETE FROM webhook_deliveries WHERE created_at < ?;
