# Live Events

Follow changes as they happen, whoever makes them.

```bash
curl -N http://127.0.0.1:7331/api/v1/events/stream
```

This is a stream of [Server-Sent Events](https://developer.mozilla.org/en-US/docs/Web/API/Server-sent_events),
which browsers read with `EventSource`. `?project=WEB` gives those of one project.
Each is an event as `GET /api/v1/events` shows it. An event named `reset` comes
first when you are new or were away for too long: read what you need from the API
then, and go on from there. To continue after a disconnect without missing
anything, send the last id you got as `Last-Event-ID`.
[`api/spec.yaml`](../api/spec.yaml) has the details.

If a program of yours should be called instead, use a [webhook](webhooks.md). To react in
Ticketer itself, use a [rule](automations.md) or a [plugin](lua.md).
