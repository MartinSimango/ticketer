# 🎟️ Ticketer

A dead-simple, JIRA-style **kanban ticketing board** with a built-in **MCP server**.
State lives in a local **SQLite** file (via Node's built-in `node:sqlite`), the UI is
built with **Next.js** + **coss ui** (Base UI + Tailwind CSS v4) in a clean
**blue & white** theme, and the board supports **drag-and-drop** between columns.

The interesting bit: the **same CRUD layer powers both the web UI and the MCP server**,
so an AI assistant (Claude Desktop, your editor, etc.) can read, create, update, and
delete tickets — across multiple projects — alongside you.

**Statuses:** Backlog → Todo → In Progress → Under Review → Done
(the board shows Todo → Done; **Backlog has its own page** so the board stays clean).

---

## Ways to run Ticketer

Ticketer is decoupled into a **server** (the data layer + REST API + MCP) and several
**front ends** you can pick from. One unified CLI ties them together:

| Mode | Command | What you get |
|------|---------|--------------|
| 🖥️ **Desktop app** | open **Ticketer.app** | Native macOS window for the Go daemon's UI; see [Mac app](#mac-app) |
| 🌐 **Web** | `ticketer web` | Starts the server and opens the board in your browser |
| 🔌 **Headless** | `ticketer serve` | Just the server/API — no UI. For scripts, remote access, or pairing with a front end |
| ⌨️ **TUI** | `ticketer tui` | A terminal kanban board. Auto-starts a local server, or point at a remote one |
| 🤖 **MCP** | `ticketer mcp` | MCP server over stdio for AI clients |

```bash
ticketer web                 # browser UI
ticketer serve --port 7000   # headless server on a custom port
ticketer tui                 # terminal UI (starts a server if none is running)
ticketer tui --server http://localhost:5164   # attach to an existing server
ticketer app                 # open the native macOS app (or show the download link)
```

Run them via `pnpm` too: `pnpm web`, `pnpm serve`, `pnpm tui`, `pnpm ticketer <cmd>`.
The TUI is a true **client** — it talks to the server over the same HTTP API the web
UI uses, so you can run the board in your terminal against a local **or** remote server.

> **Download the Mac app:** grab the latest `.dmg` from the
> [GitHub Releases page](https://github.com/your-org/ticketer/releases/latest).
> <!-- TODO: replace with the real repo URL once published -->

---

## Features

- 📁 **Projects** — group tickets under projects; each project has a key used as the
  ticket prefix (`WEB-001`, `API-003`). Create and **delete** projects from the sidebar.
- 🗂️ **Kanban board** with drag-and-drop (Todo, In Progress, Under Review, Done)
- 📥 **Separate Backlog page** per project, as a tidy list view
- 🐞 **Ticket types** like JIRA — Story, Task, Bug, Epic (with colored icons)
- 🏷️ **Labels** — add multiple labels per ticket, filter the board by label, and a
  dedicated **Labels** page that groups tickets by label
- 🔎 **Search** — search tickets by id, title, description, or label (sidebar box +
  `/search` page), scoped to the current project or global
- ➕ **Quick-create** `+` button in every header
- ⚙️ **Settings** — configurable port (default **5164**) and database path
- 🖥️ **Native macOS app** (Tauri), a window for the [Go daemon](#go-daemon-in-progress)
- 💾 Persistence — a single SQLite file in your app data directory
- 🤖 **MCP server** for projects, tickets, labels, and search

**Ticket fields:** title, description, type, status, priority, assignee, labels.

---

## Quick start

Requires **Node 22.5+** (uses the built-in `node:sqlite` module — no native
compilation needed). Any package manager works; examples use `pnpm`.

```bash
cd ticketer
pnpm install
pnpm dev
```

Open **http://localhost:3000**. On first run the database is created and seeded with
two sample projects (`WEB`, `API`) and a handful of tickets. The root URL redirects to
the first project's board.

> The app and the MCP server share the same `tickets.db` file, so changes made in one
> show up in the other (refresh the browser to see MCP-made changes).

### Pages

| Route                              | What it shows                               |
|------------------------------------|---------------------------------------------|
| `/projects/:key`                   | Kanban board (Todo → Done)                  |
| `/projects/:key/backlog`           | Backlog list for the project                |
| `/projects/:key/labels`            | Tickets grouped by label                    |
| `/search?q=…&project=KEY`          | Search results (omit `project` for global)  |

---

## Using the MCP server

The MCP server lets an AI client manage your projects and tickets over **stdio**.

### Run it directly

```bash
pnpm mcp
# → "Ticketer MCP server running on stdio"
```

It talks MCP over stdin/stdout, so you normally don't run it by hand — you point an
MCP client at it.

### Connect from Claude Desktop

Add this to your `claude_desktop_config.json`
(`~/Library/Application Support/Claude/claude_desktop_config.json` on macOS):

```jsonc
{
  "mcpServers": {
    "ticketer": {
      "command": "pnpm",
      "args": ["--dir", "/absolute/path/to/ticketer", "mcp"]
    }
  }
}
```

Prefer a package-manager-free setup? Point at `tsx` instead:

```jsonc
{
  "mcpServers": {
    "ticketer": {
      "command": "npx",
      "args": ["tsx", "/absolute/path/to/ticketer/mcp/server.ts"]
    }
  }
}
```

Restart Claude Desktop, then ask things like:

- *"List my projects."*
- *"Create a project called Mobile App with key MOB."*
- *"Create an urgent bug in WEB titled 'Fix login' labelled auth, assigned to Ada."*
- *"Search all tickets for 'overflow'."*
- *"Show me every ticket labelled frontend."*
- *"Move WEB-003 to under review."*
- *"Delete API-002."*

### Connect from OpenCode

```bash
opencode mcp add ticketer --command "pnpm --dir /absolute/path/to/ticketer mcp"
```

### Available MCP tools

**Projects**

| Tool             | Description                                   | Arguments |
|------------------|-----------------------------------------------|-----------|
| `list_projects`  | List all projects                             | — |
| `create_project` | Create a project (key becomes ticket prefix)  | `key`, `name` |
| `delete_project` | Delete a project **and all its tickets**      | `id` |

**Tickets**

| Tool             | Description                                              | Arguments |
|------------------|----------------------------------------------------------|-----------|
| `list_tickets`   | List tickets, filtered by project / status / label       | `project?`, `status?`, `label?` |
| `get_ticket`     | Get one ticket by id                                     | `id` |
| `search_tickets` | Full-text search over id/title/description/labels        | `q`, `project?`, `status?`, `label?` |
| `list_labels`    | List labels with counts (optionally per project)         | `project?` |
| `create_ticket`  | Create a ticket (`project` + `title` required)           | `project`, `title`, `description?`, `type?`, `status?`, `priority?`, `assignee?`, `labels?` |
| `update_ticket`  | Update fields / move via `status` / replace `labels`     | `id`, `title?`, `description?`, `type?`, `status?`, `priority?`, `assignee?`, `labels?` |
| `delete_ticket`  | Delete a ticket by id                                    | `id` |

> `project` accepts either a project **key** (`WEB`) or **id** (`PROJ-1`).
> `labels` is an array of strings and **replaces** the ticket's labels when updating.

**Valid values**

- `type`: `story`, `task`, `bug`, `epic`
- `status`: `backlog`, `todo`, `in_progress`, `under_review`, `done`
- `priority`: `low`, `medium`, `high`, `urgent`

---

## Terminal UI (TUI)

Prefer to stay in the terminal? Ticketer ships a keyboard-driven kanban board built
with [Ink](https://github.com/vadimdemedes/ink).

```bash
ticketer tui          # or: pnpm tui
```

By default it reuses a server already running on your configured port, or starts a
headless one for you (and shuts it down when you quit). To attach to a specific
server instead:

```bash
ticketer tui --server http://localhost:5164
```

### Keys

| Key | Action |
|-----|--------|
| `←/→` or `h`/`l` | Move between columns |
| `↑/↓` or `j`/`k` | Move between cards |
| `<` `>` or `[` `]` | Move the selected ticket to the previous / next status |
| `Enter` | Open / edit the selected ticket |
| `n` | Create a new ticket |
| `d` | Delete the selected ticket (confirms with `y`/`n`) |
| `p` | Switch project |
| `r` | Refresh from the server |
| `?` | Help |
| `q` | Quit |

In the ticket form: `↑/↓` or `Tab` move between fields, `←/→` cycle the type / status /
priority options, `Ctrl+S` saves, and `Esc` cancels.

---

## HTTP API

The web UI uses a small REST API you can also call directly:

| Method & path              | Description                                           |
|----------------------------|-------------------------------------------------------|
| `GET /api/projects`        | List projects                                         |
| `POST /api/projects`       | Create a project (`key`, `name`)                      |
| `DELETE /api/projects/:id` | Delete a project and its tickets                      |
| `GET /api/tickets`         | List tickets (`?project=`, `?status=`, `?label=`, `?q=`) |
| `POST /api/tickets`        | Create a ticket                                       |
| `GET /api/tickets/:id`     | Get one ticket                                        |
| `PATCH /api/tickets/:id`   | Update / move a ticket                                |
| `DELETE /api/tickets/:id`  | Delete a ticket                                       |
| `GET /api/labels`          | List labels with counts (`?project=`)                 |

```bash
curl 'localhost:3000/api/tickets?project=WEB&label=frontend'
curl -X POST localhost:3000/api/tickets \
  -H 'Content-Type: application/json' \
  -d '{"project":"WEB","title":"Ship v1","type":"story","priority":"high","labels":["release"]}'
```

---

## Go daemon (in progress)

Ticketer is moving to a single Go daemon that every interface talks to. It lives
next to the current app, uses its own port, and doesn't touch the current
app's data. So far it has the web UI, and the HTTP API for projects, columns and
tickets.

```bash
make build           # needs Go 1.27, Node 24 and pnpm
./ticketer serve     # then open http://127.0.0.1:7331
```

The result is one file with everything in it: copy it anywhere, and it runs
without Go or Node. The web UI looks like the current app's, and also lets each
project add, rename, reorder, hide and delete columns.

`make build-go` needs only Go and leaves the web UI out; the page then says how
to add it. The API works either way:

```bash
curl http://127.0.0.1:7331/health
curl http://127.0.0.1:7331/openapi.yaml
```

To run it in the background instead, use:

```bash
./ticketer daemon start      # returns once it answers; does nothing if it runs
./ticketer daemon status     # address, pid, version, uptime; exits with 4 if it doesn't answer
./ticketer daemon restart    # after changing the settings, for example
./ticketer daemon stop
./ticketer daemon install    # macOS: start now and at every login
./ticketer daemon uninstall
```

`start`, `restart` and `status` print the status as JSON with `--json`.

`install` creates `~/Library/LaunchAgents/com.ticketer.daemon.plist`, which runs
the `ticketer` you installed from, with the `TICKETER_*` variables set at that
moment. Run it again after moving the binary or to change the variables. macOS
then restarts the daemon if it crashes; `stop` stops it until the next `start`
or login.

One data directory, and one database, has at most one daemon. `ticketer import`
needs it to be stopped.

The API is described by [`api/spec.yaml`](api/spec.yaml) (OpenAPI 3.0). It is
public, so you can generate a client from it directly:

```
https://raw.githubusercontent.com/MartinSimango/ticketer/main/api/spec.yaml
```

| Variable              | Default                                  | What it sets                   |
|-----------------------|------------------------------------------|--------------------------------|
| `TICKETER_PORT`       | `7331`                                   | Port, always on 127.0.0.1      |
| `TICKETER_DATA_DIR`   | `~/Library/Application Support/Ticketer` | Data directory (macOS default) |
| `TICKETER_CONFIG_DIR` | `~/.config/ticketer`                     | Your [Lua plugins](docs/lua.md) and their settings |
| `TICKETER_DATABASE`   | `ticketer.db` in the data directory      | Database file                  |
| `TICKETER_ALLOWED_ORIGINS` | none                                | Other web origins that may use the API, separated by commas |
| `TICKETER_LOG_LEVEL`  | `info`                                   | `debug`, `info`, `warn`, `error` |
| `TICKETER_EVENT_RETENTION_DAYS` | `30`                           | How long events are kept       |
| `TICKETER_SERVER`     | the local daemon                         | Address the [commands](#command-line) use |

The port, database and allowed origins can also be set with
`PATCH /api/v1/settings`, which saves them in `config/settings.json` in the data
directory. The environment wins over that file, and changes need a restart. The
daemon refuses to use the current app's `tickets.db`.

Logs go to stdout and to `logs/ticketer.log` in the data directory. They never
hold ticket contents. `logs/stderr.log` has the errors that ended a background
daemon.

The API has no authentication, so it only answers requests addressed to
`localhost`, `127.0.0.1` or `[::1]`, and web pages can use it only from its own
origin or an allowed one. Request bodies must be `application/json`, up to 5 MiB.

To copy your tickets from the current app into the daemon's empty database:

```bash
go run ./cmd/ticketer import --dry-run  # check it and show the counts
go run ./cmd/ticketer import            # --from <path> for another database
```

The old database is only read, and the current app can stay open. If a row
doesn't fit, the import names it and writes nothing.

Open pages follow what others do: when an agent, the command line or another tab
changes a ticket, the board, backlog, labels and sidebar show it at once. After
the daemon was away, they catch up by themselves.

To work on the web UI, which is in [`apps/web`](apps/web), run the daemon with
its data in `./.data`, and Vite next to it:

```bash
make run
cd apps/web && pnpm install && pnpm dev   # in another terminal; http://127.0.0.1:7332
```

### Command line

These commands use the running daemon and never open the database, so start it
first (`./ticketer daemon start`).

```bash
ticketer project create WEB "Web App"
ticketer ticket create WEB "Fix the login" --type bug --priority high --label auth
ticketer ticket create WEB "Release notes" --status todo --description-file notes.md
git log -1 --format=%b | ticketer ticket create WEB "Review this" --description-file -

ticketer ticket list --project WEB --status todo
ticketer ticket search login
ticketer ticket show WEB-001
ticketer ticket update WEB-001 --assignee Ada --label auth,urgent   # replaces the labels
ticketer ticket move WEB-001 in_progress --position 0               # without a place: the end
ticketer ticket delete WEB-003                                      # asks first
ticketer ticket list --project WEB --json | jq -r '.[].title'
```

| Command                                          | What it does                                        |
|--------------------------------------------------|-----------------------------------------------------|
| `ticket list`, `search <text>`                   | Find tickets, with `--project`, `--status` and `--label` |
| `ticket show <ticket>`                           | One ticket with its description                     |
| `ticket create <project> <title>`                | Create one; a flag for every other field            |
| `ticket update <ticket>`                         | Change the fields given as flags                    |
| `ticket move <ticket> <column>`                  | Move to a column, or `--position` in it             |
| `ticket delete <ticket>`                         | Delete it                                           |
| `project list`, `create <key> <name>`, `show <project>`, `rename <project> <name>`, `delete <project>` | Projects |
| `column list <project>`, `create <project> <name>`, `rename <project> <column> <name>`, `move <project> <column> <position>`, `show` or `hide <project> <column>`, `delete <project> <column>` | A project's columns; `hide` keeps one off the board, and `delete --move-to` keeps the tickets |
| `label list`                                     | Labels with their ticket counts                     |
| `webhook list`, `show`, `create`, `update`, `delete`, `test`, `deliveries`, `redeliver` | See [Webhooks](#webhooks) |
| `tui`                                            | The board in the terminal; see [below](#the-board-in-the-terminal) |
| `open`                                           | Open the web UI in the browser                      |
| `link`                                           | Put this `ticketer` on your PATH, in `~/.local/bin` or `--dir` |

`ticketer help <command>` lists the flags.

- `--json` prints exactly the API's JSON on stdout, and errors on stderr as
  `{"code", "message", "fields"}`. A delete prints what it deleted.
- Deletes ask for confirmation. Without a terminal, as in scripts, they fail
  unless you use `--yes`.
- `--server <address>` or `TICKETER_SERVER` picks another address than the local
  daemon's.
- The exit code is 0 if all is well, 1 for an error, 2 for a wrong command line,
  3 if something doesn't exist and 4 if the daemon can't be reached.
- Tables leave out control characters in ticket text, which could mislead you.

For completion of commands, ticket ids, projects and columns, load the output of
`ticketer completion zsh` (or `bash`, `fish`) when your shell starts; `ticketer
completion zsh -h` says how.

### The board in the terminal

```bash
ticketer tui                                     # --server <address> for another daemon
```

It needs the daemon, like the other commands. What agents and others change
shows up by itself, without moving you or touching a form you are filling in. If
the daemon stops, the board stays on the screen and it reconnects when it can. A
terminal of 80 by 24 is plenty, and 16 by 6 is the least. `NO_COLOR` works.

| Key                              | Action                                                   |
|----------------------------------|----------------------------------------------------------|
| `←/→` or `h`/`l`                 | Move between columns                                     |
| `↑/↓` or `j`/`k`                 | Move between tickets                                     |
| `PgUp`/`PgDn`, `g`/`G` or `Home`/`End` | Move by a screenful; first and last ticket         |
| `<` `>` or `[` `]`               | Move the ticket to the previous or next column           |
| `Enter` or `e`                   | Edit the ticket                                          |
| `v` or `Space`                   | View the ticket with its whole description               |
| `n`                              | Create a ticket in this column                           |
| `d`                              | Delete the ticket (confirms with `y`/`n`)                |
| `b`                              | Switch between the board and the backlog, which has the columns kept off the board |
| `p`                              | Switch project                                           |
| `r`                              | Refresh                                                  |
| `?`                              | Help                                                     |
| `q` or `Ctrl+C`                  | Quit; pending changes are saved first                    |

In the ticket form, `Tab` and `Shift+Tab` or `↑/↓` move between the fields, and
`←/→` changes an option. `Enter` goes to the next field and saves on the last
one, but starts a new line in the description. `Ctrl+S` saves, and `Esc` cancels.

### Connect an AI agent (in progress)

The daemon has its own MCP server, with the tools listed
[above](#available-mcp-tools) plus `move_ticket`, `list_columns`,
`create_column`, `update_column` and `list_events`. `list_tickets` and
`search_tickets` also take `limit`, `offset` and `summary` (no descriptions),
for big projects. Until the move to the daemon is finished, it uses the daemon's
own database, not the current app's, so add it under another name than the
current server.

```bash
make build    # builds ./ticketer

# Over HTTP; the daemon must be running (./ticketer daemon start)
claude mcp add --transport http ticketer-next http://127.0.0.1:7331/mcp

# Over stdio, for clients that only start commands
claude mcp add ticketer-next -- /absolute/path/to/ticketer mcp
```

`ticketer mcp` passes everything on to the daemon, and starts it if it isn't
running.

### Follow changes live

```bash
curl -N http://127.0.0.1:7331/api/v1/events/stream              # ?project=WEB for one project
```

This is a stream of [Server-Sent Events](https://developer.mozilla.org/en-US/docs/Web/API/Server-sent_events),
which browsers read with `EventSource`. Each is an event as `GET /api/v1/events`
shows it. An event named `reset` comes first when you are new or were away for
too long: read what you need from the API then, and go on from there. To
continue after a disconnect without missing anything, send the last id you got
as `Last-Event-ID`. [`api/spec.yaml`](api/spec.yaml) has the details.

### Webhooks

A webhook sends events to a URL of yours as they happen: tickets created,
updated, moved or deleted, and changes to projects and columns.

```bash
ticketer webhook create http://localhost:8080/hooks/ticketer --event ticket.moved \
  --project WEB --to-column done --generate-secret       # prints the secret once
ticketer webhook test 1                                  # send a sample event now
ticketer webhook deliveries 1                            # what was sent, and the answers
ticketer webhook redeliver 1 1                           # webhook 1, delivery 1
ticketer webhook update 1 --enabled=false                # pause it
```

`--event '*'` sends everything. `--project` and `--to-column` are optional;
`--to-column` picks the tickets that come into that column from another. While a
webhook is paused, its unsent deliveries are kept for later, and new events are
not sent. `test` exits with 1 if the receiver doesn't take the event.

The secret signs the requests. It and the values of extra headers are never
given as the value of a flag, where other users could see them:

| Secret              | Header                                | Where it comes from                      |
|---------------------|---------------------------------------|------------------------------------------|
| `--generate-secret` |                                       | A new one, printed once on stderr        |
| `--ask-secret`      | `--ask-header Authorization`          | You type it, and it isn't shown          |
| `--secret-file f`   | `--header-file f`, with `Name: value` lines | A file, or stdin for `-`           |
| `--secret-env NAME` | `--header-env Authorization=NAME`     | The environment variable `NAME`          |

`webhook update` also has `--no-secret` and `--remove-header <name>`; headers you
don't name stay. The API does the same:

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

[`api/spec.yaml`](api/spec.yaml) describes the `data` of every type. A test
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

Answer with any 2xx status within 10 seconds. Network errors, timeouts, 408,
429 and 5xx are retried with growing waits, from a second to an hour, up to
`retry_limit` times (8 by default). `Retry-After` is respected up to an hour.
Any other status fails for good, also a redirect. An event can arrive more than
once, and after a later one if it had to be retried, so skip event ids you have
handled and compare ids where the order matters.

This receiver checks the signature, and refuses requests over five minutes old
so that nobody can replay them. It needs only Python 3:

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

Good to know:

- The secret and the header values can't be read back, and are kept out of the
  logs and the delivery log. They are stored **as plain text** in the database,
  a file that only your user can read. So are the events in the delivery log.
- URLs must be `http` or `https`. Local and private addresses are fine, but
  link-local and cloud metadata addresses and the daemon itself are refused,
  also when a name resolves to them. `HTTP_PROXY` and similar variables are
  ignored, because behind a proxy that check isn't possible.
- The log keeps the last 500 finished deliveries per webhook, for as long as
  events are kept (`TICKETER_EVENT_RETENTION_DAYS`).

See [AGENTS.md](AGENTS.md) for the architecture and development commands.

---

## Project structure

```
ticketer/
├─ app/
│  ├─ page.tsx                      # Redirects to the first project's board
│  ├─ layout.tsx
│  ├─ globals.css                   # Tailwind v4 + blue/white theme
│  ├─ (app)/
│  │  ├─ layout.tsx                 # Sidebar shell
│  │  ├─ projects/[key]/page.tsx    # Board
│  │  ├─ projects/[key]/backlog/    # Backlog list page
│  │  ├─ projects/[key]/labels/     # Group-by-label page
│  │  └─ search/page.tsx            # Search results
│  └─ api/                          # REST routes: projects, tickets, labels
├─ components/
│  ├─ sidebar.tsx                   # Projects, search box, quick-create project
│  ├─ board.tsx                     # Board + drag-and-drop + group-by-label
│  ├─ backlog.tsx                   # Backlog list view
│  ├─ labels-view.tsx              # Tickets grouped by label
│  ├─ column.tsx                    # Droppable column
│  ├─ ticket-card.tsx               # Draggable card (type icon + label chips)
│  ├─ ticket-dialog.tsx             # Create/edit form (type, labels, …)
│  └─ ui/                           # coss-style primitives (button, input, dialog…)
├─ lib/
│  ├─ db.ts                         # SQLite connection + schema + seed
│  ├─ projects.ts                   # Project CRUD (shared by API & MCP)
│  ├─ tickets.ts                    # Ticket CRUD + search + labels (API & MCP)
│  └─ types.ts                      # Statuses, priorities, types, models
├─ bin/
│  ├─ ticketer.mjs                  # Unified CLI (serve / web / tui / mcp / app)
│  └─ lib/config.mjs                # Port resolution + server start/wait helpers
├─ tui/
│  ├─ index.tsx                     # TUI entry — ensures a server, renders the app
│  ├─ app.tsx                       # Ink kanban board + navigation
│  ├─ ticket-form.tsx               # Create/edit ticket form
│  └─ api.ts                        # HTTP client for the REST API
└─ mcp/
   └─ server.ts                     # stdio MCP server
```

---

## Mac app

The Mac app is a window for the [Go daemon](#go-daemon-in-progress), with the
whole `ticketer` program inside. It needs no Node and no project folder. It uses
the daemon's data, not that of the Next.js app.

- If the daemon runs, the app opens its page. If not, it offers to start it, and
  if that fails it says why and where the log is.
- Closing the window or quitting the app leaves the daemon running, so agents
  can go on using it. `ticketer daemon stop` stops it.
- If the daemon stops while the app is open, the app offers to start it again.
  It returns to the page you were on once the daemon is back.
- If the running daemon is another version than the one in the app, the app asks
  whether to restart it, once for each pair of versions.
- **Ticketer → Install “ticketer” Command in PATH** links `~/.local/bin/ticketer`
  to the program in the app. That folder needs no administrator password, unlike
  `/usr/local/bin`, but it may not be on your PATH; the app then says what to
  add. It never replaces anything but a link to Ticketer.app. The link breaks if
  you move the app: choose the menu item again.

### Build it

Needs Go, Node, pnpm and Rust (`rustup`, 1.90 or later).

```bash
make app
```

This produces, in `src-tauri/target/release/bundle`:

```
macos/Ticketer.app       about 36 MB
dmg/Ticketer_*.dmg       about 17 MB
```

> The app isn't signed with an Apple developer certificate, so macOS may refuse
> to open a downloaded copy. Right-click the app → **Open**, or run
> `xattr -dr com.apple.quarantine /path/to/Ticketer.app`.

[AGENTS.md](AGENTS.md#desktop-app) says how to try it next to an installed one.

---

## Configuration

Ticketer keeps its **settings** and **database** in
`~/Library/Application Support/Ticketer/` on macOS (override the whole directory
with `TICKETER_DATA_DIR`).

### Settings page

Open **Settings** from the sidebar to change:

- **Port** — the app runs on **5164** by default (chosen to avoid clashing with
  common dev servers). Change it here; restart the server to apply.
- **Database file** — absolute path to the SQLite file.

Settings are stored in `settings.json` next to the database and are shared by the
web server, the TUI, and the MCP server.

### Environment overrides

| Variable                | Effect                                                 |
|-------------------------|--------------------------------------------------------|
| `TICKETER_PORT`         | Override the port (also honors `PORT`)                 |
| `TICKETER_DB`           | Override the database file path                        |
| `TICKETER_DATA_DIR`     | Override the settings/database directory               |

```bash
TICKETER_PORT=7000 TICKETER_DB=/tmp/my-tickets.db pnpm start
```

Set the same values for `pnpm mcp` so both sides share one database.

---

## Scripts

| Command           | What it does                                       |
|-------------------|----------------------------------------------------|
| `pnpm dev`        | Start the Next.js dev server (port 5164)           |
| `pnpm build`      | Production build (standalone output)               |
| `pnpm start`      | Run the production build on the configured port    |
| `pnpm serve`      | Run the server headless via the CLI (`ticketer serve`) |
| `pnpm web`        | Start the server and open the browser (`ticketer web`) |
| `pnpm tui`        | Launch the terminal UI (`ticketer tui`)            |
| `pnpm ticketer …` | The unified CLI (`serve`, `web`, `tui`, `mcp`, `app`) |
| `pnpm mcp`        | Start the MCP server (stdio)                        |

---

Built with Next.js, coss ui, SQLite, dnd-kit, Tauri, and the Model Context
Protocol SDK. App icon: a tiny pixel-art robot carrying a bunch of tickets 🤖🎟️
