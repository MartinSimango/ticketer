# CLI Commands

<!-- Made from the help of the commands by "make generate". Don't edit it. -->

Every `ticketer` command and its flags. `ticketer help <command>` shows the same in the
terminal. Most commands need [the daemon](daemon.md) to run.

## Board

### `ticketer open`

Open the web UI in the browser.

| Flag | Description |
|------|-------------|
| `--server <address>` | Use the server at this address (default: `$TICKETER_SERVER`, or the local daemon). |

### `ticketer tui`

Show the board in the terminal, and change tickets with the keyboard. Press ? in it for the keys.

| Flag | Description |
|------|-------------|
| `--server <address>` | Use the server at this address (default: `$TICKETER_SERVER`, or the local daemon). |

## Tickets

### `ticketer ticket list`

List tickets by status, then position.

| Flag | Description |
|------|-------------|
| `--label <label>` | Only with this label. |
| `--project <project>` | Only this project. |
| `--status <column>` | Only this column. |

```bash
ticketer ticket list --project WEB --status in_progress
ticketer ticket list --project WEB --json | jq -r '.[].title'
```

### `ticketer ticket search <text>`

Find tickets by text in the id, title, description or labels.

| Flag | Description |
|------|-------------|
| `--label <label>` | Only with this label. |
| `--project <project>` | Only this project. |
| `--status <column>` | Only this column. |

```bash
ticketer ticket search login --project WEB
```

### `ticketer ticket show <ticket>`

Show a ticket with its description.

### `ticketer ticket create <project> <title>`

Create a ticket at the end of its column: the backlog, or the first column if there is no backlog, unless `--status` names another.

| Flag | Description |
|------|-------------|
| `--assignee <assignee>` | Who works on it. |
| `--description <description>` | Description. |
| `--description-file <file>` | Read the description from this file, or from stdin for `-`. |
| `--effort <effort>` | How much work it is: none, `low`, `medium` or `high`. |
| `--label <label>` | A label; repeat the flag, or separate labels with commas. |
| `--priority <priority>` | `low`, `medium`, `high` or `urgent`. |
| `--source <source>` | The source it is about, if the project has several. |
| `--status <column>` | The column to put it in. |
| `--type <type>` | `story`, `task`, `bug` or `epic`. |

```bash
ticketer ticket create WEB "Fix the login" --type bug --priority high --label auth
git log -1 --format=%b | ticketer ticket create WEB "Review this" --description-file -
```

### `ticketer ticket update <ticket>`

Change the given fields of a ticket. `--label` replaces all its labels. An empty value clears the description, the source, the assignee or the labels.

| Flag | Description |
|------|-------------|
| `--assignee <assignee>` | Who works on it. |
| `--description <description>` | Description. |
| `--description-file <file>` | Read the description from this file, or from stdin for `-`. |
| `--effort <effort>` | How much work it is: none, `low`, `medium` or `high`. |
| `--label <label>` | A label; repeat the flag, or separate labels with commas. |
| `--priority <priority>` | `low`, `medium`, `high` or `urgent`. |
| `--source <source>` | The source it is about, if the project has several. |
| `--status <column>` | The column to put it in. |
| `--title <title>` | Title. |
| `--type <type>` | `story`, `task`, `bug` or `epic`. |

```bash
ticketer ticket update WEB-001 --priority urgent --assignee ""
```

### `ticketer ticket move <ticket> <column>`

Move a ticket to a column, or within its column.

| Flag | Description |
|------|-------------|
| `--position <number>` | Place in the column, counted from 0 (default: the end). |

```bash
ticketer ticket move WEB-001 in_progress --position 0
```

### `ticketer ticket answer <ticket>`

Answer what agents asked about a ticket, one question after the other, and approve the spec that they proposed or say what is wrong with it. Each answer is saved at once, and Ctrl+D stops. This needs a terminal.

### `ticketer ticket refine <ticket>`

