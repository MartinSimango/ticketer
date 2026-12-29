-- +goose Up

-- Where to send events. The secret and the header values are plain text: they
-- are needed to send, and the database is readable by its owner only.
CREATE TABLE webhooks (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    url         TEXT NOT NULL,
    event_types TEXT NOT NULL,            -- JSON array; ["*"] for all
    project     TEXT NOT NULL DEFAULT '', -- key; '' for any
    to_column   TEXT NOT NULL DEFAULT '', -- slug; '' for any
    headers     TEXT NOT NULL,            -- JSON object, name to value
    secret      TEXT NOT NULL DEFAULT '', -- '' for none
    enabled     BOOLEAN NOT NULL,
    retry_limit INTEGER NOT NULL,
    -- The last event from before the webhook was created or enabled again. It
    -- may still be on its way to the consumer, and isn't meant for the webhook.
    after_event INTEGER NOT NULL,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
);

-- What was or will be sent, at once the queue and the log. Not linked to
-- events, since it can outlive them: the body is all that sending needs.
CREATE TABLE webhook_deliveries (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    webhook_id      INTEGER NOT NULL REFERENCES webhooks (id) ON DELETE CASCADE,
    event_id        TEXT NOT NULL,
    event_type      TEXT NOT NULL,
    reason          TEXT NOT NULL CHECK (reason IN ('event', 'redelivery', 'test')),
    body            TEXT NOT NULL,
    status          TEXT NOT NULL CHECK (status IN ('pending', 'succeeded', 'failed')),
    attempts        INTEGER NOT NULL DEFAULT 0,
    created_at      TEXT NOT NULL,
    next_attempt_at TEXT, -- NULL when there is nothing left to send
    -- The result of the last attempt.
    last_attempt_at TEXT,
    duration_ms     INTEGER,
    status_code     INTEGER, -- NULL when no response came
    error           TEXT NOT NULL DEFAULT '',
    response_body   TEXT NOT NULL DEFAULT '' -- only its start
);
-- An event that the dispatcher delivers twice is still sent once.
CREATE UNIQUE INDEX webhook_deliveries_by_event ON webhook_deliveries (event_id, webhook_id) WHERE reason = 'event';
CREATE INDEX webhook_deliveries_by_webhook ON webhook_deliveries (webhook_id);
CREATE INDEX webhook_deliveries_queue ON webhook_deliveries (webhook_id, next_attempt_at) WHERE next_attempt_at IS NOT NULL;

-- +goose Down
DROP TABLE webhook_deliveries;
DROP TABLE webhooks;
