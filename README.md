# Ticketer

An AI-extensible Kanban ticketing system that runs on your own computer. Agents such
as Claude Code work on the same tickets as you, over MCP. You extend it with Lua
plugins and automation rules, which an agent can write for you, and none of them runs
before you allow it.

One program, `ticketer`, keeps your tickets in a local SQLite file and serves them to
everything that uses them:

- a **web UI** and a **Mac app**, with drag and drop
- a **command line** and a **board in the terminal**
- an **MCP server** for AI agents, which can also run the actions that plugins offer
- **Lua plugins** and **automation rules**
- an **HTTP API**, a **live event stream** and **webhooks**

Whatever changes a ticket, all the others show it at once.

Each project has a key, such as `WEB`, and its tickets are `WEB-001`, `WEB-002`
and so on. A ticket has a title, a description, a type (story, task, bug or epic),
a priority, an assignee, labels, and a status: the column it is in. A new project
has Backlog, Todo, In Progress, Under Review and Done. You can add, rename,
reorder, hide and delete columns.

## Install

Download it from the
[latest release](https://github.com/MartinSimango/ticketer/releases/latest). It
needs nothing else, neither Go nor Node. If you have Go and don't need the web UI,
you can also use [`go install`](#with-go-install).

| File                          | For                                               |
|-------------------------------|---------------------------------------------------|
| `Ticketer.dmg`                | Any Mac: the [Mac app](#mac-app), with the `ticketer` program inside |
| `ticketer-macos-arm64.tar.gz` | The program alone, for a Mac with Apple silicon   |
| `ticketer-macos-amd64.tar.gz` | The same, for a Mac with an Intel processor       |
| `ticketer-linux-amd64.tar.gz` | Linux on a 64-bit PC (`uname -m` says `x86_64`)   |
| `ticketer-linux-arm64.tar.gz` | Linux on 64-bit ARM (`aarch64`)                   |

### With the app, on a Mac

1. Download `Ticketer.dmg`, and [`checksums.txt`](#check-a-download) if you want to
   check it.
2. Open it, and drag Ticketer to Applications.
3. Open Ticketer from Applications. macOS refuses, because the app isn't signed
   with an Apple developer certificate, so Apple hasn't checked it. Choose
   **Done**, not **Move to Trash**.
4. Open System Settings → **Privacy & Security**, scroll down to **Security**, and
   click **Open Anyway** next to the message about Ticketer. Confirm with your
   password. The button is there for about an hour after step 3.

macOS remembers this until you install another version. Right-click → **Open**,
which older versions of macOS had for this, no longer works since macOS 15. If you
prefer the terminal, this takes the mark off that makes macOS check a download, and
replaces steps 3 and 4. Only do it if you trust the file:

```bash
xattr -dr com.apple.quarantine /Applications/Ticketer.app
```

For the `ticketer` command in the terminal, choose **Ticketer → Install
“ticketer” Command in PATH** in the app.

### The program alone

This is for a Mac with Apple silicon; for others, change the name of the file:

```bash
curl -fLO https://github.com/MartinSimango/ticketer/releases/latest/download/ticketer-macos-arm64.tar.gz
tar -xzf ticketer-macos-arm64.tar.gz ticketer
mkdir -p ~/.local/bin
mv ticketer ~/.local/bin/
ticketer version
```

The archive also holds `THIRD_PARTY_LICENSES.txt`, the licences of the software that
Ticketer contains. The command above leaves it there. In the Mac app it is in
`Contents/Resources`.

If the shell doesn't find `ticketer`, `~/.local/bin` isn't on your PATH. For zsh,
add `export PATH="$HOME/.local/bin:$PATH"` to `~/.zshrc`, and open a new terminal.

macOS doesn't stop a program that you download and unpack in the terminal, as here.
If you unpack it in the Finder it does, and step 4 above helps.

### With go install

You need Go 1.27 or later:

```bash
go install github.com/MartinSimango/ticketer/cmd/ticketer@latest
ticketer version
```

**This has no web UI**, because Go can't build that part. All the rest is there: the
command line, the board in the terminal, MCP, the API, plugins and automation rules.
For the web UI, take a download or [build it](#build-it).

The program goes to `~/go/bin`, unless you set `GOBIN` or `GOPATH`. If the shell
doesn't find `ticketer`, add `export PATH="$HOME/go/bin:$PATH"` to `~/.zshrc`, and open
a new terminal.

### Check a download

In the folder with the download:

```bash
curl -fLO https://github.com/MartinSimango/ticketer/releases/latest/download/checksums.txt
shasum -a 256 --ignore-missing -c checksums.txt
```

It must say `OK` after the name of your file. On Linux without `shasum`, use
`sha256sum` instead of `shasum -a 256`.

### Build it

You need Go 1.27, Node 24 and pnpm:

```bash
git clone https://github.com/MartinSimango/ticketer.git
cd ticketer
make build
./ticketer link
```

This makes `./ticketer`, one file with everything in it, and links it into
`~/.local/bin`. `link` says what to do if that folder isn't on your PATH.

### Upgrade

Your tickets and settings stay. A new version may change the database when it first
starts, so if you may want to go back, [copy it](#data-and-settings) first.

**The Mac app:** quit it, and drag the new one to Applications, over the old one.
macOS asks again, as the first time. The daemon of the old version is still running
then: when you open the app it says so, and offers to restart it. If you say no, it
goes on with the old one.

**The program alone:** put the new one in place of the old one, as above, or run
`go install` again. The daemon runs the old one until you restart it:

```bash
ticketer daemon restart
ticketer daemon status    # shows the version that runs
```

Programs that use Ticketer over MCP carry on by themselves.

### Uninstall

```bash
ticketer daemon uninstall               # only on a Mac: no longer start at login
ticketer daemon stop
claude mcp remove --scope user ticketer # if you added it to Claude Code
rm ~/.local/bin/ticketer                # the program, or the link to it
rm ~/go/bin/ticketer                    # the same after go install
```

Then move Ticketer.app to the Trash, if you have it.

**Your tickets stay**, in the [data folder](#data-and-settings), and a later
Ticketer finds them there. To get rid of them too, delete that folder; there is no
other copy. Your plugins are in `~/.config/ticketer`, and the app leaves a few small
files in folders called `com.ticketer.ticketer` in `~/Library`.

## Start

```bash
ticketer daemon start
ticketer project create WEB "Web App"
ticketer ticket create WEB "Fix the login" --type bug --priority high --label auth
ticketer open
```

The last command opens the board, http://127.0.0.1:7331, in your browser.

The daemon is the part that runs in the background and owns the data. The other
commands need it.

| Command              | What it does                                                  |
|----------------------|---------------------------------------------------------------|
| `daemon start`       | Start it, unless it runs                                      |
| `daemon status`      | Address, pid, version and uptime; exits with 4 if it doesn't answer |
| `daemon restart`     | Restart it, for example after changing the settings           |
| `daemon stop`        | Stop it                                                       |
| `daemon install`     | macOS: start it now and at every login                        |
| `daemon uninstall`   | Undo that, and stop it                                        |
| `serve`              | Run it in the foreground instead                              |

`start`, `restart` and `status` print the status as JSON with `--json`.

`install` creates `~/Library/LaunchAgents/com.ticketer.daemon.plist`, which runs
the `ticketer` you installed from, with the `TICKETER_*` variables set at that
moment. Run it again after moving the program or to change the variables. macOS
then restarts the daemon if it crashes; `stop` stops it until the next `start` or
login.

## Web UI

| Page                      | What it shows                                               |
|---------------------------|-------------------------------------------------------------|
| `/projects/WEB`           | The board. Drag tickets, group them by label, filter by label, and change the columns |
| `/projects/WEB/backlog`   | The columns that are kept off the board, as a list          |
| `/projects/WEB/labels`    | The tickets by label                                        |
| `/search?q=login`         | Search; the box in the sidebar searches the current project |
| `/settings`               | Port, database file and allowed origins                     |

Open pages follow what others do. After the daemon was away, they catch up by
themselves.

## Mac app

A window for the daemon's page, with the whole `ticketer` program inside.
[Install](#install) says how to get it.

- If the daemon runs, the app opens its page. If not, it offers to start it, and
  if that fails it says why and where the log is.
- Closing the window or quitting the app leaves the daemon running, so agents can
  go on using it. `ticketer daemon stop` stops it.
- If the daemon stops while the app is open, the app offers to start it again. It
  returns to the page you were on once the daemon is back.
- If the running daemon is another version than the one in the app, the app asks
  whether to restart it, once for each pair of versions.
- **Ticketer → Install “ticketer” Command in PATH** links `~/.local/bin/ticketer`
  to the program in the app, like `ticketer link`. It never replaces anything but a
  link to Ticketer.app. The link breaks if you move the app: choose the menu item
  again.

To build it yourself you also need Rust 1.90 or later. This makes the app for your
kind of Mac, and its DMG, in `src-tauri/target/release/bundle`:

```bash
make app
```

## Command line

```bash
ticketer ticket create WEB "Release notes" --status todo --description-file notes.md
git log -1 --format=%b | ticketer ticket create WEB "Review this" --description-file -
ticketer ticket list --project WEB --status todo
ticketer ticket search login
ticketer ticket show WEB-001
ticketer ticket update WEB-001 --assignee Ada --label auth,urgent
ticketer ticket move WEB-001 in_progress --position 0
ticketer ticket delete WEB-003
ticketer ticket list --project WEB --json | jq -r '.[].title'
```

`update --label` replaces all labels. `move` puts the ticket at the end of the
column unless you give a position. `delete` asks first.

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
| `plugin list`, `enable`, `disable`, `reload`     | See [Lua plugins](#lua-plugins)                     |
| `automation list`, `enable`, `disable`, `reload`, `history` | See [Automation rules](#automation-rules) |
| `run <script>`                                   | Run a Lua script once; see [Lua plugins](#lua-plugins) |
| `tui`                                            | The board in the terminal; see [Terminal UI](#terminal-ui) |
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
`ticketer completion zsh` (or `bash`, `fish`) when your shell starts;
`ticketer completion zsh -h` says how.

## Terminal UI

```bash
ticketer tui
```

It needs the daemon, like the other commands. What agents and others change shows
up by itself, without moving you or touching a form you are filling in. If the
daemon stops, the board stays on the screen and it reconnects when it can. A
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

## AI agents (MCP)

For **Claude Code**, add the server once, for all projects:

```bash
claude mcp add --scope user ticketer -- /absolute/path/to/ticketer mcp
```

The path is what `command -v ticketer` prints, or
`/Applications/Ticketer.app/Contents/MacOS/ticketer` for the Mac app. Call it
`ticketer`, because that name is part of the tools' names.

`ticketer mcp` speaks MCP over stdio. It passes everything on to the daemon, and
starts it if it isn't running.

**Other programs** that start a command take the same one. Many, such as Claude
Desktop, have a JSON file for it:

```json
{
  "mcpServers": {
    "ticketer": {
      "command": "/absolute/path/to/ticketer",
      "args": ["mcp"]
    }
  }
}
```

The daemon also serves MCP over HTTP, at `http://127.0.0.1:7331/mcp`. It must be
running then:

```bash
claude mcp add --scope user --transport http ticketer http://127.0.0.1:7331/mcp
```

[SKILL.md](SKILL.md) tells an agent how to work with tickets. To use it in Claude
Code, copy it to `~/.claude/skills/ticketer/SKILL.md`.

Then ask for things such as *"Create an urgent bug in WEB: the login fails on
Safari"*, *"What is in progress?"* or *"Move WEB-003 to under review"*.

| Tool             | What it does                                    | Arguments |
|------------------|-------------------------------------------------|-----------|
| `list_projects`  | List projects                                   | |
| `create_project` | Create a project                                | `key`, `name` |
| `delete_project` | Delete a project **and all its tickets**        | `id` |
| `list_tickets`   | List tickets                                    | `project?`, `status?`, `label?`, `limit?`, `offset?`, `summary?` |
| `search_tickets` | Search ids, titles, descriptions and labels     | `q`, and those of `list_tickets` |
| `get_ticket`     | Get one ticket                                  | `id` |
| `create_ticket`  | Create a ticket                                 | `project`, `title`, `description?`, `type?`, `status?`, `priority?`, `assignee?`, `labels?` |
| `update_ticket`  | Change fields; `labels` replaces all of them    | `id`, `title?`, `description?`, `type?`, `status?`, `priority?`, `assignee?`, `labels?` |
| `move_ticket`    | Move to a column, and to a place in it          | `id`, `status`, `position?` |
| `delete_ticket`  | Delete a ticket                                 | `id` |
| `list_labels`    | List labels with counts                         | `project?` |
| `list_columns`   | List a project's columns                        | `project` |
| `create_column`  | Add a column                                    | `project`, `name`, `on_board?` |
| `update_column`  | Rename, show or hide a column                   | `project`, `slug`, `name?`, `on_board?` |
| `list_events`    | List what changed                               | `after?`, `type?`, `project?`, `entity_id?`, `limit?` |
| `list_actions`   | List what [plugins](#lua-plugins) offer to do with a ticket | |
| `run_action`     | Run one of those on a ticket                    | `action`, `id`, `config?` |

A project is given by its key (`WEB`) or id (`PROJ-1`). Types are `story`, `task`,
`bug` and `epic`; priorities are `low`, `medium`, `high` and `urgent`; a status is
the slug of one of the project's columns. `summary` leaves the descriptions out,
for big projects.

## HTTP API

```bash
curl 'http://127.0.0.1:7331/api/v1/tickets?project=WEB&status=todo'
curl http://127.0.0.1:7331/api/v1/tickets -H 'Content-Type: application/json' \
  -d '{"project": "WEB", "title": "Ship v1", "labels": ["release"]}'
```

[`api/spec.yaml`](api/spec.yaml) (OpenAPI 3.0) describes all of it. The daemon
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

The API has no authentication, so the daemon listens on 127.0.0.1 only and
answers only requests addressed to `localhost`, `127.0.0.1` or `[::1]`. Web pages
can use it only from its own origin or an allowed one. Request bodies must be
`application/json`, up to 5 MiB.

## Follow changes live

```bash
curl -N http://127.0.0.1:7331/api/v1/events/stream
```

This is a stream of [Server-Sent Events](https://developer.mozilla.org/en-US/docs/Web/API/Server-sent_events),
which browsers read with `EventSource`. `?project=WEB` gives those of one project.
Each is an event as `GET /api/v1/events` shows it. An event named `reset` comes
first when you are new or were away for too long: read what you need from the API
then, and go on from there. To continue after a disconnect without missing
anything, send the last id you got as `Last-Event-ID`.
[`api/spec.yaml`](api/spec.yaml) has the details.

## Webhooks

A webhook sends events to a URL of yours as they happen: tickets created,
updated, moved or deleted, and changes to projects and columns.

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

## Lua plugins

Ticketer can run your own Lua scripts, each in a sandbox and with only the
permissions you granted. They react to events, work on tickets, run timers, post to
other programs, and offer actions that you or an agent run on a ticket.
[docs/lua.md](docs/lua.md) describes them, and [docs/plugins](docs/plugins) has
examples.

```bash
ticketer plugin list
ticketer plugin enable notify                    # shows what it may do, and asks
ticketer plugin reload notify                    # after you changed it
ticketer plugin disable notify
ticketer run ./report.lua --allow tickets:read   # a script, once, without enabling it
```

The plugins are in `~/.config/ticketer/plugins`. None runs before you enable it, and
agents can't enable one over MCP.

## Automation rules

A rule runs an action when something happens: assign each new bug to Ada, send a
webhook when a ticket is done, or have a plugin create a branch when work on it
starts. Rules are Lua files in `~/.config/ticketer/automations`, with the sandbox and
the permissions of plugins. [docs/automations.md](docs/automations.md) describes them.

```lua
ticketer.permissions{ "tickets:read", "tickets:write" }

ticketer.automation{
  name = "assign-bugs",
  on = "ticket.created",
  when = { project = "WEB", type = "bug" },
  run = "ticket.update",
  config = { assignee = "ada" },
}
```

```bash
ticketer automation enable triage    # shows what automations/triage.lua may do, and asks
ticketer automation history triage   # what its rules did, and why one failed
```

## Data and settings

Everything is in one folder: `~/Library/Application Support/Ticketer` on macOS,
and `$XDG_DATA_HOME/Ticketer` or `~/.local/share/Ticketer` on Linux.

| File                    | What it is                                                  |
|-------------------------|-------------------------------------------------------------|
| `ticketer.db`           | Your tickets. Stop the daemon before you copy it, and copy `ticketer.db-wal` too if there is one |
| `config/settings.json`  | The settings                                                |
| `config/plugins.json`   | Which plugins you allowed, and what                         |
| `config/automations.json` | The same for files with automation rules                  |
| `logs/ticketer.log`     | The log. It never holds ticket contents                     |
| `logs/stderr.log`       | The errors that ended a background daemon                   |

One data folder has at most one daemon.

The port, database file and allowed origins can be set on the Settings page of the
web UI, or with `PATCH /api/v1/settings`. Changes need a restart. These variables
win over the settings:

| Variable                        | Default                             | What it sets                |
|---------------------------------|-------------------------------------|-----------------------------|
| `TICKETER_PORT`                 | `7331`                              | Port, always on 127.0.0.1   |
| `TICKETER_DATA_DIR`             | see above                           | Data folder                 |
| `TICKETER_CONFIG_DIR`           | `~/.config/ticketer`                | Your [Lua plugins](docs/lua.md), their settings, and your [automation rules](docs/automations.md) |
| `TICKETER_DATABASE`             | `ticketer.db` in the data folder    | Database file               |
| `TICKETER_ALLOWED_ORIGINS`      | none                                | Other web origins that may use the API, separated by commas |
| `TICKETER_LOG_LEVEL`            | `info`                              | `debug`, `info`, `warn` or `error` |
| `TICKETER_EVENT_RETENTION_DAYS` | `30`                                | How long events are kept    |
| `TICKETER_SERVER`               | the local daemon                    | Address the commands use    |

## Development

`make run` serves on port 7331, with its data in `./.data` instead of your own:

```bash
make run
```

For the web UI, which is in [`apps/web`](apps/web), run Vite next to it in another
terminal, and open http://127.0.0.1:7332:

```bash
cd apps/web
pnpm install
pnpm dev
```

`make build-go` builds without the web UI, and needs only Go. `make test` and
`make test-integration` run the tests. [AGENTS.md](AGENTS.md) has the
architecture, the conventions and the other commands.