Let an agent find out what a ticket needs. It reads the code, asks you what is unclear, and proposes a spec; it changes nothing. This does what comes next: it starts the agent, or asks you what waits for your answer. config.lua says which agent. It needs the plugin refine, which comes with Ticketer: "ticketer plugin enable refine".

| Flag | Description |
|------|-------------|
| `--again` | Refine a ticket that was refined already, without asking. |
| `--discuss` | Open the agent's session in this terminal, to talk about the ticket. |

### `ticketer ticket delete <ticket>`

Delete a ticket.

| Flag | Description |
|------|-------------|
| `-y, --yes` | Don't ask for confirmation. |

### `ticketer label list`

List the labels in use with their ticket counts.

| Flag | Description |
|------|-------------|
| `--project <project>` | Only this project. |

## Questions

See [Questions](questions.md). `ticketer ticket answer` answers them.

### `ticketer questions`

List what agents wait for you to answer or approve: their questions about tickets, and the specs that they propose. "ticketer ticket answer" answers them.

| Flag | Description |
|------|-------------|
| `--project <project>` | Only this project. |
| `--json` | Print JSON, as the API gives it, also for errors. |
| `--server <address>` | Use the server at this address (default: `$TICKETER_SERVER`, or the local daemon). |

```bash
ticketer questions --project WEB
```

## Agents

See [Start an Agent from a Ticket](start-agent.md).

### `ticketer agent list`

List the agents that are at work on tickets, or wait for you. With `--all`, also the last one of each other ticket, and how it ended.

| Flag | Description |
|------|-------------|
| `--all` | Also those that have ended. |
| `--project <project>` | Only this project. |

```bash
ticketer agent list --project WEB
```

### `ticketer agent stop <ticket>`

Stop the agent that is at work on a ticket. What it changed stays, and so do its session and the place of the ticket.

### `ticketer agent attach <ticket>`

Open the session of a ticket's agent in this terminal, to see what it does or to talk to it. Claude can be joined while it is at work. The others can't: wait until they have ended, or stop them first.

### `ticketer usage <project>`

Show how many tokens the agents of a project used this day and month, and for which tickets. TOTAL is new input and output, without what came from a cache. Only agents that Ticketer started are counted. Gemini, Copilot and Cursor don't tell what they use.

| Flag | Description |
|------|-------------|
| `--json` | Print JSON, as the API gives it, also for errors. |
| `--server <address>` | Use the server at this address (default: `$TICKETER_SERVER`, or the local daemon). |

```bash
ticketer usage WEB
```

## Projects

### `ticketer project list`

List the projects.

### `ticketer project create <key> <name>`

Create a project. Its ticket ids start with the key.

```bash
ticketer project create WEB "Web App"
```

### `ticketer project show <project>`

Show a project.

### `ticketer project rename <project> <name>`

Change a project's name. The key stays.

### `ticketer project delete <project>`

Delete a project with its columns and tickets.

| Flag | Description |
|------|-------------|
| `-y, --yes` | Don't ask for confirmation. |

## Columns

List and change a project's columns. A column is named by its slug, such as `in_progress`, which is the status of its tickets and never changes.

### `ticketer column list <project>`

List a project's columns in order.

### `ticketer column create <project> <name>`

Add a column at the end.

| Flag | Description |
|------|-------------|
| `--off-board` | Keep it off the board, like the backlog. |

```bash
ticketer column create WEB "In Review"
```

### `ticketer column rename <project> <column> <name>`

Change a column's name. The slug stays.

```bash
ticketer column rename WEB in_review "Code Review"
```

### `ticketer column show <project> <column>`

Show a column on the board.

### `ticketer column hide <project> <column>`

Keep a column off the board, like the backlog.

### `ticketer column move <project> <column> <position>`

Move a column to a place, counted from 0.

```bash
ticketer column move WEB in_review 2
```

### `ticketer column delete <project> <column>`

