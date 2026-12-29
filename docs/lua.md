# Lua plugins

Ticketer can run your own Lua scripts, called plugins. The daemon runs them,
each in a sandbox of its own.

A plugin can react to changes, work on tickets by itself every now and then, tell
other programs, and offer [actions](#actions) that you or an agent run on a
ticket. [Functions](#functions) lists all it can do. Complete plugins to start from
are in [plugins/](plugins). A script that you only need now and then doesn't have to
be a plugin: see [Running a script once](#running-a-script-once). If all you want is to
run an action when something happens, write a [rule](automations.md) instead.

## Files

```
~/.config/ticketer/
  config.lua              settings for your plugins
  plugins/
    notify.lua            a plugin in one file
    standup/init.lua      a plugin in a directory
    standup/lib/dates.lua a module of it: require("lib.dates")
```

`TICKETER_CONFIG_DIR` picks another directory. All of it is optional, and
Ticketer never writes there. Files and directories whose name starts with a dot
are ignored.

`require` only finds modules in the plugin's own directory. A link that leads
out of it doesn't work.

## A plugin

```lua
ticketer.plugin{
  name = "notify",
  permissions = { "tickets:read", "network:hooks.example.com" },
}

ticketer.on("ticket.created", function(event)
  assert(ticketer.webhook.post("https://hooks.example.com/tickets", {
    channel = ticketer.config.channel,
    text = "New: " .. event.data.ticket.title,
  }))
end)
```

`ticketer.plugin{...}` has to be the first statement. It is optional: without
it, the plugin has the name of its file or directory, and no permissions. Its
values must be written out, because Ticketer reads them **without running the
script**. Nothing in a plugin runs before you have enabled it.

Put this in `~/.config/ticketer/plugins/notify.lua`, and enable it:

```
$ ticketer plugin enable notify
The plugin notify, plugins/notify.lua, asks to:
  - send anything it can read to hooks.example.com, on ports 80 and 443 (network:hooks.example.com)
  - read all tickets, and see each change to them (tickets:read)
Whoever can change this file can use what you grant, without you being asked again.
Enable it? [y/N]
```

A name has up to 64 letters, digits, dots, dashes and underscores. If two files
use the same name, the one you enabled keeps it.

| Always there | |
| --- | --- |
| `ticketer.config` | The plugin's own settings from `config.lua`, or an empty table |
| `ticketer.log.info`, `.warn`, `.error` | Write to the daemon's log, with the plugin's name. `print` is the same as `info` |

The log is `logs/ticketer.log` in the data directory. A message is cut off after
2 KiB. A plugin can write 50 at once and 5 a second after that; the log says how
many were dropped. Ticketer itself keeps ticket contents out of its log, and
what you log is up to you. The message of an error that your script throws is
logged too, so don't put a ticket's text or a secret address in it.

## Commands

| Command | |
| --- | --- |
| `ticketer plugin list` | The plugins, their state, what they ask for and what is wrong |
| `ticketer plugin enable <plugin>` | Show the permissions, ask, and load it |
| `ticketer plugin disable <plugin>` | Stop it at once, until it is enabled again |
| `ticketer plugin reload [plugin]` | Load it again after a change, or all plugins |
| `ticketer run <script>` | Run a script that isn't a plugin, [once](#running-a-script-once) |

All take `--json`. `enable` and `reload` exit with 1 if the plugin doesn't work.

Without a terminal, `enable` can't ask. Then name exactly what the plugin asks for,
or it is refused: `--allow tickets:read --allow network:hooks.example.com`, or
`--allow none` if it asks for nothing.

Agents can't do any of this over MCP. They can only see and run the actions of
plugins that you enabled.

## Settings

`config.lua` returns a table with a table for each plugin, by name:

```lua
return {
  notify = { channel = "#dev" },
}
```

It runs in the same sandbox, without any permissions and without
`ticketer.config`. A plugin sees only its own table. If there is a mistake in
`config.lua`, no plugin is loaded until it is corrected; those that are running
go on as they were.

## Permissions

| Permission | |
| --- | --- |
| `tickets:read`, `tickets:write` | Tickets, and the events about them |
| `projects:read`, `projects:write` | Projects and their columns |
| `network:<host>` | Requests to exactly this host, on ports 80 and 443 |
| `network:<host>:<port>` | Requests to this host on this port only |

There are no wildcards: `network:example.com` doesn't cover `api.example.com`.

You grant permissions by enabling the plugin, after seeing its list. A plugin
that asks for nothing has to be enabled too. What you decided is in
`config/plugins.json` in the data directory, out of reach of plugins.

- **It asks for more than you granted:** it stops at the next reload, also the
  version that was running, until you enable it again.
- **It asks for less:** it goes on, with less.
- **Only its code changes:** it goes on. You granted the permissions to the
  file, not to one version of it. So enable only plugins whose author, and
  whoever else can write to the directory, you trust with those permissions.
- **Another file takes over its name:** it gets nothing until you enable it.

A function that needs a permission the plugin doesn't have throws an error that
names it.

## Functions

| Function | Permission |
| --- | --- |
| [`ticketer.on(event, callback)`](#events) | `tickets:read` for `ticket.*`, `projects:read` for `project.*` and `column.*` |
| [`ticketer.ticket.get(id)`](#tickets) | `tickets:read` |
| [`ticketer.ticket.list(filter)`](#tickets) | `tickets:read` |
| [`ticketer.ticket.create(fields)`](#tickets) | `tickets:write` |
| [`ticketer.ticket.update(id, fields)`](#tickets) | `tickets:write` |
| [`ticketer.ticket.move(id, place)`](#tickets) | `tickets:write` |
| [`ticketer.project.get(project)`](#projects-and-columns) | `projects:read` |
| [`ticketer.project.list()`](#projects-and-columns) | `projects:read` |
| [`ticketer.column.list(project)`](#projects-and-columns) | `projects:read` |
| [`ticketer.timer.every(seconds, callback)`](#timers) | none |
| [`ticketer.action.register(name, callback)`](#actions) | `tickets:read` |
| [`ticketer.webhook.post(url, payload)`](#http) | `network:<host>` |

They do what the HTTP API does, by the same rules. Tickets, projects, columns and
events are plain tables with the API's fields, which `/openapi.yaml` describes.
Changing such a table changes nothing else.

**Errors.** When something fails, such as looking for a ticket that doesn't
exist, a function returns `nil` and a message. A mistake in the script throws an
error: a missing permission, a wrong type of argument, or a field that doesn't
exist. `assert` turns the first kind into the second:

```lua
ticketer.plugin{ permissions = { "tickets:read" } }

local ticket, err = ticketer.ticket.get("NONE-1")
if not ticket then
  ticketer.log.warn(err) -- Ticket not found: NONE-1
end
```

### Events

`ticketer.on(event, callback)` calls the function after each change of that kind,
whoever made it. There can be several functions for one event. Use it while the
plugin loads, not later inside a function.

```lua
ticketer.plugin{ permissions = { "tickets:read" } }

ticketer.on("ticket.moved", function(event)
  local from, to = event.data.from, event.data.to
  if from ~= to then
    ticketer.log.info(event.entity_id .. " went from " .. from .. " to " .. to)
  end
end)
```

| Event | `event.data` |
| --- | --- |
| `ticket.created`, `ticket.deleted` | `ticket` |
| `ticket.updated` | `ticket`, and `previous` with the old values of what changed |
| `ticket.moved` | `ticket`, `from`, `to`, `from_position`, `to_position`. Also for a move inside a column |
| `project.created` | `project`, `columns` |
| `project.updated` | `project`, `previous` |
| `project.deleted` | `project`. Its columns and tickets get no events of their own |
| `column.created`, `column.deleted` | `column` |
| `column.updated` | `column`, `previous` |
| `column.reordered` | `columns` |

Besides `data`, an event has `id`, `type`, `timestamp`, `project` (its key),
`entity_id`, `version`, and:

- `origin`: who made the change. `api` and `mcp` for people and agents,
  `plugin:<name>` for a plugin, `automation:<name>` for a [rule](automations.md).
- `depth`: 0 for people and agents, more for plugins. See [Loops](#loops).

**If the function fails** by throwing an error or taking too long, it is called
again with the same event: after about a second, then after longer and longer
breaks, 10 times in all over about 3 hours. Later events and other plugins don't
wait for it. So:

- It must not matter if a function is called twice for one event. That can also
  happen when the daemon stops in the middle. What a function did before it failed
  stays done.
- An event can come after a newer one. `event.data` is how things were right
  after the change. Use `ticketer.ticket.get` for how they are now.

Nothing is missed while the plugin or the daemon isn't running: those events come
when it is back, unless they are older than the time events are kept for. That is
also so after you disabled a plugin for a while. A plugin gets no events from
before the first time it ran with `ticketer.on`.

### Tickets

`ticketer.ticket.get(id)` returns a ticket. `ticketer.ticket.list(filter)`
returns a list of them. The filter can have `project`, `status`, `label` and `q`,
a text to look for; without one you get every ticket.

```lua
ticketer.plugin{ permissions = { "tickets:read" } }

for _, ticket in ipairs(ticketer.ticket.list{ status = "todo", label = "docs" } or {}) do
  ticketer.log.info(ticket.id .. " has priority " .. ticket.priority)
end
```

`ticketer.ticket.create(fields)` needs `project` and `title`, and takes
`description`, `type`, `status`, `priority`, `assignee` and `labels`.

```lua
ticketer.plugin{ permissions = { "projects:read", "tickets:write" } }

ticketer.on("project.created", function(event)
  assert(ticketer.ticket.create{
    project = event.project,
    title = "Write a README",
    type = "task",
    labels = { "docs" },
  })
end)
```

`ticketer.ticket.update(id, fields)` changes the fields you give it, except
`project`. `labels` replaces all labels, and `""` empties a text.

```lua
ticketer.plugin{ permissions = { "tickets:read", "tickets:write" } }

ticketer.on("ticket.created", function(event)
  local ticket = event.data.ticket
  if ticket.type == "bug" and ticket.title:lower():find("crash", 1, true) then
    assert(ticketer.ticket.update(ticket.id, { priority = "urgent" }))
  end
end)
```

`ticketer.ticket.move(id, place)` puts a ticket in the column `status`. `position`
is the place in the column, **counted from 0** as in the API. Without it, the
ticket goes to the end.

```lua
ticketer.plugin{ permissions = { "tickets:read", "tickets:write" } }

ticketer.on("ticket.updated", function(event)
  local ticket, before = event.data.ticket, event.data.previous
  if before.assignee == "" and ticket.status == "backlog" then
    assert(ticketer.ticket.move(ticket.id, { status = "todo", position = 0 }))
  end
end)
```

All three return the ticket. A plugin without `tickets:read` only gets a table
with its `id`.

### Projects and columns

`ticketer.project.get(project)` and `ticketer.column.list(project)` take a
project's key or id. The columns come in board order. A column's `slug` is the
`status` of the tickets in it.

```lua
ticketer.plugin{ permissions = { "projects:read" } }

for _, project in ipairs(assert(ticketer.project.list())) do
  local slugs = {}
  for _, column in ipairs(assert(ticketer.column.list(project.key))) do
    table.insert(slugs, column.slug)
  end
  ticketer.log.info(project.name .. ": " .. table.concat(slugs, ", "))
end
```

```lua
ticketer.plugin{ permissions = { "projects:read" } }

ticketer.on("column.created", function(event)
  local project = ticketer.project.get(event.project)
  if project then
    ticketer.log.info(project.name .. " has a new column, " .. event.data.column.name)
  end
end)
```

Plugins can't change projects and columns yet, so `projects:write` gives nothing.

### Timers

`ticketer.timer.every(seconds, callback)` calls the function again and again, the
first time after that many seconds. Use it while the plugin loads.

```lua
ticketer.plugin{ permissions = { "tickets:read" } }

ticketer.timer.every(10 * 60, function()
  local waiting = assert(ticketer.ticket.list{ status = "under_review" })
  if #waiting > 0 then
    ticketer.log.info(#waiting .. " tickets are waiting for a review")
  end
end)
```

- From 5 seconds to 30 days, and up to 16 timers for each plugin.
- Runs of a timer never overlap. If one takes longer than the interval, the next
  ones are left out.
- Time starts again when the plugin is reloaded or the daemon starts. So a timer
  of a day may never run on a computer that is turned off every night: use a
  shorter one, and look at the clock with `os.date`.
- A run that fails isn't repeated; the next one comes at its time.

### Actions

`ticketer.action.register(name, callback)` offers something to do with a ticket. It
runs when a person or an agent asks for it, or a [rule](automations.md) does. Use it
while the plugin loads.

This plugin sends a ticket to a chat:

```lua
ticketer.plugin{
  name = "notifier",
  permissions = { "tickets:read", "network:hooks.example.com" },
}

ticketer.action.register("notify.send", function(ticket, config)
  local channel = config.channel or "#general"
  local answer, err = ticketer.webhook.post("https://hooks.example.com/chat", {
    channel = channel,
    text = ticket.id .. " is " .. ticket.status .. ": " .. ticket.title,
  })
  if not answer then
    return nil, "can't send it: " .. err
  end
  return { channel = channel }
end)
```

The function gets the ticket as it is now, and `config`, a table with whatever the
one who runs it gives along, or an empty one. Don't confuse it with
`ticketer.config`, your settings.

Agents see actions with the MCP tool `list_actions` and run them with `run_action`.
Over HTTP:

```bash
curl http://127.0.0.1:7331/api/v1/actions
curl http://127.0.0.1:7331/api/v1/actions/notify.send/run \
  -H 'Content-Type: application/json' -d '{"ticket": "WEB-001", "config": {"channel": "#dev"}}'
```

- **The result** is the first value that the function returns: a text, a number, a
  table and so on, up to 64 KiB as JSON. So the one who runs the action can read
  what is in it.
- **Failing:** return `nil` and a message for what can go wrong, such as a branch
  that exists already. The message goes to the one who ran the action. Throwing an
  error does that too, but it is also logged, and 5 in a row stop the plugin. A
  failed action isn't tried again by itself, unless a rule ran it. Then it is
  better if doing it twice does no harm.
- **Whoever runs it**, an action can do what you granted the plugin, no more and no
  less. Keep in mind that agents can run it with any ticket and any `config`.
- **A name** has up to 64 lower case letters, digits, dashes and underscores, with
  dots between its parts. Names that start with `ticket.`, `project.`, `column.`,
  `webhook.` or `ticketer.` are kept for Ticketer.
- **A name belongs to one plugin.** A plugin that wants the name of another one's
  action isn't loaded, and its status says so. If it ran before, the old version
  goes on. The plugin that you enabled first keeps the name, also after a restart.
- **During a reload** the old version's actions stay until the new one takes over.
  If the new one has an error, they just stay.

### HTTP

`ticketer.webhook.post(url, payload)` sends a table as JSON. If the answer has a
status from 200 to 299, it returns a table with `status` and `body`, a text.
Anything else is a failure: `nil` and a message.

```lua
ticketer.plugin{ permissions = { "tickets:read", "network:hooks.example.com" } }

ticketer.on("ticket.deleted", function(event)
  local answer, err = ticketer.webhook.post("https://hooks.example.com/deleted", {
    id = event.entity_id,
  })
  if not answer then
    error("can't tell about a deleted ticket: " .. err) -- try again later
  end
end)
```

- The host needs the permission `network:<host>`, whatever its address. Redirects
  are not followed, since they could lead to another host.
- Also with the permission, there are no requests to Ticketer itself, to
  link-local and cloud metadata addresses, and to multicast addresses.
- A request may take 4 seconds, and its payload may have 5 MiB as JSON. `body` is
  cut off after 64 KiB.
- An empty table is sent as `{}`, never as `[]`.

Don't write a secret address into the plugin: put it in `config.lua`.

### Loops

A plugin gets events about its own changes too, and two plugins can react to
each other. Ticketer counts: a change by a person or agent has depth 0, a
plugin's reaction to it depth 1, a reaction to that depth 2, and so on. **5 is
the most.** The next change is refused: the function returns `nil` and a message,
and the error is in the log and in the plugin's status. The plugin goes on, and
still gets every event.

What a plugin does on a timer or while it loads has depth 1, and so has an action
that a person or agent runs.

The limit is a safety net, and it can't catch everything. It ends a chain, but
doesn't count how many changes each step makes. It also can't see that a timer
finishes what an event started, or that another program answers a request by
changing something. So look at `event.origin` or `event.depth` yourself:

```lua
ticketer.plugin{ permissions = { "tickets:read", "tickets:write" } }

ticketer.on("ticket.updated", function(event)
  if event.depth > 0 then
    return -- only react to people and agents
  end
  local ticket = event.data.ticket
  local title = ticket.title:gsub("%s+", " ")
  assert(ticketer.ticket.update(ticket.id, { title = title }))
end)
```

## Running a script once

`ticketer run` sends a script to the daemon, which runs it once and gives back what
it logged:

```bash
ticketer run ./todo.lua --allow tickets:read
```

```lua
-- ticketer run --allow tickets:read
for _, ticket in ipairs(assert(ticketer.ticket.list{ status = "todo" })) do
  print(ticket.id, ticket.title)
end
```

`print` and `ticketer.log.info` go to stdout, warnings and errors to stderr. If the
script throws an error, that is printed last, and the command exits with 1. What the
script did before stays done. Use `-` to read the script from stdin.

- It has only the permissions that you give with `--allow`, one for each, and none
  without. There is nothing to enable, and nothing of it stays.
- It has the sandbox and the [limits](#limits) of a plugin, such as 5 seconds. At
  most 4 scripts run at once.
- It has no `ticketer.on`, `ticketer.timer.every` or `ticketer.action.register`,
  because nothing could call it later, no `ticketer.plugin{...}` and no modules, and
  `ticketer.config` is empty. It can't reach plugins or their settings.
- What it changes has the `origin` `script` and depth 1. Plugins get those events.
- What it logs is only given to you, and not written to the daemon's log. After 1
  MiB or 10,000 messages the rest is left out, and it says so.

## Reloading

Ticketer doesn't watch the files: changes are used after `ticketer plugin reload`,
or a restart of the daemon. The new version is loaded completely, then the old one is stopped
and the new one takes over. If the new version has an error, the old one keeps
running and the plugin's status says what is wrong. A plugin whose file is gone
is stopped. A function that is running may finish first, unless you disable the
plugin.

Global variables start empty after a reload.

## The language

Lua 5.1. These are the functions there are:

- `assert`, `error`, `getmetatable`, `ipairs`, `next`, `pairs`, `pcall`,
  `print`, `rawequal`, `rawget`, `rawset`, `require`, `select`, `setmetatable`,
  `tonumber`, `tostring`, `type`, `unpack`, `xpcall`
- `string`, `table`, `math` and `coroutine`, without `string.dump`
- `os.clock`, `os.date`, `os.difftime` and `os.time`

So there are no files, processes, environment variables, `io`, `debug`,
`package`, `load`, `loadstring`, `loadfile` or `dofile`. Differences from
standard Lua:

- `setmetatable` only takes tables, and the metatable of texts is hidden.
- A coroutine can't yield from inside `pcall`, `table.sort`, `string.gsub` or
  another function that isn't written in Lua.
- `string.format` has no `%p` or `*`, and widths of at most two digits.
- A tail call uses up call depth like any other call.

Each plugin has its own globals, and one call to it runs at a time. Plugins
can't reach each other.

## Limits

| | |
| --- | --- |
| Time | 5 seconds for each call, loading included. `pcall` can't catch it |
| Failures | After 5 calls in a row that fail, the plugin is stopped until it is reloaded. Another try with the same event doesn't count |
| Chain of reactions | 5; see [Loops](#loops) |
| Timers | 16, each from 5 seconds to 30 days |
| Actions | 50; 64 KiB as JSON each for `config` and the result |
| A request | 4 seconds, 5 MiB; 64 KiB of the answer |
| A table given to a function | 5 MiB as JSON, 100,000 items, 32 tables inside each other |
| Waiting calls | 32; more are refused. An action is given up after 25 seconds, waiting included |
| Call depth | 200, and 50 coroutines inside each other |
| Blocks and expressions inside each other | 200 |
| A script file | 256 KiB, and 16,384 different names, numbers and texts |
| A text | 8 MiB |
| A list | about 4 million items |
| Memory | See below |

### What the limits don't do

**There is no hard limit on memory.** The Lua engine doesn't count what a script
uses, and plugins share the daemon's memory. Instead, Ticketer checks about
every 10 ms during a call how much the whole daemon grew. Above 512 MB it ends
the call and stops the plugin. That catches a plugin that collects data in a
loop. It has gaps:

- A plugin can use a lot between two checks, or keep a little less than the limit
  from every call. If the computer runs out of memory, the daemon can be killed.
- Something else in the daemon may be what grew. Then the plugin is stopped
  without being at fault.

**A call can't always be ended.** Lua code, and the functions listed above, stop
when their time is up. A function of Ticketer's own that hangs may not. One
second later the plugin is given up: it is stopped, and everything else goes on,
but the hanging call keeps its memory until it returns.

**The sandbox is not a wall between programs.** It limits what a script can
reach. A mistake in the engine or in Ticketer could still let it do more, since
plugins run inside the daemon. Don't enable a plugin you have a reason to
distrust.
