# HTTP API

All that Ticketer can do, over HTTP and JSON. The web UI and the command line use it too.

```bash
curl 'http://127.0.0.1:7331/api/v1/tickets?project=WEB&status=todo'
curl http://127.0.0.1:7331/api/v1/tickets -H 'Content-Type: application/json' \
  -d '{"project": "WEB", "title": "Ship v1", "labels": ["release"]}'
```

## The spec

[`api/spec.yaml`](../api/spec.yaml) (OpenAPI 3.0) describes all of it. The daemon
serves it at `/openapi.yaml`, and each release has the `spec.yaml` of its version. So
you can generate a client for the version you use, for example in Go or TypeScript:

```bash
curl -fLO https://github.com/MartinSimango/ticketer/releases/download/v0.1.0/spec.yaml
go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.5.1 \
  -generate types,client -package ticketer spec.yaml > ticketer.gen.go
npx openapi-typescript@7.13.0 spec.yaml -o ticketer.d.ts
```

Its `info.version` is the version of Ticketer. In the repository that is always
0.0.0.

## Who can use it

The API has no authentication, so the daemon listens on 127.0.0.1 only and
answers only requests addressed to `localhost`, `127.0.0.1` or `[::1]`. Web pages
can use it only from its own origin or an allowed one. Request bodies must be
`application/json`, up to 5 MiB.