Delete a column.

| Flag | Description |
|------|-------------|
| `--move-to <column>` | Column that takes its tickets; needed if it has any. |
| `-y, --yes` | Don't ask for confirmation. |

```bash
ticketer column delete WEB in_review --move-to done
```

## Sources

List and change where a project's code is. A source is a folder, and optionally the address of its Git repository. It is named by its slug, which never changes. See [Sources](sources.md).

### `ticketer source list <project>`

List where a project's code is.

### `ticketer source add <project> <folder>`

Add a folder with the project's code. Ticketer only remembers where it is, and changes nothing in it.

| Flag | Description |
|------|-------------|
| `--git <address>` | Address of its Git repository, without a password or token. |
| `--name <name>` | Name (default: the folder's). |

```bash
ticketer source add WEB .
ticketer source add WEB ~/code/shop --name Shop --git git@github.com:ada/shop.git
```

### `ticketer source update <project> <source>`

Change the given fields of a source. The slug stays.

| Flag | Description |
|------|-------------|
| `--git <address>` | Address of its Git repository; empty for none. |
| `--name <name>` | Name. |
| `--path <folder>` | The folder. |

```bash
ticketer source update WEB shop --path ~/work/shop --git ""
```

### `ticketer source delete <project> <source>`

Forget a source. The folder stays as it is, and so do the tickets, which then don't name a source any more.

| Flag | Description |
|------|-------------|
| `-y, --yes` | Don't ask for confirmation. |

## Automations

Manage automation rules, and see what they did. An automation is a file with rules, in `automations/` in the config directory, `~/.ticketer` by default. Only those you enable run. See [Automation Rules](automations.md).

### `ticketer automation list`

List the automations with their rules, and what is wrong with them.

### `ticketer automation enable <automation>`

Grant an automation what it asks for, and load it. It shows the permissions and asks first. Without a terminal, `--allow` has to name exactly what it asks for.

| Flag | Description |
|------|-------------|
| `--allow <permission>` | Don't ask, and grant this permission; repeat it for each one the automation asks for, or use none if it asks for nothing. |

```bash
ticketer automation enable triage
ticketer automation enable triage --allow tickets:read --allow tickets:write
```

### `ticketer automation disable <automation>`

Stop an automation at once, until it is enabled again.

### `ticketer automation reload [automation]`

Load an automation again after changing it, or all of them. One that can't be loaded goes on as it was. It exits with 1 if something is wrong with one.

### `ticketer automation history [automation]`

List what rules did, newest first.

| Flag | Description |
|------|-------------|
| `--before <run>` | Only those before the run with this id. |
| `--limit <number>` | At most this many, up to 500 (default: 100). |
| `--rule <rule>` | Only this rule. |
| `--status <status>` | Only `running`, `retrying`, `succeeded`, `failed` or `cancelled`. |

```bash
ticketer automation history triage --status failed
```

## Plugins

Manage Lua plugins, and what they may do. They are the files in `plugins/` in the config directory, `~/.ticketer` by default, and those in built-in/, which come with Ticketer. Only those you enable run. See [Lua Plugins](lua.md).

### `ticketer plugin list`

List the plugins: what they are for, what they ask for and what is wrong.

### `ticketer plugin enable <plugin>`

Grant a plugin what it asks for, and load it. It shows the permissions and asks first. Without a terminal, `--allow` has to name exactly what the plugin asks for.

| Flag | Description |
|------|-------------|
| `--allow <permission>` | Don't ask, and grant this permission; repeat it for each one the plugin asks for, or use none if it asks for nothing. |

```bash
ticketer plugin enable notify
ticketer plugin enable notify --allow tickets:read --allow network:hooks.example.com
```

### `ticketer plugin disable <plugin>`

Stop a plugin at once, until it is enabled again.

### `ticketer plugin reload [plugin]`

Load a plugin again after changing it, or all of them. One that can't be loaded goes on as it was. It exits with 1 if something is wrong with a plugin.

### `ticketer run <script>`

Run a Lua script once in the daemon, and print what it logs. It runs in the sandbox of plugins and may do only what `--allow` says. Use `-` to read it from stdin. It exits with 1 if the script fails.

| Flag | Description |
|------|-------------|
| `--allow <permission>` | Let the script do this: `tickets:read`, `tickets:write`, `projects:read`, `projects:write`, agents:start or `network:<host>`; repeat the permission flag for each. |
| `--json` | Print JSON, as the API gives it, also for errors. |
| `--server <address>` | Use the server at this address (default: `$TICKETER_SERVER`, or the local daemon). |

```bash
ticketer run ./report.lua --allow tickets:read
ticketer run ./cleanup.lua --allow tickets:read --allow tickets:write
```

## Webhooks

See [Webhooks](webhooks.md).

### `ticketer webhook list`

List the webhooks.

### `ticketer webhook show <webhook>`

Show a webhook, without its secret and header values.

### `ticketer webhook create <url>`

Create a webhook: from now on, events of the types given with `--event` are sent to the URL. Secrets and header values can't be read back.

| Flag | Description |
|------|-------------|
| `--ask-header <name>` | Ask for the value of the request header with this name, without showing it. |
| `--ask-secret` | Ask for the secret to sign requests with, without showing it. |
| `--enabled` | Whether it sends anything; `--enabled=false` pauses it. |
| `--event <type>` | Event type to send, or `*` for all; repeat it, or separate types with commas. |
| `--generate-secret` | Make a new secret and print it once, on stderr. |
| `--header-env <name=variable>` | Take a header's value from an environment variable: name=variable. |
| `--header-file <file>` | Read request headers from this file, or from stdin for `-`; one `Name: value` per line. |
| `--project <project>` | Send only this project's events. |
| `--retry-limit <number>` | How often to retry a delivery, up to 20 (default: 8 for a new webhook). |
| `--secret-env <variable>` | Take the secret from the environment variable with this name. |
| `--secret-file <file>` | Read the secret from this file, or from stdin for `-`. |
| `--to-column <column>` | Of `ticket.moved`, send only moves into this column. |

```bash
ticketer webhook create http://localhost:8080/hook --event ticket.moved --project WEB --to-column done
ticketer webhook create http://localhost:8080/hook --event '*' --generate-secret
ticketer webhook create http://localhost:8080/hook --event '*' --header-env Authorization=HOOK_AUTH
```

### `ticketer webhook update <webhook>`

Change the given fields of a webhook. Headers that aren't named stay as they are. An empty `--project` or `--to-column` stands for all of them.

| Flag | Description |
|------|-------------|
| `--ask-header <name>` | Ask for the value of the request header with this name, without showing it. |
| `--ask-secret` | Ask for the secret to sign requests with, without showing it. |
| `--enabled` | Whether it sends anything; `--enabled=false` pauses it. |
| `--event <type>` | Event type to send, or `*` for all; repeat it, or separate types with commas. |
| `--generate-secret` | Make a new secret and print it once, on stderr. |
| `--header-env <name=variable>` | Take a header's value from an environment variable: name=variable. |
| `--header-file <file>` | Read request headers from this file, or from stdin for `-`; one `Name: value` per line. |
| `--no-secret` | Stop signing requests. |
| `--project <project>` | Send only this project's events. |
| `--remove-header <name>` | Remove the request header with this name. |
| `--retry-limit <number>` | How often to retry a delivery, up to 20 (default: 8 for a new webhook). |
| `--secret-env <variable>` | Take the secret from the environment variable with this name. |
| `--secret-file <file>` | Read the secret from this file, or from stdin for `-`. |
| `--to-column <column>` | Of `ticket.moved`, send only moves into this column. |
| `--url <url>` | Where to send events. |

```bash
ticketer webhook update 1 --enabled=false
ticketer webhook update 1 --ask-secret --remove-header Authorization
```

### `ticketer webhook delete <webhook>`

Delete a webhook and its deliveries.

| Flag | Description |
|------|-------------|
| `-y, --yes` | Don't ask for confirmation. |

### `ticketer webhook test <webhook>`

Send a sample event now; exits with 1 if the receiver doesn't take it.

### `ticketer webhook deliveries <webhook>`

List what a webhook sent, newest first.

| Flag | Description |
|------|-------------|
| `--before <delivery>` | Only those before the delivery with this id. |
| `--limit <number>` | At most this many, up to 500 (default: 100). |
| `--status <status>` | Only `pending`, `succeeded` or `failed`. |

```bash
ticketer webhook deliveries 1 --status failed
```

### `ticketer webhook redeliver <webhook> <delivery>`

Send a delivery again.

## Daemon

See [The Daemon](daemon.md).

### `ticketer daemon start`

Start the daemon, unless it is running.

| Flag | Description |
|------|-------------|
| `--json` | Print JSON, as the API gives it, also for errors. |

### `ticketer daemon stop`

Stop the daemon.

### `ticketer daemon restart`

Stop the daemon and start it again.

| Flag | Description |
|------|-------------|
| `--json` | Print JSON, as the API gives it, also for errors. |

### `ticketer daemon status`

Show whether it is running; exits with 4 if it doesn't answer.

| Flag | Description |
|------|-------------|
| `--json` | Print JSON, as the API gives it, also for errors. |

### `ticketer daemon install`

Start the daemon now and at every login (macOS).

### `ticketer daemon uninstall`

Stop starting it at login (macOS).

### `ticketer serve`

Run the server in the foreground.

## Other

### `ticketer mcp`

Serve MCP over stdio, for AI agents that start a command.

### `ticketer link`

Put this ticketer on your PATH, with a symbolic link to it. Only a link to Ticketer.app is ever replaced. On Windows it adds the folder that this ticketer is in to your PATH instead. `--remove` undoes it, and leaves everything else as it is.

| Flag | Description |
|------|-------------|
| `--dir <directory>` | The directory for the link (default `~/.local/bin`). |
| `--remove` | Take this ticketer off your PATH again. |
| `--json` | Print JSON, as the API gives it, also for errors. |

### `ticketer import`

Copy the projects and tickets of the old Ticketer app, which kept them in `tickets.db`, into an empty database. The old database is only read, and the old app can stay open.

| Flag | Description |
|------|-------------|
| `--dry-run` | Check the import and show the counts, but write nothing. |
| `--from <database>` | The old database (default: the one the old app uses). |

### `ticketer completion <shell>`

Print a script that completes commands, ticket ids, projects and columns in bash, zsh, fish or
PowerShell. `ticketer completion zsh -h` says how to load it.

### `ticketer version`

Show the versions of this command and of the daemon. They differ if the daemon has been running since before an upgrade. For scripts, `--version` instead of a command prints only the version of this command.

| Flag | Description |
|------|-------------|
| `--json` | Print JSON, as the API gives it, also for errors. |
| `--server <address>` | Use the server at this address (default: `$TICKETER_SERVER`, or the local daemon). |

## Global Options

Commands that read or change the board accept these.

| Flag | Description |
|------|-------------|
| `--json` | Print JSON, as the [HTTP API](http-api.md) gives it. Errors go to stderr as `{"code", "message", "fields"}`. |
| `--server <address>` | Use the server at this address. Defaults to `$TICKETER_SERVER`, or the local daemon. |
| `-h, --help` | Show the help of the command. Every command has it. |

## Exit Codes

| Code | Meaning |
|------|---------|
| `0` | All is well |
| `1` | An error |
| `2` | A wrong command line, or a delete in a script without `--yes` |
| `3` | Something doesn't exist |
| `4` | The daemon can't be reached |
