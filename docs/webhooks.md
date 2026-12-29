# Webhooks

A webhook sends events to a URL of yours as they happen: tickets created,
updated, moved or deleted, and changes to projects and columns.

## Commands

```bash
ticketer webhook create http://localhost:8080/hooks/ticketer --event ticket.moved \
  --project WEB --to-column done --generate-secret
ticketer webhook test 1
ticketer webhook deliveries 1
ticketer webhook redeliver 1 1
ticketer webhook update 1 --enabled=false
```

`create` prints the secret, once. `test` sends a sample event now, `deliveries`
shows what was sent and what the receiver answered, and `redeliver` sends
delivery 1 of webhook 1 again. The last command pauses the webhook.

`--event '*'` sends everything. `--project` and `--to-column` are optional;
`--to-column` picks the tickets that come into that column from another. While a
webhook is paused, its unsent deliveries are kept for later, and new events are
not sent. `test` exits with 1 if the receiver doesn't take the event.

## Secrets

The secret signs the requests. It and the values of extra headers are never
given as the value of a flag, where other users could see them:

| Secret              | Header                                | Where it comes from                      |
|---------------------|---------------------------------------|------------------------------------------|
| `--generate-secret` |                                       | A new one, printed once on stderr        |
| `--ask-secret`      | `--ask-header Authorization`          | You type it, and it isn't shown          |
| `--secret-file f`   | `--header-file f`, with `Name: value` lines | A file, or stdin for `-`           |
| `--secret-env NAME` | `--header-env Authorization=NAME`     | The environment variable `NAME`          |

`webhook update` also has `--no-secret` and `--remove-header <name>`; headers you
don't name stay.

## Over the API

```bash
curl http://127.0.0.1:7331/api/v1/webhooks -H 'Content-Type: application/json' -d '{
  "url": "http://localhost:8080/hooks/ticketer",
  "event_types": ["ticket.moved"],
  "project": "WEB",
  "to_column": "done",
  "headers": {"Authorization": "Bearer abc123"},
  "secret": "change-me"
}'
```

## The request

Each event is a `POST` whose body is the event as `GET /api/v1/events` shows it:

```json
{
  "id": "42",
  "type": "ticket.moved",
  "timestamp": "2026-12-29T18:57:21.714Z",
  "project": "WEB",
  "entity_id": "WEB-001",
  "version": 1,
  "origin": "api",
  "depth": 0,
  "data": {
    "ticket": { "id": "WEB-001", "title": "Fix login", "status": "done", "...": "..." },
    "from": "in_progress",
    "to": "done",
    "from_position": 0,
    "to_position": 3
  }
}
```

[`api/spec.yaml`](../api/spec.yaml) describes the `data` of every type. A test
sends the type `webhook.test` with id `0`.

| Header                  | Value                                                         |
|-------------------------|---------------------------------------------------------------|
| `Content-Type`          | `application/json`                                            |
| `User-Agent`            | `Ticketer/<version>`                                          |
| `X-Ticketer-Event`      | The event's type                                              |
| `X-Ticketer-Event-Id`   | The event's id. Higher is later                               |
| `X-Ticketer-Delivery`   | The delivery's id, the same when it is retried                |
| `X-Ticketer-Timestamp`  | When this request was sent, in Unix seconds                   |
| `X-Ticketer-Signature`  | `sha256=` and the hex HMAC-SHA256 of the timestamp, a `.` and the body, with the secret as key. Only if there is a secret |

## The answer

Answer with any 2xx status within 10 seconds. Network errors, timeouts, 408,
429 and 5xx are retried with growing waits, from a second to an hour, up to
`retry_limit` times (8 by default). `Retry-After` is respected up to an hour.
Any other status fails for good, also a redirect. An event can arrive more than
once, and after a later one if it had to be retried, so skip event ids you have
handled and compare ids where the order matters.

## A receiver

This receiver checks the signature, and refuses requests over five minutes old
so that nobody can replay them. It needs only Python 3. Put the webhook's secret
in `SECRET`:

```python
import hashlib, hmac, time
from http.server import BaseHTTPRequestHandler, HTTPServer

SECRET = b"change-me"

def is_genuine(headers, body):
    timestamp = headers.get("X-Ticketer-Timestamp", "")
    signature = headers.get("X-Ticketer-Signature", "")
    if not timestamp.isdecimal() or abs(time.time() - int(timestamp)) > 300:
        return False
    expected = hmac.new(SECRET, timestamp.encode() + b"." + body, hashlib.sha256)
    return hmac.compare_digest("sha256=" + expected.hexdigest(), signature)

class Receiver(BaseHTTPRequestHandler):
    def do_POST(self):
        body = self.rfile.read(int(self.headers.get("Content-Length", 0)))  # as sent, before parsing it
        genuine = is_genuine(self.headers, body)
        if genuine:
            print(self.headers["X-Ticketer-Event"], body.decode(), flush=True)
        self.send_response(204 if genuine else 401)
        self.end_headers()

HTTPServer(("127.0.0.1", 8080), Receiver).serve_forever()
```

## Good to know

- The secret and the header values can't be read back, and are kept out of the
  logs and the delivery log. They are stored **as plain text** in the database,
  a file that only your user can read. So are the events in the delivery log.
- URLs must be `http` or `https`. Local and private addresses are fine, but
  link-local and cloud metadata addresses and the daemon itself are refused,
  also when a name resolves to them. `HTTP_PROXY` and similar variables are
  ignored, because behind a proxy that check isn't possible.
- The log keeps the last 500 finished deliveries per webhook, for as long as
  events are kept (`TICKETER_EVENT_RETENTION_DAYS`).
