# Lua API

What [plugins](lua.md) can call, and the Lua they are written in. The examples are complete
plugins.

## Functions

| Function | Permission |
| --- | --- |
| [`ticketer.on(event, callback)`](#events) | `tickets:read` for `ticket.*` and `agent.*`, `projects:read` for `project.*` and `column.*` |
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
| [`ticketer.agent.start(options)`](#agents) | `agents:start` |
| [`ticketer.agent.resume(ticket)`](#agents) | `agents:start` |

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

## Events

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
| `agent.started`, `agent.failed` | `ticket` (only its id), `started_by`, `agent`, `purpose` (`work` or `refine`), `model`, `effort` |
| `agent.changed`, `agent.ended` | The same, and `state`: `waiting` if it needs the user in its session or `working` if it goes on, and for an agent that ended `finished`, `stopped`, `failed` or `unknown` |
| `questions.asked`, `questions.answered`, `spec.proposed`, `spec.approved` | `ticket` (only its id), `asked_by` |

Besides `data`, an event has `id`, `type`, `timestamp`, `project` (its key),
`entity_id`, `version`, and:

- `origin`: who made the change. `api` and `mcp` for people and agents,
  `plugin:<name>` for a plugin, `automation:<name>` for a [rule](automations.md).
- `depth`: 0 for people and agents, more for plugins. See [Loops](lua.md#loops).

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

## Tickets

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
`description`, `type`, `status`, `priority`, `effort`, `source`, `assignee` and `labels`.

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

## Projects and columns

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

## Timers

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

## Actions

`ticketer.action.register(name, callback)` offers something to do with a ticket. It
runs when a person or an agent asks for it, or a [rule](automations.md) does. Use it
while the plugin loads.

This plugin sends a ticket to a chat:

```lua
ticketer.plugin{
  name = "notifier",
  description = "Posts where a ticket is to our chat",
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

## HTTP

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

## Agents

`ticketer.agent.start(options)` starts a coding agent on a ticket, in the background.
The plugin [start-agent](start-agent.md) does this for tickets that you move to In
Progress, and that page says what the agent does and where.

```lua
ticketer.plugin{ permissions = { "tickets:read", "agents:start" } }

-- Plans each story that is ready, and changes nothing.
ticketer.on("ticket.moved", function(event)
  local ticket = event.data.ticket
  if ticket.type == "story" and event.data.to == "todo" and event.origin == "api" then
    assert(ticketer.agent.start{ ticket = ticket.id, agent = "claude", model = "opus", permission_mode = "plan" })
  end
end)
```

| Option | |
| --- | --- |
| `ticket` | The ticket's id. Required |
| `agent` | `claude`, `codex`, `opencode`, `gemini`, `copilot` or `cursor`: see [Choose an agent](start-agent.md#choose-an-agent). Required: nobody has all of them, so none is assumed |
| `model`, `effort` | As the agent takes them. Without them, the user's settings apply. Not every agent has an effort |
| `permission_mode` | Claude only, as for the command `claude`. `bypassPermissions` can't be chosen |
| `worktree` | `true` gives the agent a copy of the code of its own |
| `refine` | `true` starts an agent that only [refines](refine.md) the ticket. It can read, ask and propose a spec, and change nothing. It can't have a `worktree` or a `permission_mode`. Only `claude`, `codex` and `opencode` can |
| `graphify` | With `refine`, lets it query the graph of [graphify](refine.md#with-graphify), if the source has one |

- It is not a way to run commands: it starts only one of the agents above, only in a
  [source](sources.md) of the ticket's project, and you can't choose what it is
  told.
- It returns at once, with `id` and `ticket`. Whether the start worked comes later, as
  an event `agent.started` or `agent.failed`, and that it ended as `agent.ended`. Why it failed is on the ticket, for the
  user.
- An agent can't start another one, also not by running your plugin's action over MCP.
- It is refused while an agent is at work on the ticket, or three are on others.
- One event starts one agent for a ticket, also if it is delivered again.
- Check `event.origin`, as above. Otherwise an agent that moves a ticket starts the
  next one.

An agent that [asked something](questions.md) has stopped.
`ticketer.agent.resume(ticket)` lets it go on once you have answered:

```lua
ticketer.plugin{ permissions = { "tickets:read", "agents:start" } }

ticketer.on("questions.answered", function(event)
  assert(ticketer.agent.resume(event.entity_id) ~= nil)
end)
```

It is for the last agent that was started on the ticket, if your plugin did that, and returns what
`start` does, or `false` if somebody else started it. The agent is the one that was started then. If it doesn't have that session any
more, a new agent is started in the same way.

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
